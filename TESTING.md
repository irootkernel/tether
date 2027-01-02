# Testing

## Contract

Contract: aquarium-test-contract/v2
Profile: make

The root `Makefile` is the sole top-level test and release orchestration authority across Go and Python layers. It declares `.NOTPARALLEL:` and zero-prerequisite recursive aggregates so top-level stages run serially without overlap under `make -j`, never invokes `gaori` inside recipes, and enforces pairwise disjointness across the three verification cadence tiers (`make test`, `make test-deploy`, and `make test-release`) plus unified clean-tree `make release` packaging into gitignored `RELEASE_DIR ?= release`.

Automated tests verify CLI/`TIDE-1` wire contracts, local IPC permissions (`0700`/`0600` UDS + `LOCAL_PEERCRED` on macOS; Protected SDDL Named Pipe + owner-SID + NTFS Protected DACL on Windows), closed-by-default OAuth 2.1 (`PKCE S256`) pairing leases, WebCrypto `PBKDF2-HMAC-SHA256` challenge proofs, stable non-rotating Refresh Tokens, Streamable HTTP (`POST /mcp`) two-track `Standalone` (11-tool) vs `Aquarium` (12-tool) dispatch and `readOnlyHint` annotations, 2-tier `workspace_roots` containment (`realpath` / Windows `GetFinalPathNameByHandleW` junction defense) and POSIX/PowerShell roadmap `git commit` gate enforcement, single `herdr-core` (`hc 0.1.23+`) ownership isolation (non-starting `AF_UNIX` / Named Pipe probe, `[C]` naming, label-only visibility, `airlock` `TAKEOVER_LOCKED`), Aquarium skill live loading, and bounded-longpoll Rendezvous `room` ping-pong semantics. Tests never assert quantitative wall-clock thresholds (`AQTEST-013`), never match prose in `docs/` or `README*.md` (`AQTEST-014`), and never touch the host's live `~/.root-kernel/tether` home, `~/.local/bin/tether`, `xyz.rootkernel.tether` LaunchAgent, `\RootKernel\Tether` Task Scheduler task, Tailscale Funnel state, or live `herdr-core` sessions. Ongoing post-`EPIC-010` Windows VM orchestration remains deferred to `DF-002`.

## Canonical Commands

- Everyday complete serial gate (`prepare -> unit -> int -> e2e`): `make test`
- Auto-formatting, runtime preflight, & structural preparation: `make test-prepare`
- Pure in-memory Go unit specs (`./internal/...`): `make test-unit`
- Local UDS, ephemeral loopback HTTP, & fake-binary Go integration specs (`./tests/integration`): `make test-int`
- Black-box CLI & daemon lifecycle Python E2E suite (`tests/e2e`): `make test-e2e`
- Disjoint Epic/Initiative closeout & binary conformance gate (`tests/deploy`): `make test-deploy`
- Disjoint Version-release multi-room/token concurrency soak & hygiene gate (`tests/release`): `make test-release`
- Clean-tree `CHANGELOG.md` & version parity check: `make release-preflight`
- Unified release verification & archive packaging (`release-preflight -> test -> test-deploy -> test-release -> release-package` into `RELEASE_DIR ?= release`): `make release`
- Local binary build helper (outside test stages): `make build`
- Standalone formatting helper: `make fmt`

`Makefile` executes every test and verification command through repository-owned `scripts/run_prepared.py` (`/usr/bin/python3 -I -B`, failing closed when `mise ls --current --missing --json` is non-empty) and exports non-interactive, zero-auto-install, offline `NO_NETWORK_ENV` guards (`MISE_AUTO_INSTALL=0`, `MISE_EXEC_AUTO_INSTALL=0`, `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`, `GOFLAGS=-mod=readonly`, `GIT_TERMINAL_PROMPT=0`, `GIT_ALLOW_PROTOCOL=file`, `GIT_PAGER=cat`, `PAGER=cat`, `PIP_NO_INDEX=1`, `PYTEST_DISABLE_PLUGIN_AUTOLOAD=1`, `PYTHONDONTWRITEBYTECODE=1`, `TETHER_IGNORE_LOCAL_CONFIG=1`, and empty `PYTEST_ADDOPTS`).

## Stage Mapping

