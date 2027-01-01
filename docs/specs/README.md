# Specifications

This directory owns the **AS-IS** maintainer-facing specifications for Tether's `tide v0.1.1` (`tide.contract/v1`, `ADR-0006` `surfaces.cli`) contracts, cross-platform macOS & Windows native CLI/daemon/config surfaces, Tailscale Funnel + OAuth 2.1 (`PKCE S256`) & two-track `Standalone` (11-tool) / `Aquarium` (12-tool) Streamable HTTP MCP catalog, 2-tier workspace + single `herdr-core` + Aquarium/5-Mode `Sorage` hybrid bridge, and Rendezvous `room` multi-session debate protocol.

## Bootstrap Status Note

Delivery epics (`EPIC-001`–`EPIC-009`), `EPIC-000` `TASK-040` (`tide v0.1.1` contract alignment), and `EPIC-010` Windows native adapters, two-track `Standalone` / `Aquarium` MCP profiles, and multi-target packaging are implemented across `cmd/tether`, `internal/*`, `scripts/package_release.py`, and `skills/use-tether`.

## Detailed Specifications

| Document | Scope |
| --- | --- |
| [`tide v0.1.1` & Aquarium TO-BE wire reference](tide-and-aquarium-tobe.md) | `tide` (`v0.1.1`, via `TETHER_TIDE_BIN` or `PATH`) `tide check --cli` validation probes, complete 7-surface `tide.contract/v1` (`"tide_version": "1.0"`, `ADR-0006` `surfaces.cli`, `0` local STDIO MCP, `uds` service), `tide.doctor/v1`, `tide.error/v1`, and `tide-tree-sha256/v1` byte framing + 4 official golden vectors |
| [CLI, daemon, and config contract](cli-daemon-and-config-contract.md) | `TIDE-CLI` command/output grammar (`init` with `--no-autostart`/`--no-launchd`, `version`, `doctor`, `config show\|init\|reset`, `clean`, `daemon run\|start\|stop\|restart\|status\|install\|uninstall`, `oauth`, `room`), macOS `< 103`-byte UDS / Windows Named Pipe & NTFS Protected DACL rules, Task Scheduler `\RootKernel\Tether`, strict flat `config.yaml`, and `tether.envelope/v1` |
| [OAuth 2.1, Tailscale Funnel, and 12-tool MCP catalog](oauth-funnel-and-mcp-tools.md) | Tailscale Funnel (`:8443` -> `127.0.0.1:47502`), `/.well-known/oauth-authorization-server`, `PKCE S256`, closed-by-default 10-minute (`<= 600s`) `tether oauth pair` lease, non-rotating Refresh Tokens, Streamable HTTP `POST /mcp`, and deterministic two-track `Standalone` (11-tool) vs `Aquarium` (12-tool) MCP catalogs |
| [Workspace, `herdr-core`, and Aquarium bridge](workspace-herdr-and-aquarium-bridge.md) | Two-tier `workspace_roots` `realpath` / `GetFinalPathNameByHandleW` junction containment + project alias discovery, macOS `/bin/zsh` & Windows Job-Object `pwsh.exe` `term_exec` + POSIX/PowerShell commit guards, single `herdr-core` (`hc 0.1.23+`) Named Pipe/`AF_UNIX` probe & `airlock` guard, `aquarium_load` 5-Mode execution, and Gemini router templates |
| [Rendezvous `room` debate protocol](rendezvous-room-protocol.md) | Multi-session Gemini ↔ Gemini and Gemini ↔ Host AI (`tether room` local UDS / Named Pipe CLI) state machine, 25-second bounded-longpoll heartbeats, `max_rounds` caps, sequence fencing, and idempotent retries |

## Exact Authorities

| Domain | Exact authority |
| --- | --- |
| Process entrypoint and exit status propagation | [`cmd/tether/`](../../cmd/tether/) and [`internal/cli/`](../../internal/cli/) |
| `~/.root-kernel/tether` home layout and `config.yaml` loader | [`internal/config/`](../../internal/config/) |
| Foreground/background daemon supervision, `flock`, UDS, and loopback HTTP | [`internal/daemon/`](../../internal/daemon/) |
| Single-owner OAuth 2.1 (`PKCE S256`), pairing leases, and `0600` audit logs | [`internal/oauth/`](../../internal/oauth/) |
| Streamable HTTP `POST /mcp` JSON-RPC server and 12-tool catalog | [`internal/mcp/`](../../internal/mcp/) |
| Two-tier workspace containment, `term_exec`, `task-commit` guard, and `aquarium_load` | [`internal/workspace/`](../../internal/workspace/) |
| Single `herdr-core` (`hc 0.1.23+`) adapter, non-starting probe, `[C]` naming, and `airlock.sock` guard | [`internal/herdr/`](../../internal/herdr/) |
| Rendezvous `room` broker across MCP and local UDS CLI | [`internal/room/`](../../internal/room/) |
| `tide.contract/v1` wire envelopes and `tide-tree-sha256/v1` skill digest | [`internal/tide/`](../../internal/tide/) |
| Paired Agent Skill instructions and operator references | [`skills/use-tether/SKILL.md`](../../skills/use-tether/SKILL.md) and [`skills/use-tether/references/`](../../skills/use-tether/references/) |
| Executable test stages and Gaori command mapping | [`Makefile`](../../Makefile), [`TESTING.md`](../../TESTING.md), and [`.gaori/tester.yaml`](../../.gaori/tester.yaml) |
