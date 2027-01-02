"""Offline Gemini skill suite contract verifier, AQTEST-014 negative sentinels, and Aquarium sync tests."""

from __future__ import annotations

import json
import re
import shutil
import stat
import subprocess
import sys
from pathlib import Path

from _support import REPO_ROOT

SYNC_CHECKER = REPO_ROOT / "scripts" / "check_aquarium_skill_sync.py"

EXPECTED_SKILLS = (
    "tether-herdr-review",
    "tether-herdr-review-repeat",
    "tether-review-triage",
    "tether-task-commit",
    "tether-host",
    "tether-host-ko",
    "tether-aquarium",
    "tether-aquarium-ko",
)
LEAF_SKILLS = frozenset(
    {
        "tether-herdr-review",
        "tether-herdr-review-repeat",
        "tether-review-triage",
        "tether-task-commit",
    }
)
LEAF_MAX_BYTES = 4096
EN_ROUTERS = frozenset({"tether-host", "tether-aquarium"})
KO_WRAPPERS = {
    "tether-host-ko": "tether-host",
    "tether-aquarium-ko": "tether-aquarium",
}
STRICT_PURITY_SKILLS = frozenset(
    {
        "tether-herdr-review",
        "tether-herdr-review-repeat",
        "tether-host",
        "tether-host-ko",
    }
)
BANNED_SHARED_TOKENS = (
    "aquarium_load",
    "podway",
    "sorage",
    "mulgae",
    "herdr_core_pane.py",
    "/bin/",
)
BANNED_TRIAGE_TOKENS = (
    "aquarium_load",
    "podway",
    "herdr_core_pane.py",
    "/bin/",
)
BANNED_STANDALONE_EXTRA = ("aquarium", "gaori")
# Substrings that trip Google Gemini skills:save_skill ZIP_NOT_CLEAN malware scanner across any SKILL.md.
BANNED_SCANNER_TOKENS = (
    "-windowstyle hidden",
    "start-process -windowstyle",
)
MODE2_PIPELINE_FAMILIES = (
    ("initiative-commander", "initiative-tribe"),
    ("epic-squad",),
    ("epic-handler",),
    ("epic-validator",),
    ("release-handler", "handle-release"),
    ("tool-adoption", "adopt-tool"),
    ("task-handler", "agent-work"),
)


def _parse_frontmatter(text: str) -> tuple[str | None, str | None]:
    match = re.match(r"^---\n(.*?)\n---\n", text, re.DOTALL)
    if not match:
        return None, None
    fm = match.group(1)
    name_m = re.search(r"^name:\s*(\S+)\s*$", fm, re.MULTILINE)
    name = name_m.group(1) if name_m else None
    desc_m = re.search(
        r"^description:\s*(?:>-\s*\n((?:  .*\n?)+)|(.+))$", fm, re.MULTILINE
    )
    if not desc_m:
        return name, None
    if desc_m.group(1) is not None:
        desc = " ".join(ln.strip() for ln in desc_m.group(1).splitlines() if ln.strip())
    else:
        desc = desc_m.group(2).strip()
    return name, desc


def _parse_go_commit_guard_contract(repo_root: Path) -> dict[str, object]:
    common = (repo_root / "internal" / "workspace" / "commit_guard.go").read_text(
        encoding="utf-8"
    )
    darwin = (
        repo_root / "internal" / "workspace" / "commit_guard_darwin.go"
    ).read_text(encoding="utf-8")
    windows = (
        repo_root / "internal" / "workspace" / "commit_guard_windows.go"
    ).read_text(encoding="utf-8")

    hdr_m = re.search(
        r"approvedHeaderRe\s*=\s*regexp\.MustCompile\(`\^\\\[\(([A-Z|]+)\)\\\]",
        common,
    )
    assert hdr_m, "failed to parse approvedHeaderRe from commit_guard.go"
    headers = hdr_m.group(1).split("|")

    id_m = re.search(
        r"primaryIDInSubj\s*=\s*regexp\.MustCompile\(`\\b\(([A-Z|]+)\)-", common
    )
    assert id_m, "failed to parse primaryIDInSubj from commit_guard.go"
    id_prefixes = [f"{p}-" for p in id_m.group(1).split("|")]

    trailers = re.findall(
        r'case strings\.HasPrefix\(trimmed, "(Aquarium-[A-Za-z-]+:)"\)', common
    )
    assert trailers, "failed to parse required Aquarium-* trailers from commit_guard.go"

    assert "AQUARIUM_COMMIT_GATE=task-commit-v1" in darwin
    assert "$env:AQUARIUM_COMMIT_GATE" in windows
    assert "consumePowerShellHereString" in windows

    return {
        "headers": headers,
        "id_prefixes": id_prefixes,
        "trailers": trailers,
    }


