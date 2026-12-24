# Architecture

Tether is a standalone Mac-local infrastructure daemon and CLI (`tether`, Go `1.27.1+`, `0` local STDIO MCP) paired with `skills/use-tether`. It provides a secure, No-sandbox remote control cable connecting **Gemini Web, Desktop, and Mobile** (via Custom Connected Apps / Remote MCP over Tailscale Funnel) to the live macOS host environment, dual **`herdr-tui` / `herdr-core` (`hc`)** terminal multiplexers, **Aquarium** skills, **`sorage`** asynchronous messaging, and **Rendezvous `room`** multi-session debates.

## Core Architectural Topology

```text
[Gemini Web / Desktop / Mobile (+ Custom MCP)]
        |  HTTPS: https://<node>.<tailnet>.ts.net:8443/mcp (Tailscale Funnel, disjoint from Gul :443)
        |  Auth: Closed-by-default OAuth 2.1 (PKCE S256, <= 300s local `tether oauth pair`, stable Refresh Token)
        v
[Loopback Listener: 127.0.0.1:47502] -----> [Tether Daemon (`tether daemon run`)] <----- [Local UDS: run/tether.sock (0600, LOCAL_PEERCRED)]
                                              |  1. Two-tier `workspace_roots` + alias containment (`fs_*`, `term_exec` + `task-commit` guard)
                                              |  2. Live Aquarium skill loader (`aquarium_load`) & host `sorage` CLI compatibility
                                              |  3. Dual `herdr-tui` (default, `--no-focus`, ownership ledger) & `herdr-core` (`hc`, `owner=tether`)
                                              |  4. Rendezvous `room` broker (25s bounded-longpoll, `max_rounds`, `readOnlyHint: true`)
                                              v
                     [Real macOS Host Session (`mise`, Git, `sorage`, `herdr-tui`, `herdr-core`)]
```

1. **Dual Transport Isolation (`ADR-0001`):**
   - **External Remote MCP path:** Binds strictly to loopback `127.0.0.1:47502` behind a dedicated Tailscale Funnel port (`8443` or `10000`, never colliding with `Gul` on `:443` and never binding `0.0.0.0`). Every `/mcp` request requires an OAuth 2.1 Bearer token.
   - **Local host CLI / AI path:** Binds `<TETHER_HOME>/run/tether.sock` (`mode 0600`, `<= 103`-byte `sun_path`, kernel `LOCAL_PEERCRED` same-UID verification) so local `tether daemon status`, `tether oauth pair`, and host-agent `tether room` calls require zero network ports or Bearer tokens on the Mac.
2. **Closed-by-Default OAuth 2.1 Pairing & Zero Local STDIO MCP (`ADR-0002`):**
   - `/oauth/authorize` refuses all external traffic (`403 PAIRING_WINDOW_CLOSED`) unless unlocked for `<= 300s` by `tether oauth pair` on the local Mac. Refresh Tokens remain non-rotating across refreshes so Gemini never triggers repeated re-linking prompts.
   - `tide.contract/v1` declares `surfaces.mcp.supported: false` so the four local coding harnesses (`agy`, Claude Code, Codex, ZCode) incur zero duplicate STDIO MCP prompt overhead.
3. **Dual `herdr` Non-Invasive Lifecycle & Hybrid Aquarium Bridge (`ADR-0002`):**
   - Defaults to `herdr-tui` (`--no-focus`, explicit `pane_id`/`workspace_id`, `HERDR_PANE_ID`/`HERDR_TAB_ID` scrubbing, and an ownership ledger blocking accidental edits/closures of user panes) while allowing per-call switching to `herdr-core` (`hc`, `--label owner=tether`). Restarting `tether` never kills `herdr` or `hc` panes.
   - Loads live host Aquarium `SKILL.md` / `references/*.md` (`aquarium_load`), guards roadmap `git commit` inside `term_exec`, executes lightweight design/diagnosis skills directly, delegates long-running handlers (`task-handler`, `epic-handler`, `epic-squad`) to `herdr` panes, and invokes host `sorage` CLI directly for asynchronous Handoffs and Project Memos without adding a `Consultation` domain to `sorage`.
4. **Rendezvous `Room` Multi-Session Broker (`ADR-0003`):**
   - Bridges Gemini ↔ Gemini and Gemini ↔ host AI (`$use-tether` CLI) debates using 25-second bounded-longpoll heartbeats (`status: "peer_thinking"`), `readOnlyHint: true` turn progression, and `max_rounds` ceilings.

## Package Responsibilities

| Package / Directory | Responsibility |
| --- | --- |
| [`cmd/tether/`](../../cmd/tether/) | Thin `main` entrypoint binding `os.Args`, stdio streams, and `0`/`1`/`2` exit status into `internal/app` |
| [`internal/app/`](../../internal/app/) | Clean Architecture composition root wiring domain services (`workspace`, `herdr`, `room`, `oauth`) into MCP, UDS (`/v1/room/*`, `/v1/oauth/*`), loopback HTTP, and `internal/cli` |
| [`internal/domain/`](../../internal/domain/) | Transport-neutral core errors (`*domain.Error`), inward ports (`WorkspacePort`), and process environment scrubbing |
| [`internal/cli/`](../../internal/cli/) | `TIDE-CLI` parser and human/JSON formatters for `version`, `doctor`, `config`, `clean`, `daemon`, `oauth`, and `room` |
| [`internal/config/`](../../internal/config/) | `TETHER_HOME` / `ROOT_KERNEL_HOME` resolution, `< 103`-byte `sun_path` validation, and strict flat `config.yaml` helper |
| [`internal/daemon/`](../../internal/daemon/) | Foreground/background supervision, `flock` lock/PID hygiene, `AQUARIUM_CONTEXT` stripping, and dual UDS + loopback HTTP lifecycles |
| [`internal/oauth/`](../../internal/oauth/) | Closed-by-default single-owner OAuth 2.1 (`PKCE S256`) split across stat-cached `store.go`, pure `service.go`, `http_adapter.go`, and `0600` `audit.go` |
| [`internal/mcp/`](../../internal/mcp/) | Streamable HTTP (`POST /mcp`) JSON-RPC server, Bearer middleware, 12-tool schema/annotation catalog, and `tools_adapter.go` |
| [`internal/workspace/`](../../internal/workspace/) | Transport-free 2-tier `workspace_roots` + TTL-cached zero-subprocess alias resolution, atomic `fs_edit`, login-PATH `term_exec`, `task-commit` guard, and `aquarium_load` |
| [`internal/herdr/`](../../internal/herdr/) | Transport-free dual `herdr-tui` (`default`, stat-cached ledger + 1-subprocess owned fast-path) and `herdr-core` (`hc`) runtime adapters |
| [`internal/room/`](../../internal/room/) | Transport-free Rendezvous debate broker (`model.go`, out-of-lock `store.go`, `broker.go` with bounded concluded-room eviction) |
| [`internal/tide/`](../../internal/tide/) | `tide.contract/v1`, `tide.doctor/v1`, `tide.error/v1`, and build-embedded `tide-tree-sha256/v1` skill digest |
| [`skills/use-tether/`](../../skills/use-tether/) | Distributed Agent Skill (`SKILL.md` + `references/`) bound by `tide-tree-sha256/v1` |
