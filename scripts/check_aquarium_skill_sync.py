"""Validate skills/gemini/ against aquarium-sync.json and optionally inspect live upstream Aquarium drift."""

from __future__ import annotations

import argparse
import json
import os
import re
import stat
import sys
from pathlib import Path

EXPECTED_SCHEMA = "tether.aquarium-skill-sync/v1"
HEADER_TABLE_RE = re.compile(r"^\|\s*`\[([A-Z]+)\]`\s*\|", re.MULTILINE)
CONFIG_ROOT_RE = re.compile(
    r'^\s*aquarium_plugin_root\s*:\s*(?:"([^"]*)"|\'([^\']*)\'|([^\s#]+))\s*$',
    re.MULTILINE,
)


def _is_symlink_or_missing_regular(path: Path) -> str | None:
    try:
        st = path.lstat()
    except FileNotFoundError:
        return f"missing required file: {path}"
    if stat.S_ISLNK(st.st_mode):
        return f"symlink prohibited: {path}"
    if not stat.S_ISREG(st.st_mode):
        return f"not a regular file: {path}"
    return None


def _is_safe_dir(path: Path) -> str | None:
    try:
        st = path.lstat()
    except FileNotFoundError:
        return f"directory does not exist: {path}"
    if stat.S_ISLNK(st.st_mode):
        return f"symlink directory prohibited: {path}"
    if not stat.S_ISDIR(st.st_mode):
        return f"not a directory: {path}"
    return None


def _detect_local_aquarium_root() -> Path | None:
    tether_home = Path(
        os.environ.get("TETHER_HOME") or Path.home() / ".root-kernel" / "tether"
    )
    cfg_path = tether_home / "config.yaml"
    if cfg_path.is_file() and not cfg_path.is_symlink():
        try:
            text = cfg_path.read_text(encoding="utf-8")
            match = CONFIG_ROOT_RE.search(text)
            if match:
                val = next((g for g in match.groups() if g), "").strip()
                if val:
                    cand = Path(val).expanduser()
                    if cand.is_dir() and not cand.is_symlink():
                        return cand
        except OSError:
            pass
    default_root = Path.home() / ".gemini" / "config" / "plugins" / "aquarium"
    if default_root.is_dir() and not default_root.is_symlink():
        return default_root
    return None


def check_offline(repo_root: Path) -> tuple[dict, list[str]]:
    errors: list[str] = []
    manifest_path = repo_root / "skills" / "gemini" / "aquarium-sync.json"
    file_err = _is_symlink_or_missing_regular(manifest_path)
    if file_err:
        return {}, [file_err]
    try:
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        return {}, [f"invalid aquarium-sync.json: {exc}"]

    if manifest.get("schema") != EXPECTED_SCHEMA:
        errors.append(
            f"unexpected manifest schema: {manifest.get('schema')!r} != {EXPECTED_SCHEMA!r}"
        )

    managed = manifest.get("managed_gemini_skills", [])
    if len(managed) != 8:
        errors.append(f"expected 8 managed_gemini_skills, got {len(managed)}")

    for skill in managed:
        skill_path = repo_root / "skills" / "gemini" / skill / "SKILL.md"
        err = _is_symlink_or_missing_regular(skill_path)
        if err:
            errors.append(err)
            continue
        raw = skill_path.read_bytes()
        if b"\r" in raw:
            errors.append(f"CRLF/CR line ending found in {skill_path}")
        try:
            raw.decode("utf-8")
        except UnicodeDecodeError:
            errors.append(f"non-UTF-8 content in {skill_path}")

    commit_skill = repo_root / "skills" / "gemini" / "tether-task-commit" / "SKILL.md"
    if commit_skill.is_file():
        commit_text = commit_skill.read_text(encoding="utf-8")
        for hdr in manifest.get("expected_commit_headers", []):
            if f"[{hdr}]" not in commit_text:
                errors.append(
                    f"tether-task-commit missing expected commit header [{hdr}]"
                )
        last_pos = -1
        for trailer in manifest.get("required_ordered_trailers", []):
            pos = commit_text.find(trailer)
            if pos < 0:
                errors.append(
                    f"tether-task-commit missing required trailer {trailer!r}"
                )
            elif pos <= last_pos:
                errors.append(f"tether-task-commit trailer out of order: {trailer!r}")
            else:
                last_pos = pos

    triage_skill = repo_root / "skills" / "gemini" / "tether-review-triage" / "SKILL.md"
    if triage_skill.is_file():
        triage_text = triage_skill.read_text(encoding="utf-8")
        for bucket in manifest.get("review_disposition_buckets", []):
            if bucket not in triage_text:
                errors.append(
                    f"tether-review-triage missing disposition bucket {bucket!r}"
                )

    aq_router = repo_root / "skills" / "gemini" / "tether-aquarium" / "SKILL.md"
    if aq_router.is_file():
        aq_text = aq_router.read_text(encoding="utf-8")
        aliases = manifest.get("planned_v020_aliases", {})
        for slug in (
            "task-handler",
            "epic-handler",
            "epic-squad",
            "epic-validator",
            "release-handler",
            "tool-adoption",
            "initiative-commander",
        ):
            candidates = [slug, *aliases.get(slug, [])]
            if not any(c in aq_text for c in candidates):
                errors.append(
                    f"tether-aquarium missing Explicit-Only Mode 2 pipeline slug {slug!r}"
                )

    return manifest, errors