| Stage | Boundary & Ownership |
| --- | --- |
| `test-prepare` | `scripts/run_prepared.py` `mise` runtime preflight, auto-applying `gofmt -w cmd internal skills tests`, all-package `go vet ./cmd/... ./internal/... ./tests/...`, auto-applying `ruff format` and `ruff check --no-cache` over `scripts/` and `tests/`, full-repository Markdown relative-link and `#heading-anchor` reachability (`scripts/check_markdown_links.py`), conditional `seachart check --repository .`, and `git --no-pager diff --check` (`AQTEST-003`). |
| `test-unit` | Pure in-memory Go Ginkgo v2 + Gomega (`-race`) unit suites (`./internal/...`) covering `TIDE-CLI` option parsing, `tide-tree-sha256/v1` golden vectors, OAuth 2.1 `PKCE S256` & 10-minute WebCrypto pairing state transitions over injected `Clock`, 2-tier `workspace_roots` + alias TTL caching, `task-commit` command guard classification, `herdr-core` `[C]` naming, non-starting `AF_UNIX` probe, label-only visibility, and `airlock.sock` `TAKEOVER_LOCKED` rules, and `room` bounded-longpoll / `max_rounds` state machines over fake timers with zero subprocesses (`internal/herdr/core_probe_test.go` and `airlock_test.go` bind short isolated temporary `AF_UNIX` mock sockets, never live host sockets) (`AQTEST-004`). |
| `test-int` | Local-boundary Go Ginkgo v2 + Gomega (`-race`) integration suite (`./tests/integration`) exercising `< 103`-byte UDS sockets (`0700` dir, `0600` `tether.sock`, `LOCAL_PEERCRED`, `flock`), `127.0.0.1:0` Streamable HTTP MCP + OAuth 2.1 handshakes synchronized deterministically via `daemon.Hooks.OnReady` (zero `time.Sleep`), real `/bin/zsh -lc` subprocess `term_exec` & process-group timeout termination, 1x-compiled parameterized `fake-hc` binary (`BeforeSuite`), `TETHER_TAILSCALE_BIN` `init` port suggestion, and bounded 2-round single-room MCP ↔ UDS turn exchange (`AQTEST-005`). |
| `test-e2e` | Primary black-box Python `pytest` suites (`tests/e2e/`) compiling `./cmd/tether` once per session (or honoring `TETHER_TEST_INSTALLED_BINARY`) across isolated `< 103`-byte `TETHER_HOME` roots for `version`, `doctor`, `config`, `clean`, `daemon`, `oauth`, `mcp`, `workspace`, `herdr`, `room`, and interactive `tether init` + `launchd`/Funnel flows (`AQTEST-006`). |
| `test-deploy` | Disjoint deploy-tier Python `pytest` suite (`tests/deploy/`, `CGO_ENABLED=0` static binary or `TETHER_TEST_INSTALLED_BINARY`) verifying neutral-temp zero-access 7-surface `tide.contract/v1` (`ADR-0006` `surfaces.cli`) & Python-recomputed `tide-tree-sha256/v1` parity, zero-write stopped `doctor`/`config show`, `tide` (`v0.1.1`, via fail-closed `TETHER_TIDE_BIN` or `PATH`) `tide check --cli`, sealed-binary WebCrypto `PBKDF2`/`HMAC` OAuth + `aquarium_load` flow, GNU Make `make -p -n` / `make -n` plan & `.gaori/tester.yaml` conformance, offline `test_gemini_skill_contracts.py` (8 `skills/gemini/` files, live `commit_guard*.go` parity, doc-sync, and `check_aquarium_skill_sync.py` drift fixtures), and isolated `AQTEST-014` negative mutation sentinels (`Makefile`, `.gaori/tester.yaml`, Markdown links/skill containment, skill tree digest, Gemini skill contracts, and `release_preflight.py` + multi-target `package_release.py` `skills/gemini/` inclusion) (`AQTEST-010`, `AQTEST-014`). |
| `test-release` | Disjoint release-tier Python `pytest` suite (`tests/release/`, `CGO_ENABLED=0` static binary or `TETHER_TEST_INSTALLED_BINARY`) executing a 12-room × 4-round (96-turn) concurrent Streamable HTTP MCP ↔ local IPC Rendezvous `room` soak alongside concurrent OAuth `/oauth/token` non-rotating Refresh Token renewals and `workspace_*` MCP calls, durable JSONL room transcript verification, and tracked public-repository hygiene / `skills/use-tether` LF-only bundle checks (`AQTEST-006`, `AQTEST-010`). |
| `release-preflight` / `release` | `scripts/release_preflight.py` enforces a clean Git worktree, settled `CHANGELOG.md` without `Unreleased`, and `internal/cli.Version` SemVer/tag parity; `release` runs `release-preflight -> test -> test-deploy -> test-release -> release-package` (`scripts/package_release.py --targets darwin/arm64,windows/arm64,windows/amd64`), bundling `skills/use-tether/` and `skills/gemini/` into `.tar.gz` and Windows `.zip`/`.exe` archives, raw binaries, and one consolidated sorted `SHA256SUMS` inside gitignored `RELEASE_DIR ?= release` while qualifying host-runnable extracted binaries (`AQTEST-001`, `AQTEST-002`, `AQTEST-011`). |

