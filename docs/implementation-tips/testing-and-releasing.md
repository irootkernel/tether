# Testing and Releasing Tether

## Layer Discipline (`aquarium-test-contract/v1`)

1. **Pure In-Memory Unit Tests (`make test-unit`, `./internal/...`):**
   - Inject a narrow `Clock` / timer seam into `internal/oauth` and `internal/room` so 5-minute OAuth pairing expiry, `PKCE S256` verification, non-rotating Refresh Token renewals, and 25-second `room` `"peer_thinking"` heartbeat transitions execute instantaneously without `time.Sleep` (`AQTEST-013`).
   - Assert the 4 official `tide-tree-sha256/v1` golden vectors, `realpath` symlink-escape refusals, `task-commit` command guard classification, and `herdr-tui`/`core` ownership-ledger rules over in-memory ports (`AQTEST-004`).
2. **Local UDS, Loopback HTTP, & Fake-`Herdr`/`hc` Integration Tests (`make test-int`, `./tests/integration/...`):**
   - Allocate short `< 103`-byte UDS directories via `os.MkdirTemp("/tmp", "tt-*")` and bind loopback HTTP listeners on `127.0.0.1:0` (never fixed host ports or `0.0.0.0`).
   - Compile parameterized fake `herdr` (`TETHER_HERDR_BIN`) and fake `hc` (`TETHER_HC_BIN`) helper binaries **once per suite** to verify `--no-focus`, `HERDR_PANE_ID` scrubbing, ownership-ledger write denials, and concurrent MCP HTTP ↔ UDS CLI `room` ping-pong exchanges (`AQTEST-005`).
3. **Black-Box CLI & Daemon E2E Tests (`make test-e2e`, `tests/e2e/`):**
   - Build `./cmd/tether` once per `pytest` session (or honor `TETHER_TEST_INSTALLED_BINARY`), verify bare-SemVer `version --json`, zero-access `/tmp` `version --contract --json` compliance, zero-write `doctor` `service_state: "stopped"` vs `"running"`, `config`, `clean`, `daemon`, `oauth`, and `room` CLI flows in isolated `TETHER_HOME` roots (`AQTEST-006`).

## Pre-Release Checklist

Follow the normative [Release policy](../ops/release-policy.md): reconcile [`CHANGELOG.md`](../../CHANGELOG.md), confirm [`README.md`](../../README.md) and [`README.ko.md`](../../README.ko.md) parity, pass `make test` and `make test-deploy`, pass system-installed `tide` (`v0.1.0`) `TMPDIR=/tmp tide check ./bin/tether --cli --source-root .`, and package `darwin/arm64` static binaries with `.sha256` checksums.
