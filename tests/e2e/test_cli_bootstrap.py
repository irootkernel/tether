"""Black-box CLI bootstrap E2E checks for tether reusing the session-scoped binary."""

from __future__ import annotations

import json
import subprocess
from pathlib import Path


def test_version_cli_human_and_json(tether_bin: Path, tmp_path: Path) -> None:
    human = subprocess.run(
        [str(tether_bin), "version"],
        cwd=tmp_path,
        capture_output=True,
        text=True,
        check=False,
    )
    assert human.returncode == 0
    assert human.stdout == "tether v0.1.0\n"
    assert human.stderr == ""

    as_json = subprocess.run(
        [str(tether_bin), "version", "--json"],
        cwd=tmp_path,
        capture_output=True,
        text=True,
        check=False,
    )
    assert as_json.returncode == 0
    payload = json.loads(as_json.stdout)
    assert payload == {"name": "tether", "version": "0.1.0"}
