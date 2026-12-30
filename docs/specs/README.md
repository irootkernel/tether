# Specifications

This directory owns the **AS-IS** maintainer-facing specifications for Tether's `tide v0.1.1` (`tide.contract/v1`, `ADR-0006` `surfaces.cli`) contracts, CLI/daemon/config surfaces, Tailscale Funnel + OAuth 2.1 (`PKCE S256`) & 12-tool Streamable HTTP MCP catalog, 2-tier workspace + single `herdr-core` + Aquarium/5-Mode `Sorage` hybrid bridge, and Rendezvous `room` multi-session debate protocol.

## Bootstrap Status Note

All delivery epics (`EPIC-001`–`EPIC-009` in [`docs/roadmap/README.md`](../roadmap/README.md)) and `EPIC-000` `TASK-040` (`tide v0.1.1` contract alignment) are implemented and verified across `cmd/tether`, `internal/*`, and `skills/use-tether`.

## Detailed Specifications

| Document | Scope |
| --- | --- |
| [`tide v0.1.1` & Aquarium TO-BE wire reference](tide-and-aquarium-tobe.md) | `tide` (`v0.1.1`, via `TETHER_TIDE_BIN` or `PATH`) `tide check --cli` validation probes, complete 7-surface `tide.contract/v1` (`"tide_version": "1.0"`, `ADR-0006` `surfaces.cli`, `0` local STDIO MCP, `uds` service), `tide.doctor/v1`, `tide.error/v1`, and `tide-tree-sha256/v1` byte framing + 4 official golden vectors |
| [CLI, daemon, and config contract](cli-daemon-and-config-contract.md) | `TIDE-CLI` command/output grammar (`version`, `doctor`, `config show\|init\|reset`, `clean`, `daemon run\|start\|stop\|restart\|status\|install\|uninstall`, `oauth`, `room`), `< 103`-byte `TETHER_HOME` rules, strict flat `config.yaml`, and `tether.envelope/v1` |
| [OAuth 2.1, Tailscale Funnel, and 12-tool MCP catalog](oauth-funnel-and-mcp-tools.md) | Tailscale Funnel (`:8443` -> `127.0.0.1:47502`), `/.well-known/oauth-authorization-server`, `PKCE S256`, closed-by-default 10-minute (`<= 600s`) `tether oauth pair` lease, non-rotating Refresh Tokens, Streamable HTTP `POST /mcp`, and the 12 MCP tool schemas/annotations |
| [Workspace, `herdr-core`, and Aquarium bridge](workspace-herdr-and-aquarium-bridge.md) | Two-tier `workspace_roots` `realpath` containment + project alias discovery, login-PATH (`~/go/bin`) `term_exec` + `task-commit` guard, single `herdr-core` (`hc 0.1.23+`) ownership isolation & `airlock.sock` guard, `aquarium_load` 5-Mode execution, Gemini router skill template, and `sorage` CLI usage |
| [Rendezvous `room` debate protocol](rendezvous-room-protocol.md) | Multi-session Gemini ↔ Gemini and Gemini ↔ Host AI (`tether room` UDS CLI) state machine, 25-second bounded-longpoll heartbeats, `max_rounds` caps, sequence fencing, and idempotent retries |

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
