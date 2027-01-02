---
name: tether-task-commit
description: Lightweight Aquarium roadmap-gated commit leaf for macOS zsh and Windows PowerShell enforcing headers, subject ID bans, 6-key local identity pins, ordered trailers, and allow_task_commit
---
# Tether Task Commit

Create one authorized commit inside an Aquarium roadmap repository (`docs/roadmap/README.md`) via `term_exec` with `allow_task_commit: true`. Replaces loading bulky upstream commit workflows on both macOS (`zsh`) and Windows (`pwsh`).

## 1. Pre-Commit Checks & Exact Staging

1. Inspect `git status --short --branch`, `git diff --cached --stat`, and `docs/roadmap/README.md` (plus `CHANGELOG.md` when enrolled and optional `use-sanho` when the repo is Sanho-managed).
2. Confirm winning **local** (or worktree) Git identity exists:
   - `git config --show-scope --get user.name` and `git config --show-scope --get user.email` must both return `local` or `worktree` non-empty values (`global`/`system` alone fails closed).
3. Stage strictly approved paths with `git add -- <exact-paths>`. Never run `git add -A` or `git add .`. Verify `git --no-pager diff --cached --check`.

## 2. Commit Message Contract

- **Subject:** Exactly one approved header followed by a concise English imperative summary:
  `[FEAT]`, `[FIX]`, `[DEV]`, `[TEST]`, `[DOC]`, `[CI]`, `[REL]`, or `[INT]`.
- **No Primary IDs in Subject:** Never place `EPIC-NNN`, `TASK-NNN`, or `INIT-NNN` (`\b(EPIC|TASK|INIT)-[0-9]{3,}\b`) in the subject line.
- **Release Subject:** `[REL]` commits must match `[REL] Release v<version>` exactly.
- **Ordered Trailer Block:** End with one blank line followed by one contiguous trailer block containing exactly one occurrence of each key in order (verify with `git interpret-trailers --parse`):
  ```text
  Aquarium-Workflow: aquarium:<owning-skill-name>
  Aquarium-Epic: <EPIC-NNN|none>
  Aquarium-Task: <TASK-NNN|none>
  ```
  Optional trailers (`Release-note:`, `Tested:`, `Constraint:`, `Rejected:`) may accompany them without blank lines between trailers.

## 3. Forbidden Flags & Wrappers

Never pass `-a`/`--all`, `-n`/`--no-verify`, `-i`/`--include`, `-o`/`--only`, `--interactive`, `-p`/`--patch`, `--author`, `--pathspec-from-file`, positional pathspecs (including after `--`), `--amend`, or shell `-c`/`eval` wrappers. Never export `AQUARIUM_COMMIT_GATE` persistently.

## 4. Execute Through Roadmap Gate (`allow_task_commit: true`)

Always pass `allow_task_commit: true` to `term_exec`, clear `GIT_AUTHOR_*` / `GIT_COMMITTER_*`, pin all 6 Git identity keys (`user.name`, `user.email`, `author.name`, `author.email`, `committer.name`, `committer.email`), and supply the message via `-F -`:

**macOS (`zsh` — keep `git ... commit -F -` on a single line):**
```bash
unset GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL
AQUARIUM_COMMIT_GATE=task-commit-v1 git -c user.name="$NAME" -c user.email="$EMAIL" -c author.name="$NAME" -c author.email="$EMAIL" -c committer.name="$NAME" -c committer.email="$EMAIL" commit -F - <<'EOF'
[FEAT] Concise imperative summary

Aquarium-Workflow: aquarium:task-commit
Aquarium-Epic: EPIC-000
Aquarium-Task: TASK-001
EOF
```

**Windows (`pwsh` — closing `'@` MUST start at column 0):**
```powershell
Remove-Item Env:GIT_AUTHOR_*,Env:GIT_COMMITTER_* -ErrorAction SilentlyContinue
$env:AQUARIUM_COMMIT_GATE = "task-commit-v1"
@'
[FEAT] Concise imperative summary

Aquarium-Workflow: aquarium:task-commit
Aquarium-Epic: EPIC-000
Aquarium-Task: TASK-001
'@ | git `
  -c user.name="$NAME" -c user.email="$EMAIL" `
  -c author.name="$NAME" -c author.email="$EMAIL" `
  -c committer.name="$NAME" -c committer.email="$EMAIL" `
  commit -F -
Remove-Item Env:AQUARIUM_COMMIT_GATE -ErrorAction SilentlyContinue
```

## 5. Post-Commit Verification

Verify `git rev-parse HEAD`, `git log -1 --format=%B`, `git log -1 --format=%an%x00%ae%x00%cn%x00%ce`, and `git status --short`. Never auto-amend or push without separate explicit user approval.
