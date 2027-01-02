# Testing and Releasing Tether

## Local Development, Source Build, and Verification Commands

Required developer runtimes: Go `1.27.5+`, Git `2.39+`, and Python `3.11+` (`pytest`, `ruff` — pinned in [`mise.toml`](../../mise.toml)).

### Building from Source and Installing the Paired Host Skill (`$use-tether`)

**macOS (`zsh`):**
```bash
make build
install -m 0755 ./bin/tether ~/.local/bin/tether
rm -rf ~/.agents/skills/use-tether && cp -R skills/use-tether ~/.agents/skills/use-tether
tether version
```

**Windows (PowerShell):**
```powershell
$env:CGO_ENABLED = "0"
go build -trimpath -o "$env:USERPROFILE\.local\bin\tether.exe" ./cmd/tether
Remove-Item -Recurse -Force "$env:USERPROFILE\.agents\skills\use-tether" -ErrorAction SilentlyContinue
Copy-Item -Recurse -Force skills\use-tether "$env:USERPROFILE\.agents\skills\use-tether"
tether.exe version
```

### Disjoint `Makefile` Verification Tiers

```bash
make test-prepare   # mise preflight, gofmt -w, go vet, ruff format/check, and Markdown link/#anchor check
make test           # Tier 1 everyday gate: test-prepare -> test-unit -> test-int -> test-e2e
make test-deploy    # Tier 2 disjoint gate: static binary conformance, tide check --cli, & negative sentinels
make test-release   # Tier 3 disjoint gate: 12-room MCP <-> UDS concurrency soak & public hygiene checks
make release        # Clean-tree release-preflight -> test -> test-deploy -> test-release -> release/ bundle
make build          # Build ./bin/tether
```

See [`TESTING.md`](../../TESTING.md) for the full `aquarium-test-contract/v2` stage map and [Workspace, `herdr-core`, and Aquarium bridge](../specs/workspace-herdr-and-aquarium-bridge.md) / [Daemon, Tailscale Funnel, and OAuth runbook](../ops/daemon-funnel-and-oauth-runbook.md) for Gemini User Skill bundles (`skills/gemini/`) and `architect` workspace integration.

## Layer Discipline (`aquarium-test-contract/v2`)

1. **Pure In-Memory Unit Specs (`make test-unit`, `./internal/...`):**
   - Run canonical Ginkgo v2 + Gomega (`-race`) suites injecting narrow `Clock` / timer seams into `internal/oauth` and `internal/room` so 10-minute OAuth pairing expiry, `PKCE S256` verification, WebCrypto `PBKDF2`/`HMAC` proofs, non-rotating Refresh Token renewals, and 25-second `room` `"peer_thinking"` heartbeat transitions execute instantaneously without `time.Sleep` (`AQTEST-013`).
   - Assert the `tide-tree-sha256/v1` golden vectors, `realpath` symlink-escape refusals, `task-commit` command guard classification, and `herdr-core` `[C]` naming, non-starting `AF_UNIX` probe, label-only visibility, and `airlock.sock` `TAKEOVER_LOCKED` rules with zero subprocesses (`internal/herdr/core_probe_test.go` and `airlock_test.go` bind short isolated temporary `AF_UNIX` mock sockets, never live host sockets) (`AQTEST-004`).
2. **Local UDS, Loopback HTTP, & Fake-Binary Integration Specs (`make test-int`, `./tests/integration`):**
   - Allocate short `< 103`-byte UDS directories via `os.MkdirTemp("/tmp", "tt-*")`, synchronize daemon startup deterministically via `daemon.Hooks.OnReady` (zero `time.Sleep`), bind loopback HTTP listeners on `127.0.0.1:0`, and preserve scratch directories only on failure (`AQTEST-011`).
   - Compile a parameterized `fake-hc` helper binary **once per suite** (`BeforeSuite`) to verify `HERDR_PANE_ID` scrubbing, label-only visibility/ownership denials, `airlock.sock` takeover gating, and bounded single-room MCP HTTP ↔ UDS CLI exchanges (`AQTEST-005`).
3. **Three Pairwise-Disjoint Black-Box Tiers (`make test-e2e`, `make test-deploy`, `make test-release`) & Unified `make release`:**
   - `tests/e2e/` (`make test-e2e`) verifies primary CLI and daemon flows; `tests/deploy/` (`make test-deploy`) verifies static `CGO_ENABLED=0` binary conformance, `tide check --cli` (`tide v0.1.1` via fail-closed `TETHER_TIDE_BIN` or `PATH`), WebCrypto OAuth + `aquarium_load`, and `AQTEST-014` negative mutation sentinels; `tests/release/` (`make test-release`) verifies 12-room × 4-round HTTP MCP ↔ UDS soak, concurrent OAuth Refresh Token stability, and tracked public-repository hygiene. All three honor `TETHER_TEST_INSTALLED_BINARY` identically (`AQTEST-006`, `AQTEST-010`).

## Pre-Release Checklist

Follow the normative [Release policy](../ops/release-policy.md): reconcile [`CHANGELOG.md`](../../CHANGELOG.md), confirm [`README.md`](../../README.md) and [`README.ko.md`](../../README.ko.md) parity, pass `base`, `deploy`, and `test-release` via `$use-gaori`, and package clean-tree multi-target `darwin/arm64` (`.tar.gz` + raw binary) and `windows/{arm64,amd64}` (`.zip` + `.exe`) artifacts with one consolidated sorted `SHA256SUMS` manifest into `RELEASE_DIR ?= release` via `make release`.