def validate_gemini_skill_suite(repo_root: Path) -> list[str]:
    """Validate all 8 skills/gemini/*/SKILL.md files against live Go commit_guard and 2x2 matrix contracts."""
    errors: list[str] = []
    skills_dir = repo_root / "skills" / "gemini"
    if not skills_dir.is_dir():
        return ["missing skills/gemini directory"]

    texts: dict[str, str] = {}
    for skill in EXPECTED_SKILLS:
        path = skills_dir / skill / "SKILL.md"
        try:
            st = path.lstat()
        except FileNotFoundError:
            errors.append(f"missing skill file: {skill}/SKILL.md")
            continue
        if stat.S_ISLNK(st.st_mode) or not stat.S_ISREG(st.st_mode):
            errors.append(
                f"skill file must be a regular non-symlink file: {skill}/SKILL.md"
            )
            continue

        raw = path.read_bytes()
        if b"\r" in raw:
            errors.append(f"CR/CRLF line ending prohibited in {skill}/SKILL.md")
        try:
            text = raw.decode("utf-8")
        except UnicodeDecodeError:
            errors.append(f"non-UTF-8 content in {skill}/SKILL.md")
            continue
        texts[skill] = text

        if "/Vol" + "umes/" in text:
            errors.append(
                f"machine-specific volume path prohibited in {skill}/SKILL.md"
            )

        name, desc = _parse_frontmatter(text)
        if name != skill:
            errors.append(
                f"frontmatter name mismatch in {skill}/SKILL.md: got {name!r}"
            )
        if not desc:
            errors.append(f"missing frontmatter description in {skill}/SKILL.md")
        elif skill in EN_ROUTERS and "." in desc:
            errors.append(
                f"period prohibited inside EN router frontmatter description: {skill}"
            )

        if skill in LEAF_SKILLS and len(raw) > LEAF_MAX_BYTES:
            errors.append(
                f"leaf skill {skill} exceeds {LEAF_MAX_BYTES} B limit: {len(raw)} B"
            )

        low = text.lower()
        for tok in BANNED_SCANNER_TOKENS:
            if tok in low:
                errors.append(
                    f"forbidden Gemini skill scanner token {tok!r} leaked into {skill}"
                )
        if skill in STRICT_PURITY_SKILLS:
            for tok in BANNED_SHARED_TOKENS:
                if tok in low:
                    errors.append(f"forbidden token {tok!r} leaked into {skill}")
            if skill.startswith("tether-host"):
                for tok in BANNED_STANDALONE_EXTRA:
                    if tok in low:
                        errors.append(
                            f"forbidden Aquarium token {tok!r} leaked into {skill}"
                        )
        elif skill == "tether-review-triage":
            for tok in BANNED_TRIAGE_TOKENS:
                if tok in low:
                    errors.append(f"forbidden token {tok!r} leaked into {skill}")

        if skill in KO_WRAPPERS:
            en_ssot = KO_WRAPPERS[skill]
            if en_ssot not in text or "lookup_skills" not in text:
                errors.append(
                    f"KO wrapper {skill} must co-load English SSOT {en_ssot} via lookup_skills"
                )
            if "## Mode 3." in text or "## Mode 4." in text or "## Mode 5." in text:
                errors.append(
                    f"KO wrapper {skill} must not duplicate English Mode execution sections"
                )

    # Go commit_guard parity checks against live internal/workspace/commit_guard*.go.
    if "tether-task-commit" in texts:
        guard = _parse_go_commit_guard_contract(repo_root)
        tc = texts["tether-task-commit"]
        documented_headers = set(re.findall(r"`\[([A-Z]+)\]`", tc))
        expected_headers = set(guard["headers"])  # type: ignore[arg-type]
        if documented_headers != expected_headers:
            errors.append(
                f"tether-task-commit header set mismatch: documented={sorted(documented_headers)!r}, guard={sorted(expected_headers)!r}"
            )
        for prefix in guard["id_prefixes"]:  # type: ignore[union-attr]
            if prefix not in tc:
                errors.append(
                    f"tether-task-commit missing forbidden subject ID prefix {prefix!r}"
                )
        if "[REL] Release v<version>" not in tc:
            errors.append("tether-task-commit missing [REL] Release v<version> rule")
        if "allow_task_commit: true" not in tc:
            errors.append("tether-task-commit missing allow_task_commit: true")
        last_pos = -1
        for tr in guard["trailers"]:  # type: ignore[union-attr]
            pos = tc.find(tr)
            if pos < 0:
                errors.append(f"tether-task-commit missing ordered trailer {tr!r}")
            elif pos <= last_pos:
                errors.append(f"tether-task-commit trailer out of order: {tr!r}")
            else:
                last_pos = pos
        if (
            "unset GIT_AUTHOR_NAME" not in tc
            or "AQUARIUM_COMMIT_GATE=task-commit-v1 git " not in tc
        ):
            errors.append(
                "tether-task-commit missing single-line POSIX AQUARIUM_COMMIT_GATE=task-commit-v1 form"
            )
        if re.search(r"AQUARIUM_COMMIT_GATE=task-commit-v1\s+git\s+\\", tc):
            errors.append(
                "tether-task-commit POSIX commit form must not use backslash-newline continuation"
            )
        if (
            '$env:AQUARIUM_COMMIT_GATE = "task-commit-v1"' not in tc
            or "\n'@ | git" not in tc
        ):
            errors.append(
                "tether-task-commit missing Windows PowerShell $env:AQUARIUM_COMMIT_GATE and col-0 here-string form"
            )

    # Anti-over-verification, triage, dual-OS .omc/, Explicit-Only Mode 2, and Mode 4 checks.
    if "tether-herdr-review" in texts:
        hr = texts["tether-herdr-review"]
        for phrase in (
            "Zero-Finding Legitimacy",
            "No Over-Verification",
            "No Over-Immersion",
            "Read Deep, Scope Lean",
        ):
            if phrase not in hr:
                errors.append(f"tether-herdr-review missing required guard {phrase!r}")

    if "tether-review-triage" in texts:
        rt = texts["tether-review-triage"]
        for phrase in (
            "Surface absence != valid defect",
            ">= 5",
            "Reject == 0",
            "Zero-Bloat Remedy",
        ):
            if phrase not in rt:
                errors.append(f"tether-review-triage missing required rule {phrase!r}")

    if "tether-herdr-review-repeat" in texts:
        hrr = texts["tether-herdr-review-repeat"]
        for phrase in (
            "git diff --",
            "rm -rf -- .omc",
            "Remove-Item -LiteralPath .omc",
            "converge",
            "apply-and-close",
        ):
            if phrase not in hrr:
                errors.append(
                    f"tether-herdr-review-repeat missing required clause {phrase!r}"
                )

    if "tether-aquarium" in texts:
        aq = texts["tether-aquarium"]
        if "Explicit-Only" not in aq:
            errors.append("tether-aquarium missing Explicit-Only Mode 2 gate")
        for family in MODE2_PIPELINE_FAMILIES:
            if not any(slug in aq for slug in family):
                errors.append(
                    f"tether-aquarium missing Explicit-Only Mode 2 pipeline family {family!r}"
                )
        for phrase in (
            "/bin/cat --",
            "Get-Content -LiteralPath",
            "U+2018",
            "U+2019",
            "U+201A",
            "U+201B",
        ):
            if phrase not in aq:
                errors.append(
                    f"tether-aquarium missing Mode 4 quoting clause {phrase!r}"
                )

    return errors


