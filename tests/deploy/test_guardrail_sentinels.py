"""Structural Make/Gaori/link/digest/release guardrails and isolated negative mutation sentinels (AQTEST-014)."""

from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
import sys
import tarfile
import zipfile
from pathlib import Path
from typing import Any

import pytest
from _support import NEUTRAL_CWD, REPO_ROOT, compute_tide_tree_digest

LINK_CHECKER = REPO_ROOT / "scripts" / "check_markdown_links.py"
RELEASE_PREFLIGHT = REPO_ROOT / "scripts" / "release_preflight.py"
PACKAGE_RELEASE = REPO_ROOT / "scripts" / "package_release.py"

PROHIBITED_TARGETS = frozenset(
    {
        "test-offline",
        "test-online",
        "dist",
        "dist-patch",
        "dist-preflight",
        "patch-release-preflight",
        "release-prepare",
    }
)
REQUIRED_MAKE_TARGETS = (
    "test",
    "test-prepare",
    "test-unit",
    "test-int",
    "test-e2e",
    "test-deploy",
    "test-release",
    "release-preflight",
    "release",
)
REQUIRED_GAORI_MAP = {
    "base": "test",
    "prepare": "test-prepare",
    "unit": "test-unit",
    "int": "test-int",
    "e2e": "test-e2e",
    "deploy": "test-deploy",
    "test-release": "test-release",
    "release": "release",
}
PROHIBITED_GAORI_IDS = frozenset(
    {"full", "offline", "online", "test-offline", "integration"}
)