### Physical Adapter Contracts in `test-int` (`AQTEST-005`)

`tests/integration` uses local filesystem/UDS/loopback/subprocess fixtures strictly for physical adapter boundaries that in-memory fakes cannot prove: macOS `< 103`-byte `AF_UNIX` `0600` socket creation and `LOCAL_PEERCRED` UID checks, `flock` lockfile contention (`run/tether.lock`), `/bin/zsh -lc` process-group `SIGTERM`/`SIGKILL` timeout reaping, and 1x-compiled `fake-hc` subprocess wire framing.

### Coverage Traceability Matrix (`AQTEST-015`)

| Existing Test (`v1`) | Disposition | Replacement / Retained Functional Test (`v2`) |
| --- | --- | --- |
| `internal/*/*_test.go` (`Test*` `*testing.T` functions) | `convert` | Canonical Ginkgo v2 + Gomega `Describe`/`It` specs across all 11 `internal/*` packages (`36` specs, `-race`) with 1:1 behavioral assertions preserved. |
| `internal/cli/init_test.go::TestInitAutoSuggestsFreePortAndDistinguishesTailscaleServe` | `shift-up (unit -> int)` | `tests/integration/daemon_integration_test.go` (`auto-suggests free Funnel port 10000 when a TETHER_TAILSCALE_BIN subprocess reports occupied 443 and 8443`), keeping `test-unit` 100% subprocess-free (`AQTEST-004`). |
| `tests/integration/room_integration_test.go::TestConcurrentMCPUDSRoomDebateStress` (ran in both `test-int` and `test-deploy`) | `split-tiers` | Fast 1-room × 2-round HTTP MCP ↔ UDS transport spec retained in `tests/integration/room_integration_test.go` (`test-int`); 12-room × 4-round + concurrent OAuth refresh soak moved to `tests/release/test_release_soak.py::test_multi_room_concurrent_mcp_uds_and_oauth_refresh_soak` (`test-release`). |
| `tests/e2e/test_cli_bootstrap.py::test_markdown_link_checker_negative_mutation_sentinel` | `relocate (e2e -> deploy)` | `tests/deploy/test_guardrail_sentinels.py::test_negative_sentinel_markdown_link_and_skill_containment_fail_closed` alongside `Makefile`, `.gaori/tester.yaml`, skill digest, and `release-preflight` negative mutation sentinels (`AQTEST-014`). |
| `Makefile::test-deploy` inline `$(MAKE) test-e2e` re-entry & ad-hoc shell probes | `replace-disjoint` | Dedicated `tests/deploy/test_binary_conformance.py` (`version --contract --json`, zero-write `doctor`/`config show`, system `tide check --cli`, and sealed-binary WebCrypto OAuth + `aquarium_load` conformance) with zero `test-e2e` stage re-entry (`AQTEST-001`, `AQTEST-010`). |

## Test Frameworks

