# Architecture Decision Records

This directory preserves **AS-IS** durable architecture decisions for Tether.

## Decision Index

| ID | Title | Status | Notes |
| --- | --- | --- | --- |
| [ADR-0001](0001-dual-uds-and-tailscale-funnel-remote-mcp-gateway.md) | Build Tether as a Dual Local-UDS and Loopback Streamable-HTTP Daemon Behind Tailscale Funnel | `Accepted` | Separates external Gemini Custom MCP (`:8443` Funnel -> `127.0.0.1:47502`) from `Gul` (`:443`), `airlock`, and `sorage`, while preserving `tide v0.1.0` `uds` service uniformity |
| [ADR-0002](0002-closed-oauth-pairing-dual-herdr-and-hybrid-aquarium.md) | Enforce Closed-by-Default OAuth 2.1 Pairing, Dual `herdr-tui`/`core` Isolation, Hybrid Aquarium Execution, and `0` Local STDIO MCP | `Accepted` | Locks `/oauth/authorize` outside 5-minute local `tether oauth pair` windows, protects `herdr-tui` focus/panes, guards roadmap `git commit`, and eliminates duplicate local STDIO MCP |
| [ADR-0003](0003-bounded-longpoll-rendezvous-room-over-readonly-mcp.md) | Implement Multi-Session Debates via 25-Second Bounded-Longpoll Rendezvous Rooms instead of `Sorage` `Consultation` | `Accepted` | Enables live multi-round Gemini ↔ Gemini and Gemini ↔ Host AI debates within active turns while keeping asynchronous messaging on native `sorage` Handoffs/Memos |

## Record Contract

Every ADR states its status (`Accepted`, `Superseded`, `Deprecated`, or `Rejected`), context, decision, rejected alternatives, and consequences. Proposed decisions stay in roadmap dossiers until accepted.
