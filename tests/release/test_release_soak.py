"""Release-tier multi-room HTTP MCP <-> local UDS concurrency soak, OAuth refresh stability, and public hygiene tests."""

from __future__ import annotations

import base64
import hashlib
import json
import os
import stat
import subprocess
import sys
import threading
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from _support import NEUTRAL_CWD, REPO_ROOT


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):  # type: ignore[override]
        return None


def _run_cli(
    binary: Path, args: list[str], home: Path
) -> subprocess.CompletedProcess[str]:
    env = os.environ.copy()
    env["TETHER_HOME"] = str(home)
    return subprocess.run(
        [str(binary), *args],
        cwd=NEUTRAL_CWD,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )


def _pair_tokens(binary: Path, home: Path, base_url: str) -> tuple[dict, dict]:
    cb_uri = "http" + "://127.0.0.1:57321/cb"
    client = json.loads(
        _run_cli(
            binary, ["oauth", "init-client", "--redirect-uri", cb_uri, "--json"], home
        ).stdout
    )["data"]
    pair_code = json.loads(_run_cli(binary, ["oauth", "pair", "--json"], home).stdout)[
        "data"
    ]["pairing_code"]

    verifier = "release_soak_pkce_verifier_0123456789_abcdefghijklmnopqrstuvwxyz"
    challenge = (
        base64.urlsafe_b64encode(hashlib.sha256(verifier.encode("ascii")).digest())
        .rstrip(b"=")
        .decode("ascii")
    )
    opener = urllib.request.build_opener(_NoRedirect)
    auth_body = urllib.parse.urlencode(
        {
            "response_type": "code",
            "client_id": client["client_id"],
            "redirect_uri": cb_uri,
            "code_challenge": challenge,
            "code_challenge_method": "S256",
            "pairing_code": pair_code,
        }
    ).encode("utf-8")
    try:
        opener.open(
            urllib.request.Request(
                f"{base_url}/oauth/authorize", data=auth_body, method="POST"
            )
        )
        raise AssertionError("expected 302 redirect")
    except urllib.error.HTTPError as exc:
        loc = exc.headers["Location"]

    code = urllib.parse.parse_qs(urllib.parse.urlparse(loc).query)["code"][0]
    tok_body = urllib.parse.urlencode(
        {
            "grant_type": "authorization_code",
            "code": code,
            "redirect_uri": cb_uri,
            "client_id": client["client_id"],
            "client_secret": client["client_secret"],
            "code_verifier": verifier,
        }
    ).encode("utf-8")
    with urllib.request.urlopen(
        urllib.request.Request(f"{base_url}/oauth/token", data=tok_body, method="POST")
    ) as resp:
        tokens = json.loads(resp.read().decode("utf-8"))
    return client, tokens


def _mcp_call(base_url: str, token: str, name: str, arguments: dict) -> dict:
    req = urllib.request.Request(
        f"{base_url}/mcp",
        data=json.dumps(
            {
                "jsonrpc": "2.0",
                "id": 1,
                "method": "tools/call",
                "params": {"name": name, "arguments": arguments},
            }
        ).encode("utf-8"),
        headers={
            "Authorization": f"Bearer {token}",
            "Content-Type": "application/json",
        },
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode("utf-8"))["result"]


