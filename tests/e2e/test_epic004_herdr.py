"""Black-box E2E tests for unified herdr-core (hc 0.1.20+) adapter."""

from __future__ import annotations

import base64
import contextlib
import hashlib
import json
import os
import socket
import subprocess
import sys
import tempfile
import threading
import urllib.error
import urllib.parse
import urllib.request
from collections.abc import Iterator
from pathlib import Path

import pytest
from _support import NEUTRAL_CWD, SHORT_TMP_DIR

REPO_ROOT = Path(__file__).resolve().parents[2]


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):  # type: ignore[override]
        return None


@contextlib.contextmanager
def _mock_core_socket() -> Iterator[Path]:
    """Run a minimal in-process AF_UNIX JSON-RPC 2.0 herdr-core mock."""
    if not hasattr(socket, "AF_UNIX"):
        pytest.skip("AF_UNIX not supported by this Python build")
    with tempfile.TemporaryDirectory(prefix="tt-hc-", dir=SHORT_TMP_DIR) as tmp_dir:
        sock_path = Path(tmp_dir) / "hc.sock"
        srv = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        srv.bind(str(sock_path))
        srv.listen(8)
        srv.settimeout(0.2)
        stop = threading.Event()

        def _handle(conn: socket.socket) -> None:
            try:
                buf = b""
                while not stop.is_set():
                    chunk = conn.recv(4096)
                    if not chunk:
                        return
                    buf += chunk
                    while b"\n" in buf:
                        line, buf = buf.split(b"\n", 1)
                        req = json.loads(line.decode("utf-8"))
                        method = req.get("method")
                        if method == "hello":
                            resp = {
                                "jsonrpc": "2.0",
                                "id": req["id"],
                                "result": {"generation": 7, "protocol": 1},
                            }
                        elif method == "server.status":
                            resp = {
                                "jsonrpc": "2.0",
                                "id": req["id"],
                                "result": {
                                    "core": {"id": "e2e-core"},
                                    "pid": os.getpid(),
                                    "version": "0.1.23",
                                },
                            }
                        else:
                            resp = {
                                "jsonrpc": "2.0",
                                "id": req["id"],
                                "error": {"code": -32601, "message": "not found"},
                            }
                        conn.sendall((json.dumps(resp) + "\n").encode("utf-8"))
            except OSError:
                return
            finally:
                conn.close()

        def _serve() -> None:
            while not stop.is_set():
                try:
                    conn, _ = srv.accept()
                except TimeoutError:
                    continue
                except OSError:
                    return
                threading.Thread(target=_handle, args=(conn,), daemon=True).start()

        t = threading.Thread(target=_serve, daemon=True)
        t.start()
        try:
            yield sock_path
        finally:
            stop.set()
            srv.close()
            t.join(timeout=1.0)


@contextlib.contextmanager
def _mock_airlock_socket(locked: bool) -> Iterator[Path]:
    """Run a minimal in-process HTTP-over-AF_UNIX airlock.sock mock."""
    if not hasattr(socket, "AF_UNIX"):
        pytest.skip("AF_UNIX not supported by this Python build")
    with tempfile.TemporaryDirectory(prefix="tt-al-", dir=SHORT_TMP_DIR) as tmp_dir:
        al_home = Path(tmp_dir)
        run_dir = al_home / "run"
        run_dir.mkdir(mode=0o700)
        sock_path = run_dir / "airlock.sock"
        srv = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        srv.bind(str(sock_path))
        srv.listen(8)
        srv.settimeout(0.2)
        stop = threading.Event()
        payload = json.dumps(
            {
                "schema": "airlock.envelope/v1",
                "ok": True,
                "data": {"pane": {"takeover": {"locked": locked}}},
                "request_id": "req_e2e0000000000001",
            }
        ).encode("utf-8")

        def _handle(conn: socket.socket) -> None:
            try:
                _ = conn.recv(4096)
                resp = (
                    b"HTTP/1.1 200 OK\r\n"
                    b"Content-Type: application/json\r\n"
                    + f"Content-Length: {len(payload)}\r\n".encode("ascii")
                    + b"Connection: close\r\n\r\n"
                    + payload
                )
                conn.sendall(resp)
            except OSError:
                return
            finally:
                conn.close()

        def _serve() -> None:
            while not stop.is_set():
                try:
                    conn, _ = srv.accept()
                except TimeoutError:
                    continue
                except OSError:
                    return
                threading.Thread(target=_handle, args=(conn,), daemon=True).start()

        t = threading.Thread(target=_serve, daemon=True)
        t.start()
        try:
            yield al_home
        finally:
            stop.set()
            srv.close()
            t.join(timeout=1.0)


