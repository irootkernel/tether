"""Shared session-scoped binary build and short < 103-byte TETHER_HOME fixtures for pytest E2E."""

from __future__ import annotations

import os
import shutil
import subprocess
import tempfile
from collections.abc import Iterator
from pathlib import Path

import pytest

REPO_ROOT = Path(__file__).resolve().parents[2]


@pytest.fixture(scope="session")
def tether_bin() -> Iterator[Path]:
    installed = os.environ.get("TETHER_TEST_INSTALLED_BINARY", "").strip()
    if installed:
        binary = Path(installed)
        assert binary.is_file(), (
            f"TETHER_TEST_INSTALLED_BINARY does not exist: {binary}"
        )
        yield binary
        return

    build_dir = Path(tempfile.mkdtemp(prefix="tt-bin-", dir="/tmp"))
    output_bin = build_dir / "tether"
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
    if proc.returncode != 0:
        shutil.rmtree(build_dir, ignore_errors=True)
        pytest.fail(f"go build ./cmd/tether failed:\n{proc.stderr}")

    yield output_bin
    shutil.rmtree(build_dir, ignore_errors=True)


@pytest.fixture()
def short_tether_home() -> Iterator[Path]:
    base = Path(tempfile.mkdtemp(prefix="tt-e2e-", dir="/tmp"))
    home = base / "th"
    try:
        yield home
    finally:
        shutil.rmtree(base, ignore_errors=True)
