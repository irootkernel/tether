"""Shared binary resolution, out-of-worktree preserve-on-failure scratch helpers, and TIDE tree digest calculator."""

from __future__ import annotations

import hashlib
import os
import shutil
import stat
import struct
import subprocess
import sys
import tempfile
from collections.abc import Iterator
from pathlib import Path

import pytest

REPO_ROOT = Path(__file__).resolve().parents[1]
TREE_DIGEST_PREFIX = b"tide-tree-sha256/v1"
NEUTRAL_CWD = Path(tempfile.gettempdir()) if sys.platform == "win32" else Path("/tmp")
SHORT_TMP_DIR = str(NEUTRAL_CWD)


def make_writable_recursive(root: Path) -> None:
    if not root.exists():
        return
    for dirpath, dirnames, filenames in os.walk(root, followlinks=False):
        dp = Path(dirpath)
        if not dp.is_symlink():
            try:
                dp.chmod(0o700)
            except OSError:
                pass
        for name in [*dirnames, *filenames]:
            child = dp / name
            if not child.is_symlink():
                try:
                    mode = child.lstat().st_mode
                    child.chmod(0o700 if stat.S_ISDIR(mode) else 0o600)
                except OSError:
                    pass


def resolve_or_build_tether_binary(
    session: pytest.Session, prefix: str, *, cgo_disabled: bool = False
) -> Iterator[Path]:
    installed = os.environ.get("TETHER_TEST_INSTALLED_BINARY", "").strip()
    if installed:
        binary = Path(installed)
        assert binary.is_file(), (
            f"TETHER_TEST_INSTALLED_BINARY does not exist: {binary}"
        )
        if sys.platform != "win32":
            assert os.access(binary, os.X_OK), (
                f"TETHER_TEST_INSTALLED_BINARY is not executable: {binary}"
            )
        yield binary
        return

    build_dir = Path(tempfile.mkdtemp(prefix=prefix, dir=SHORT_TMP_DIR))
    bin_name = "tether.exe" if sys.platform == "win32" else "tether"
    output_bin = build_dir / bin_name
    env = os.environ.copy()
    env.update(
        GOTOOLCHAIN="local",
        GOPROXY="off",
        GOSUMDB="off",
        GOFLAGS="-mod=readonly",
    )
    if cgo_disabled:
        env["CGO_ENABLED"] = "0"

    proc = subprocess.run(
        ["go", "build", "-trimpath", "-o", str(output_bin), "./cmd/tether"],
        cwd=REPO_ROOT,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    if proc.returncode != 0:
        print(
            f"preserved_build_scratch={build_dir} status=build_failed",
            file=sys.stderr,
        )
        pytest.fail(f"go build ./cmd/tether failed:\n{proc.stderr}")

    yield output_bin

    if getattr(session, "testsfailed", 0) > 0:
        print(
            f"preserved_build_scratch={build_dir} failed_count={session.testsfailed}",
            file=sys.stderr,
        )
        return
    make_writable_recursive(build_dir)
    shutil.rmtree(build_dir, ignore_errors=True)


def managed_short_tether_home(
    request: pytest.FixtureRequest, prefix: str
) -> Iterator[Path]:
    base = Path(tempfile.mkdtemp(prefix=prefix, dir=SHORT_TMP_DIR))
    home = base / "th"
    yield home
    rep_call = getattr(request.node, "_tether_rep_call", None)
    rep_setup = getattr(request.node, "_tether_rep_setup", None)
    failed = bool(
        (rep_setup is not None and rep_setup.failed)
        or (rep_call is not None and rep_call.failed)
    )
    if failed:
        print(
            f"preserved_scratch={base} test={request.node.nodeid}",
            file=sys.stderr,
        )
        return
    make_writable_recursive(base)
    shutil.rmtree(base, ignore_errors=True)


def compute_tide_tree_digest(skill_root: Path) -> str:
    """Independently compute `tide-tree-sha256/v1:<64-hex>` without following symlinks."""
    st_root = skill_root.lstat()
    if stat.S_ISLNK(st_root.st_mode) or not stat.S_ISDIR(st_root.st_mode):
        raise ValueError(
            f"SKILL_TREE_UNSAFE: root {skill_root} is not a regular directory"
        )

    entries: list[tuple[str, bool, bytes]] = []

    def _walk(abs_dir: Path, rel_dir: str) -> None:
        for name in sorted(os.listdir(abs_dir)):
            child_abs = abs_dir / name
            child_rel = f"{rel_dir}/{name}" if rel_dir else name
            st = child_abs.lstat()
            if stat.S_ISLNK(st.st_mode):
                raise ValueError(f"SKILL_TREE_UNSAFE: symlink {child_rel}")
            if stat.S_ISDIR(st.st_mode):
                _walk(child_abs, child_rel)
                continue
            if not stat.S_ISREG(st.st_mode):
                raise ValueError(f"SKILL_TREE_UNSAFE: non-regular {child_rel}")
            if name == ".DS_Store":
                continue
            is_exec = (
                False
                if sys.platform == "win32"
                else bool(stat.S_IMODE(st.st_mode) & 0o111)
            )
            entries.append((child_rel, is_exec, child_abs.read_bytes()))

    _walk(skill_root, "")
    entries.sort(key=lambda item: item[0].encode("utf-8"))

    outer = hashlib.sha256()
    outer.update(TREE_DIGEST_PREFIX)
    outer.update(b"\x00")
    for rel_path, is_exec, content in entries:
        path_bytes = rel_path.encode("utf-8")
        outer.update(struct.pack(">Q", len(path_bytes)))
        outer.update(path_bytes)
        outer.update(b"\x01" if is_exec else b"\x00")
        outer.update(struct.pack(">Q", len(content)))
        outer.update(hashlib.sha256(content).digest())
    return f"tide-tree-sha256/v1:{outer.hexdigest()}"