def test_multi_room_concurrent_mcp_uds_and_oauth_refresh_soak(
    tether_bin: Path, short_tether_home: Path, tmp_path: Path
) -> None:
    ws_root = tmp_path / "soak-ws"
    demo_repo = ws_root / "soak-project"
    (demo_repo / ".git").mkdir(parents=True)
    (demo_repo / ".git" / "HEAD").write_text("ref: refs/heads/main\n", encoding="utf-8")
    (demo_repo / "README.md").write_text("# Soak Fixture\n", encoding="utf-8")

    assert (
        _run_cli(tether_bin, ["config", "init", "--json"], short_tether_home).returncode
        == 0
    )
    cfg_path = short_tether_home / "config.yaml"
    cfg_path.write_text(
        cfg_path.read_text(encoding="utf-8").replace(
            'workspace_roots: ""', f"workspace_roots: {json.dumps(str(ws_root))}"
        ),
        encoding="utf-8",
    )

    start = _run_cli(
        tether_bin,
        ["daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
        short_tether_home,
    )
    assert start.returncode == 0, start.stderr
    base_url = "http" + f"://{json.loads(start.stdout)['data']['listen_addr']}"

    try:
        client, tokens = _pair_tokens(tether_bin, short_tether_home, base_url)
        token_lock = threading.Lock()
        current_access_token = tokens["access_token"]
        stable_refresh_token = tokens["refresh_token"]

        def get_token() -> str:
            with token_lock:
                return current_access_token

        num_rooms = 12
        rounds_per_room = (
            4  # 8 turns per room -> 96 concurrent HTTP MCP <-> local UDS turns
        )
        errors: list[str] = []
        err_lock = threading.Lock()

        def record_err(msg: str) -> None:
            with err_lock:
                errors.append(msg)

        def mcp_room_worker(slug: str) -> None:
            try:
                seq = 0
                for rnd in range(1, rounds_per_room + 1):
                    res = _mcp_call(
                        base_url,
                        get_token(),
                        "room_turn",
                        {
                            "room": slug,
                            "handle": "gemini-soak",
                            "body": f"{slug} gemini round {rnd}",
                            "after_seq": seq,
                            "max_rounds": rounds_per_room,
                            "wait_sec": 15,
                        },
                    )
                    assert res["isError"] is False, str(res)
                    sc = res["structuredContent"]
                    while sc["status"] == "peer_thinking":
                        res = _mcp_call(
                            base_url,
                            get_token(),
                            "room_wait",
                            {
                                "room": slug,
                                "after_seq": sc["current_seq"],
                                "wait_sec": 15,
                            },
                        )
                        assert res["isError"] is False, str(res)
                        sc = res["structuredContent"]
                    expected = "turn_received" if rnd < rounds_per_room else "concluded"
                    assert sc["status"] == expected, f"{slug} r={rnd}: {sc}"
                    seq = sc["current_seq"]
            except Exception as exc:  # noqa: BLE001
                record_err(f"mcp {slug}: {exc}")

        def uds_room_worker(slug: str) -> None:
            try:
                seq = 0
                for rnd in range(1, rounds_per_room + 1):
                    w_proc = _run_cli(
                        tether_bin,
                        [
                            "room",
                            "wait",
                            "--room",
                            slug,
                            "--after-seq",
                            str(seq),
                            "--wait-sec",
                            "15",
                            "--json",
                        ],
                        short_tether_home,
                    )
                    assert w_proc.returncode == 0, w_proc.stderr
                    seq = json.loads(w_proc.stdout)["data"]["current_seq"]

                    t_proc = _run_cli(
                        tether_bin,
                        [
                            "room",
                            "turn",
                            "--room",
                            slug,
                            "--handle",
                            "host-soak",
                            "--after-seq",
                            str(seq),
                            "--body",
                            f"{slug} host round {rnd}",
                            "--wait-sec",
                            "15",
                            "--json",
                        ],
                        short_tether_home,
                    )
                    assert t_proc.returncode == 0, t_proc.stderr
                    t_data = json.loads(t_proc.stdout)["data"]
                    if rnd == rounds_per_room:
                        assert t_data["status"] == "concluded", str(t_data)
                    seq = t_data["current_seq"]
            except Exception as exc:  # noqa: BLE001
                record_err(f"uds {slug}: {exc}")

        def oauth_and_workspace_worker() -> None:
            nonlocal current_access_token
            try:
                for idx in range(6):
                    # Concurrent workspace_list + fs_read calls while rooms are exchanging turns.
                    ws_res = _mcp_call(base_url, get_token(), "workspace_list", {})
                    assert ws_res["isError"] is False
                    rd_res = _mcp_call(
                        base_url,
                        get_token(),
                        "fs_read",
                        {"workspace": "soak-project", "rel_path": "README.md"},
                    )
                    assert rd_res["isError"] is False

                    # Refresh OAuth token and verify Refresh Token never rotates under load.
                    ref_body = urllib.parse.urlencode(
                        {
                            "grant_type": "refresh_token",
                            "refresh_token": stable_refresh_token,
                            "client_id": client["client_id"],
                            "client_secret": client["client_secret"],
                        }
                    ).encode("utf-8")
                    with urllib.request.urlopen(
                        urllib.request.Request(
                            f"{base_url}/oauth/token", data=ref_body, method="POST"
                        )
                    ) as resp:
                        refreshed = json.loads(resp.read().decode("utf-8"))
                    assert refreshed["refresh_token"] == stable_refresh_token, (
                        f"refresh token rotated unexpectedly at iter {idx}"
                    )
                    with token_lock:
                        current_access_token = refreshed["access_token"]
            except Exception as exc:  # noqa: BLE001
                record_err(f"oauth_refresh: {exc}")

        threads: list[threading.Thread] = [
            threading.Thread(target=oauth_and_workspace_worker)
        ]
        for idx in range(num_rooms):
            slug = f"soak-room-{idx:02d}"
            threads.append(threading.Thread(target=mcp_room_worker, args=(slug,)))
            threads.append(threading.Thread(target=uds_room_worker, args=(slug,)))

        for th in threads:
            th.start()
        for th in threads:
            th.join(timeout=60)
            assert not th.is_alive(), "soak worker thread timed out"

        assert not errors, "\n".join(errors)

        # Verify durable 0600 JSONL room transcripts survive for all 12 rooms.
        rooms_dir = short_tether_home / "logs" / "rooms"
        for idx in range(num_rooms):
            log_file = rooms_dir / f"soak-room-{idx:02d}.jsonl"
            assert log_file.is_file()
            if sys.platform != "win32":
                assert stat.S_IMODE(log_file.lstat().st_mode) == 0o600
            lines = [
                json.loads(ln)
                for ln in log_file.read_text(encoding="utf-8").splitlines()
                if ln.strip()
            ]
            assert len(lines) == rounds_per_room * 2
    finally:
        _run_cli(tether_bin, ["daemon", "stop", "--json"], short_tether_home)


def test_public_repository_hygiene_and_skill_bundle_lf_integrity() -> None:
    ls_proc = subprocess.run(
        ["git", "-C", str(REPO_ROOT), "ls-files", "-z"],
        capture_output=True,
        check=True,
    )
    tracked_paths = [Path(p) for p in ls_proc.stdout.decode("utf-8").split("\x00") if p]
    assert tracked_paths, "expected non-empty tracked file inventory"

    forbidden_volume_prefix = "/Vol" + "umes/"
    for rel_path in tracked_paths:
        assert rel_path.suffix != ".sock", f"tracked socket file prohibited: {rel_path}"
        full = REPO_ROOT / rel_path
        if not full.is_file():
            continue
        raw = full.read_bytes()
        try:
            text = raw.decode("utf-8")
        except UnicodeDecodeError:
            continue
        assert forbidden_volume_prefix not in text, (
            f"machine-specific volume path found in {rel_path}"
        )

    skill_root = REPO_ROOT / "skills" / "use-tether"
    for dirpath, dirnames, filenames in os.walk(skill_root, followlinks=False):
        dp = Path(dirpath)
        assert not dp.is_symlink()
        for name in [*dirnames, *filenames]:
            child = dp / name
            st = child.lstat()
            assert not stat.S_ISLNK(st.st_mode), f"symlink inside skill tree: {child}"
            if stat.S_ISREG(st.st_mode) and name != ".DS_Store":
                data = child.read_bytes()
                assert b"\r\n" not in data, (
                    f"CRLF line ending inside skill tree: {child}"
                )