def _make_isolated_repo_copy(tmp_path: Path) -> Path:
    dest = tmp_path / "repo"
    shutil.copytree(REPO_ROOT / "skills" / "gemini", dest / "skills" / "gemini")
    ws_dst = dest / "internal" / "workspace"
    ws_dst.mkdir(parents=True)
    for fname in (
        "commit_guard.go",
        "commit_guard_darwin.go",
        "commit_guard_windows.go",
    ):
        shutil.copy2(REPO_ROOT / "internal" / "workspace" / fname, ws_dst / fname)
    return dest


def test_live_gemini_skill_suite_conformance() -> None:
    assert validate_gemini_skill_suite(REPO_ROOT) == []


def test_negative_sentinels_gemini_skill_contracts_fail_closed(tmp_path: Path) -> None:
    # 1. Period inside EN router description fails closed.
    r1 = _make_isolated_repo_copy(tmp_path / "s1")
    host_md = r1 / "skills" / "gemini" / "tether-host" / "SKILL.md"
    host_md.write_text(
        host_md.read_text(encoding="utf-8").replace(
            "when routed\n---", "when routed.\n---", 1
        ),
        encoding="utf-8",
        newline="\n",
    )
    assert any("period prohibited" in e for e in validate_gemini_skill_suite(r1))

    # 2. Dropping INIT- from tether-task-commit fails closed.
    r2 = _make_isolated_repo_copy(tmp_path / "s2")
    tc_md = r2 / "skills" / "gemini" / "tether-task-commit" / "SKILL.md"
    tc_md.write_text(
        tc_md.read_text(encoding="utf-8").replace("INIT-", "OTHER-"),
        encoding="utf-8",
        newline="\n",
    )
    assert any("INIT-" in e for e in validate_gemini_skill_suite(r2))

    # 3. Leaking aquarium_load into tether-herdr-review fails closed.
    r3 = _make_isolated_repo_copy(tmp_path / "s3")
    hr_md = r3 / "skills" / "gemini" / "tether-herdr-review" / "SKILL.md"
    hr_md.write_text(
        hr_md.read_text(encoding="utf-8") + "\nCall aquarium_load first.\n",
        encoding="utf-8",
        newline="\n",
    )
    assert any("aquarium_load" in e for e in validate_gemini_skill_suite(r3))

    # 4. Removing Explicit-Only from tether-aquarium fails closed.
    r4 = _make_isolated_repo_copy(tmp_path / "s4")
    aq_md = r4 / "skills" / "gemini" / "tether-aquarium" / "SKILL.md"
    aq_md.write_text(
        aq_md.read_text(encoding="utf-8").replace("Explicit-Only", "Default-Auto"),
        encoding="utf-8",
        newline="\n",
    )
    assert any("Explicit-Only" in e for e in validate_gemini_skill_suite(r4))

    # 5. Exceeding 4,096 B on a leaf skill fails closed.
    r5 = _make_isolated_repo_copy(tmp_path / "s5")
    rt_md = r5 / "skills" / "gemini" / "tether-review-triage" / "SKILL.md"
    rt_md.write_text(
        rt_md.read_text(encoding="utf-8") + ("\n" + "x" * 1000),
        encoding="utf-8",
        newline="\n",
    )
    assert any("exceeds 4096 B" in e for e in validate_gemini_skill_suite(r5))

    # 6. Leaking Gemini ZIP_NOT_CLEAN scanner token into a skill fails closed.
    r6 = _make_isolated_repo_copy(tmp_path / "s6")
    th_md = r6 / "skills" / "gemini" / "tether-host" / "SKILL.md"
    th_md.write_text(
        th_md.read_text(encoding="utf-8")
        + "\nNever call Start-Process -WindowStyle Hidden.\n",
        encoding="utf-8",
        newline="\n",
    )
    assert any("-windowstyle hidden" in e for e in validate_gemini_skill_suite(r6))


