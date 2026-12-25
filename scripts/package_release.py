"""Build, package, checksum, and qualify Tether release archives inside RELEASE_DIR."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import stat
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

VERSION_CONST_RE = re.compile(r'^\s*const\s+Version\s*=\s*"([^"]+)"\s*$', re.MULTILINE)
INCLUDED_DOCS = (
    "LICENSE",
    "README.md",
    "README.ko.md",
    "CHANGELOG.md",
    "config.template.yaml",
)


def _make_writable_tree(root: Path) -> None:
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


def _sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(65536), b""):
            digest.update(chunk)
    return digest.hexdigest()


def resolve_version(root: Path) -> str:
    cli_go = root / "internal" / "cli" / "cli.go"
    match = VERSION_CONST_RE.search(cli_go.read_text(encoding="utf-8"))
    if not match:
        raise RuntimeError("unable to read Version from internal/cli/cli.go")
    return match.group(1)


def package_release(
    root: Path, release_dir: Path, goos: str = "darwin", goarch: str = "arm64"
) -> Path:
    version = resolve_version(root)
    stem = f"tether-v{version}-{goos}-{goarch}"
    archive_name = f"{stem}.tar.gz"

    release_dir.mkdir(parents=True, exist_ok=True)
    archive_path = release_dir / archive_name
    checksums_path = release_dir / "SHA256SUMS"

    scratch = Path(tempfile.mkdtemp(prefix="tt-pkg-", dir="/tmp"))
    failed = False
    try:
        stage_root = scratch / stem
        stage_root.mkdir(parents=True, exist_ok=True)
        binary_path = stage_root / "tether"

        env = os.environ.copy()
        env.update(
            CGO_ENABLED="0",
            GOOS=goos,
            GOARCH=goarch,
            GOTOOLCHAIN="local",
            GOPROXY="off",
            GOSUMDB="off",
            GOFLAGS="-mod=readonly",
        )
        proc = subprocess.run(
            ["go", "build", "-trimpath", "-o", str(binary_path), "./cmd/tether"],
            cwd=root,
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )
        if proc.returncode != 0:
            raise RuntimeError(f"go build failed:\n{proc.stderr}")
        binary_path.chmod(0o755)

        for rel_doc in INCLUDED_DOCS:
            src = root / rel_doc
            if not src.is_file() or src.is_symlink():
                raise RuntimeError(f"missing required release file: {rel_doc}")
            shutil.copy2(src, stage_root / rel_doc)

        skill_src = root / "skills" / "use-tether"
        skill_dst = stage_root / "skills" / "use-tether"
        shutil.copytree(skill_src, skill_dst, symlinks=True)

        with tarfile.open(archive_path, "w:gz") as tar:
            tar.add(stage_root, arcname=stem, recursive=True)

        archive_digest = _sha256_file(archive_path)
        binary_digest = _sha256_file(binary_path)
        shutil.copy2(binary_path, release_dir / f"tether-v{version}-{goos}-{goarch}")
        checksums_content = (
            f"{archive_digest}  {archive_name}\n"
            f"{binary_digest}  tether-v{version}-{goos}-{goarch}\n"
        )
        checksums_path.write_text(checksums_content, encoding="utf-8")

        # Re-verify recorded SHA256SUMS and qualify extracted binary in neutral /tmp.
        for line in checksums_path.read_text(encoding="utf-8").splitlines():
            expected_hash, rel_name = line.split("  ", 1)
            actual_hash = _sha256_file(release_dir / rel_name)
            if actual_hash != expected_hash:
                raise RuntimeError(
                    f"SHA256 mismatch for {rel_name}: {actual_hash} != {expected_hash}"
                )

        verify_dir = scratch / "verify"
        verify_dir.mkdir(parents=True, exist_ok=True)
        with tarfile.open(archive_path, "r:gz") as tar:
            for member in tar.getmembers():
                if member.issym() or member.islnk() or member.name.startswith("/"):
                    raise RuntimeError(
                        f"unsafe tar entry in release archive: {member.name}"
                    )
            tar.extractall(verify_dir, filter="data")

        extracted_bin = verify_dir / stem / "tether"
        probe_env = os.environ.copy()
        probe_env.update(
            HOME=str(scratch / "nohome"),
            TETHER_HOME=str(scratch / "noth"),
        )
        probe = subprocess.run(
            [str(extracted_bin), "version", "--contract", "--json"],
            cwd=Path("/tmp"),
            env=probe_env,
            capture_output=True,
            text=True,
            check=False,
        )
        if probe.returncode != 0:
            raise RuntimeError(
                f"packaged binary contract probe failed ({probe.returncode}): {probe.stderr}"
            )
        contract = json.loads(probe.stdout)
        if (
            contract.get("schema") != "tide.contract/v1"
            or contract.get("tool", {}).get("version") != version
        ):
            raise RuntimeError(f"unexpected packaged contract payload: {contract}")

        return archive_path
    except Exception:
        failed = True
        print(f"preserved_release_scratch={scratch} status=failed", file=sys.stderr)
        raise
    finally:
        if not failed:
            _make_writable_tree(scratch)
            shutil.rmtree(scratch, ignore_errors=True)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repository", default=".")
    parser.add_argument("--release-dir", default="release")
    parser.add_argument("--goos", default="darwin")
    parser.add_argument("--goarch", default="arm64")
    args = parser.parse_args(argv)

    root = Path(args.repository).expanduser().resolve()
    rel_dir = Path(args.release_dir)
    if not rel_dir.is_absolute():
        rel_dir = root / rel_dir
    try:
        archive = package_release(root, rel_dir, goos=args.goos, goarch=args.goarch)
    except Exception as exc:  # noqa: BLE001
        print(f"release-package: {exc}", file=sys.stderr)
        return 1
    print(f"release-package: {archive}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