def check_live_aquarium(manifest: dict, aquarium_root: Path) -> list[str]:
    errors: list[str] = []
    dir_err = _is_safe_dir(aquarium_root)
    if dir_err:
        return [f"aquarium-root invalid: {dir_err}"]

    commit_attr = aquarium_root / "references" / "commit-attribution.md"
    ca_err = _is_symlink_or_missing_regular(commit_attr)
    if ca_err:
        errors.append(f"upstream commit-attribution.md missing: {ca_err}")
    else:
        ca_text = commit_attr.read_text(encoding="utf-8")
        found_headers = HEADER_TABLE_RE.findall(ca_text)
        expected_headers = list(manifest.get("expected_commit_headers", []))
        if found_headers != expected_headers:
            errors.append(
                f"upstream commit headers drifted: got {found_headers!r}, expected {expected_headers!r}"
            )
        found_trailers = list(
            dict.fromkeys(re.findall(r"^(Aquarium-[A-Za-z-]+:)", ca_text, re.MULTILINE))
        )
        expected_trailers = list(manifest.get("required_ordered_trailers", []))
        if found_trailers != expected_trailers:
            errors.append(
                f"upstream commit trailers drifted: got {found_trailers!r}, expected {expected_trailers!r}"
            )

    skills_dir = aquarium_root / "skills"
    sd_err = _is_safe_dir(skills_dir)
    if sd_err:
        errors.append(f"upstream skills/ directory invalid: {sd_err}")
        return errors

    aliases = manifest.get("planned_v020_aliases", {})
    for slug in manifest.get("expected_upstream_skills", []):
        candidates = [slug, *aliases.get(slug, [])]
        matched = False
        for cand in candidates:
            cand_skill = skills_dir / cand / "SKILL.md"
            if cand_skill.is_file() and not cand_skill.is_symlink():
                matched = True
                break
        if not matched:
            errors.append(
                f"upstream Aquarium skill slug drifted or removed: expected one of {candidates!r} under {skills_dir}"
            )

    return errors


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repository", default=".")
    parser.add_argument("--aquarium-root", default="")
    parser.add_argument(
        "--if-present",
        action="store_true",
        help="Auto-detect local Aquarium plugin root when --aquarium-root is omitted; skip live check if absent.",
    )
    args = parser.parse_args(argv)

    repo_root = Path(args.repository).expanduser().resolve()
    manifest, errors = check_offline(repo_root)

    live_root: Path | None = None
    if args.aquarium_root.strip():
        live_root = Path(args.aquarium_root).expanduser()
    elif args.if_present:
        live_root = _detect_local_aquarium_root()

    if live_root is not None and not errors:
        errors.extend(check_live_aquarium(manifest, live_root))

    if errors:
        for item in errors:
            print(f"aquarium-skill-sync: {item}", file=sys.stderr)
        return 1

    mode = f"offline+live ({live_root})" if live_root is not None else "offline"
    print(f"aquarium-skill-sync: ok ({mode})")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
