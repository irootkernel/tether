"""Read-only release-preflight checks for clean Git state, CHANGELOG.md settlement, and version parity."""

from __future__ import annotations

import argparse
import re
import subprocess
import sys
from pathlib import Path

VERSION_CONST_RE = re.compile(r'^\s*const\s+Version\s*=\s*"([^"]+)"\s*$', re.MULTILINE)
CHANGELOG_HEADING_RE = re.compile(r"^##\s+(.+?)\s*$", re.MULTILINE)
UNRELEASED_RE = re.compile(r"\bunreleased\b", re.IGNORECASE)
RELEASE_HEADING_RE = re.compile(
    r"^v?(?P<version>\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)\s+-\s+\d{4}-\d{2}-\d{2}$"
)


def parse_cli_version(cli_go: Path) -> str | None:
    if not cli_go.is_file():
        return None
    match = VERSION_CONST_RE.search(cli_go.read_text(encoding="utf-8"))
    return match.group(1) if match else None


def check_release_preflight(root: Path) -> list[str]:
    errors: list[str] = []
    if not root.is_dir() or root.is_symlink():
        return [f"repository root {root} must be a regular directory"]

    status_proc = subprocess.run(
        ["git", "-C", str(root), "status", "--porcelain", "--untracked-files=all"],
        capture_output=True,
        text=True,
        check=False,
    )
    if status_proc.returncode != 0:
        errors.append(
            f"git status failed ({status_proc.returncode}): {status_proc.stderr.strip()}"
        )
    elif status_proc.stdout.strip():
        errors.append(
            "Git working tree is not clean; commit or remove all changes before running make release"
        )

    cli_version = parse_cli_version(root / "internal" / "cli" / "cli.go")
    if not cli_version:
        errors.append("unable to resolve Version constant in internal/cli/cli.go")

    changelog_path = root / "CHANGELOG.md"
    if not changelog_path.is_file() or changelog_path.is_symlink():
        errors.append("CHANGELOG.md is missing or symlinked")
        return errors

    changelog = changelog_path.read_text(encoding="utf-8")
    headings = [m.group(1).strip() for m in CHANGELOG_HEADING_RE.finditer(changelog)]
    if not headings:
        errors.append(
            "CHANGELOG.md contains no version headings ('## vX.Y.Z - YYYY-MM-DD')"
        )
        return errors

    for heading in headings:
        if UNRELEASED_RE.search(heading):
            errors.append(
                f"CHANGELOG.md still contains an Unreleased section ('## {heading}'); settle release notes before make release"
            )

    top_heading = headings[0]
    top_match = RELEASE_HEADING_RE.fullmatch(top_heading)
    if not top_match:
        errors.append(
            f"top CHANGELOG.md heading '## {top_heading}' must match '## v<SemVer> - YYYY-MM-DD'"
        )
    elif cli_version and top_match.group("version") != cli_version:
        errors.append(
            f"version mismatch: internal/cli/cli.go has {cli_version!r} while top CHANGELOG.md heading has {top_match.group('version')!r}"
        )

    if cli_version:
        tag_name = f"v{cli_version}"
        tag_proc = subprocess.run(
            [
                "git",
                "-C",
                str(root),
                "rev-parse",
                "-q",
                "--verify",
                f"refs/tags/{tag_name}^{{commit}}",
            ],
            capture_output=True,
            text=True,
            check=False,
        )
        head_proc = subprocess.run(
            ["git", "-C", str(root), "rev-parse", "HEAD"],
            capture_output=True,
            text=True,
            check=False,
        )
        if (
            tag_proc.returncode == 0
            and head_proc.returncode == 0
            and tag_proc.stdout.strip() != head_proc.stdout.strip()
        ):
            errors.append(
                f"existing Git tag {tag_name} points to {tag_proc.stdout.strip()}, not HEAD ({head_proc.stdout.strip()})"
            )

    return errors


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repository", default=".")
    args = parser.parse_args(argv)
    errors = check_release_preflight(Path(args.repository).expanduser().resolve())
    if errors:
        for item in errors:
            print(f"release-preflight: {item}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
