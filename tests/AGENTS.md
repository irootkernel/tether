# Verification and Test Suite Guidance (`tests/`)

This directory guide covers Tether's local-UDS / loopback-HTTP Go integration suite (`tests/integration/`), black-box Python CLI/daemon E2E suite (`tests/e2e/`), deploy conformance & negative mutation sentinel suite (`tests/deploy/`), and release concurrency soak & repository hygiene suite (`tests/release/`). Pure in-memory Go unit specs live next to their packages under [`internal/`](../internal/AGENTS.md).

Repository-wide workflow, approval, commit-attribution, and release rules remain in root [`AGENTS.md`](../AGENTS.md).

## Area-to-Canonical-Document Map

| Path under `tests/` | Responsibility | Canonical Authorities |
| --- | --- | --- |
| `_support.py` | Shared cross-platform Python binary resolution (`tether` / `tether.exe`, `TETHER_TEST_INSTALLED_BINARY` or 1x out-of-worktree build), `NEUTRAL_CWD` & preserve-on-failure `TETHER_HOME` scratch helpers (`AQTEST-011`), and independent `tide-tree-sha256/v1` digest calculator | [TESTING.md](../TESTING.md#e2e-environment), [`tide v0.1.1` (`tide.contract/v1`) wire reference](../docs/specs/tide-and-aquarium-tobe.md) |
| `integration/` | Go Ginkgo v2 + Gomega (`-race`) suite verifying `< 103`-byte UDS / Windows Named Pipe binds, `127.0.0.1:0` OAuth 2.1 PKCE + two-track Streamable HTTP MCP calls (`Hooks.OnReady`), `/bin/zsh -lc` & Windows Job-Object `pwsh` `term_exec` + NTFS `mklink /J` junction defense (`windows_native_test.go`), 1x-compiled fake `hc` (`fakebins/hc`) isolation, and 2-round single-room MCP ↔ local IPC turns | [TESTING.md](../TESTING.md#stage-mapping), [Testing and releasing](../docs/implementation-tips/testing-and-releasing.md) |
| `e2e/` | Native Python `pytest` primary black-box CLI/daemon suites exercising a 1x-built `tether` binary (or `TETHER_TEST_INSTALLED_BINARY`) and `integration/fakebins/{launchctl,tailscale}` harnesses across isolated `TETHER_HOME` directories on macOS and Windows | [TESTING.md](../TESTING.md#e2e-environment), [CLI, daemon, and config contract](../docs/specs/cli-daemon-and-config-contract.md) |
| `deploy/` | Disjoint Python `pytest` deploy-tier conformance suite (`CGO_ENABLED=0` static binary or `TETHER_TEST_INSTALLED_BINARY`, `tide check --cli` via `TETHER_TIDE_BIN` or `PATH`, WebCrypto OAuth + `aquarium_load`, offline `test_gemini_skill_contracts.py` Go `commit_guard` parity + doc-sync + `check_aquarium_skill_sync.py` fixtures, and `AQTEST-014` negative mutation sentinels including multi-target `package_release.py` `skills/gemini/` inclusion) | [TESTING.md](../TESTING.md#stage-mapping), [Release policy](../docs/ops/release-policy.md) |
| `release/` | Disjoint Python `pytest` release-tier 12-room × 4-round HTTP MCP ↔ local IPC soak, concurrent OAuth Refresh Token stability, and tracked public-hygiene / skill-bundle LF checks | [TESTING.md](../TESTING.md#stage-mapping), [Release policy](../docs/ops/release-policy.md) |

## Local Working Rules

- **Short `< 103`-byte UDS paths, ephemeral HTTP ports, & live-host isolation:** Always bind test sockets inside short `/tmp/tt-*` directories (`TETHER_HOME` override), bind HTTP servers on `127.0.0.1:0`, preserve scratch directories only on failure (`AQTEST-011`), and never touch the host's live `~/.root-kernel/tether` daemon, Tailscale Funnel, or live `herdr-core` (`hc`) terminals.
- **Pairwise tier disjointness, zero sleeps, & negative sentinels (`AQTEST-010`, `AQTEST-013`, `AQTEST-014`):** Never duplicate suites across `test`, `test-deploy`, and `test-release`, never assert wall-clock thresholds or prose substrings against `docs/` or `README*.md`, and back every mechanical guardrail verifier with an isolated negative mutation sentinel.
