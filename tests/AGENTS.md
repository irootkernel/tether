# Verification and Test Suite Guidance (`tests/`)

This directory guide covers Tether's local-UDS / loopback-HTTP Go integration suites (`tests/integration/`) and black-box Python CLI/daemon E2E suites (`tests/e2e/`). Pure in-memory Go unit tests live next to their packages under [`internal/`](../internal/AGENTS.md).

Repository-wide workflow, approval, commit-attribution, and release rules remain in root [`AGENTS.md`](../AGENTS.md).

## Area-to-Canonical-Document Map

| Path under `tests/` | Responsibility | Canonical Authorities |
| --- | --- | --- |
| `integration/` *(created in `EPIC-001`)* | Go Ginkgo v2 + Gomega (`-race`) suites verifying `< 103`-byte UDS binds, `127.0.0.1:0` OAuth 2.1 PKCE + Streamable HTTP MCP calls, workspace `realpath` containment, `task-commit` guard refusals, 1x-compiled fake `herdr`/`hc` isolation, and multi-client `room` long-polls | [TESTING.md](../TESTING.md#stage-mapping), [Testing and releasing](../docs/implementation-tips/testing-and-releasing.md) |
| `e2e/` | Native Python `pytest` black-box CLI/daemon suites exercising a 1x-built `tether` binary (or `TETHER_TEST_INSTALLED_BINARY`) across isolated `TETHER_HOME` directories | [TESTING.md](../TESTING.md#e2e-environment), [CLI, daemon, and config contract](../docs/specs/cli-daemon-and-config-contract.md) |

## Local Working Rules

- **Short `< 103`-byte UDS paths, ephemeral HTTP ports, & live-host isolation:** Always bind test sockets inside short `/tmp/tt-*` directories (`TETHER_HOME` override), bind HTTP servers on `127.0.0.1:0`, and never touch the host's live `~/.root-kernel/tether` daemon, Tailscale Funnel, or live `herdr` panes.
- **Behavioral checks & negative sentinels (`AQTEST-013`, `AQTEST-014`):** Never assert wall-clock thresholds or prose substrings against `docs/` or `README*.md`; test observable JSON/HTTP responses, file modes, OAuth/PKCE refusals, and exit codes (`0`/`1`/`2`).
