"""Black-box E2E tests for EPIC-002 OAuth 2.1 PKCE S256 pairing, stable refresh tokens, and two-track Streamable HTTP MCP."""

from __future__ import annotations

import base64
import hashlib
import json
import os
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from _support import NEUTRAL_CWD

BANNED_STANDALONE_TOKENS = (
    "aquarium",
    "sorage",
    "gaori",
    "mulgae",
    "tide",
    "seachart",
    "sanho",
    "podway",
    "airlock",
    "dolgorae",
    "haepari",
    "haeryong",
    "gul",
    "architect",
    "task-commit",
    "aquarium_load",
)


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):  # type: ignore[override]
        return None


def _run_cli(
    binary: Path, args: list[str], home: Path, *, ignore_local: bool = True
) -> subprocess.CompletedProcess[str]:
    env = os.environ.copy()
    env["TETHER_HOME"] = str(home)
    if ignore_local:
        env["TETHER_IGNORE_LOCAL_CONFIG"] = "1"
    else:
        env.pop("TETHER_IGNORE_LOCAL_CONFIG", None)
    return subprocess.run(
        [str(binary), *args],
        cwd=NEUTRAL_CWD,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )


def _pair_and_exchange_tokens(
    binary: Path, home: Path, base: str, cb_uri: str, verifier: str
) -> dict:
    init_res = _run_cli(
        binary,
        ["oauth", "init-client", "--redirect-uri", cb_uri, "--json"],
        home,
    )
    assert init_res.returncode == 0, init_res.stderr
    client_data = json.loads(init_res.stdout)["data"]

    pair_res = _run_cli(binary, ["oauth", "pair", "--json"], home)
    assert pair_res.returncode == 0, pair_res.stderr
    pair_code = json.loads(pair_res.stdout)["data"]["pairing_code"]

    challenge = (
        base64.urlsafe_b64encode(hashlib.sha256(verifier.encode("ascii")).digest())
        .rstrip(b"=")
        .decode("ascii")
    )

    opener = urllib.request.build_opener(_NoRedirect)
    auth_body = urllib.parse.urlencode(
        {
            "response_type": "code",
            "client_id": client_data["client_id"],
            "redirect_uri": cb_uri,
            "code_challenge": challenge,
            "code_challenge_method": "S256",
            "state": "e2e-st",
            "pairing_code": pair_code,
        }
    ).encode("utf-8")
    try:
        opener.open(
            urllib.request.Request(
                f"{base}/oauth/authorize", data=auth_body, method="POST"
            )
        )
        raise AssertionError("expected 302 redirect")
    except urllib.error.HTTPError as exc:
        assert exc.code == 302
        location = exc.headers["Location"]

    parsed_loc = urllib.parse.urlparse(location)
    qs = urllib.parse.parse_qs(parsed_loc.query)
    assert qs["state"] == ["e2e-st"]
    auth_code = qs["code"][0]

    tok_body = urllib.parse.urlencode(
        {
            "grant_type": "authorization_code",
            "code": auth_code,
            "redirect_uri": cb_uri,
            "client_id": client_data["client_id"],
            "client_secret": client_data["client_secret"],
            "code_verifier": verifier,
        }
    ).encode("utf-8")
    with urllib.request.urlopen(
        urllib.request.Request(f"{base}/oauth/token", data=tok_body, method="POST")
    ) as resp:
        tok1 = json.loads(resp.read().decode("utf-8"))

    ref_body = urllib.parse.urlencode(
        {
            "grant_type": "refresh_token",
            "refresh_token": tok1["refresh_token"],
            "client_id": client_data["client_id"],
            "client_secret": client_data["client_secret"],
        }
    ).encode("utf-8")
    with urllib.request.urlopen(
        urllib.request.Request(f"{base}/oauth/token", data=ref_body, method="POST")
    ) as resp:
        tok2 = json.loads(resp.read().decode("utf-8"))
    assert tok2["refresh_token"] == tok1["refresh_token"]
    return tok2


def _mcp_post(base: str, access_token: str, payload: dict) -> bytes:
    req = urllib.request.Request(
        f"{base}/mcp",
        data=json.dumps(payload).encode("utf-8"),
        headers={
            "Authorization": f"Bearer {access_token}",
            "Content-Type": "application/json",
            "Accept": "application/json, text/event-stream",
            "MCP-Protocol-Version": "2025-11-25",
        },
        method="POST",
    )
    with urllib.request.urlopen(req) as resp:
        return resp.read()