def _build_fake_hc_bin(out_dir: Path) -> Path:
    env = os.environ.copy()
    env.update(GOTOOLCHAIN="local", GOPROXY="off", GOSUMDB="off")
    fake_hc = out_dir / ("fake-hc.exe" if sys.platform == "win32" else "fake-hc")
    proc = subprocess.run(
        [
            "go",
            "build",
            "-trimpath",
            "-o",
            str(fake_hc),
            "./tests/integration/fakebins/hc",
        ],
        cwd=REPO_ROOT,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc.returncode == 0, proc.stderr
    return fake_hc


def _run_cli(
    binary: Path, args: list[str], home: Path, extra_env: dict[str, str]
) -> subprocess.CompletedProcess[str]:
    env = os.environ.copy()
    env["TETHER_HOME"] = str(home)
    env.update(extra_env)
    return subprocess.run(
        [str(binary), *args],
        cwd=NEUTRAL_CWD,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )


def _pair_and_get_token(
    binary: Path, home: Path, base: str, extra_env: dict[str, str]
) -> str:
    cb_uri = "http" + "://127.0.0.1:54324/cb"
    init_res = _run_cli(
        binary,
        ["oauth", "init-client", "--redirect-uri", cb_uri, "--json"],
        home,
        extra_env,
    )
    client = json.loads(init_res.stdout)["data"]
    pair_res = _run_cli(binary, ["oauth", "pair", "--json"], home, extra_env)
    pair_code = json.loads(pair_res.stdout)["data"]["pairing_code"]

    verifier = "epic004_pkce_verifier_0123456789_abcdefghijklmnopqrstuvwxyz"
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
                f"{base}/oauth/authorize", data=auth_body, method="POST"
            )
        )
        raise AssertionError("expected 302")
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
        urllib.request.Request(f"{base}/oauth/token", data=tok_body, method="POST")
    ) as resp:
        return json.loads(resp.read().decode("utf-8"))["access_token"]


