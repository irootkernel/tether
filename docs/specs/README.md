# Specifications

This directory owns the **AS-IS** maintainer-facing specifications for Tether's `tide v0.1.0` (`tide.contract/v1`) contracts, CLI/daemon/config surfaces, Tailscale Funnel + OAuth 2.1 (`PKCE S256`) & 12-tool Streamable HTTP MCP catalog, 2-tier workspace + dual `herdr-tui`/`herdr-core` + Aquarium hybrid bridge, and Rendezvous `room` multi-session debate protocol.

## Bootstrap Status Note

At initial repository bootstrap (`v0.1.0 - Unreleased`), only the walking-skeleton CLI entrypoint (`cmd/tether`) and repository verification harness (`Makefile`, `scripts/check_markdown_links.py`) are executable; full daemon, OAuth 2.1, Streamable HTTP MCP, workspace/`herdr`/Aquarium adapters, and Rendezvous `room` brokers are scheduled in [`docs/roadmap/README.md`](../roadmap/README.md) (`EPIC-001`–`EPIC-005`) and frozen here as the self-contained authoritative contracts for `v0.1.0` delivery.

## Detailed Specifications

| Document | Scope |
| --- | --- |
| [`tide v0.1.0` & Aquarium TO-BE wire reference](tide-and-aquarium-tobe.md) | System-installed `tide` (`v0.1.0`) `tide check --cli` validation probes, complete `tide.contract/v1` (`"tide_version": "1.0"`, `0` local STDIO MCP, `uds` service), `tide.doctor/v1`, `tide.error/v1`, and `tide-tree-sha256/v1` byte framing + 4 official golden vectors |
| [CLI, daemon, and config contract](cli-daemon-and-config-contract.md) | `TIDE-CLI` command/output grammar (`version`, `doctor`, `config show\|init\|reset`, `clean`, `daemon run\|start\|stop\|restart\|status`, `oauth`, `room`), `< 103`-byte `TETHER_HOME` rules, strict flat `config.yaml`, and `tether.envelope/v1` |
| [OAuth 2.1, Tailscale Funnel, and 12-tool MCP catalog](oauth-funnel-and-mcp-tools.md) | Tailscale Funnel (`:8443` -> `127.0.0.1:47502`), `/.well-known/oauth-authorization-server`, `PKCE S256`, closed-by-default 5-minute `tether oauth pair` lease, non-rotating Refresh Tokens, Streamable HTTP `POST /mcp`, and the 12 MCP tool schemas/annotations |
| [Workspace, dual `herdr`, and Aquarium bridge](workspace-herdr-and-aquarium-bridge.md) | Two-tier `workspace_roots` `realpath` containment + project alias discovery, login-PATH `term_exec` + `task-commit` guard, dual `herdr-tui` (default) / `herdr-core` (`hc`) ownership isolation, `aquarium_load` hybrid execution, Gemini router skill template, and `sorage` CLI usage |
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
| Dual `herdr-tui` and `herdr-core` (`hc`) adapters and ownership ledger | [`internal/herdr/`](../../internal/herdr/) |
| Rendezvous `room` broker across MCP and local UDS CLI | [`internal/room/`](../../internal/room/) |
| `tide.contract/v1` wire envelopes and `tide-tree-sha256/v1` skill digest | [`internal/tide/`](../../internal/tide/) |
| Paired Agent Skill instructions and operator references | [`skills/use-tether/SKILL.md`](../../skills/use-tether/SKILL.md) and [`skills/use-tether/references/`](../../skills/use-tether/references/) |
| Executable test stages and Gaori command mapping | [`Makefile`](../../Makefile), [`TESTING.md`](../../TESTING.md), and [`.gaori/tester.yaml`](../../.gaori/tester.yaml) |
