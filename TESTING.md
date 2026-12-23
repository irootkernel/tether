# Testing

## Contract

Contract: aquarium-test-contract/v1
Profile: make

The root `Makefile` is the sole top-level test orchestration authority across Go and Python layers. It declares `.NOTPARALLEL:` so top-level stages run serially (`prepare -> unit -> int -> e2e`) without overlap under `make -j`, while leaf runners parallelize safely across isolated temporary state directories and ephemeral loopback ports.

Automated tests verify CLI/`TIDE-1` wire contracts, UDS permissions (`0700`/`0600`) and same-UID peer checks, closed-by-default OAuth 2.1 (`PKCE S256`) pairing leases and stable Refresh Token refresh flows, Streamable HTTP (`POST /mcp`) 12-tool dispatch and `readOnlyHint` annotations, 2-tier `workspace_roots` `realpath` containment and roadmap `git commit` gate enforcement, dual `herdr-tui` / `herdr-core` (`hc`) ownership isolation, Aquarium skill live loading, and 25-second bounded-longpoll Rendezvous `room` ping-pong semantics. Tests never assert quantitative wall-clock thresholds (`AQTEST-013`), never match prose in `docs/` or `README*.md` (`AQTEST-014`), and never touch the host's live `~/.root-kernel/tether` home, Tailscale Funnel state, or live `herdr` sessions.

## Canonical Commands

- Everyday complete serial gate: `make test`
- Read-only static & structural preparation: `make test-prepare`
- Pure in-memory Go unit tests: `make test-unit`
- Local UDS, ephemeral loopback HTTP, & fake-`herdr`/`hc` Go integration tests: `make test-int`
- Black-box CLI & daemon lifecycle Python E2E tests: `make test-e2e`
- Heavy / cross-binary deploy-tier gate (disjoint from `make test`): `make test-deploy`
- Local binary build helper (outside test stages): `make build`

`Makefile` exports non-interactive, zero-auto-install, and offline environment guards (`MISE_AUTO_INSTALL=0`, `MISE_EXEC_AUTO_INSTALL=0`, `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`, `GOFLAGS=-mod=readonly`, `GIT_TERMINAL_PROMPT=0`, `GIT_ALLOW_PROTOCOL=file`, `GIT_PAGER=cat`, `PAGER=cat`, `PYTEST_DISABLE_PLUGIN_AUTOLOAD=1`, `TETHER_IGNORE_LOCAL_CONFIG=1`, and empty `PYTEST_ADDOPTS`).

## Stage Mapping

| Stage | Boundary & Ownership |
| --- | --- |
| `test-prepare` | Read-only `gofmt -l` formatting check, `go vet ./...`, full-repository Markdown relative-link and `#heading-anchor` reachability (`scripts/check_markdown_links.py`), Python harness lint/format check, conditional `seachart check`, and `git --no-pager diff --check`. |
| `test-unit` | Pure in-memory Go unit suites (`./internal/...`) covering `TIDE-CLI` option parsing, `tide-tree-sha256/v1` golden vectors, OAuth 2.1 `PKCE S256` & 5-minute pairing window state transitions over injected `Clock`, 2-tier `workspace_roots` + alias resolution, `task-commit` command guard classification, `herdr-tui`/`core` ownership-ledger rules, and `room` bounded-longpoll / `max_rounds` state machines with zero sockets or subprocesses (`AQTEST-004`). |
| `test-int` | Local-boundary Go integration suites (`./tests/integration/...` and `./cmd/...`) exercising `< 103`-byte UDS sockets (`0700` dir, `0600` `tether.sock`, `LOCAL_PEERCRED`), `127.0.0.1:0` Streamable HTTP MCP + OAuth 2.1 handshakes, real filesystem atomic edits and `term_exec` runs inside temp workspaces, 1x-compiled parameterized fake `herdr` and fake `hc` binaries (`TETHER_HERDR_BIN`, `TETHER_HC_BIN`), and concurrent multi-party `room` exchanges across MCP HTTP and UDS CLI clients (`AQTEST-005`). |
| `test-e2e` | Black-box Python `pytest` suites (`tests/e2e/`) compiling `./cmd/tether` once per session (or honoring `TETHER_TEST_INSTALLED_BINARY`) and testing `tether version` (bare-SemVer `--json` and 6-surface `--contract --json` in neutral `/tmp`), `tether doctor` (`service_state: "stopped"` vs `"running"`), `tether config <show|init|reset>`, `tether clean` (`global` scope), `tether daemon`, `tether oauth`, and `tether room` against isolated `TETHER_HOME` roots (`AQTEST-006`). |
| `test-deploy` | Disjoint heavy/compatibility deploy-tier gate compiling an out-of-worktree static `CGO_ENABLED=0` `tether` binary, running neutral-`/tmp` `tide.contract/v1` and zero-write `doctor` binary probes, executing `TMPDIR=/tmp tide check <bin> --cli --source-root .` when system `tide` (`v0.1.0`) is installed, running the 8-room concurrent MCP ↔ UDS Rendezvous `room` `-race` stress suite, and running `test-e2e` against `TETHER_TEST_INSTALLED_BINARY` (`AQTEST-007`). |