def test_epic002_oauth_pkce_stable_refresh_and_mcp_11_tool_standalone(
    tether_bin: Path, short_tether_home: Path
) -> None:
    start = _run_cli(
        tether_bin,
        ["daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
        short_tether_home,
        ignore_local=True,
    )
    assert start.returncode == 0, start.stderr
    listen_addr = json.loads(start.stdout)["data"]["listen_addr"]
    base = "http" + f"://{listen_addr}"

    try:
        # 1. Closed-by-default /oauth/authorize returns 403 PAIRING_WINDOW_CLOSED.
        try:
            urllib.request.urlopen(f"{base}/oauth/authorize?response_type=code")
            raise AssertionError("expected 403 PAIRING_WINDOW_CLOSED")
        except urllib.error.HTTPError as exc:
            assert exc.code == 403
            err_payload = json.loads(exc.read().decode("utf-8"))
            assert err_payload["error_code"] == "PAIRING_WINDOW_CLOSED"

        # 2. Register client, pair, and verify refresh_token stability.
        tokens = _pair_and_exchange_tokens(
            tether_bin,
            short_tether_home,
            base,
            "http" + "://127.0.0.1:54321/oauth/cb",
            "e2e_pkce_verifier_standalone_0123456789_abcdefghijklmnop",
        )

        # 3. Verify 11-tool Standalone profile (TETHER_IGNORE_LOCAL_CONFIG=1 + empty aquarium_plugin_root).
        init_payload = json.loads(
            _mcp_post(
                base,
                tokens["access_token"],
                {
                    "jsonrpc": "2.0",
                    "id": 0,
                    "method": "initialize",
                    "params": {
                        "protocolVersion": "2025-11-25",
                        "capabilities": {},
                        "clientInfo": {"name": "e2e-standalone", "version": "1.0"},
                    },
                },
            ).decode("utf-8")
        )
        init_result = init_payload["result"]
        want_standalone_title = (
            "Tether Windows Host, Herdr, and Room Bridge"
            if sys.platform == "win32"
            else "Tether Mac Host, Herdr, and Room Bridge"
        )
        want_os_kw = "Windows" if sys.platform == "win32" else "macOS"
        want_shell_kw = (
            "PowerShell (pwsh)" if sys.platform == "win32" else "/bin/zsh -lc"
        )
        assert init_result["serverInfo"]["title"] == want_standalone_title
        assert 0 < len(init_result["instructions"]) <= 400
        assert "." not in init_result["instructions"].rstrip(".")
        assert init_result["instructions"].isascii()
        for kw in (
            "Tether",
            want_os_kw,
            want_shell_kw,
            "Pure Herdr",
            "herdr_open",
            "herdr_send",
            "herdr_read",
            "OSC 7501",
            "herdr_close",
            "room_turn",
            "room_wait",
        ):
            assert kw in init_result["instructions"]

        raw_tools_bytes = _mcp_post(
            base,
            tokens["access_token"],
            {"jsonrpc": "2.0", "id": 1, "method": "tools/list"},
        )
        assert len(raw_tools_bytes) <= 16384
        tools_text = raw_tools_bytes.decode("utf-8")
        tools = json.loads(tools_text)["result"]["tools"]
        for tool in tools:
            assert tool["description"].isascii()
            assert tool.get("title")
            assert tool["title"] == tool["annotations"]["title"]
            assert "." not in tool["description"].rstrip(".")

        tool_names = [t["name"] for t in tools]
        assert tool_names == [
            "workspace_list",
            "fs_read",
            "fs_edit",
            "term_exec",
            "herdr_list",
            "herdr_open",
            "herdr_read",
            "herdr_send",
            "herdr_close",
            "room_turn",
            "room_wait",
        ]

        combined_lower = (
            init_result["serverInfo"]["title"]
            + "\n"
            + init_result["instructions"]
            + "\n"
            + tools_text
        ).lower()
        for banned in BANNED_STANDALONE_TOKENS:
            assert banned not in combined_lower, (
                f"Standalone profile leaked banned token {banned!r}"
            )

        # 4. Calling aquarium_load in Standalone mode fails closed with JSON-RPC -32602.
        aq_err = json.loads(
            _mcp_post(
                base,
                tokens["access_token"],
                {
                    "jsonrpc": "2.0",
                    "id": 2,
                    "method": "tools/call",
                    "params": {
                        "name": "aquarium_load",
                        "arguments": {"skill": "task-commit"},
                    },
                },
            ).decode("utf-8")
        )
        assert aq_err["error"]["code"] == -32602

        # 5. Revoke invalidates active access and refresh tokens immediately.
        rev = _run_cli(tether_bin, ["oauth", "revoke", "--json"], short_tether_home)
        assert rev.returncode == 0
        try:
            _mcp_post(
                base,
                tokens["access_token"],
                {"jsonrpc": "2.0", "id": 3, "method": "tools/list"},
            )
            raise AssertionError("expected 401 after revoke")
        except urllib.error.HTTPError as exc:
            assert exc.code == 401
    finally:
        _run_cli(tether_bin, ["daemon", "stop", "--json"], short_tether_home)


def test_epic002_oauth_pkce_and_mcp_12_tool_aquarium_profile(
    tether_bin: Path, short_tether_home: Path, tmp_path: Path
) -> None:
    # Configure explicit (even unmounted/nonexistent) aquarium_plugin_root to exercise Safeguard 1 + 12-tool Aquarium profile.
    init_cfg = _run_cli(tether_bin, ["config", "init", "--json"], short_tether_home)
    assert init_cfg.returncode == 0, init_cfg.stderr
    cfg_path = short_tether_home / "config.yaml"
    unmounted_aq = tmp_path / "unmounted-aquarium-root"
    cfg_path.write_text(
        cfg_path.read_text(encoding="utf-8").replace(
            'aquarium_plugin_root: ""',
            f"aquarium_plugin_root: {json.dumps(str(unmounted_aq))}",
        ),
        encoding="utf-8",
    )

    start = _run_cli(
        tether_bin,
        ["daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
        short_tether_home,
        ignore_local=True,
    )
    assert start.returncode == 0, start.stderr
    listen_addr = json.loads(start.stdout)["data"]["listen_addr"]
    base = "http" + f"://{listen_addr}"

    try:
        tokens = _pair_and_exchange_tokens(
            tether_bin,
            short_tether_home,
            base,
            "http" + "://127.0.0.1:54325/oauth/cb",
            "e2e_pkce_verifier_aquarium_0123456789_abcdefghijklmnopqr",
        )

        init_payload = json.loads(
            _mcp_post(
                base,
                tokens["access_token"],
                {
                    "jsonrpc": "2.0",
                    "id": 0,
                    "method": "initialize",
                    "params": {
                        "protocolVersion": "2025-11-25",
                        "capabilities": {},
                        "clientInfo": {"name": "e2e-aquarium", "version": "1.0"},
                    },
                },
            ).decode("utf-8")
        )
        init_result = init_payload["result"]
        want_aq_title = (
            "Tether Windows Host, Herdr, Aquarium, Sorage, and Room Bridge"
            if sys.platform == "win32"
            else "Tether Mac Host, Herdr, Aquarium, Sorage, and Room Bridge"
        )
        want_os_kw = "Windows" if sys.platform == "win32" else "macOS"
        assert init_result["serverInfo"]["title"] == want_aq_title
        assert 0 < len(init_result["instructions"]) <= 400
        assert "." not in init_result["instructions"].rstrip(".")
        assert init_result["instructions"].isascii()
        for kw in (
            "Tether",
            want_os_kw,
            "commits",
            "tests",
            "Herdr",
            "Aquarium",
            "Sorage",
            "architect",
            "Rendezvous",
            "sanho",
            "podway",
            "airlock",
            "gul",
        ):
            assert kw in init_result["instructions"]

        raw_tools_bytes = _mcp_post(
            base,
            tokens["access_token"],
            {"jsonrpc": "2.0", "id": 1, "method": "tools/list"},
        )
        assert len(raw_tools_bytes) <= 16384
        tools = json.loads(raw_tools_bytes.decode("utf-8"))["result"]["tools"]
        want_keywords = {
            "workspace_list": (
                "Tether:",
                "sync",
                want_os_kw,
                "architect",
                "Sorage",
            ),
            "term_exec": (
                "Tether:",
                "commit",
                "push",
                "sorage",
                "gaori",
                "mulgae",
                "tide",
                "seachart",
                "sanho",
                "podway",
                "airlock",
                "gul",
                "task-commit",
            ),
            "herdr_open": (
                "Tether:",
                "reviewer/worker",
                "agy",
                "claude",
                "codex",
                "zcode",
            ),
            "aquarium_load": (
                "Tether:",
                "Aquarium",
                "SKILL markdown",
                "herdr-review-repeat",
                "release-handler",
                "tool-adoption",
                "task-commit",
            ),
            "room_turn": ("Tether:", "Rendezvous", "25s"),
        }
        for tool in tools:
            assert tool["description"].isascii()
            assert tool.get("title")
            assert tool["title"] == tool["annotations"]["title"]
            assert "." not in tool["description"].rstrip(".")
            for kw in want_keywords.get(tool["name"], ()):
                assert kw in tool["description"], f"{tool['name']} missing {kw!r}"
        tool_names = [t["name"] for t in tools]
        assert tool_names == [
            "workspace_list",
            "fs_read",
            "fs_edit",
            "term_exec",
            "herdr_list",
            "herdr_open",
            "herdr_read",
            "herdr_send",
            "herdr_close",
            "aquarium_load",
            "room_turn",
            "room_wait",
        ]
    finally:
        _run_cli(tether_bin, ["daemon", "stop", "--json"], short_tether_home)
