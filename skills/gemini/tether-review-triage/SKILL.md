---
name: tether-review-triage
description: Evidence-based anti-bloat triage for code, design, and documentation review findings from Tether reviewers (Herdr, Mulgae, Sorage, subagents) or pasted text in regular non-Tether chats
---
# Tether Review Triage

Adjudicate external review findings into `Accept`, `Defer`, or `Reject` using direct source evidence while blocking quota-driven over-verification and remedy bloat.

## 1. Dual-Surface Activation (Tether & Non-Tether Chat)

- **Tether-routed sessions:** Directly inspect target `path:line`, callers, and contracts via `fs_read` / `term_exec` to verify findings from Herdr (`[C] rev-*`), Mulgae, Sorage (`Channel`/`Handoff`/`Exchange`), or subagents.
- **Regular non-Tether chats (pasted critiques):** When a user pastes review feedback directly in chat (or references desktop Connected Folder files), evaluate the pasted text and available files immediately **without** demanding a `"Tether: "` prefix or remote host tools.

## 2. Classification & Anti-Over-Verification Rules

Verify every finding against real source lines, callers, and declared requirements before classifying:

- **`Accept` (Must Fix):** Established correctness, security, privacy, data-integrity, compatibility, or contract defect, or an unmet mandatory requirement with a concrete reachable trigger or missing artifact.
- **`Defer` (Valid Low / Out-of-Cycle):** Genuine minor future improvement or independent non-blocking hardening that does not break current acceptance criteria.
- **`Reject` (Do Not Implement):** Reject any finding that rests on:
  1. **Caller- or boundary-guarded invariants:** Preconditions already enforced by reachable callers, schema validators, or OS/runtime boundaries.
  2. **Declared `Non-goals` or out-of-scope expansion:** Requests contradicting explicit non-goals or demanding unrequested features.
  3. **Speculative schema/flag/hardening bloat:** Extra config keys, CLI flags, fallback layers, or redundant checks without a concrete failure path.
  4. **Adversarial over-immersion / threat-model misreads:** Invented attacker models or runtime implementation minutiae demanded inside high-level planning or roadmap docs.
  5. **Prose, naming, or equivalent-alternative preferences.**

## 3. Mandatory Quality Gates

1. **`Surface absence != valid defect`:** The mere absence of an unrequested defensive guard, helper, option, or wording is **not** a valid defect. Require an observable failure or violated requirement before marking `Accept`.
2. **`Zero-Finding Legitimacy`:** Accepting `0` findings when all claims are refuted or clean is a valid, high-signal outcome.
3. **`Zero-Rejection Auto-Recheck`:** Whenever total reported findings `>= 5` and your initial classification has `Reject == 0`, **stop before reporting** and re-audit every item against the five `Reject` criteria above to strip sycophantic acceptance and over-verification noise.
4. **`Zero-Bloat Remedy`:** For every `Accept` item, specify the smallest complete fix that solves the root defect cleanly — zero extra tables, polymorphic columns, CLI flags, regex scrubbers, or speculative wrappers.

## 4. Curated Output Format

Present results concisely in valid-first order:
1. **Summary & Verdict:** Counts (`Accept` / `Defer` / `Reject`) and whether any blocker remains.
2. **`Accept` Items:** Finding ID, verified `path:line` defect, and minimal `Zero-Bloat Remedy`.
3. **`Defer` Items:** Finding ID, rationale, and deferred owner (if applicable).
4. **`Reject` Items:** Finding ID, concise rebuttal citing exact `path:line`, caller guard, `Non-goal`, or threat-model boundary.
