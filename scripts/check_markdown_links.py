"""Read-only repository Markdown relative-link, #heading-anchor, and symlink checker."""

from __future__ import annotations

import argparse
import os
import re
import stat
import subprocess
import sys
import unicodedata
from collections import Counter
from pathlib import Path

HEADING_RE = re.compile(r"^\s{0,3}(#{1,6})\s+(.+?)\s*#*\s*$")
FENCE_RE = re.compile(r"^\s{0,3}(`{3,}|~{3,})")
INLINE_CODE_RE = re.compile(r"`+[^`]*`+")
LINK_RE = re.compile(r"!?\[[^\]]*\]\(([^)]+)\)")
PAIRED_SKILL_DIR = ("skills", "use-tether")


def lexical_symlinked(path: Path) -> bool:
    absolute = Path(os.path.abspath(path))
    current = Path(absolute.parts[0])
    for part in absolute.parts[1:]:
        current /= part
        try:
            if stat.S_ISLNK(current.lstat().st_mode):
                return True
        except FileNotFoundError:
            return False
    return False


def github_slug(heading_text: str) -> str:
    cleaned = re.sub(r"!?\[([^\]]*)\]\([^)]*\)", r"\1", heading_text)
    cleaned = cleaned.replace("`", "")
    cleaned = re.sub(r"<[^>]+>", "", cleaned)
    cleaned = cleaned.strip().lower()
    out: list[str] = []
    for ch in cleaned:
        if ch in {" ", "\t"}:
            out.append("-")
        elif ch == "-" or ch == "_":
            out.append(ch)
        else:
            cat = unicodedata.category(ch)
            if cat.startswith(("L", "N")):
                out.append(ch)
    return "".join(out)


def extract_anchors_and_links(text: str) -> tuple[set[str], list[tuple[int, str]]]:
    anchors: set[str] = set()
    slug_counts: Counter[str] = Counter()
    links: list[tuple[int, str]] = []
    fence = ""
    in_html_comment = False

    for lineno, raw_line in enumerate(text.splitlines(), start=1):
        line = raw_line
        if in_html_comment:
            if "-->" in line:
                line = line.split("-->", 1)[1]
                in_html_comment = False
            else:
                continue
        while "<!--" in line:
            before, after = line.split("<!--", 1)
            if "-->" in after:
                line = before + after.split("-->", 1)[1]
            else:
                line = before
                in_html_comment = True
                break

        marker = FENCE_RE.match(line)
        if marker:
            token = marker.group(1)
            if not fence:
                fence = token
                continue
            if token[0] == fence[0] and len(token) >= len(fence):
                fence = ""
                continue
        if fence:
            continue

        heading_match = HEADING_RE.match(line)
        if heading_match:
            base = github_slug(heading_match.group(2))
            if base:
                count = slug_counts[base]
                slug_counts[base] += 1
                anchors.add(base if count == 0 else f"{base}-{count}")

        scrubbed = INLINE_CODE_RE.sub("", line)
        for match in LINK_RE.finditer(scrubbed):
            links.append((lineno, match.group(1).strip()))

    return anchors, links


def inventory_markdown(root: Path) -> list[Path]:
    proc = subprocess.run(
        [
            "git",
            "-C",
            str(root),
            "--literal-pathspecs",
            "ls-files",
            "-z",
            "--cached",
            "--others",
            "--exclude-standard",
        ],
        check=False,
        capture_output=True,
    )
    if proc.returncode == 0:
        rel_paths = [
            Path(item)
            for item in proc.stdout.decode("utf-8").split("\0")
            if item and item.lower().endswith(".md")
        ]
        return sorted(set(rel_paths), key=lambda p: p.as_posix())
    return sorted(
        path.relative_to(root)
        for path in root.rglob("*.md")
        if ".git" not in path.relative_to(root).parts
    )


def resolve_relative(
    root: Path, source: Path, raw_target: str
) -> tuple[Path | None, str | None, str | None]:
    cleaned = (
        re.sub(r"""\s+(?:"[^"]*"|'[^']*')\s*$""", "", raw_target).strip().strip("<>")
    )
    if not cleaned or "://" in cleaned or cleaned.startswith(("mailto:", "tel:")):
        return None, None, None
    if cleaned.startswith(("/", "\\")):
        return None, None, f"absolute repository link {cleaned!r} is forbidden"

    path_part, _, fragment = cleaned.partition("#")
    path_part = path_part.split("?", 1)[0]
    anchor = fragment if "#" in cleaned else None

    if not path_part:
        return source, anchor, None

    parts: list[str] = []
    for part in (source.parent / path_part).parts:
        if part in {"", "."}:
            continue
        if part == "..":
            if not parts:
                return None, None, f"link {raw_target!r} escapes repository root"
            parts.pop()
        else:
            parts.append(part)

    resolved = Path(*parts) if parts else Path(".")
    if source.parts[:2] == PAIRED_SKILL_DIR and resolved.parts[:2] != PAIRED_SKILL_DIR:
        return (
            None,
            None,
            f"paired skill link {raw_target!r} escapes {'/'.join(PAIRED_SKILL_DIR)}/",
        )

    current = root
    for part in resolved.parts:
        current = current / part
        try:
            mode = current.lstat().st_mode
        except FileNotFoundError:
            return None, None, f"target {resolved.as_posix()!r} does not exist"
        if stat.S_ISLNK(mode):
            return None, None, f"target {resolved.as_posix()!r} traverses a symlink"

    return resolved, anchor, None


def check_repository(root: Path) -> list[str]:
    if lexical_symlinked(root):
        return [f"repository path {root} or an ancestor is a symlink"]
    root = root.resolve()
    md_files = inventory_markdown(root)
    parsed: dict[Path, tuple[set[str], list[tuple[int, str]]]] = {}
    errors: list[str] = []

    for rel in md_files:
        full = root / rel
        if lexical_symlinked(full):
            errors.append(f"{rel.as_posix()}: file or parent is a symlink")
            continue
        try:
            content = full.read_text(encoding="utf-8")
        except (OSError, UnicodeError) as exc:
            errors.append(f"{rel.as_posix()}: unreadable UTF-8 Markdown ({exc})")
            continue
        parsed[rel] = extract_anchors_and_links(content)

    for rel, (_, links) in parsed.items():
        for lineno, raw_target in links:
            target_rel, anchor, err = resolve_relative(root, rel, raw_target)
            if err is not None:
                errors.append(f"{rel.as_posix()}:{lineno}: {err}")
                continue
            if target_rel is None:
                continue
            target_full = root / target_rel
            if anchor is not None:
                anchor_file = (
                    target_rel / "README.md" if target_full.is_dir() else target_rel
                )
                if anchor_file not in parsed:
                    if (root / anchor_file).is_file():
                        text = (root / anchor_file).read_text(encoding="utf-8")
                        parsed[anchor_file] = extract_anchors_and_links(text)
                    else:
                        errors.append(
                            f"{rel.as_posix()}:{lineno}: anchor target {anchor_file.as_posix()!r} is not a Markdown file"
                        )
                        continue
                known_anchors = parsed[anchor_file][0]
                if anchor and anchor not in known_anchors:
                    errors.append(
                        f"{rel.as_posix()}:{lineno}: missing heading anchor '#{anchor}' in {anchor_file.as_posix()}"
                    )
    return errors


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repository", default=".")
    args = parser.parse_args(argv)
    errors = check_repository(Path(args.repository).expanduser())
    if errors:
        for item in errors:
            print(f"markdown-link-check: {item}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
