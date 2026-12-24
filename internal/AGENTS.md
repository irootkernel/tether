# Core Daemon, OAuth, MCP, Herdr, and Room Packages Guidance (`internal/`)

This directory guide covers Tether's internal Go packages (`app`, `domain`, `cli`, `config`, `daemon`, `oauth`, `mcp`, `workspace`, `herdr`, `room`, `tide`). Repository-wide workflow, approval, commit-attribution, and release rules remain in root [`AGENTS.md`](../AGENTS.md).

## Package-to-Canonical-Document Map

| Package under `internal/` | Responsibility | Canonical Authorities |
| --- | --- | --- |
| `app/` | Clean Architecture composition root (`BuildDaemonHooks`, `Run`) and UDS room adapter (`room_uds.go`) wiring domain services to transports and CLI | [Architecture](../docs/architecture/README.md#package-responsibilities) |
| `domain/` | Zero-transport domain errors (`*domain.Error`), narrow inward ports (`WorkspacePort`), and process environment scrubbing | [Architecture](../docs/architecture/README.md#package-responsibilities) |
| `cli/` | `TIDE-CLI` option-position argument parsing and human/JSON rendering for `version`, `doctor`, `config`, `clean`, `daemon`, `oauth`, and `room` | [CLI, daemon, and config contract](../docs/specs/cli-daemon-and-config-contract.md), [TIDE v1.0 wire reference](../docs/specs/tide-and-aquarium-tobe.md) |
| `config/` | `${TETHER_HOME:-${ROOT_KERNEL_HOME:-~/.root-kernel}/tether}` resolution, `< 103`-byte UDS `sun_path` validation, and strict flat `config.yaml` loader (`show`/`init`/`reset`) | [CLI, daemon, and config contract](../docs/specs/cli-daemon-and-config-contract.md), [Operations](../docs/ops/README.md) |
| `daemon/` | Foreground/background daemon supervision, `flock` lockfile/PID hygiene, `AQUARIUM_CONTEXT` stripping, dual listener orchestration (`run/tether.sock` `0600` UDS + `127.0.0.1:47502` loopback HTTP), and graceful drain | [CLI, daemon, and config contract](../docs/specs/cli-daemon-and-config-contract.md#3-tether-subcommands-and-tetherenvelopev1), [Daemon runbook](../docs/ops/daemon-funnel-and-oauth-runbook.md) |
| `oauth/` | Closed-by-default single-owner OAuth 2.1 (`PKCE S256`) split across stat-cached `store.go`, pure `service.go`, `http_adapter.go`, and `0600` `audit.go` | [OAuth, Tailscale Funnel, and MCP tools](../docs/specs/oauth-funnel-and-mcp-tools.md), [ADR-0002](../docs/architecture-decision-records/0002-closed-oauth-pairing-dual-herdr-and-hybrid-aquarium.md) |
| `mcp/` | Streamable HTTP (`POST /mcp`) JSON-RPC handler (`2025-06-18` / `2025-11-25`), Bearer verification, 12-tool schema catalog, and `tools_adapter.go` | [OAuth, Tailscale Funnel, and MCP tools](../docs/specs/oauth-funnel-and-mcp-tools.md) |
| `workspace/` | Transport-free 2-tier `workspace_roots` `realpath` containment + TTL-cached zero-subprocess alias discovery, atomic `fs_edit`, login-shell/`mise` `term_exec`, `task-commit` guard, and `aquarium_load` | [Workspace, Herdr, and Aquarium bridge](../docs/specs/workspace-herdr-and-aquarium-bridge.md) |
| `herdr/` | Transport-free multi-session `herdr-tui` (`0.9.5+`, `--no-focus`, `<session>/<pane_id>` stat-cached ledger + 1-subprocess owned fast-path) and Herdr Desktop `herdr-core` (`hc 0.1.20+`, `--label owner=tether`, `HC_SESSION` routing) runtime adapters with `runtime: "all"` unified discovery and `HERDR_SESSION_REQUIRED` ambiguity guards | [Workspace, Herdr, and Aquarium bridge](../docs/specs/workspace-herdr-and-aquarium-bridge.md#3-dual-herdr-tui-default-and-herdr-core-hc-runtime-contract-internalherdr) |
| `room/` | Transport-free Go channel-backed Rendezvous multi-session debate broker (`model.go`, out-of-lock `store.go`, `broker.go` with bounded concluded-room eviction) | [Rendezvous room protocol](../docs/specs/rendezvous-room-protocol.md), [ADR-0003](../docs/architecture-decision-records/0003-bounded-longpoll-rendezvous-room-over-readonly-mcp.md) |
| `tide/` | `tide.contract/v1`, `tide.doctor/v1` (`service_state`), `tide.error/v1`, minimal raw-UTF-8 `QuoteJSON`, and build-embedded `tide-tree-sha256/v1` skill digest | [TIDE v1.0 wire reference](../docs/specs/tide-and-aquarium-tobe.md) |

## Local Working Rules

- **Strict inward Clean Architecture dependency rule:** Keep `internal/domain`, `internal/workspace`, `internal/herdr`, and `internal/room` free of `net/http`, `internal/mcp`, and `internal/cli` imports; wire transport adapters in `internal/mcp`, `internal/oauth`, and `internal/app`.
- **Inject narrow `Clock` and runtime ports (`AQTEST-004`, `AQTEST-013`):** Never use `time.Sleep` to test 5-minute OAuth pairing window expiry or 25-second `room` long-poll heartbeats; drive deterministic transitions through an injected `Clock` / timer port.
- **Defense-in-depth invariance:** Never bind non-loopback TCP interfaces, never rotate Refresh Tokens on `/oauth/token` refresh, never omit explicit `pane_id`/`workspace_id` or `--no-focus` on `herdr-tui` mutations, and never bypass the roadmap `git commit` guard outside an authorized `AQUARIUM_COMMIT_GATE=task-commit-v1` flow.
