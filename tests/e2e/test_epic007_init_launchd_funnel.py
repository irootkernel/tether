"""Black-box E2E tests for EPIC-007 interactive `tether init`, macOS `launchd` LaunchAgent, and managed Tailscale Funnel port switching."""

from __future__ import annotations

import json
import os
import socket
import subprocess
import sys
from pathlib import Path

import pytest
from _support import NEUTRAL_CWD

REPO_ROOT = Path(__file__).resolve().parents[2]


def _pick_free_loopback_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def _build_fake_system_bins(out_dir: Path) -> tuple[Path, Path]:
    env = os.environ.copy()
    env.update(GOTOOLCHAIN="local", GOPROXY="off", GOSUMDB="off")
    fake_ts = out_dir / "fake-tailscale"
    fake_lc = out_dir / "fake-launchctl"
    for out_bin, pkg in [
        (fake_ts, "./tests/integration/fakebins/tailscale"),
        (fake_lc, "./tests/integration/fakebins/launchctl"),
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
    return fake_ts, fake_lc


def _run_cli(
    binary: Path,
    args: list[str],
    home: Path,
    extra_env: dict[str, str],
    stdin_data: str | None = None,
) -> subprocess.CompletedProcess[str]:
    env = os.environ.copy()
    env["TETHER_HOME"] = str(home)
    env.update(extra_env)
    return subprocess.run(
        [str(binary), *args],
        cwd=NEUTRAL_CWD,
        env=env,
        input=stdin_data,
        capture_output=True,
        text=True,
        check=False,
    )


@pytest.mark.skipif(
    sys.platform == "win32", reason="macOS launchd LaunchAgent E2E test"
)
def test_epic007_interactive_init_tab_completion_launchd_and_funnel_port_switching(
    tether_bin: Path, short_tether_home: Path, tmp_path: Path
) -> None:
    fake_ts, fake_lc = _build_fake_system_bins(tmp_path)

    ws_a = tmp_path / "roots" / "proj-aquarium"
    ws_b = tmp_path / "roots" / "proj-product"
    for d in (ws_a / "tether" / ".git", ws_b / "web" / ".git"):
        d.mkdir(parents=True)

    launch_dir = tmp_path / "LaunchAgents"
    ts_state = tmp_path / "ts_state.json"
    lc_state = tmp_path / "lc_state.json"
    free_port = _pick_free_loopback_port()

    extra_env = {
        "TETHER_TAILSCALE_BIN": str(fake_ts),
        "TETHER_LAUNCHCTL_BIN": str(fake_lc),
        "TETHER_LAUNCHAGENTS_DIR": str(launch_dir),
        "FAKE_TAILSCALE_STATE": str(ts_state),
        "FAKE_LAUNCHCTL_STATE": str(lc_state),
        "TETHER_INIT_RAW_MODE": "1",
    }

    # Pre-seed custom ephemeral loopback listen_addr so launchd-spawned daemon never collides with 47502!
    _run_cli(tether_bin, ["config", "init", "--json"], short_tether_home, extra_env)
    cfg_path = short_tether_home / "config.yaml"
    cfg_path.write_text(
        cfg_path.read_text(encoding="utf-8").replace(
            "127.0.0.1:47502", f"127.0.0.1:{free_port}"
        ),
        encoding="utf-8",
    )

    try:
        # 1. Run `tether init`:
        #    - Autocompletes ws_a and ws_b via <Tab>
        #    - Tries port 443 first (blocked because Gul occupies :443 in fake-tailscale!), then selects 8443
        #    - Accepts MagicDNS URL ("https://localhost:8443"), installs LaunchAgent, starts daemon, and enables Funnel :8443!
        prefix_a = str(ws_a.parent / "proj-aq")
        prefix_b = str(ws_b.parent / "proj-pr")
        init_inputs = (
            "\r".join(
                [
                    prefix_a + "\t",  # Directory #1 via Tab
                    prefix_b + "\t",  # Directory #2 via Tab
                    "",  # Finish directory list
                    "443",  # Attempt Gul-occupied port 443 -> rejected!
                    "8443",  # Pick unused port 8443
                    "",  # Accept suggested MagicDNS public_base_url
                    "-",  # Skip aquarium_plugin_root
                    "Tether#2026!E2e",  # Step 4: OAuth pairing password (>= 12 chars, complex)
                    "Tether#2026!E2e",  # Confirm OAuth pairing password
                    "y",  # Write configuration?
                    "y",  # Install macOS launchd auto-start LaunchAgent?
                ]
            )
            + "\r"
        )

        init_res = _run_cli(
            tether_bin, ["init"], short_tether_home, extra_env, stdin_data=init_inputs
        )
        assert init_res.returncode == 0, (
            f"stdout={init_res.stdout}\nstderr={init_res.stderr}"
        )
        assert "Port 443 is already forwarding" in init_res.stdout
        assert (short_tether_home / "oauth" / "password.json").is_file()

        plist_file = launch_dir / "xyz.rootkernel.tether.plist"
        assert plist_file.is_file()

        st1 = json.loads(
            _run_cli(
                tether_bin, ["daemon", "status", "--json"], short_tether_home, extra_env
            ).stdout
        )["data"]
        assert st1["service_state"] == "running"
        pid1 = st1["pid"]

        ts_data1 = json.loads(ts_state.read_text(encoding="utf-8"))
        assert ts_data1["port_targets"]["443"] == 3847  # Gul untouched!
        assert ts_data1["port_targets"]["8443"] == free_port

        # 2. Re-run `tether init` while daemon is running:
        #    - Keeps existing multi-directory workspace_roots ("n")
        #    - Changes Funnel port 8443 -> 10000 ("y", "10000", "")
        #    - Keeps Aquarium ("n"), & OAuth password ("n"), saves ("y"), and restarts running daemon via launchctl kickstart -k ("y")!
        rerun_inputs = "n\ry\r10000\r\rn\rn\ry\ry\r"
        rerun_res = _run_cli(
            tether_bin, ["init"], short_tether_home, extra_env, stdin_data=rerun_inputs
        )
        assert rerun_res.returncode == 0, (
            f"stdout={rerun_res.stdout}\nstderr={rerun_res.stderr}"
        )

        st2 = json.loads(
            _run_cli(
                tether_bin, ["daemon", "status", "--json"], short_tether_home, extra_env
            ).stdout
        )["data"]
        assert st2["service_state"] == "running"
        assert st2["pid"] != pid1

        ts_data2 = json.loads(ts_state.read_text(encoding="utf-8"))
        assert ts_data2["port_targets"]["443"] == 3847  # Gul still untouched!
        assert "8443" not in ts_data2["port_targets"]  # Old 8443 turned off!
        assert ts_data2["port_targets"]["10000"] == free_port

        # 3. `tether daemon restart --funnel-port 8443 --json` switches Funnel port back via CLI flag and restarts launchd service!
        cli_switch = _run_cli(
            tether_bin,
            ["daemon", "restart", "--funnel-port", "8443", "--json"],
            short_tether_home,
            extra_env,
        )
        assert cli_switch.returncode == 0, cli_switch.stderr
        ts_data3 = json.loads(ts_state.read_text(encoding="utf-8"))
        assert "10000" not in ts_data3["port_targets"]
        assert ts_data3["port_targets"]["8443"] == free_port

        # 4. `tether daemon uninstall --funnel-off --json` unloads LaunchAgent, deletes plist, stops daemon, and turns off :8443 (preserving Gul :443).
        uninst = _run_cli(
            tether_bin,
            ["daemon", "uninstall", "--funnel-off", "--json"],
            short_tether_home,
            extra_env,
        )
        assert uninst.returncode == 0, uninst.stderr
        assert not plist_file.exists()
        ts_data4 = json.loads(ts_state.read_text(encoding="utf-8"))
        assert ts_data4["port_targets"] == {"443": 3847}
    finally:
        _run_cli(
            tether_bin,
            ["daemon", "uninstall", "--json"],
            short_tether_home,
            extra_env,
        )