All transient UDS test roots use short paths (`< 103`-byte macOS `sun_path` limit), clean up on pass, and preserve out-of-worktree diagnostic directories only on failure (`AQTEST-011`).

## Test Frameworks

| Language and layer | Framework | Dependency evidence | Command | Waiver |
| --- | --- | --- | --- | --- |
| Go unit (`internal/...`) | Ginkgo v2 + Gomega (`-race`, fallback `go test -race` on bootstrap stub before `EPIC-001` pins Ginkgo/Gomega) | `go.mod` (`go 1.27.5`), pinned `ginkgo/v2` & `gomega` in `EPIC-001` | `make test-unit` | None |
| Go integration (`tests/integration/...`, `cmd/...`) | Ginkgo v2 + Gomega (`-race`) | `go.mod` (`go 1.27.5`) | `make test-int` | None |
| Python black-box CLI & daemon E2E (`tests/e2e/`) | Native `pytest` functions & plain `assert` | `pyproject.toml`, `requirements.txt` | `make test-e2e` | None |

## Gaori Mapping

Outer-layer Gaori wraps root `Makefile` targets via `.gaori/tester.yaml` (`version: 2`); `Makefile` recipes never invoke `gaori` directly. Aggregate timeouts satisfy `timeout_sec(full) >= prepare + unit + int + e2e` (`1500 >= 300 + 300 + 300 + 600`).

| Gaori command ID | Handler | Output family | Parser | Timeout (s) |
| --- | --- | --- | --- | --- |
| `full` | `make test` | Mixed Make, Go, and Python stages | `generic` | `1500` |
| `prepare` | `make test-prepare` | Static format, vet, and link checks | `generic` | `300` |
| `unit` | `make test-unit` | Ginkgo v2 (`internal/...`) | `ginkgo` | `300` |
| `int` | `make test-int` | Ginkgo v2 (`tests/integration/...`) | `ginkgo` | `300` |
| `e2e` | `make test-e2e` | Python `pytest` (`tests/e2e`) | `pytest` | `600` |
| `deploy` | `make test-deploy` | System-installed `tide check` & `herdr`/`hc` compatibility | `generic` | `900` |

## E2E Environment

`tests/e2e/` builds `./cmd/tether` once per `pytest` session (or uses `TETHER_TEST_INSTALLED_BINARY`), allocates short `< 103`-byte temporary `TETHER_HOME` directories under `/tmp`, binds ephemeral loopback HTTP ports (`127.0.0.1:0`), and spawns isolated daemon instances bound only to synthetic fake `herdr` / `hc` fixtures. No user-global `~/.root-kernel/tether`, LaunchAgents, Tailscale Funnel settings, or live `herdr` multiplexers are touched.

## Language Diagnostics

- `gofmt -l cmd internal` enforces canonical Go formatting in `test-prepare` without mutating tracked files.
- `go vet ./...` and `.golangci.yml` linters check static Go correctness.
- `-race` enables the Go race detector across concurrent HTTP MCP, UDS CLI, OAuth pairing, and Rendezvous `room` suites on `darwin/arm64`.
- `ruff format --check` and `ruff check` validate Python helper and E2E scripts under `scripts/` and `tests/`.

## Legacy Waivers

None. As a greenfield repository, `tether` carries zero `AQTEST-*` legacy waivers.
