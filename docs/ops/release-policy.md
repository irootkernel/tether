# Release Policy

This document is the normative release policy for `irootkernel/tether`, designated by root [`AGENTS.md`](../../AGENTS.md). It defines prerequisites and verification gates; it never grants authority to tag, push, install on host, or publish a release without Master's explicit approval.

## Target Environment and Scope

- **Target artifacts:** Multi-target `CGO_ENABLED=0` static `tether` executables and archives (`darwin/arm64` `.tar.gz` + raw binary; `windows/arm64` and `windows/amd64` `.zip` + `.exe` binaries), one consolidated sorted `SHA256SUMS` manifest, the paired `skills/use-tether` tree (`tide-tree-sha256/v1`, LF-enforced), and the `skills/gemini/` Gemini User Skill suite (outside the paired digest).
- **Owner:** Repository maintainers operating through `$aquarium:release-handler` under Master's release and publication approval boundaries.
- **Versioning:** Semantic Versioning (`vMAJOR.MINOR.PATCH`). Breaking CLI, `TIDE-1`, OAuth, or MCP tool-schema changes during `0.y.z` increment `MINOR`.

## Pre-Release Gates and Safe Read-Only Diagnosis

1. **Clean Git worktree & zero secret leakage:** Verify empty `git status --porcelain --untracked-files=all`, canonical `main` branch state, and zero tracked `.sock`, OAuth client secret, or token files.
2. **Release notes & bilingual README alignment:** Reconcile [`CHANGELOG.md`](../../CHANGELOG.md) and confirm [`README.md`](../../README.md) and [`README.ko.md`](../../README.ko.md) match shipped behavior.
3. **Full automated verification (`aquarium-test-contract/v2`):**
   - Pass `make test` (`test-prepare` -> `test-unit` -> `test-int` -> `test-e2e`) via `$use-gaori` (`base`).
   - Pass `make test-deploy` via `$use-gaori` (`deploy`).
   - Pass `make test-release` via `$use-gaori` (`test-release`).
4. **`tide v0.1.1` & Security Invariant Verification:**
   - Verify `tether version` outputs 1-line `tether v<version>`, `tether version --json` outputs bare SemVer `{"name":"tether","version":"<version>"}`, and neutral-`/tmp` `tether version --contract --json` exits `0` under zero-access conditions with all 7 required `surfaces` (`ADR-0006` `surfaces.cli`, `surfaces.mcp: {"supported": false}`, `surfaces.service: {"supported": true, "transport": "uds"}`) and exact `skills/use-tether` `tide-tree-sha256/v1` parity.
   - Verify `tether doctor --contract --json` reports `status: "ready", service_state: "stopped"` (`exit 0`, zero writes) in an isolated temp home when stopped.
   - Run the `tide` (`v0.1.1`, via fail-closed `TETHER_TIDE_BIN` or host `PATH`) validator: `TMPDIR=/tmp "${TETHER_TIDE_BIN:-tide}" check ./bin/tether --cli --source-root .`.
5. **Host-Pinned Guard (`ADR-0008`):** Building or tagging a release candidate must never overwrite `~/.local/bin/tether`, `~/.agents/skills/use-tether`, live Tailscale Funnel rules, or a running host daemon without separate host-install approval.

## Bounded Release Procedure

1. Settle [`CHANGELOG.md`](../../CHANGELOG.md) (replacing `Unreleased` with the release date) and verify `internal/cli` `Version` parity in one reviewed release diff.
2. Commit `[REL] Release v<version>` via `$aquarium:task-commit` / `$aquarium:agent-commit`.
3. Run unified `make release` (executing `release-preflight` -> `make test` -> `make test-deploy` -> `make test-release` -> `release-package`, building `tether-v<version>-darwin-arm64.tar.gz`, `tether-v<version>-windows-arm64.zip`, `tether-v<version>-windows-amd64.zip`, the 3 raw binaries, and one consolidated 6-line `SHA256SUMS` into gitignored `RELEASE_DIR ?= release`, and qualifying every host-runnable extracted binary). Ongoing post-`EPIC-010` Windows VM test gates remain deferred to [`DF-002`](../deferred-feedback/README.md).
4. After separate publication approval, push annotated tag `v<version>` and publish release assets from `release/`.

## Rollback and Escalation

Discard out-of-worktree build artifacts on any pre-publication gate failure and fix forward on `main`. Never rewrite or delete a published Git tag without Master's explicit destructive-Git authorization. Escalation owner: Master (`irootkernel`).
