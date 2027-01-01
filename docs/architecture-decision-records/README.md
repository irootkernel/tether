# Architecture Decision Records

This directory preserves **AS-IS** durable architecture decisions for Tether.

## Decision Index

| ID | Title | Status | Notes |
| --- | --- | --- | --- |
| [ADR-0001](0001-dual-uds-and-tailscale-funnel-remote-mcp-gateway.md) | Build Tether as a Dual Local-UDS and Loopback Streamable-HTTP Daemon Behind Tailscale Funnel | `Accepted` | Separates external Gemini Custom MCP (`:8443` Funnel -> `127.0.0.1:47502`) from `Gul` (`:443`), `airlock`, and `sorage`, while preserving `tide v0.1.0` `uds` service uniformity |
| [ADR-0002](0002-closed-oauth-pairing-dual-herdr-and-hybrid-aquarium.md) | Enforce Closed-by-Default OAuth 2.1 Pairing, Dual `herdr-tui`/`core` Isolation, Hybrid Aquarium Execution, and `0` Local STDIO MCP | `Partially Superseded` | Locks `/oauth/authorize` outside 10-minute (`<= 600s`) local `tether oauth pair` windows, guards roadmap `git commit`, and eliminates duplicate local STDIO MCP; dual-`herdr` clause superseded by `ADR-0004` |
| [ADR-0003](0003-bounded-longpoll-rendezvous-room-over-readonly-mcp.md) | Implement Multi-Session Debates via 25-Second Bounded-Longpoll Rendezvous Rooms instead of `Sorage` `Consultation` | `Accepted` | Enables live multi-round Gemini ↔ Gemini and Gemini ↔ Host AI debates within active turns while keeping asynchronous messaging on native `sorage` Handoffs/Memos |
| [ADR-0004](0004-single-herdr-core-c-prefix-and-sorage-orchestration.md) | Standardize on Single `herdr-core` (`hc`), `[C]` Dual Naming, Airlock Guard, and 5-Mode `Sorage` Orchestration | `Accepted` | Retires `herdr-tui` and ownership ledger, adds non-starting `AF_UNIX` probe, `[C]` / `c-` dual naming with non-focus `Herdr.app` adoption, label-only visibility, `airlock.sock` `TAKEOVER_LOCKED` guard, `~/go/bin` `PATH`, Gaori-first Mode 1 (`<= 25s`), and 5-Mode `Sorage` with two-tier provenance |
| [ADR-0005](0005-windows-native-adapters-and-two-track-mcp-profiles.md) | Deliver Windows Native OS Adapters (`CGO_ENABLED=0`) and Two-Track `Standalone` vs `Aquarium` MCP Profiles | `Accepted` | Isolates `darwin`/`windows` OS adapters (`CGO_ENABLED=0`, zero WSL2, zero Session-0 SCM), adds Windows Named Pipe SDDL/SQOS/owner-SID IPC, NTFS Protected DACLs, `LockFileEx`, Job Object `pwsh.exe`, `GetFinalPathNameByHandleW` junction containment, Task Scheduler `\RootKernel\Tether`, Win32 Console VT, multi-target `.tar.gz`/`.zip`/`.exe` packaging, and deterministic 11-tool `Standalone` vs 12-tool `Aquarium` MCP profiles |

## Record Contract

Every ADR states its status (`Accepted`, `Superseded`, `Deprecated`, or `Rejected`), context, decision, rejected alternatives, and consequences. Proposed decisions stay in roadmap dossiers until accepted.