| Language and layer | Framework | Dependency evidence | Command | Waiver |
| --- | --- | --- | --- | --- |
| Go unit (`internal/...`) | Ginkgo v2 + Gomega (`-race`) | `go.mod`, `go.sum` (`go 1.27.5`, `ginkgo/v2 v2.39.1`, `gomega v1.47.1`) | `make test-unit` | None |
| Go integration (`tests/integration`) | Ginkgo v2 + Gomega (`-race`) | `go.mod`, `go.sum` (`go 1.27.5`, `ginkgo/v2 v2.39.1`, `gomega v1.47.1`) | `make test-int` | None |
| Python black-box CLI & daemon E2E (`tests/e2e/`) | Native `pytest` functions & plain `assert` | `pyproject.toml`, `requirements.txt` (`pytest>=8.0.0`) | `make test-e2e` | None |
| Python deploy conformance & guardrail sentinels (`tests/deploy/`) | Native `pytest` + `tide` (`v0.1.1`, `TETHER_TIDE_BIN` or `PATH`) CLI | `pyproject.toml`, `requirements.txt`, `tide` validator binary | `make test-deploy` | None |
| Python release soak & repository hygiene (`tests/release/`) | Native `pytest` functions & plain `assert` | `pyproject.toml`, `requirements.txt` | `make test-release` | None |

## Gaori Mapping

Outer-layer Gaori wraps root `Makefile` targets via tracked `.gaori/tester.yaml` (`version: 2`); `Makefile` recipes never invoke `gaori`. Aggregate timeouts satisfy `timeout_sec(base) >= prepare + unit + int + e2e` (`1500 >= 300 + 300 + 300 + 600`) and `timeout_sec(release) >= base + deploy + test-release` (`4500 >= 1500 + 900 + 1800`).

| Gaori command ID | Handler | Output family | Parser | Timeout (s) |
| --- | --- | --- | --- | --- |
| `base` | `make test` | Mixed Make, Go Ginkgo, and Python pytest stages | `generic` | `1500` |
| `prepare` | `make test-prepare` | Auto-format (`gofmt -w`, `ruff format`), vet, lint, link/anchor, and diff checks | `generic` | `300` |
| `unit` | `make test-unit` | Ginkgo v2 (`./internal`) | `ginkgo` | `300` |
| `int` | `make test-int` | Ginkgo v2 (`./tests/integration`) | `ginkgo` | `300` |
| `e2e` | `make test-e2e` | Python `pytest` (`tests/e2e`) | `pytest` | `600` |
| `deploy` | `make test-deploy` | Python `pytest` (`tests/deploy`, wrapping `tide check --cli` & sentinels) | `pytest` | `900` |
| `test-release` | `make test-release` | Python `pytest` (`tests/release` soak & hygiene) | `pytest` | `1800` |
| `release` | `make release` | Clean-tree preflight, 3 verification tiers, and archive packaging | `generic` | `4500` |

## E2E Environment

`tests/e2e/`, `tests/deploy/`, and `tests/release/` share `tests/_support.py` to build `./cmd/tether` once per `pytest` session into an out-of-worktree `/tmp/tt-*` directory (`CGO_ENABLED=0` static builds for `deploy` and `release`) or honor `TETHER_TEST_INSTALLED_BINARY` identically across all three tiers (failing closed if the override path is missing or non-executable). Transient `< 103`-byte `TETHER_HOME` sandboxes are allocated under `/tmp`, bind ephemeral loopback HTTP ports (`127.0.0.1:0`), use synthetic fake `hc` / `herdr-app` / `tailscale` / `launchctl` binaries, restore write permissions (`chmod 0700`/`0600`) before deletion on pass, and preserve out-of-worktree scratch directories only on failure (emitting a single `preserved_scratch=<path>` diagnostic line) while leaving the Git worktree 100% clean (`AQTEST-011`). No live `~/.root-kernel/tether`, `~/.local/bin/tether`, `xyz.rootkernel.tether` LaunchAgent, Tailscale Funnel configuration, or live `herdr-core` sessions are ever touched.

## Language Diagnostics

- `scripts/run_prepared.py` verifies `mise ls --current --missing --json` returns `{}` with zero auto-installation before invoking `mise exec --`.
- `gofmt -w cmd internal skills tests` automatically applies canonical Go formatting during `test-prepare` (`make fmt` remains available as a standalone helper).
- `go vet ./cmd/... ./internal/... ./tests/...` statically checks all production, integration, and fake-binary packages.
- `-race` enables the Go race detector across all Ginkgo unit and integration suites on `darwin/arm64`.
- `ruff format` automatically applies canonical Python formatting and `ruff check --no-cache` lints scripts and test suites under `scripts/` and `tests/`.

## Legacy Waivers

None. `tether` uses canonical Ginkgo v2 + Gomega for Go unit/integration layers and native `pytest` for Python black-box E2E/deploy/release layers with zero `AQTEST-*` waivers.