def validate_make_plan(
    makefile_path: Path, extra_env: dict[str, str] | None = None
) -> list[str]:
    """Inspect GNU Make's parsed target database (`make -p -n`) and dry-run plans (`make -n`)."""
    errors: list[str] = []
    env = os.environ.copy()
    if extra_env:
        env.update(extra_env)

    db_proc = subprocess.run(
        ["make", "-f", str(makefile_path), "-p", "-n", "test"],
        cwd=makefile_path.parent,
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    db = db_proc.stdout

    phony_targets: set[str] = set()
    declared_targets: dict[str, list[str]] = {}
    variables: dict[str, str] = {}

    for line in db.splitlines():
        if not line or line.startswith(("#", "\t")):
            continue
        var_match = re.match(r"^([A-Za-z_][A-Za-z0-9_]*)\s*[:?+]?=\s*(.*)$", line)
        if var_match:
            variables[var_match.group(1)] = var_match.group(2).strip()
            continue
        tgt_match = re.match(r"^([^\s:#=%][^:=]*?):(?![=])\s*(.*)$", line)
        if tgt_match:
            name = tgt_match.group(1).strip()
            prereqs = [p for p in tgt_match.group(2).split() if p != "|"]
            if name == ".PHONY":
                phony_targets.update(prereqs)
            else:
                declared_targets[name] = prereqs

    if ".NOTPARALLEL" not in declared_targets:
        errors.append("missing .NOTPARALLEL: declaration")

    if "DIST_DIR" in variables:
        errors.append("prohibited DIST_DIR variable declared")
    if "RELEASE_DIR" not in variables:
        errors.append("missing RELEASE_DIR declaration")

    bad_targets = sorted(set(declared_targets) & PROHIBITED_TARGETS)
    if bad_targets:
        errors.append(f"prohibited targets declared: {', '.join(bad_targets)}")

    for req in REQUIRED_MAKE_TARGETS:
        if req not in declared_targets:
            errors.append(f"missing required target: {req}")
        elif req not in phony_targets:
            errors.append(f"target {req} must be declared .PHONY")

    for agg in ("test", "release"):
        if declared_targets.get(agg):
            errors.append(f"aggregate target {agg} must have zero prerequisites")

    tier_commands: dict[str, set[str]] = {}
    for tier in ("test", "test-deploy", "test-release"):
        if tier not in declared_targets:
            continue
        plan_proc = subprocess.run(
            ["make", "-f", str(makefile_path), "-n", tier],
            cwd=makefile_path.parent,
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )
        if plan_proc.returncode != 0:
            errors.append(f"make -n {tier} failed: {plan_proc.stderr.strip()}")
            continue
        lines: set[str] = set()
        for raw_ln in plan_proc.stdout.splitlines():
            ln = raw_ln.strip()
            if not ln:
                continue
            if re.search(r"\bgaori\b", ln):
                errors.append(f"{tier} invokes gaori inside Make recipe")
            if tier != "test" and re.search(
                r"\bmake\b.*\b(?:test|test-prepare|test-unit|test-int|test-e2e)\b",
                ln,
            ):
                errors.append(f"{tier} re-enters Tier-1 stage: {ln}")
            if not re.match(r"^(?:\S*make|\$\(MAKE\))\b", ln):
                lines.add(ln)
        tier_commands[tier] = lines

    tiers = list(tier_commands)
    for idx, left in enumerate(tiers):
        for right in tiers[idx + 1 :]:
            overlap = tier_commands[left] & tier_commands[right]
            if overlap:
                errors.append(
                    f"tiers {left} and {right} share leaf commands: {overlap}"
                )

    if "release" in declared_targets:
        rel_plan = subprocess.run(
            ["make", "-f", str(makefile_path), "-n", "release"],
            cwd=makefile_path.parent,
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )
        sub_calls = [
            m.group(1)
            for ln in rel_plan.stdout.splitlines()
            if (
                m := re.search(
                    r"--no-print-directory\s+([A-Za-z0-9_-]+)\s*$", ln.strip()
                )
            )
        ]
        top_calls = [
            c
            for c in sub_calls
            if c not in {"test-prepare", "test-unit", "test-int", "test-e2e"}
        ]
        expected_prefix = ["release-preflight", "test", "test-deploy", "test-release"]
        if top_calls[:4] != expected_prefix:
            errors.append(
                f"release target must delegate {expected_prefix} in order, got {top_calls}"
            )

    return errors


def _parse_scalar(raw: str) -> Any:
    val = raw.strip()
    if not val:
        return None
    if val.startswith("[") and val.endswith("]"):
        inner = val[1:-1].strip()
        if not inner:
            return []
        return [
            _parse_scalar(p)
            for p in re.split(r",(?=(?:[^\"']*[\"'][^\"']*[\"'])*[^\"']*$)", inner)
        ]
    if len(val) >= 2 and val[0] == val[-1] and val[0] in {"'", '"'}:
        return val[1:-1]
    return int(val) if re.fullmatch(r"-?\d+", val) else val


def validate_gaori_tester_yaml(path: Path) -> list[str]:
    """Validate .gaori/tester.yaml v2 required IDs, Make parity, redaction, and timeout hierarchy."""
    errors: list[str] = []
    if not path.is_file():
        return ["missing .gaori/tester.yaml"]

    version: Any = None
    commands: dict[str, dict[str, Any]] = {}
    redaction_count = 0
    sec = cmd = key = ""
    in_patterns = False

    for raw in path.read_text(encoding="utf-8").splitlines():
        clean = (
            raw.split("#", 1)[0].rstrip()
            if "'" not in raw and '"' not in raw
            else raw.rstrip()
        )
        if not clean.strip():
            continue
        indent = len(clean) - len(clean.lstrip(" "))
        stripped = clean.strip()
        if indent == 0 and ":" in stripped:
            sec, rest = (p.strip() for p in stripped.split(":", 1))
            cmd = key = ""
            in_patterns = False
            if sec == "version":
                version = _parse_scalar(rest)
        elif sec == "commands" and indent == 2 and ":" in stripped:
            cmd = stripped.split(":", 1)[0].strip()
            commands[cmd] = {}
        elif sec == "commands" and indent >= 4 and cmd:
            if stripped.startswith("-") and key == "command":
                commands[cmd].setdefault("command", []).append(
                    _parse_scalar(stripped[1:])
                )
            elif ":" in stripped:
                k, v = stripped.split(":", 1)
                key = k.strip()
                parsed = _parse_scalar(v)
                commands[cmd][key] = (
                    [] if key == "command" and parsed is None else parsed
                )
        elif sec == "redaction":
            if indent == 2 and stripped.startswith("patterns:"):
                in_patterns = True
            elif in_patterns and indent >= 4 and stripped.startswith("-"):
                redaction_count += 1

    if version != 2:
        errors.append(f"expected version: 2, got {version!r}")

    bad_ids = [
        cid for cid in commands if cid in PROHIBITED_GAORI_IDS or cid.startswith("dist")
    ]
    if bad_ids:
        errors.append(f"prohibited Gaori command IDs: {bad_ids}")

    for req_id, make_target in REQUIRED_GAORI_MAP.items():
        if req_id not in commands:
            errors.append(f"missing required Gaori command ID: {req_id}")
            continue
        entry = commands[req_id]
        if entry.get("command") != ["make", make_target]:
            errors.append(
                f"{req_id} must map to ['make', {make_target!r}], got {entry.get('command')!r}"
            )
        if not isinstance(entry.get("parser"), str) or not entry["parser"].strip():
            errors.append(f"{req_id} missing parser")
        tsec = entry.get("timeout_sec")
        if not isinstance(tsec, int) or tsec <= 0:
            errors.append(f"{req_id} invalid timeout_sec: {tsec!r}")

    if all(
        k in commands and isinstance(commands[k].get("timeout_sec"), int)
        for k in ("base", "prepare", "unit", "int", "e2e")
    ):
        base_t = commands["base"]["timeout_sec"]
        children_t = sum(
            commands[k]["timeout_sec"] for k in ("prepare", "unit", "int", "e2e")
        )
        if base_t < children_t:
            errors.append(
                f"base timeout ({base_t}) < prepare+unit+int+e2e ({children_t})"
            )

    if all(
        k in commands and isinstance(commands[k].get("timeout_sec"), int)
        for k in ("release", "base", "deploy", "test-release")
    ):
        rel_t = commands["release"]["timeout_sec"]
        children_t = sum(
            commands[k]["timeout_sec"] for k in ("base", "deploy", "test-release")
        )
        if rel_t < children_t:
            errors.append(
                f"release timeout ({rel_t}) < base+deploy+test-release ({children_t})"
            )

    if redaction_count < 1:
        errors.append("missing redaction.patterns")

    return errors


def test_live_makefile_and_gaori_v2_structural_conformance(tmp_path: Path) -> None:
    if sys.platform != "win32":
        assert validate_make_plan(REPO_ROOT / "Makefile") == []

        fake_bin = tmp_path / "sealed-tether"
        fake_bin.write_text("#!/bin/sh\nexit 0\n", encoding="utf-8")
        fake_bin.chmod(0o755)
        assert (
            validate_make_plan(
                REPO_ROOT / "Makefile",
                extra_env={"TETHER_TEST_INSTALLED_BINARY": str(fake_bin)},
            )
            == []
        )
    assert validate_gaori_tester_yaml(REPO_ROOT / ".gaori" / "tester.yaml") == []


@pytest.mark.skipif(sys.platform == "win32", reason="GNU make plan check is POSIX-only")
def test_negative_sentinel_makefile_mutations_fail_closed(tmp_path: Path) -> None:
    base_makefile = (REPO_ROOT / "Makefile").read_text(encoding="utf-8")

    # Sentinel A: prohibited `dist` target added.
    mut_dist = tmp_path / "Makefile.dist"
    mut_dist.write_text(
        base_makefile + "\n.PHONY: dist\ndist:\n\t@echo bad\n", encoding="utf-8"
    )
    assert any("prohibited targets" in e for e in validate_make_plan(mut_dist))

    # Sentinel B: `.NOTPARALLEL:` removed.
    mut_par = tmp_path / "Makefile.nopar"
    mut_par.write_text(base_makefile.replace(".NOTPARALLEL:", ""), encoding="utf-8")
    assert any(".NOTPARALLEL" in e for e in validate_make_plan(mut_par))

    # Sentinel C: `test-deploy` re-enters `test-e2e`.
    mut_reentry = tmp_path / "Makefile.reentry"
    mut_reentry.write_text(
        base_makefile + "\n\t@$(MAKE) --no-print-directory test-e2e\n"
        if base_makefile.rstrip().endswith("tests/deploy")
        else base_makefile.replace(
            "tests/deploy",
            "tests/deploy\n\t@$(MAKE) --no-print-directory test-e2e",
            1,
        ),
        encoding="utf-8",
    )
    reentry_errors = validate_make_plan(mut_reentry)
    assert reentry_errors, "expected stage re-entry in test-deploy to fail closed"


def test_negative_sentinel_gaori_tester_yaml_mutations_fail_closed(
    tmp_path: Path,
) -> None:
    base_yaml = (REPO_ROOT / ".gaori" / "tester.yaml").read_text(encoding="utf-8")

    # Sentinel A: shrink `base` timeout below child sum.
    mut_timeout = tmp_path / "tester_timeout.yaml"
    mut_timeout.write_text(
        re.sub(
            r"(base:\n(?:    .*\n)*?    timeout_sec:\s*)\d+",
            r"\g<1>100",
            base_yaml,
            count=1,
        ),
        encoding="utf-8",
    )
    assert any("base timeout" in e for e in validate_gaori_tester_yaml(mut_timeout))

    # Sentinel B: rename `int:` -> prohibited `integration:`.
    mut_int = tmp_path / "tester_integration.yaml"
    mut_int.write_text(
        base_yaml.replace("\n  int:\n", "\n  integration:\n", 1), encoding="utf-8"
    )
    int_errors = validate_gaori_tester_yaml(mut_int)
    assert any("prohibited" in e for e in int_errors)
    assert any("missing required Gaori command ID: int" in e for e in int_errors)

    # Sentinel C: rename `base:` -> prohibited `full:`.
    mut_full = tmp_path / "tester_full.yaml"
    mut_full.write_text(
        base_yaml.replace("\n  base:\n", "\n  full:\n", 1), encoding="utf-8"
    )
    full_errors = validate_gaori_tester_yaml(mut_full)
    assert any("prohibited" in e for e in full_errors)
    assert any("missing required Gaori command ID: base" in e for e in full_errors)


def test_negative_sentinel_markdown_link_and_skill_containment_fail_closed(
    tmp_path: Path,
) -> None:
    repo = tmp_path / "md-fixture"
    repo.mkdir()
    doc = repo / "README.md"
    doc.write_text(
        "# Demo\n\nBroken [section](#nonexistent-anchor).\n", encoding="utf-8"
    )

    proc_anchor = subprocess.run(
        [sys.executable, "-I", "-B", str(LINK_CHECKER), "--repository", str(repo)],
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc_anchor.returncode == 1
    assert "nonexistent-anchor" in proc_anchor.stderr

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


def test_negative_sentinel_skill_digest_release_preflight_and_packaging(
    tether_bin: Path, tmp_path: Path
) -> None:
    # 1. Negative sentinel on paired skill digest parity: 1-byte mutation fails closed.
    contract_proc = subprocess.run(
        [str(tether_bin), "version", "--contract", "--json"],
        cwd=NEUTRAL_CWD,
        capture_output=True,
        text=True,
        check=False,
    )
    assert contract_proc.returncode == 0
    embedded_digest = json.loads(contract_proc.stdout)["paired_skills"][0][
        "tree_digest"
    ]

    mutated_skill = tmp_path / "use-tether-mutated"
    shutil.copytree(REPO_ROOT / "skills" / "use-tether", mutated_skill)
    skill_md = mutated_skill / "SKILL.md"
    skill_md.write_bytes(skill_md.read_bytes() + b"\n")
    assert compute_tide_tree_digest(mutated_skill) != embedded_digest

    # 2. Negative sentinels + clean pass on release_preflight.py inside an isolated temp Git repo.
    rel_repo = tmp_path / "rel-repo"
    (rel_repo / "internal" / "cli").mkdir(parents=True)
    (rel_repo / "internal" / "cli" / "cli.go").write_text(
        'package cli\n\nconst Version = "0.1.0"\n', encoding="utf-8"
    )
    git_env = {
        **os.environ,
        "GIT_CONFIG_NOSYSTEM": "1",
        "GIT_AUTHOR_NAME": "Fixture Bot",
        "GIT_AUTHOR_EMAIL": "fixture@example.invalid",
        "GIT_COMMITTER_NAME": "Fixture Bot",
        "GIT_COMMITTER_EMAIL": "fixture@example.invalid",
    }
    subprocess.run(
        ["git", "-C", str(rel_repo), "init"],
        env=git_env,
        check=True,
        capture_output=True,
    )

    # Unreleased section fails closed.
    (rel_repo / "CHANGELOG.md").write_text(
        "# Changelog\n\n## v0.1.0 - Unreleased\n\n- Draft.\n", encoding="utf-8"
    )
    subprocess.run(
        ["git", "-C", str(rel_repo), "add", "."],
        env=git_env,
        check=True,
        capture_output=True,
    )
    subprocess.run(
        ["git", "-C", str(rel_repo), "commit", "-m", "init"],
        env=git_env,
        check=True,
        capture_output=True,
    )

    unrel = subprocess.run(
        [
            sys.executable,
            "-I",
            "-B",
            str(RELEASE_PREFLIGHT),
            "--repository",
            str(rel_repo),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert unrel.returncode == 1
    assert "Unreleased" in unrel.stderr

    # Version mismatch fails closed.
    (rel_repo / "CHANGELOG.md").write_text(
        "# Changelog\n\n## v9.9.9 - 2026-12-25\n\n- Mismatch.\n", encoding="utf-8"
    )
    subprocess.run(
        ["git", "-C", str(rel_repo), "commit", "-am", "mismatch"],
        env=git_env,
        check=True,
        capture_output=True,
    )
    mismatch = subprocess.run(
        [
            sys.executable,
            "-I",
            "-B",
            str(RELEASE_PREFLIGHT),
            "--repository",
            str(rel_repo),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert mismatch.returncode == 1
    assert "version mismatch" in mismatch.stderr

    # Settled clean tree passes, then dirty untracked file fails closed.
    (rel_repo / "CHANGELOG.md").write_text(
        "# Changelog\n\n## v0.1.0 - 2026-12-25\n\n- Initial release.\n",
        encoding="utf-8",
    )
    subprocess.run(
        ["git", "-C", str(rel_repo), "commit", "-am", "settle"],
        env=git_env,
        check=True,
        capture_output=True,
    )
    settled = subprocess.run(
        [
            sys.executable,
            "-I",
            "-B",
            str(RELEASE_PREFLIGHT),
            "--repository",
            str(rel_repo),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert settled.returncode == 0, settled.stderr

    (rel_repo / "dirty.txt").write_text("untracked", encoding="utf-8")
    dirty = subprocess.run(
        [
            sys.executable,
            "-I",
            "-B",
            str(RELEASE_PREFLIGHT),
            "--repository",
            str(rel_repo),
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert dirty.returncode == 1
    assert "not clean" in dirty.stderr

    # 3. Verify multi-target release packaging into an isolated out-of-worktree RELEASE_DIR prunes
    #    stale prior-version / partial-run SHA256SUMS rows, produces darwin .tar.gz with normalized
    #    uid/gid/uname/gname, emits windows .zip/.exe artifacts, and writes a consolidated 6-line
    #    sorted SHA256SUMS.
    out_release_dir = tmp_path / "release-out"
    out_release_dir.mkdir(parents=True, exist_ok=True)
    (out_release_dir / "SHA256SUMS").write_text(
        "0" * 64
        + "  tether-v0.1.0-darwin-arm64\n"
        + "1" * 64
        + "  tether-v0.1.0-darwin-arm64.tar.gz\n"
        + "2" * 64
        + "  tether-v0.1.1-windows-amd64.zip\n",
        encoding="utf-8",
    )
    pkg_proc = subprocess.run(
        [
            sys.executable,
            "-I",
            "-B",
            str(PACKAGE_RELEASE),
            "--repository",
            str(REPO_ROOT),
            "--release-dir",
            str(out_release_dir),
            "--targets",
            "darwin/arm64,windows/arm64,windows/amd64",
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    assert pkg_proc.returncode == 0, pkg_proc.stderr
    expected_files = [
        "tether-v0.1.1-darwin-arm64",
        "tether-v0.1.1-darwin-arm64.tar.gz",
        "tether-v0.1.1-windows-amd64.exe",
        "tether-v0.1.1-windows-amd64.zip",
        "tether-v0.1.1-windows-arm64.exe",
        "tether-v0.1.1-windows-arm64.zip",
    ]
    for fname in expected_files:
        assert (out_release_dir / fname).is_file(), (
            f"missing packaged artifact: {fname}"
        )
    sums_path = out_release_dir / "SHA256SUMS"
    assert sums_path.is_file()
    sums_lines = [
        ln for ln in sums_path.read_text(encoding="utf-8").splitlines() if ln.strip()
    ]
    assert len(sums_lines) == 6
    assert not any("v0.1.0" in ln for ln in sums_lines)
    recorded_names = [ln.split("  ", 1)[1] for ln in sums_lines]
    assert recorded_names == sorted(expected_files)

    expected_skill_entries = {
        "skills/use-tether/SKILL.md",
        "skills/gemini/aquarium-sync.json",
        "skills/gemini/tether-herdr-review/SKILL.md",
        "skills/gemini/tether-herdr-review-repeat/SKILL.md",
        "skills/gemini/tether-review-triage/SKILL.md",
        "skills/gemini/tether-task-commit/SKILL.md",
        "skills/gemini/tether-host/SKILL.md",
        "skills/gemini/tether-host-ko/SKILL.md",
        "skills/gemini/tether-aquarium/SKILL.md",
        "skills/gemini/tether-aquarium-ko/SKILL.md",
    }

    with tarfile.open(
        out_release_dir / "tether-v0.1.1-darwin-arm64.tar.gz", "r:gz"
    ) as tf:
        members = tf.getmembers()
        assert members, "expected non-empty darwin .tar.gz release archive"
        tar_rel_names = {m.name.split("/", 1)[1] for m in members if "/" in m.name}
        missing_tar = expected_skill_entries - tar_rel_names
        assert not missing_tar, (
            f"missing skill entries in darwin tar.gz: {sorted(missing_tar)}"
        )
        for member in members:
            assert member.uid == 0, f"non-zero uid {member.uid} on {member.name}"
            assert member.gid == 0, f"non-zero gid {member.gid} on {member.name}"
            assert member.uname == "", (
                f"non-empty uname {member.uname!r} on {member.name}"
            )
            assert member.gname == "", (
                f"non-empty gname {member.gname!r} on {member.name}"
            )

    for win_zip in (
        "tether-v0.1.1-windows-arm64.zip",
        "tether-v0.1.1-windows-amd64.zip",
    ):
        with zipfile.ZipFile(out_release_dir / win_zip, "r") as zf:
            zip_rel_names = {n.split("/", 1)[1] for n in zf.namelist() if "/" in n}
            missing_zip = expected_skill_entries - zip_rel_names
            assert not missing_zip, (
                f"missing skill entries in {win_zip}: {sorted(missing_zip)}"
            )
