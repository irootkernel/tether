"""Black-box CLI bootstrap and guardrail negative-sentinel E2E checks for tether."""

from __future__ import annotations

import json
import os
import subprocess
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
LINK_CHECKER = REPO_ROOT / "scripts" / "check_markdown_links.py"


def _resolve_tether_binary(tmp_root: Path) -> Path:
    installed = os.environ.get("TETHER_TEST_INSTALLED_BINARY", "").strip()
    if installed:
        binary = Path(installed)
        assert binary.is_file(), (
            f"TETHER_TEST_INSTALLED_BINARY does not exist: {binary}"
        )
        return binary

    output_bin = tmp_root / "tether"
    env = os.environ.copy()
    env.update(
        GOTOOLCHAIN="local",
        GOPROXY="off",
        GOSUMDB="off",
    )
    proc = subprocess.run(
        ["go", "build", "-trimpath", "-o", str(output_bin), "./cmd/tether"],
        cwd=REPO_ROOT,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc.returncode == 0, f"go build failed: {proc.stderr}"
    return output_bin


def test_version_cli_human_and_json(tmp_path: Path) -> None:
    binary = _resolve_tether_binary(tmp_path)

    human = subprocess.run(
        [str(binary), "version"],
        cwd=tmp_path,
        capture_output=True,
        text=True,
        check=False,
    )
    assert human.returncode == 0
    assert human.stdout == "tether v0.1.0\n"
    assert human.stderr == ""

    as_json = subprocess.run(
        [str(binary), "version", "--json"],
        cwd=tmp_path,
        capture_output=True,
        text=True,
        check=False,
    )
    assert as_json.returncode == 0
    payload = json.loads(as_json.stdout)
    assert payload == {"name": "tether", "version": "0.1.0"}


def test_markdown_link_checker_negative_mutation_sentinel(tmp_path: Path) -> None:
    """Prove link/anchor guardrail fails closed on broken anchors and skill link escapes (AQTEST-014)."""
    repo = tmp_path.resolve()
    doc = repo / "README.md"
    doc.write_text(
        "# Demo\n\nBroken [section](#nonexistent-anchor).\n", encoding="utf-8"
    )

    proc = subprocess.run(
        [sys.executable, "-I", "-B", str(LINK_CHECKER), "--repository", str(repo)],
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc.returncode == 1
    assert "nonexistent-anchor" in proc.stderr

    skills_dir = repo / "skills" / "use-tether"
    skills_dir.mkdir(parents=True)
    doc.write_text("# Demo\n", encoding="utf-8")
    (skills_dir / "SKILL.md").write_text(
        "# Skill\n\nEscaping [root](../../README.md).\n",
        encoding="utf-8",
    )
    proc_escape = subprocess.run(
        [sys.executable, "-I", "-B", str(LINK_CHECKER), "--repository", str(repo)],
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc_escape.returncode == 1
    assert "escapes skills/use-tether/" in proc_escape.stderr