def _write_fake_aquarium(
    root: Path,
    skills: list[str],
    headers: list[str],
    trailers: list[str],
) -> None:
    (root / "references").mkdir(parents=True, exist_ok=True)
    header_rows = "\n".join(f"| `[{h}]` | Purpose |" for h in headers)
    trailer_block = "\n".join(f"{t} example" for t in trailers)
    (root / "references" / "commit-attribution.md").write_text(
        f"# Commit Attribution\n\n| Header | Purpose |\n| --- | --- |\n{header_rows}\n\n```text\n{trailer_block}\n```\n",
        encoding="utf-8",
        newline="\n",
    )
    for slug in skills:
        sdir = root / "skills" / slug
        sdir.mkdir(parents=True, exist_ok=True)
        (sdir / "SKILL.md").write_text(
            f"---\nname: {slug}\n---\n# {slug}\n",
            encoding="utf-8",
            newline="\n",
        )


def test_aquarium_skill_sync_offline_live_and_drift_rejection(tmp_path: Path) -> None:
    # 1. Offline verification against live repository passes.
    offline = subprocess.run(
        [sys.executable, "-I", "-B", str(SYNC_CHECKER), "--repository", str(REPO_ROOT)],
        capture_output=True,
        text=True,
        check=False,
    )
    assert offline.returncode == 0, offline.stderr

    manifest = json.loads(
        (REPO_ROOT / "skills" / "gemini" / "aquarium-sync.json").read_text(
            encoding="utf-8"
        )
    )
    headers = manifest["expected_commit_headers"]
    trailers = manifest["required_ordered_trailers"]
    skills = list(manifest["expected_upstream_skills"])

    # 2. Clean matching upstream fixture passes.
    clean_aq = tmp_path / "aq-clean"
    _write_fake_aquarium(clean_aq, skills, headers, trailers)
    ok_proc = subprocess.run(
        [
            sys.executable,
            "-I",
            "-B",
            str(SYNC_CHECKER),
            "--repository",
            str(REPO_ROOT),
            "--aquarium-root",
            str(clean_aq),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert ok_proc.returncode == 0, ok_proc.stderr

    # 3. Declared v0.2.0 alias transitions pass.
    alias_aq = tmp_path / "aq-v020-alias"
    alias_skills = [manifest["planned_v020_aliases"].get(s, [s])[0] for s in skills]
    _write_fake_aquarium(alias_aq, alias_skills, headers, trailers)
    alias_proc = subprocess.run(
        [
            sys.executable,
            "-I",
            "-B",
            str(SYNC_CHECKER),
            "--repository",
            str(REPO_ROOT),
            "--aquarium-root",
            str(alias_aq),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert alias_proc.returncode == 0, alias_proc.stderr

    # 4. Undeclared skill rename fails closed.
    drift_slug_aq = tmp_path / "aq-drift-slug"
    bad_skills = ["epic-runner" if s == "epic-handler" else s for s in skills]
    _write_fake_aquarium(drift_slug_aq, bad_skills, headers, trailers)
    bad_slug = subprocess.run(
        [
            sys.executable,
            "-I",
            "-B",
            str(SYNC_CHECKER),
            "--repository",
            str(REPO_ROOT),
            "--aquarium-root",
            str(drift_slug_aq),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert bad_slug.returncode == 1
    assert "epic-handler" in bad_slug.stderr

    # 5. Drifted commit headers and trailer order fail closed independently.
    drift_trailer_aq = tmp_path / "aq-drift-trailer"
    _write_fake_aquarium(
        drift_trailer_aq, skills, headers[:-1], list(reversed(trailers))
    )
    bad_trailer = subprocess.run(
        [
            sys.executable,
            "-I",
            "-B",
            str(SYNC_CHECKER),
            "--repository",
            str(REPO_ROOT),
            "--aquarium-root",
            str(drift_trailer_aq),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert bad_trailer.returncode == 1
    assert "headers drifted" in bad_trailer.stderr
    assert "trailers drifted" in bad_trailer.stderr

    # 6. Extra upstream required trailer fails closed even when headers match.
    extra_trailer_aq = tmp_path / "aq-extra-trailer"
    _write_fake_aquarium(
        extra_trailer_aq, skills, headers, [*trailers, "Aquarium-Initiative:"]
    )
    bad_extra = subprocess.run(
        [
            sys.executable,
            "-I",
            "-B",
            str(SYNC_CHECKER),
            "--repository",
            str(REPO_ROOT),
            "--aquarium-root",
            str(extra_trailer_aq),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert bad_extra.returncode == 1
    assert "trailers drifted" in bad_extra.stderr


INLINE_SKILL_FENCE_RE = re.compile(
    r"```markdown\n(---\nname:\s*(tether-[a-z0-9-]+)\n.*?\n)```",
    re.DOTALL,
)


def validate_doc_skill_sync(repo_root: Path) -> list[str]:
    """Verify inline fenced tether-* skill blocks and canonical skills/gemini/ references stay synchronized."""
    errors: list[str] = []
    doc_requirements = {
        Path("README.md"): (
            "skills/gemini/tether-host/SKILL.md",
            "skills/gemini/tether-aquarium/SKILL.md",
            "skills/gemini/tether-herdr-review/SKILL.md",
        ),
        Path("README.ko.md"): (
            "skills/gemini/tether-host-ko/SKILL.md",
            "skills/gemini/tether-aquarium-ko/SKILL.md",
            "skills/gemini/tether-herdr-review/SKILL.md",
        ),
        Path("docs/specs/workspace-herdr-and-aquarium-bridge.md"): tuple(
            f"skills/gemini/{s}/SKILL.md" for s in EXPECTED_SKILLS
        ),
    }

    for rel_doc, required_refs in doc_requirements.items():
        doc_path = repo_root / rel_doc
        if not doc_path.is_file():
            errors.append(f"missing doc for skill sync check: {rel_doc}")
            continue
        text = doc_path.read_text(encoding="utf-8")
        for ref in required_refs:
            if ref not in text:
                errors.append(f"{rel_doc.as_posix()} missing canonical reference {ref}")
        for match in INLINE_SKILL_FENCE_RE.finditer(text):
            block_body, skill_name = match.group(1), match.group(2)
            canonical = repo_root / "skills" / "gemini" / skill_name / "SKILL.md"
            if not canonical.is_file():
                errors.append(
                    f"{rel_doc.as_posix()} embeds unknown inline skill block {skill_name!r}"
                )
                continue
            if block_body != canonical.read_text(encoding="utf-8"):
                errors.append(
                    f"{rel_doc.as_posix()} inline block for {skill_name} drifted from skills/gemini/{skill_name}/SKILL.md"
                )
    return errors


def test_live_doc_skill_sync_and_negative_sentinel(tmp_path: Path) -> None:
    assert validate_doc_skill_sync(REPO_ROOT) == []

    # AQTEST-014 negative sentinel: stale inline skill block in README.md fails closed.
    mut_repo = _make_isolated_repo_copy(tmp_path / "doc-sync-mut")
    for rel in (
        Path("README.md"),
        Path("README.ko.md"),
        Path("docs/specs/workspace-herdr-and-aquarium-bridge.md"),
    ):
        dst = mut_repo / rel
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(REPO_ROOT / rel, dst)

    stale_block = "\n```markdown\n---\nname: tether-host\ndescription: stale copy\n---\n# Stale\n```\n"
    readme = mut_repo / "README.md"
    readme.write_text(
        readme.read_text(encoding="utf-8") + stale_block,
        encoding="utf-8",
        newline="\n",
    )
    assert any(
        "drifted from skills/gemini/tether-host/SKILL.md" in e
        for e in validate_doc_skill_sync(mut_repo)
    )
