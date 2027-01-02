"""Build, package, checksum, and qualify Tether release archives inside RELEASE_DIR."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import re
import shutil
import stat
import subprocess
import sys
import tarfile
import tempfile
import zipfile
from pathlib import Path, PurePosixPath

VERSION_CONST_RE = re.compile(r'^\s*const\s+Version\s*=\s*"([^"]+)"\s*$', re.MULTILINE)
INCLUDED_DOCS = (
    "LICENSE",
    "README.md",
    "README.ko.md",
    "CHANGELOG.md",
    "config.template.yaml",
)
VALID_GOOS = frozenset({"darwin", "windows", "linux"})
VALID_GOARCH = frozenset({"arm64", "amd64"})


def _short_temp_dir() -> Path:
    if sys.platform == "darwin" and Path("/tmp").is_dir():
        return Path("/tmp")
    return Path(tempfile.gettempdir())


def _safe_chmod(path: Path, mode: int) -> None:
    if sys.platform == "win32":
        try:
            # On Windows, only the read-only attribute bit is meaningful; 0o600/0o700 clears read-only.
            path.chmod(0o600 if not path.is_dir() else 0o700)
        except OSError:
            pass
        return
    try:
        path.chmod(mode)
    except OSError:
        pass


def _make_writable_tree(root: Path) -> None:
    if not root.exists():
        return
    for dirpath, dirnames, filenames in os.walk(root, followlinks=False):
        dp = Path(dirpath)
        if not dp.is_symlink():
            _safe_chmod(dp, 0o700)
        for name in [*dirnames, *filenames]:
            child = dp / name
            if not child.is_symlink():
                try:
                    mode = child.lstat().st_mode
                    _safe_chmod(child, 0o700 if stat.S_ISDIR(mode) else 0o600)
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


def _host_goos_goarch() -> tuple[str, str]:
    plat = sys.platform
    if plat == "darwin":
        host_os = "darwin"
    elif plat == "win32":
        host_os = "windows"
    elif plat.startswith("linux"):
        host_os = "linux"
    else:
        host_os = plat

    mach = platform.machine().lower()
    if mach in {"arm64", "aarch64"}:
        host_arch = "arm64"
    elif mach in {"x86_64", "amd64"}:
        host_arch = "amd64"
    else:
        host_arch = mach
    return host_os, host_arch


def _is_host_runnable(goos: str, goarch: str) -> bool:
    host_os, host_arch = _host_goos_goarch()
    return host_os == goos and host_arch == goarch


def _parse_targets(raw_targets: str) -> list[tuple[str, str]]:
    seen: set[tuple[str, str]] = set()
    parsed: list[tuple[str, str]] = []
    for raw in raw_targets.split(","):
        item = raw.strip()
        if not item:
            continue
        if "/" not in item:
            raise RuntimeError(f"invalid target {item!r}: expected <goos>/<goarch>")
        goos, goarch = (p.strip() for p in item.split("/", 1))
        if goos not in VALID_GOOS or goarch not in VALID_GOARCH:
            raise RuntimeError(
                f"unsupported target {item!r} (valid goos={sorted(VALID_GOOS)}, goarch={sorted(VALID_GOARCH)})"
            )
        pair = (goos, goarch)
        if pair not in seen:
            seen.add(pair)
            parsed.append(pair)
    if not parsed:
        raise RuntimeError("--targets must specify at least one <goos>/<goarch>")
    return parsed


def _load_existing_checksums(checksums_path: Path) -> dict[str, str]:
    entries: dict[str, str] = {}
    if not checksums_path.is_file():
        return entries
    for raw_line in checksums_path.read_text(encoding="utf-8").splitlines():
        line = raw_line.strip()
        if not line:
            continue
        if "  " not in line:
            raise RuntimeError(f"malformed SHA256SUMS line: {raw_line!r}")
        expected_hash, rel_name = line.split("  ", 1)
        entries[rel_name] = expected_hash
    return entries


def _target_artifact_names(version: str, goos: str, goarch: str) -> tuple[str, str]:
    is_windows = goos == "windows"
    stem = f"tether-v{version}-{goos}-{goarch}"
    archive_name = f"{stem}.zip" if is_windows else f"{stem}.tar.gz"
    raw_bin_name = f"{stem}.exe" if is_windows else stem
    return archive_name, raw_bin_name


def _normalize_tarinfo(tarinfo: tarfile.TarInfo) -> tarfile.TarInfo:
    tarinfo.uid = 0
    tarinfo.gid = 0
    tarinfo.uname = ""
    tarinfo.gname = ""
    return tarinfo


def _write_and_verify_checksums(
    release_dir: Path,
    checksums_path: Path,
    version: str,
    updates: dict[str, str],
    drop_names: set[str] | None = None,
) -> None:
    version_prefix = f"tether-v{version}-"
    drop = drop_names or set()
    entries = {
        rel_name: expected_hash
        for rel_name, expected_hash in _load_existing_checksums(checksums_path).items()
        if rel_name.startswith(version_prefix) and rel_name not in drop
    }
    entries.update(updates)
    content = "".join(
        f"{entries[rel_name]}  {rel_name}\n" for rel_name in sorted(entries)
    )
    checksums_path.write_text(content, encoding="utf-8")

    for line in checksums_path.read_text(encoding="utf-8").splitlines():
        expected_hash, rel_name = line.split("  ", 1)
        target_file = release_dir / rel_name
        if not target_file.is_file():
            raise RuntimeError(f"recorded SHA256SUMS file missing: {rel_name}")
        actual_hash = _sha256_file(target_file)
        if actual_hash != expected_hash:
            raise RuntimeError(
                f"SHA256 mismatch for {rel_name}: {actual_hash} != {expected_hash}"
            )


def _create_zip_archive(stage_root: Path, stem: str, archive_path: Path) -> None:
    files: list[Path] = []
    for dirpath, dirnames, filenames in os.walk(stage_root, followlinks=False):
        dp = Path(dirpath)
        dirnames.sort()
        filenames.sort()
        for name in dirnames:
            child_dir = dp / name
            if child_dir.is_symlink():
                raise RuntimeError(f"symlink prohibited in zip archive: {child_dir}")
        for name in filenames:
            child = dp / name
            if child.is_symlink():
                raise RuntimeError(f"symlink prohibited in zip archive: {child}")
            files.append(child)

    with zipfile.ZipFile(archive_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        for fpath in files:
            rel = fpath.relative_to(stage_root).as_posix()
            zf.write(fpath, arcname=f"{stem}/{rel}")


def _verify_and_extract_zip(archive_path: Path, verify_dir: Path) -> None:
    with zipfile.ZipFile(archive_path, "r") as zf:
        for info in zf.infolist():
            name = info.filename
            unix_mode = (info.external_attr >> 16) & 0o170000
            if unix_mode == stat.S_IFLNK:
                raise RuntimeError(
                    f"unsafe symlink zip entry in release archive: {name}"
                )
            if name.startswith(("/", "\\")):
                raise RuntimeError(
                    f"unsafe absolute zip entry in release archive: {name}"
                )
            norm = name.replace("\\", "/")
            parts = PurePosixPath(norm).parts
            if not parts or ".." in parts or ":" in parts[0]:
                raise RuntimeError(f"unsafe path zip entry in release archive: {name}")
            if info.is_dir():
                (verify_dir / Path(*parts)).mkdir(parents=True, exist_ok=True)
                continue
            dest = (verify_dir / Path(*parts)).resolve()
            if verify_dir.resolve() not in dest.parents:
                raise RuntimeError(f"zip entry escapes extract root: {name}")
            dest.parent.mkdir(parents=True, exist_ok=True)
            with zf.open(info, "r") as src, dest.open("wb") as dst:
                shutil.copyfileobj(src, dst)


def package_release(
    root: Path,
    release_dir: Path,
    goos: str = "darwin",
    goarch: str = "arm64",
    drop_names: set[str] | None = None,
) -> Path:
    version = resolve_version(root)
    is_windows = goos == "windows"
    stem = f"tether-v{version}-{goos}-{goarch}"
    archive_name, raw_bin_name = _target_artifact_names(version, goos, goarch)
    bin_name = "tether.exe" if is_windows else "tether"

    release_dir.mkdir(parents=True, exist_ok=True)
    archive_path = release_dir / archive_name
    checksums_path = release_dir / "SHA256SUMS"

    temp_base = _short_temp_dir()
    scratch = Path(tempfile.mkdtemp(prefix="tt-pkg-", dir=str(temp_base)))
    failed = False
    try:
        stage_root = scratch / stem
        stage_root.mkdir(parents=True, exist_ok=True)
        binary_path = stage_root / bin_name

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
            raise RuntimeError(f"go build failed for {goos}/{goarch}:\n{proc.stderr}")
        if not is_windows:
            _safe_chmod(binary_path, 0o755)

        for rel_doc in INCLUDED_DOCS:
            src = root / rel_doc
            if not src.is_file() or src.is_symlink():
                raise RuntimeError(f"missing required release file: {rel_doc}")
            shutil.copy2(src, stage_root / rel_doc)

        skill_src = root / "skills" / "use-tether"
        skill_dst = stage_root / "skills" / "use-tether"
        shutil.copytree(skill_src, skill_dst, symlinks=True)

        gemini_src = root / "skills" / "gemini"
        if not gemini_src.is_dir() or gemini_src.is_symlink():
            raise RuntimeError("missing required release directory: skills/gemini")
        gemini_dst = stage_root / "skills" / "gemini"
        shutil.copytree(gemini_src, gemini_dst, symlinks=True)

        if is_windows:
            _create_zip_archive(stage_root, stem, archive_path)
        else:
            with tarfile.open(archive_path, "w:gz") as tar:
                tar.add(
                    stage_root,
                    arcname=stem,
                    recursive=True,
                    filter=_normalize_tarinfo,
                )

        archive_digest = _sha256_file(archive_path)
        binary_digest = _sha256_file(binary_path)
        shutil.copy2(binary_path, release_dir / raw_bin_name)

        effective_drops = {archive_name, raw_bin_name}
        if drop_names:
            effective_drops.update(drop_names)
        _write_and_verify_checksums(
            release_dir,
            checksums_path,
            version,
            {
                archive_name: archive_digest,
                raw_bin_name: binary_digest,
            },
            drop_names=effective_drops,
        )

        verify_dir = scratch / "verify"
        verify_dir.mkdir(parents=True, exist_ok=True)
        if is_windows:
            _verify_and_extract_zip(archive_path, verify_dir)
        else:
            with tarfile.open(archive_path, "r:gz") as tar:
                for member in tar.getmembers():
                    if member.issym() or member.islnk() or member.name.startswith("/"):
                        raise RuntimeError(
                            f"unsafe tar entry in release archive: {member.name}"
                        )
                tar.extractall(verify_dir, filter="data")

        extracted_bin = verify_dir / stem / bin_name
        if not extracted_bin.is_file() or extracted_bin.is_symlink():
            raise RuntimeError(f"extracted release binary missing: {extracted_bin}")

        if _is_host_runnable(goos, goarch):
            probe_env = os.environ.copy()
            probe_env.update(
                HOME=str(scratch / "nohome"),
                TETHER_HOME=str(scratch / "noth"),
            )
            probe = subprocess.run(
                [str(extracted_bin), "version", "--contract", "--json"],
                cwd=temp_base,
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


def package_targets(
    root: Path, release_dir: Path, targets: list[tuple[str, str]]
) -> list[Path]:
    version = resolve_version(root)
    archives: list[Path] = []
    for idx, (goos, goarch) in enumerate(targets):
        pending_drops: set[str] = set()
        for rem_goos, rem_goarch in targets[idx:]:
            pending_drops.update(_target_artifact_names(version, rem_goos, rem_goarch))
        archives.append(
            package_release(
                root,
                release_dir,
                goos=goos,
                goarch=goarch,
                drop_names=pending_drops,
            )
        )
    return archives


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repository", default=".")
    parser.add_argument("--release-dir", default="release")
    parser.add_argument("--goos", default="darwin")
    parser.add_argument("--goarch", default="arm64")
    parser.add_argument(
        "--targets",
        default="",
        help="Comma-separated list of <goos>/<goarch> targets (e.g. darwin/arm64,windows/arm64,windows/amd64).",
    )
    args = parser.parse_args(argv)

    root = Path(args.repository).expanduser().resolve()
    rel_dir = Path(args.release_dir)
    if not rel_dir.is_absolute():
        rel_dir = root / rel_dir
    try:
        if args.targets.strip():
            targets = _parse_targets(args.targets)
        else:
            targets = _parse_targets(f"{args.goos}/{args.goarch}")
        archives = package_targets(root, rel_dir, targets)
    except Exception as exc:  # noqa: BLE001
        print(f"release-package: {exc}", file=sys.stderr)
        return 1
    for archive in archives:
        print(f"release-package: {archive}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
