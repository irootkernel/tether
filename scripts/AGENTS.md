# Verification, Link-Check, and Release Scripts Guidance (`scripts/`)

This directory guide covers Tether's repository-owned Python verification and release automation scripts under `scripts/`. Repository-wide workflow, approval, commit-attribution, and release rules remain in root [`AGENTS.md`](../AGENTS.md).

## Area-to-Canonical-Document Map

| Path under `scripts/` | Responsibility | Canonical Authorities |
| --- | --- | --- |
| `run_prepared.py` | Non-installing `mise` runtime preflight (`mise ls --current --missing --json`), process-group timeout termination, and in-repo `mise` rejection wrapping every `Makefile` verification stage | [TESTING.md](../TESTING.md#canonical-commands), [Makefile](../Makefile) |
| `check_markdown_links.py` | Read-only Markdown relative-link, `#heading-anchor`, symlink, and standalone `skills/use-tether/` link-containment validator run by `make test-prepare` and documentation checks | [Documentation index](../docs/README.md#documentation-checks), [`skills/AGENTS.md`](../skills/AGENTS.md) |
| `release_preflight.py` | Read-only release gate verifying clean Git worktree, settled `CHANGELOG.md` without `Unreleased`, `internal/cli/cli.go` `Version` parity, and tag-to-HEAD alignment | [Release policy](../docs/ops/release-policy.md), [TESTING.md](../TESTING.md#stage-mapping) |
| `package_release.py` | Static `CGO_ENABLED=0` `darwin/arm64` binary build, release archive (`tether-v<version>-darwin-arm64.tar.gz`) + `SHA256SUMS` generation into `RELEASE_DIR ?= release`, tar symlink/absolute-path rejection, and neutral-`/tmp` `version --contract --json` qualification | [Release policy](../docs/ops/release-policy.md), [Testing and releasing](../docs/implementation-tips/testing-and-releasing.md) |

## Local Working Rules

- **Offline, non-installing, and read-only safety (`AQTEST-003`, `AQTEST-011`):** Keep `run_prepared.py`, `check_markdown_links.py`, and `release_preflight.py` strictly read-only with `MISE_AUTO_INSTALL=0` and `GOTOOLCHAIN=local`; keep `package_release.py` temporary build/verify trees under `/tmp` (preserving scratch only on failure) and emit artifacts only under `RELEASE_DIR`.
- **Ruff hygiene & `AQTEST-014` negative sentinels:** Keep all scripts formatted and clean under `ruff format` / `ruff check --no-cache` (`make test-prepare`), and keep the isolated negative mutation sentinels in [`tests/deploy/test_guardrail_sentinels.py`](../tests/deploy/test_guardrail_sentinels.py) synchronized whenever changing link, containment, preflight, or packaging invariants.
