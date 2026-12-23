# ADR-0001: Build Tether as a Dual Local-UDS and Loopback Streamable-HTTP Daemon Behind Tailscale Funnel

- **Status:** `Accepted`
- **Date:** `2026-12-24`

## Context

Gemini Web (`gemini.google.com`), Gemini Mobile, and Gemini Desktop Custom Connected Apps (`+ Custom`) require a publicly reachable `https://` Remote MCP endpoint speaking **Streamable HTTP** (`POST /mcp`) with OAuth 2.1 (`PKCE S256`) and disallow multiple MCP servers sharing different URL paths on the same hostname. Meanwhile, on the developer's Apple Silicon Mac:
- `airlock` (`ADR-0001`, `ADR-0002`) is a strictly `0-MCP`, zero-TCP local UDS bridge between `Gul` and `herdr` for human step-up takeover;
- `sorage` (`SEC-001`, `SEC-013`) forbids public tunnel exposure of its single-OS-user broker daemon; and
- `Gul` occupies the primary Cockpit gateway role (`:443` on Tailscale).

## Decision

1. Build `tether` in Go (`1.27.1+`) as an independent infrastructure daemon under `${TETHER_HOME:-${ROOT_KERNEL_HOME:-~/.root-kernel}/tether}` (`mode 0700`).
2. Bind two strictly local listeners inside `tether daemon run`:
   - **Local UDS (`<TETHER_HOME>/run/tether.sock`, `mode 0600`, `<= 103` bytes, `LOCAL_PEERCRED` same-UID check):** Serves local `tether daemon status`, `tether oauth pair`, and host-agent `tether room` CLI calls, and satisfies `tide v0.1.0` `surfaces.service: {"supported": true, "transport": "uds"}`.
   - **Loopback HTTP (`127.0.0.1:47502`, never `0.0.0.0`):** Serves OAuth 2.1 metadata/token routes and Streamable HTTP `POST /mcp` behind a dedicated **Tailscale Funnel** port (`8443` or `10000`, e.g., `https://<node>.<tailnet>.ts.net:8443/mcp`), avoiding any collision with `Gul` on `:443`.

## Rejected Alternatives

- **Extend `airlock` to expose TCP/HTTPS and MCP tools:** Rejected because it violates `airlock` `ADR-0001`/`ADR-0002`, breaks `Gul D53` local UDS isolation, and conflates human `stepup.key` PTY takeover with LLM workspace/terminal tool execution.
- **Expose `sorage` daemon directly over Tailscale Funnel:** Rejected because public tunnel exposure violates `sorage` `SEC-001` and `SEC-013`, and `sorage` provides messaging/artifacts rather than host terminal or `herdr` execution.
- **Use `tailscale serve` (Tailnet-only) without Funnel:** Rejected because Google's Gemini cloud backend connects from Google-managed egress outside the user's private Tailnet.

## Consequences

- `tether`, `airlock`, `Gul`, and `sorage` retain clean, non-overlapping security boundaries and independent release cycles.
- Operators can sever external Gemini access instantaneously by stopping `tether` (`tether daemon stop`) or turning off Tailscale Funnel on `:8443` without affecting `Gul` or running `herdr` sessions.
