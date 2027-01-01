"""Black-box E2E tests for EPIC-005 Rendezvous room multi-round debates across HTTP MCP and UDS CLI."""

from __future__ import annotations

import base64
import hashlib
import json
import os
import subprocess
import threading
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from _support import NEUTRAL_CWD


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


def _pair_and_get_token(binary: Path, home: Path, base: str) -> str:
    cb_uri = "http" + "://127.0.0.1:54325/cb"
    init_res = _run_cli(
        binary, ["oauth", "init-client", "--redirect-uri", cb_uri, "--json"], home
    )
    client = json.loads(init_res.stdout)["data"]
    pair_res = _run_cli(binary, ["oauth", "pair", "--json"], home)
    pair_code = json.loads(pair_res.stdout)["data"]["pairing_code"]

    verifier = "epic005_pkce_verifier_0123456789_abcdefghijklmnopqrstuvwxyz"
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
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode("utf-8"))["result"]


def test_epic005_gemini_mcp_and_host_uds_cli_multi_round_debate(
    tether_bin: Path, short_tether_home: Path
) -> None:
    start = _run_cli(
        tether_bin,
        ["daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
        short_tether_home,
    )
    assert start.returncode == 0, start.stderr
    base = "http" + f"://{json.loads(start.stdout)['data']['listen_addr']}"

    try:
        token = _pair_and_get_token(tether_bin, short_tether_home, base)
        gemini_results: list[dict] = []
        errors: list[str] = []

        def gemini_participant() -> None:
            try:
                r1 = _mcp_call(
                    base,
                    token,
                    "room_turn",
                    {
                        "room": "design-sync",
                        "handle": "gemini-web",
                        "body": "Opening proposal from Gemini",
                        "after_seq": 0,
                        "max_rounds": 2,
                        "wait_sec": 10,
                    },
                )
                assert r1["isError"] is False
                sc1 = r1["structuredContent"]
                assert sc1["status"] == "turn_received"
                assert sc1["current_seq"] == 2

                r2 = _mcp_call(
                    base,
                    token,
                    "room_turn",
                    {
                        "room": "design-sync",
                        "handle": "gemini-web",
                        "body": "Round 2 refinement from Gemini",
                        "after_seq": 2,
                        "wait_sec": 10,
                    },
                )
                assert r2["isError"] is False
                gemini_results.append(r2["structuredContent"])
            except Exception as exc:  # noqa: BLE001
                errors.append(str(exc))

        t_gemini = threading.Thread(target=gemini_participant)
        t_gemini.start()

        # Host coding agent participates via `tether room wait` and `tether room turn` over 0600 UDS.
        w1 = _run_cli(
            tether_bin,
            [
                "room",
                "wait",
                "--room",
                "design-sync",
                "--after-seq",
                "0",
                "--wait-sec",
                "10",
                "--json",
            ],
            short_tether_home,
        )
        assert w1.returncode == 0, w1.stderr
        assert json.loads(w1.stdout)["data"]["current_seq"] == 1

        h1 = _run_cli(
            tether_bin,
            [
                "room",
                "turn",
                "--room",
                "design-sync",
                "--handle",
                "claude-host",
                "--after-seq",
                "1",
                "--body",
                "Host counter-proposal round 1",
                "--wait-sec",
                "10",
                "--json",
            ],
            short_tether_home,
        )
        assert h1.returncode == 0, h1.stderr
        assert json.loads(h1.stdout)["data"]["current_seq"] == 3

        h2 = _run_cli(
            tether_bin,
            [
                "room",
                "turn",
                "--room",
                "design-sync",
                "--handle",
                "claude-host",
                "--after-seq",
                "3",
                "--body",
                "Host final agreement round 2",
                "--wait-sec",
                "10",
                "--json",
            ],
            short_tether_home,
        )
        assert h2.returncode == 0, h2.stderr
        h2_data = json.loads(h2.stdout)["data"]
        assert h2_data["status"] == "concluded"
        assert len(h2_data["transcript"]) == 4

        t_gemini.join(timeout=10)
        assert not errors, errors
        assert gemini_results[0]["status"] == "concluded"
        assert len(gemini_results[0]["transcript"]) == 4

        # Verify `tether room list` and `tether room read`.
        rm_list = _run_cli(tether_bin, ["room", "list", "--json"], short_tether_home)
        assert rm_list.returncode == 0
        assert json.loads(rm_list.stdout)["data"]["rooms"][0]["state"] == "concluded"

        rm_read = _run_cli(
            tether_bin,
            ["room", "read", "--room", "design-sync", "--json"],
            short_tether_home,
        )
        assert rm_read.returncode == 0
        assert len(json.loads(rm_read.stdout)["data"]["transcript"]) == 4
    finally:
        _run_cli(tether_bin, ["daemon", "stop", "--json"], short_tether_home)