def _mcp_call(base: str, token: str, name: str, arguments: dict) -> dict:
    req = urllib.request.Request(
        f"{base}/mcp",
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
    with urllib.request.urlopen(req) as resp:
        return json.loads(resp.read().decode("utf-8"))["result"]


def test_herdr_core_survives_daemon_restart_and_rejects_legacy_runtimes(
    tether_bin: Path, short_tether_home: Path, tmp_path: Path
) -> None:
    fake_hc = _build_fake_hc_bin(tmp_path)
    ws_root = tmp_path / "ws"
    repo_dir = ws_root / "tether"
    (repo_dir / ".git").mkdir(parents=True)
    (repo_dir / ".git" / "HEAD").write_text("ref: refs/heads/main\n", encoding="utf-8")

    hc_state = tmp_path / "hc_state.json"
    isolated_airlock = tmp_path / "airlock-absent"

    with _mock_core_socket() as hc_sock:
        extra_env = {
            "TETHER_HC_BIN": str(fake_hc),
            "TETHER_HERDR_APP_BIN": "none",
            "HC_SOCKET": str(hc_sock),
            "AIRLOCK_HOME": str(isolated_airlock),
            "FAKE_HC_STATE": str(hc_state),
            "HERDR_PANE_ID": "caller-pane-99",
        }

        _run_cli(tether_bin, ["config", "init", "--json"], short_tether_home, extra_env)
        cfg = short_tether_home / "config.yaml"
        cfg.write_text(
            cfg.read_text(encoding="utf-8").replace(
                'workspace_roots: ""', f"workspace_roots: {json.dumps(str(ws_root))}"
            )
            + 'default_runtime: "tui"\ntui_session: "legacy"\n',
            encoding="utf-8",
        )

        start = _run_cli(
            tether_bin,
            ["daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
            short_tether_home,
            extra_env,
        )
        assert start.returncode == 0, start.stderr
        base = "http" + f"://{json.loads(start.stdout)['data']['listen_addr']}"

        try:
            token = _pair_and_get_token(tether_bin, short_tether_home, base, extra_env)

            for bad_rt in ("tui", "all", "bogus"):
                rej = _mcp_call(
                    base,
                    token,
                    "herdr_open",
                    {"runtime": bad_rt, "workspace": "tether"},
                )
                assert rej["isError"] is True
                assert (
                    rej["structuredContent"]["error"]["code"] == "UNSUPPORTED_RUNTIME"
                )

            # Default (omitted runtime) routes directly to herdr-core (hc) with [C] <-> c- normalization.
            core_open = _mcp_call(
                base,
                token,
                "herdr_open",
                {
                    "workspace": "tether",
                    "name": "core-job",
                    "command": "make build",
                },
            )
            assert core_open["isError"] is False
            assert core_open["structuredContent"]["runtime"] == "core"
            assert core_open["structuredContent"]["name"] == "c-tether-core-job"
            assert (
                core_open["structuredContent"]["display_name"] == "[C] tether-core-job"
            )
            assert core_open["structuredContent"]["labels"]["subagent_pane"] == "1"
            core_id = core_open["structuredContent"]["target"]

            # Restart tether daemon and confirm the terminal remains alive and owned.
            restart = _run_cli(
                tether_bin,
                ["daemon", "restart", "--listen-addr", "127.0.0.1:0", "--json"],
                short_tether_home,
                extra_env,
            )
            assert restart.returncode == 0, restart.stderr
            base = "http" + f"://{json.loads(restart.stdout)['data']['listen_addr']}"

            core_list = _mcp_call(base, token, "herdr_list", {})
            assert core_list["isError"] is False
            assert core_list["structuredContent"]["runtime"] == "core"
            assert len(core_list["structuredContent"]["panes"]) == 1
            assert core_list["structuredContent"]["panes"][0]["target"] == core_id
            assert core_list["structuredContent"]["panes"][0]["owned_by_tether"] is True

            send_res = _mcp_call(
                base,
                token,
                "herdr_send",
                {"target": core_id, "input": "echo hello", "wait": True},
            )
            assert send_res["isError"] is False
            assert "echo hello" in send_res["structuredContent"]["scrollback"]["lines"]

            close_res = _mcp_call(base, token, "herdr_close", {"target": core_id})
            assert close_res["isError"] is False
            assert close_res["structuredContent"]["closed"] is True

            # Verify HERDR_PANE_ID was scrubbed before reaching fake-hc.
            recorded_hc = json.loads(hc_state.read_text(encoding="utf-8"))
            for inv in recorded_hc["invocations"]:
                assert "HERDR_PANE_ID" not in inv["env"]
        finally:
            _run_cli(
                tether_bin, ["daemon", "stop", "--json"], short_tether_home, extra_env
            )


def test_airlock_takeover_lock_blocks_herdr_send_and_close(
    tether_bin: Path, short_tether_home: Path, tmp_path: Path
) -> None:
    fake_hc = _build_fake_hc_bin(tmp_path)
    ws_root = tmp_path / "ws"
    repo_dir = ws_root / "tether"
    (repo_dir / ".git").mkdir(parents=True)
    (repo_dir / ".git" / "HEAD").write_text("ref: refs/heads/main\n", encoding="utf-8")

    hc_state = tmp_path / "hc_state.json"

    with _mock_core_socket() as hc_sock, _mock_airlock_socket(locked=True) as al_home:
        extra_env = {
            "TETHER_HC_BIN": str(fake_hc),
            "TETHER_HERDR_APP_BIN": "none",
            "HC_SOCKET": str(hc_sock),
            "AIRLOCK_HOME": str(al_home),
            "FAKE_HC_STATE": str(hc_state),
        }

        _run_cli(tether_bin, ["config", "init", "--json"], short_tether_home, extra_env)
        cfg = short_tether_home / "config.yaml"
        cfg.write_text(
            cfg.read_text(encoding="utf-8").replace(
                'workspace_roots: ""', f"workspace_roots: {json.dumps(str(ws_root))}"
            ),
            encoding="utf-8",
        )

        start = _run_cli(
            tether_bin,
            ["daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
            short_tether_home,
            extra_env,
        )
        assert start.returncode == 0, start.stderr
        base = "http" + f"://{json.loads(start.stdout)['data']['listen_addr']}"

        try:
            token = _pair_and_get_token(tether_bin, short_tether_home, base, extra_env)

            opened = _mcp_call(
                base,
                token,
                "herdr_open",
                {"workspace": "tether", "name": "[C] rev-lock"},
            )
            assert opened["isError"] is False
            assert opened["structuredContent"]["name"] == "c-rev-lock"
            assert opened["structuredContent"]["display_name"] == "[C] rev-lock"
            core_id = opened["structuredContent"]["target"]

            send_res = _mcp_call(
                base, token, "herdr_send", {"target": core_id, "input": "nope"}
            )
            assert send_res["isError"] is True
            assert send_res["structuredContent"]["error"]["code"] == "TAKEOVER_LOCKED"

            close_res = _mcp_call(base, token, "herdr_close", {"target": core_id})
            assert close_res["isError"] is True
            assert close_res["structuredContent"]["error"]["code"] == "TAKEOVER_LOCKED"
        finally:
            _run_cli(
                tether_bin, ["daemon", "stop", "--json"], short_tether_home, extra_env
            )
