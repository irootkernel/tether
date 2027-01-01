"""Deploy-tier static binary conformance, system tide CLI check, and WebCrypto OAuth + Aquarium bridge tests."""

from __future__ import annotations

import base64
import hashlib
import hmac
import json
import os
import re
import shutil
import subprocess
import sys
import urllib.parse
import urllib.request
from pathlib import Path

import pytest
from _support import NEUTRAL_CWD, REPO_ROOT, compute_tide_tree_digest


def test_zero_access_contract_and_skill_digest_recomputation(
    tether_bin: Path, tmp_path: Path
) -> None:
    env = os.environ.copy()
    env.update(
        HOME=str(tmp_path / "absent-home"),
        ROOT_KERNEL_HOME=str(tmp_path / "absent-rk"),
        TETHER_HOME=str(tmp_path / "absent-th"),
    )
    proc = subprocess.run(
        [str(tether_bin), "version", "--contract", "--json"],
        cwd=NEUTRAL_CWD,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc.returncode == 0, proc.stderr
    assert proc.stderr == ""
    assert not (tmp_path / "absent-home").exists()
    assert not (tmp_path / "absent-th").exists()

    contract = json.loads(proc.stdout)
    assert contract["schema"] == "tide.contract/v1"
    assert contract["tide_version"] == "1.0"
    surfaces = contract["surfaces"]
    assert set(surfaces) == {
        "clean",
        "cli",
        "config",
        "doctor",
        "mcp",
        "receipt",
        "service",
    }
    assert surfaces["cli"] == {
        "read_only_commands": [
            "daemon status",
            "oauth status",
            "room open",
            "room turn",
            "room wait",
            "room read",
            "room list",
            "room close",
        ],
        "write_commands": [
            "init",
            "daemon run",
            "daemon start",
            "daemon stop",
            "daemon restart",
            "daemon install",
            "daemon uninstall",
            "oauth init-client",
            "oauth set-password",
            "oauth pair",
            "oauth revoke",
            "clean",
        ],
        "state_scopes": ["tool_home", "uds_daemon"],
        "worktree_runtime_dirs": [],
    }
    assert surfaces["mcp"]["supported"] is False
    assert surfaces["service"] == {"supported": True, "transport": "uds"}

    paired = contract["paired_skills"]
    assert len(paired) == 1
    assert paired[0]["name"] == "use-tether"
    recomputed = compute_tide_tree_digest(REPO_ROOT / "skills" / "use-tether")
    assert paired[0]["tree_digest"] == recomputed


def test_zero_write_stopped_doctor_and_config_show_conformance(
    tether_bin: Path, short_tether_home: Path
) -> None:
    env = os.environ.copy()
    env["TETHER_HOME"] = str(short_tether_home)
    env["HC_SOCKET"] = str(short_tether_home.parent / "no-core.sock")
    env["TETHER_HERDR_APP_BIN"] = "none"
    env["AIRLOCK_HOME"] = str(short_tether_home.parent / "airlock")

    doc_proc = subprocess.run(
        [str(tether_bin), "doctor", "--contract", "--json"],
        cwd=NEUTRAL_CWD,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    assert doc_proc.returncode == 0, doc_proc.stderr
    doc_payload = json.loads(doc_proc.stdout)
    assert doc_payload["schema"] == "tide.doctor/v1"
    assert doc_payload["status"] == "ready"
    assert doc_payload["service_state"] == "stopped"
    assert not short_tether_home.exists()

    cfg_proc = subprocess.run(
        [str(tether_bin), "config", "show", "--json"],
        cwd=NEUTRAL_CWD,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    assert cfg_proc.returncode == 0, cfg_proc.stderr
    assert not short_tether_home.exists()


def _resolve_tide_validator_bin(env: dict[str, str]) -> str:
    if "TETHER_TIDE_BIN" in env:
        explicit_tide = env["TETHER_TIDE_BIN"].strip()
        assert explicit_tide != "", (
            "TETHER_TIDE_BIN is set to an empty string; unset it or point to an executable tide validator"
        )
        if "/" in explicit_tide or os.sep in explicit_tide:
            candidate = Path(explicit_tide)
            assert candidate.is_file() and os.access(candidate, os.X_OK), (
                f"TETHER_TIDE_BIN not found or not executable: {explicit_tide}"
            )
            return str(candidate.resolve())
        resolved = shutil.which(explicit_tide, path=env.get("PATH"))
        assert resolved is not None, (
            f"TETHER_TIDE_BIN not found or not executable on PATH: {explicit_tide}"
        )
        return resolved
    tide_bin = shutil.which("tide", path=env.get("PATH"))
    assert tide_bin is not None, (
        "system tide validator binary is required on PATH (or via TETHER_TIDE_BIN) for make test-deploy"
    )
    return tide_bin


def test_system_tide_cli_conformance(tether_bin: Path, tmp_path: Path) -> None:
    non_exec = tmp_path / "non-exec-tide"
    non_exec.write_text("#!/bin/sh\nexit 0\n", encoding="utf-8")
    non_exec.chmod(0o644)
    dir_target = tmp_path / "tide-dir"
    dir_target.mkdir()

    bad_envs: list[dict[str, str]] = [
        {"TETHER_TIDE_BIN": ""},
        {"TETHER_TIDE_BIN": "   "},
        {"TETHER_TIDE_BIN": str(tmp_path / "missing-tide-bin")},
        {"TETHER_TIDE_BIN": str(dir_target)},
        {"TETHER_TIDE_BIN": "definitely-missing-tide-cmd", "PATH": str(tmp_path)},
    ]
    if sys.platform != "win32":
        bad_envs.append({"TETHER_TIDE_BIN": str(non_exec)})
    for bad_env in bad_envs:
        with pytest.raises(AssertionError, match="TETHER_TIDE_BIN"):
            _resolve_tide_validator_bin(bad_env)

    override_bin = tmp_path / "override-tide"
    override_bin.write_text("#!/bin/sh\nexit 0\n", encoding="utf-8")
    override_bin.chmod(0o755)
    assert _resolve_tide_validator_bin(
        {"TETHER_TIDE_BIN": str(override_bin), "PATH": ""}
    ) == str(override_bin.resolve())

    env = os.environ.copy()
    if (
        sys.platform == "win32"
        and "TETHER_TIDE_BIN" not in env
        and shutil.which("tide", path=env.get("PATH")) is None
    ):
        pytest.skip("system tide validator binary is not installed on Windows")
    tide_bin = _resolve_tide_validator_bin(env)
    env["TMPDIR"] = str(NEUTRAL_CWD)
    proc = subprocess.run(
        [
            tide_bin,
            "check",
            str(tether_bin),
            "--cli",
            "--source-root",
            str(REPO_ROOT),
            "--json",
        ],
        cwd=REPO_ROOT,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc.returncode == 0, f"stdout:\n{proc.stdout}\nstderr:\n{proc.stderr}"
    report = json.loads(proc.stdout)
    assert report["result"] == "pass", report
    checks_by_id = {chk["id"]: chk["status"] for chk in report["checks"]}
    assert checks_by_id.get("tide1.contract.read-only") == "pass", (
        f"tide v0.1.1+ validator required (missing/failed tide1.contract.read-only): {checks_by_id}"
    )


def test_sealed_binary_webcrypto_oauth_challenge_and_aquarium_bridge(
    tether_bin: Path, short_tether_home: Path, tmp_path: Path
) -> None:
    ws_root = tmp_path / "ws"
    demo_repo = ws_root / "demo-service"
    (demo_repo / ".git").mkdir(parents=True)
    (demo_repo / ".git" / "HEAD").write_text("ref: refs/heads/main\n", encoding="utf-8")

    aq_plugin = tmp_path / "plugins" / "aquarium"
    (aq_plugin / "skills" / "task-commit").mkdir(parents=True)
    (aq_plugin / "skills" / "task-commit" / "SKILL.md").write_text(
        "# Live Aquarium Skill Fixture\n", encoding="utf-8"
    )

    env = os.environ.copy()
    env["TETHER_HOME"] = str(short_tether_home)

    init_cfg = subprocess.run(
        [str(tether_bin), "config", "init", "--json"],
        cwd=NEUTRAL_CWD,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    assert init_cfg.returncode == 0, init_cfg.stderr

    cfg_path = short_tether_home / "config.yaml"
    cfg_text = cfg_path.read_text(encoding="utf-8")
    cfg_text = cfg_text.replace(
        'workspace_roots: ""', f"workspace_roots: {json.dumps(str(ws_root))}"
    )
    cfg_text = cfg_text.replace(
        'aquarium_plugin_root: ""',
        f"aquarium_plugin_root: {json.dumps(str(aq_plugin))}",
    )
    cfg_path.write_text(cfg_text, encoding="utf-8")

    password = "Deploy#2026!Password"
    set_pw = subprocess.run(
        [str(tether_bin), "oauth", "set-password", "--password-stdin", "--json"],
        cwd=NEUTRAL_CWD,
        env=env,
        input=password + "\n",
        capture_output=True,
        text=True,
        check=False,
    )
    assert set_pw.returncode == 0, set_pw.stderr

    start = subprocess.run(
        [str(tether_bin), "daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
        cwd=NEUTRAL_CWD,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    assert start.returncode == 0, start.stderr
    listen_addr = json.loads(start.stdout)["data"]["listen_addr"]
    base_url = "http" + f"://{listen_addr}"

    try:
        cb_uri = "http" + "://127.0.0.1:56123/oauth/cb"
        init_client = subprocess.run(
            [
                str(tether_bin),
                "oauth",
                "init-client",
                "--redirect-uri",
                cb_uri,
                "--json",
            ],
            cwd=NEUTRAL_CWD,
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )
        assert init_client.returncode == 0, init_client.stderr
        client = json.loads(init_client.stdout)["data"]

        pair = subprocess.run(
            [str(tether_bin), "oauth", "pair", "--json"],
            cwd=NEUTRAL_CWD,
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )
        assert pair.returncode == 0, pair.stderr
        assert json.loads(pair.stdout)["data"]["auth_mode"] == "password"

        verifier = "deploy_webcrypto_pkce_verifier_0123456789_abcdefghijklmnopqrstuv"
        challenge = (
            base64.urlsafe_b64encode(hashlib.sha256(verifier.encode("ascii")).digest())
            .rstrip(b"=")
            .decode("ascii")
        )

        query = urllib.parse.urlencode(
            {
                "response_type": "code",
                "client_id": client["client_id"],
                "redirect_uri": cb_uri,
                "code_challenge": challenge,
                "code_challenge_method": "S256",
                "state": "deploy-wc",
            }
        )
        with urllib.request.urlopen(f"{base_url}/oauth/authorize?{query}") as get_resp:
            html_body = get_resp.read().decode("utf-8")

        nonce_match = re.search(r'name="challenge_nonce"\s+value="([^"]+)"', html_body)
        assert nonce_match is not None
        nonce = nonce_match.group(1)

        pw_record = json.loads(
            (short_tether_home / "oauth" / "password.json").read_text(encoding="utf-8")
        )
        salt = base64.b64decode(pw_record["salt_b64"])
        dk = hashlib.pbkdf2_hmac(
            "sha256", password.encode("utf-8"), salt, int(pw_record["iterations"]), 32
        )
        msg = f"{nonce}:{client['client_id']}:{challenge}".encode()
        proof = base64.b64encode(hmac.new(dk, msg, hashlib.sha256).digest()).decode(
            "ascii"
        )

        post_form = urllib.parse.urlencode(
            {
                "response_type": "code",
                "client_id": client["client_id"],
                "redirect_uri": cb_uri,
                "code_challenge": challenge,
                "code_challenge_method": "S256",
                "state": "deploy-wc",
                "challenge_nonce": nonce,
                "pairing_proof": proof,
            }
        ).encode("utf-8")
        auth_req = urllib.request.Request(
            f"{base_url}/oauth/authorize",
            data=post_form,
            headers={
                "Content-Type": "application/x-www-form-urlencoded",
                "Accept": "application/json",
            },
            method="POST",
        )
        with urllib.request.urlopen(auth_req) as auth_resp:
            redirect_payload = json.loads(auth_resp.read().decode("utf-8"))
        assert redirect_payload["ok"] is True
        code = urllib.parse.parse_qs(
            urllib.parse.urlparse(redirect_payload["redirect_to"]).query
        )["code"][0]

        tok_form = urllib.parse.urlencode(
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
            urllib.request.Request(
                f"{base_url}/oauth/token", data=tok_form, method="POST"
            )
        ) as tok_resp:
            access_token = json.loads(tok_resp.read().decode("utf-8"))["access_token"]

        mcp_req = urllib.request.Request(
            f"{base_url}/mcp",
            data=json.dumps(
                {
                    "jsonrpc": "2.0",
                    "id": 1,
                    "method": "tools/call",
                    "params": {
                        "name": "aquarium_load",
                        "arguments": {"skill": "task-commit"},
                    },
                }
            ).encode("utf-8"),
            headers={
                "Authorization": f"Bearer {access_token}",
                "Content-Type": "application/json",
            },
            method="POST",
        )
        with urllib.request.urlopen(mcp_req) as mcp_resp:
            mcp_result = json.loads(mcp_resp.read().decode("utf-8"))["result"]
        assert mcp_result["isError"] is False
        assert (
            "# Live Aquarium Skill Fixture"
            in mcp_result["structuredContent"]["content"]
        )
    finally:
        subprocess.run(
            [str(tether_bin), "daemon", "stop", "--json"],
            cwd=NEUTRAL_CWD,
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )
