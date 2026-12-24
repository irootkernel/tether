"""Black-box E2E tests for EPIC-004 & EPIC-006 multi-session herdr-tui (0.9.5+) and Herdr Desktop herdr-core (hc 0.1.20+) adapters."""

from __future__ import annotations

import base64
import hashlib
import json
import os
import subprocess
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):  # type: ignore[override]
        return None


def _build_fake_herdr_bins(out_dir: Path) -> tuple[Path, Path]:
    env = os.environ.copy()
    env.update(GOTOOLCHAIN="local", GOPROXY="off", GOSUMDB="off")
    fake_herdr = out_dir / "fake-herdr"
    fake_hc = out_dir / "fake-hc"
    for out_bin, pkg in [
        (fake_herdr, "./tests/integration/fakebins/herdr"),
        (fake_hc, "./tests/integration/fakebins/hc"),
    ]:
        proc = subprocess.run(
            ["go", "build", "-trimpath", "-o", str(out_bin), pkg],
            cwd=REPO_ROOT,
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )
        assert proc.returncode == 0, proc.stderr
    return fake_herdr, fake_hc


def _run_cli(
    binary: Path, args: list[str], home: Path, extra_env: dict[str, str]
) -> subprocess.CompletedProcess[str]:
    env = os.environ.copy()
    env["TETHER_HOME"] = str(home)
    env.update(extra_env)
    return subprocess.run(
        [str(binary), *args],
        cwd=Path("/tmp"),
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


def test_epic004_dual_herdr_tui_and_core_survive_daemon_restart(
    tether_bin: Path, short_tether_home: Path, tmp_path: Path
) -> None:
    fake_herdr, fake_hc = _build_fake_herdr_bins(tmp_path)
    ws_root = tmp_path / "ws"
    repo_dir = ws_root / "tether"
    (repo_dir / ".git").mkdir(parents=True)
    (repo_dir / ".git" / "HEAD").write_text("ref: refs/heads/main\n", encoding="utf-8")

    herdr_state = tmp_path / "herdr_state.json"
    hc_state = tmp_path / "hc_state.json"
    extra_env = {
        "TETHER_HERDR_BIN": str(fake_herdr),
        "TETHER_HC_BIN": str(fake_hc),
        "FAKE_HERDR_STATE": str(herdr_state),
        "FAKE_HC_STATE": str(hc_state),
        "HERDR_PANE_ID": "caller-pane-99",
    }

    _run_cli(tether_bin, ["config", "init", "--json"], short_tether_home, extra_env)
    cfg = short_tether_home / "config.yaml"
    cfg.write_text(
        cfg.read_text(encoding="utf-8").replace(
            'workspace_roots: ""', f'workspace_roots: "{ws_root}"'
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

        # Because both tui:default and core:default are live, omitting runtime+session fails closed!
        ambig_open = _mcp_call(base, token, "herdr_open", {"workspace": "tether"})
        assert ambig_open["isError"] is True
        assert (
            ambig_open["structuredContent"]["error"]["code"] == "HERDR_SESSION_REQUIRED"
        )

        tui_open = _mcp_call(
            base,
            token,
            "herdr_open",
            {
                "runtime": "tui",
                "workspace": "tether",
                "name": "tui-job",
                "command": "make test",
            },
        )
        assert tui_open["isError"] is False
        tui_id = tui_open["structuredContent"]["target"]

        core_open = _mcp_call(
            base,
            token,
            "herdr_open",
            {
                "runtime": "core",
                "workspace": "tether",
                "name": "core-job",
                "command": "make build",
            },
        )
        assert core_open["isError"] is False
        core_id = core_open["structuredContent"]["target"]

        # Restart tether daemon and confirm both panes remain alive and owned!
        restart = _run_cli(
            tether_bin,
            ["daemon", "restart", "--listen-addr", "127.0.0.1:0", "--json"],
            short_tether_home,
            extra_env,
        )
        assert restart.returncode == 0, restart.stderr
        base = "http" + f"://{json.loads(restart.stdout)['data']['listen_addr']}"

        unified_list = _mcp_call(base, token, "herdr_list", {})
        assert unified_list["structuredContent"]["runtime"] == "all"
        assert len(unified_list["structuredContent"]["panes"]) == 2

        tui_list = _mcp_call(base, token, "herdr_list", {"runtime": "tui"})
        assert tui_list["structuredContent"]["panes"][0]["target"] == tui_id
        assert tui_list["structuredContent"]["panes"][0]["owned_by_tether"] is True

        core_list = _mcp_call(base, token, "herdr_list", {"runtime": "core"})
        assert core_list["structuredContent"]["panes"][0]["target"] == core_id
        assert core_list["structuredContent"]["panes"][0]["owned_by_tether"] is True

        # Verify HERDR_PANE_ID was scrubbed before reaching fake-herdr.
        recorded_herdr = json.loads(herdr_state.read_text(encoding="utf-8"))
        for inv in recorded_herdr["invocations"]:
            assert "HERDR_PANE_ID" not in inv["env"]
    finally:
        _run_cli(tether_bin, ["daemon", "stop", "--json"], short_tether_home, extra_env)


def test_epic006_multi_session_tui_workspace_matching_and_desktop_core_isolation(
    tether_bin: Path, short_tether_home: Path, tmp_path: Path
) -> None:
    fake_herdr, fake_hc = _build_fake_herdr_bins(tmp_path)
    ws_root = tmp_path / "ws"
    for slug in ("tether", "aquarium"):
        repo_dir = ws_root / slug
        (repo_dir / ".git").mkdir(parents=True)
        (repo_dir / ".git" / "HEAD").write_text(
            "ref: refs/heads/main\n", encoding="utf-8"
        )

    herdr_state = tmp_path / "herdr_multi_state.json"
    hc_state = tmp_path / "hc_multi_state.json"
    extra_env = {
        "TETHER_HERDR_BIN": str(fake_herdr),
        "TETHER_HC_BIN": str(fake_hc),
        "FAKE_HERDR_STATE": str(herdr_state),
        "FAKE_HERDR_SESSIONS": "rk-aquarium,rk-product",
        "FAKE_HC_STATE": str(hc_state),
    }

    _run_cli(tether_bin, ["config", "init", "--json"], short_tether_home, extra_env)
    cfg = short_tether_home / "config.yaml"
    cfg.write_text(
        cfg.read_text(encoding="utf-8").replace(
            'workspace_roots: ""', f'workspace_roots: "{ws_root}"'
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

        # 1. Omitting session on runtime="tui" with rk-aquarium + rk-product returns HERDR_SESSION_REQUIRED.
        tui_ambig = _mcp_call(
            base, token, "herdr_open", {"runtime": "tui", "workspace": "tether"}
        )
        assert tui_ambig["isError"] is True
        assert (
            tui_ambig["structuredContent"]["error"]["code"] == "HERDR_SESSION_REQUIRED"
        )
        assert set(tui_ambig["structuredContent"]["error"]["sessions"]) == {
            "rk-aquarium",
            "rk-product",
        }

        # 2. First open in rk-aquarium creates dedicated workspace w1; second open for same repo creates tab w1:t2 in w1;
        #    opening a different repo ("aquarium") in rk-aquarium creates dedicated workspace w2 instead of polluting w1!
        aq_open1 = _mcp_call(
            base,
            token,
            "herdr_open",
            {
                "runtime": "tui",
                "session": "rk-aquarium",
                "workspace": "tether",
                "name": "tether-main",
                "command": "echo ready",
            },
        )
        assert aq_open1["isError"] is False
        assert aq_open1["structuredContent"]["target"] == "w1:p1"
        assert aq_open1["structuredContent"]["workspace_id"] == "w1"

        aq_open2 = _mcp_call(
            base,
            token,
            "herdr_open",
            {
                "runtime": "tui",
                "session": "rk-aquarium",
                "workspace": "tether",
                "name": "tether-tab2",
            },
        )
        assert aq_open2["isError"] is False
        assert aq_open2["structuredContent"]["workspace_id"] == "w1"
        assert aq_open2["structuredContent"]["target"] == "w1:p2"

        aq_other_repo = _mcp_call(
            base,
            token,
            "herdr_open",
            {
                "runtime": "tui",
                "session": "rk-aquarium",
                "workspace": "aquarium",
                "name": "aquarium-ws",
            },
        )
        assert aq_other_repo["isError"] is False
        assert aq_other_repo["structuredContent"]["workspace_id"] == "w2"

        # 3. Open Desktop Core terminal ("default") and verify unified herdr_list returns all 3 sessions and 4 panes.
        desktop_open = _mcp_call(
            base,
            token,
            "herdr_open",
            {
                "runtime": "core",
                "workspace": "tether",
                "name": "desktop-worker",
                "command": "make test",
            },
        )
        assert desktop_open["isError"] is False
        assert desktop_open["structuredContent"]["session"] == "default"

        all_list = _mcp_call(base, token, "herdr_list", {})
        assert all_list["isError"] is False
        sessions = {
            (s["runtime"], s["session"])
            for s in all_list["structuredContent"]["sessions"]
        }
        assert sessions == {
            ("tui", "rk-aquarium"),
            ("tui", "rk-product"),
            ("core", "default"),
        }
        assert len(all_list["structuredContent"]["panes"]) == 4

        # 4. Multiline herdr_send delivers both lines cleanly via bracketed-paste send-text + send-keys enter.
        send_multi = _mcp_call(
            base,
            token,
            "herdr_send",
            {
                "runtime": "tui",
                "session": "rk-aquarium",
                "target": "w1:p1",
                "input": "prompt line 1\nprompt line 2",
                "wait": True,
            },
        )
        assert send_multi["isError"] is False
        assert "prompt line 2" in send_multi["structuredContent"]["scrollback"]["lines"]
    finally:
        _run_cli(tether_bin, ["daemon", "stop", "--json"], short_tether_home, extra_env)
