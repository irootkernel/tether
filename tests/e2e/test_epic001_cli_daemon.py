"""Black-box E2E tests for EPIC-001 TIDE-CLI surfaces, daemon supervision, and global clean."""

from __future__ import annotations

import json
import os
import stat
import subprocess
import sys
from pathlib import Path

from _support import NEUTRAL_CWD


def _run_tether(
    binary: Path,
    args: list[str],
    tether_home: Path,
    *,
    cwd: Path | None = None,
    extra_env: dict[str, str] | None = None,
) -> subprocess.CompletedProcess[str]:
    env = os.environ.copy()
    env["TETHER_HOME"] = str(tether_home)
    env["HC_SOCKET"] = str(tether_home.parent / "no-core.sock")
    env["TETHER_HERDR_APP_BIN"] = "none"
    env["AIRLOCK_HOME"] = str(tether_home.parent / "airlock")
    if extra_env:
        env.update(extra_env)
    return subprocess.run(
        [str(binary), *args],
        cwd=cwd or NEUTRAL_CWD,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )


def test_tide_contract_doctor_config_and_clean_e2e(
    tether_bin: Path, short_tether_home: Path
) -> None:
    # 1. Zero-access `tether version --contract --json` from /tmp.
    locked = short_tether_home.parent / "locked"
    locked.mkdir(mode=0o700)
    locked.chmod(0o000)
    try:
        contract_res = _run_tether(
            tether_bin,
            ["version", "--contract", "--json"],
            locked / "home",
            cwd=NEUTRAL_CWD,
            extra_env={
                "HOME": str(locked / "u"),
                "ROOT_KERNEL_HOME": str(locked / "rk"),
            },
        )
    finally:
        locked.chmod(0o700)

    assert contract_res.returncode == 0, contract_res.stderr
    assert contract_res.stderr == ""
    contract = json.loads(contract_res.stdout)
    assert contract["schema"] == "tide.contract/v1"
    assert contract["tide_version"] == "1.0"
    assert set(contract["surfaces"]) == {
        "clean",
        "cli",
        "config",
        "doctor",
        "mcp",
        "receipt",
        "service",
    }
    assert contract["surfaces"]["cli"] == {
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
    assert contract["surfaces"]["mcp"] == {"supported": False}
    assert contract["surfaces"]["service"] == {"supported": True, "transport": "uds"}
    assert contract["paired_skills"][0]["name"] == "use-tether"
    assert contract["paired_skills"][0]["tree_digest"].startswith(
        "tide-tree-sha256/v1:"
    )

    # `--contract` without `--json` fails closed with exit 2.
    bad_contract = _run_tether(tether_bin, ["version", "--contract"], short_tether_home)
    assert bad_contract.returncode == 2
    assert bad_contract.stdout == ""
    assert bad_contract.stderr == "tether: --contract requires --json\n"

    # 2. Zero-write stopped `tether doctor --contract --json`.
    doc_stopped = _run_tether(
        tether_bin, ["doctor", "--contract", "--json"], short_tether_home
    )
    assert doc_stopped.returncode == 0
    assert not short_tether_home.exists()
    doc_json = json.loads(doc_stopped.stdout)
    assert doc_json["status"] == "ready"
    assert doc_json["service_state"] == "stopped"

    # 3. `tether config init`, duplicate rejection, and `0700`/`0600` file modes.
    init_ok = _run_tether(tether_bin, ["config", "init", "--json"], short_tether_home)
    assert init_ok.returncode == 0
    cfg_file = short_tether_home / "config.yaml"
    assert cfg_file.is_file()
    if sys.platform != "win32":
        assert stat.S_IMODE(short_tether_home.lstat().st_mode) == 0o700
        assert stat.S_IMODE(cfg_file.lstat().st_mode) == 0o600

    init_dup = _run_tether(tether_bin, ["config", "init", "--json"], short_tether_home)
    assert init_dup.returncode == 2
    assert json.loads(init_dup.stdout)["error"]["code"] == "INVALID_USAGE"


def test_background_daemon_start_status_restart_stop_and_clean(
    tether_bin: Path, short_tether_home: Path
) -> None:
    start = _run_tether(
        tether_bin,
        ["daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
        short_tether_home,
        extra_env={"AQUARIUM_CONTEXT": "epic-handler"},
    )
    assert start.returncode == 0, f"stdout={start.stdout} stderr={start.stderr}"
    start_data = json.loads(start.stdout)["data"]
    assert start_data["service_state"] == "running"
    first_pid = start_data["pid"]
    assert first_pid > 0

    try:
        # Idempotent second start returns already_running=True with same PID.
        start_again = _run_tether(
            tether_bin,
            ["daemon", "start", "--listen-addr", "127.0.0.1:0", "--json"],
            short_tether_home,
        )
        assert start_again.returncode == 0
        again_data = json.loads(start_again.stdout)["data"]
        assert again_data["already_running"] is True
        assert again_data["pid"] == first_pid

        # Doctor observes running daemon without mutating files.
        doc = _run_tether(
            tether_bin, ["doctor", "--contract", "--json"], short_tether_home
        )
        assert doc.returncode == 0
        assert json.loads(doc.stdout)["service_state"] == "running"

        # Restart rotates daemon PID cleanly.
        restart = _run_tether(
            tether_bin,
            ["daemon", "restart", "--listen-addr", "127.0.0.1:0", "--json"],
            short_tether_home,
        )
        assert restart.returncode == 0
        restarted_pid = json.loads(restart.stdout)["data"]["pid"]
        assert restarted_pid > 0
        assert restarted_pid != first_pid
    finally:
        stop = _run_tether(tether_bin, ["daemon", "stop", "--json"], short_tether_home)
        assert stop.returncode == 0

    # Verify stopped state and run global clean preserving config.yaml and oauth/.
    _run_tether(tether_bin, ["config", "init", "--json"], short_tether_home)
    init_client = _run_tether(
        tether_bin,
        [
            "oauth",
            "init-client",
            "--redirect-uri",
            "http://127.0.0.1:59123/cb",
            "--json",
        ],
        short_tether_home,
    )
    assert init_client.returncode == 0, init_client.stderr
    client_file = short_tether_home / "oauth" / "client.json"
    assert client_file.is_file()

    clean_res = _run_tether(tether_bin, ["clean", "--all", "--json"], short_tether_home)
    assert clean_res.returncode == 0, clean_res.stderr
    assert (short_tether_home / "config.yaml").is_file()
    assert client_file.is_file()
