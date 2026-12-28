"""Black-box E2E tests for EPIC-002 OAuth 2.1 PKCE S256 pairing, stable refresh tokens, and Streamable HTTP MCP."""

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
        cwd=Path("/tmp"),
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )


def test_epic002_oauth_pkce_stable_refresh_and_mcp_12_tools(
    tether_bin: Path, short_tether_home: Path
) -> None:
    start = _run_cli(
        tether_bin,
        ["daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
        short_tether_home,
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

        # 2. Register static single-owner client and open 5-minute pairing lease.
        cb_uri = "http" + "://127.0.0.1:54321/oauth/cb"
        init_res = _run_cli(
            tether_bin,
            ["oauth", "init-client", "--redirect-uri", cb_uri, "--json"],
            short_tether_home,
        )
        assert init_res.returncode == 0, init_res.stderr
        client_data = json.loads(init_res.stdout)["data"]

        pair_res = _run_cli(tether_bin, ["oauth", "pair", "--json"], short_tether_home)
        assert pair_res.returncode == 0, pair_res.stderr
        pair_code = json.loads(pair_res.stdout)["data"]["pairing_code"]

        verifier = "e2e_pkce_verifier_string_0123456789_abcdefghijklmnopqrstuvwxyz"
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

        # 3. Exchange auth code and refresh token (verifying refresh_token stays identical).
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

        # 4. Streamable HTTP POST /mcp initialize + tools/list publishes discovery metadata and exact 12 tools within 16 KiB.
        init_req = urllib.request.Request(
            f"{base}/mcp",
            data=json.dumps(
                {
                    "jsonrpc": "2.0",
                    "id": 0,
                    "method": "initialize",
                    "params": {
                        "protocolVersion": "2025-11-25",
                        "capabilities": {},
                        "clientInfo": {"name": "e2e-test", "version": "1.0"},
                    },
                }
            ).encode("utf-8"),
            headers={
                "Authorization": f"Bearer {tok2['access_token']}",
                "Content-Type": "application/json",
                "Accept": "application/json, text/event-stream",
                "MCP-Protocol-Version": "2025-11-25",
            },
            method="POST",
        )
        with urllib.request.urlopen(init_req) as resp:
            init_payload = json.loads(resp.read().decode("utf-8"))
        init_result = init_payload["result"]
        assert (
            init_result["serverInfo"]["title"]
            == "Tether Mac Host, Herdr, Aquarium, Sorage, and Room Bridge"
        )
        assert 0 < len(init_result["instructions"]) <= 400
        assert "." not in init_result["instructions"].rstrip(".")
        assert init_result["instructions"].isascii()
        for kw in (
            "Tether",
            "macOS",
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

        mcp_req = urllib.request.Request(
            f"{base}/mcp",
            data=json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).encode(
                "utf-8"
            ),
            headers={
                "Authorization": f"Bearer {tok2['access_token']}",
                "Content-Type": "application/json",
                "Accept": "application/json, text/event-stream",
                "MCP-Protocol-Version": "2025-11-25",
            },
            method="POST",
        )
        with urllib.request.urlopen(mcp_req) as resp:
            raw_tools_bytes = resp.read()
        assert len(raw_tools_bytes) <= 16384
        tools_payload = json.loads(raw_tools_bytes.decode("utf-8"))
        tools = tools_payload["result"]["tools"]
        want_keywords = {
            "workspace_list": (
                "Tether:",
                "sync",
                "macOS",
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
        for tool in tools:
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

        # 5. Revoke invalidates active access and refresh tokens immediately.
        rev = _run_cli(tether_bin, ["oauth", "revoke", "--json"], short_tether_home)
        assert rev.returncode == 0
        try:
            urllib.request.urlopen(mcp_req)
            raise AssertionError("expected 401 after revoke")
        except urllib.error.HTTPError as exc:
            assert exc.code == 401
    finally:
        _run_cli(tether_bin, ["daemon", "stop", "--json"], short_tether_home)
