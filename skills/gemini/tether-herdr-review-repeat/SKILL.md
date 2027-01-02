---
name: tether-herdr-review-repeat
description: Apply minimal confirmed review fixes with pre-edit git diff guards, dual-OS residue cleanup, and 2-mode converge or apply-and-close closure on an open Herdr reviewer pane
---
# Tether Herdr Review Repeat

Continue an open `tether-herdr-review` session (`[C] rev-<id>`) in either **`converge`** or **`apply-and-close`** mode. Works identically on macOS (`zsh`) and Windows (`pwsh`) across Standalone and Aquarium hosts.

## 1. Pre-Edit Unstaged Diff Guard & Minimal Fix Application

1. Inspect `git status --porcelain=v1 -uall` and capture the baseline untracked list.
2. For every file targeted by a confirmed `Accept` finding, run `git diff -- <path>` **before** calling `fs_edit` or `git add`:
   - If pre-existing unstaged hunks exist outside the confirmed `Accept` scope, **halt and isolate** rather than blindly mixing or restaging them.
3. Apply the smallest complete fix (`Zero-Bloat Remedy`) via `fs_edit` — zero extra wrappers, tables, polymorphic columns, CLI flags, or speculative hardening.
4. Stage strictly via `git add -- <exact-paths>`. Never run `git add -A` or `git add .`.
5. Run fast verification (`<= 25s`, `timeout_sec: 30`) following the active router (`tether-host` runs native project tests + `git --no-pager diff --cached --check`; `tether-aquarium` runs configured fast verification or disclosed native fallback + `git --no-pager diff --cached --check`).

## 2. Mode A — `converge` (Rebuttal & Consensus Loop)

1. Send one concise `[ORCHESTRATOR: Gemini Architect]` follow-up message to the retained `[C] rev-<id>` pane via `herdr_send(target=..., input=..., wait=true)` containing:
   - Applied & restaged minimal `Accept` fixes plus verification results.
   - An evidence table for every `Reject` and `Defer` item citing exact `path:line`, caller/boundary guards, declared `Non-goals`, or spec/validator limits.
   - Explicit convergence rules: **`No sycophancy`** (re-verify cited facts independently; keep a defect only with concrete counter-evidence) and **`No stubbornness -> Withdrawn`** (withdraw refuted or non-goal items cleanly).
2. Read the complete reply via `herdr_read`.
3. Clean any newly introduced untracked reviewer hook residue (not present in the Step 1 snapshot):
   - **macOS (`zsh`):** `rm -rf -- .omc`
   - **Windows (`pwsh`):** `Remove-Item -LiteralPath .omc -Recurse -Force -ErrorAction SilentlyContinue`
4. **Closure vs. Deadlock Circuit Breaker:**
   - On `AGREED` (all items resolved or withdrawn): close `[C] rev-<id>` immediately via `herdr_close` and report the clean final state.
   - On **`Still Disputed`** without new factual evidence: **trip the Deadlock Circuit Breaker immediately** — run zero extra reviewer rounds, preserve the exact disputed evidence summary, and ask the user whether to accept the current code and close `[C] rev-<id>` (`"Tether: apply-and-close"`) or apply a specific user-chosen edit.

## 3. Mode B — `apply-and-close` (Fast Closure Without Extra Reviewer Turns)

1. Complete Section 1 (pre-edit `git diff -- <path>` guard, minimal `Accept` fixes, explicit `git add -- <exact-paths>`, and fast verification).
2. Clean any newly introduced untracked reviewer hook residue using the macOS (`rm -rf -- .omc`) or Windows (`Remove-Item -LiteralPath .omc -Recurse -Force -ErrorAction SilentlyContinue`) command above.
3. Immediately close `[C] rev-<id>` via `herdr_close` with **zero extra reviewer turns**.
4. Report exact modified/staged paths, verification status, and confirmed pane closure.
