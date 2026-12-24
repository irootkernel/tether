# TODO-TETHER-V010-MVP: Tether `v0.1.0` Execution Dossier

- **Consumers:** [`EPIC-001`](../roadmap/README.md#epic-001-establish-tide-clitide-1-surface-root-kerneltether-home-dual-udsloopback-daemon-lifecycle-and-ginkgopytest-harness), [`EPIC-002`](../roadmap/README.md#epic-002-implement-closed-by-default-single-owner-oauth-21-pkce-s256-tailscale-funnel-compatibility-and-streamable-http-mcp-transport), [`EPIC-003`](../roadmap/README.md#epic-003-implement-2-tier-workspace_roots-containment-fs_readfs_edit-login-shell-term_exec-task-commit-guard-and-aquarium_load-bridge), [`EPIC-004`](../roadmap/README.md#epic-004-implement-dual-herdr-tui-default-and-herdr-core-hc-terminal-adapters-with-focus-safety-and-ownership-ledger-isolation), [`EPIC-005`](../roadmap/README.md#epic-005-implement-rendezvous-room-multi-session-debate-broker-mcp--uds-cli-finalize-paired-use-tether-skill-and-qualify-v010)
- **Lifecycle Authority:** Owned solely by [`docs/roadmap/README.md`](../roadmap/README.md).
- **Closeout Rule:** Retain until all five consumer Epics reach `Completed`, promote durable contracts to [`docs/specs/`](../specs/README.md), [`docs/architecture/`](../architecture/README.md), and [`docs/ops/`](../ops/README.md), replace `Detailed SOT` with `Canonical Outcomes`, and delete under Master's deletion grant.

## 1. Goal and Six Core Pillars (`v0.1.0` MVP)

Deliver `tether v0.1.0` (`darwin/arm64` static Go `1.27.1+` CLI & daemon + `skills/use-tether`) without mutating `airlock`, `gul`, `sorage`, or `aquarium`:

1. **`tide v0.1.0` (`TIDE-CLI` / `TIDE-1`) & Dual Local Transport (`ADR-0001`):** `${TETHER_HOME:-${ROOT_KERNEL_HOME:-~/.root-kernel}/tether}` (`0700`), `run/tether.sock` (`0600` UDS, `<= 103` B, `LOCAL_PEERCRED` same-UID check), loopback HTTP `127.0.0.1:47502` behind Tailscale Funnel (`:8443`), zero-write `doctor` (`service_state: "running" | "stopped"`), and `0` local STDIO MCP (`surfaces.mcp.supported: false`).
2. **Tailscale Funnel + Closed-by-Default Single-Owner OAuth 2.1 (`PKCE S256`, `ADR-0002`):** `/.well-known/oauth-authorization-server`, closed `/oauth/authorize` (`403` except during a `<= 300s` local `tether oauth pair` window), persistent non-rotating Refresh Tokens, and Streamable HTTP `POST /mcp` exposing the exact 12-tool catalog.
3. **Two-Tier Workspace Containment & No-Sandbox Host Execution:** `realpath`-verified `workspace_roots` + short project alias resolution (`workspace_list`), `fs_read`, atomic `fs_edit`, and login-`PATH`/`mise` `term_exec` (enabling native host `make test`, `tide check`, and `sorage` Handoff/Memo CLI collaboration from a dedicated registered `architect` Project workspace).
4. **Dual `herdr-tui` (Default) & `herdr-core` (`hc`) Control:** Unified `herdr_*` tools defaulting to `herdr-tui` (`--no-focus`, explicit `pane_id`/`workspace_id`, `HERDR_*` scrubbing, ownership-ledger write protection) with per-call selection of `herdr-core` (`hc`, `--label owner=tether`).
5. **Aquarium Hybrid Bridge:** `aquarium_load` (`readOnlyHint: true`) live `SKILL.md`/`references/*.md` loading + daemon-side `task-commit` guard inside `term_exec` + `herdr`-delegated execution for long-running handlers (`task-handler`, `epic-handler`, `epic-squad`).
6. **Rendezvous `Room` Multi-Session Debate Broker (`ADR-0003`):** `room_turn` and `room_wait` (`readOnlyHint: true`, 25-second bounded-longpoll `"peer_thinking"` heartbeat, `max_rounds` cap) + local UDS `tether room` CLI (`$use-tether`) bridging Gemini ↔ Gemini and Gemini ↔ Host AI debates.

## 2. Explicit Exclusions (`v0.1.0`)

- Binding non-loopback network interfaces (`0.0.0.0` / `::`) or enabling open OAuth Dynamic Client Registration (`DCR`).
- Exposing a local STDIO `tether mcp` server to local coding harnesses (`surfaces.mcp.supported` remains `false`).
- Hardcoding `sorage_*` MCP wrappers inside `tether` (asynchronous `sorage` Handoffs and Project Memos run natively via `term_exec` from `workspace: "architect"` + the `tether-aquarium` Gemini User Skill).

## 3. Epic Acceptance Checklists

### `EPIC-001` (`TASK-002`–`TASK-004`)
- [x] `tether version` (`tether v0.1.0`), bare-SemVer `version --json` (`"0.1.0"`), zero-access `version --contract --json` (`tide.contract/v1`), and zero-write `doctor --contract --json` (`service_state: "stopped"` exits `0`).
- [x] `< 103`-byte UDS path validation, loopback-only `listen_addr` check in `config <show|init|reset>`, `daemon run|start|stop|restart|status` (stripping `AQUARIUM_CONTEXT`), and `global`-scope `clean` preserving `config.yaml` and `oauth/` files.
- [x] Ginkgo v2 + Gomega (`-race`) unit/int (4 `tide-tree-sha256/v1` golden vectors) and `pytest` E2E suites passing `make test`.

### `EPIC-002` (`TASK-005`–`TASK-006`)
- [x] `/oauth/authorize` returns `403 PAIRING_WINDOW_CLOSED` by default, accepts one-time pairing codes within `<= 300s` of `tether oauth pair`, validates `PKCE S256` on `/oauth/token`, preserves Refresh Tokens across refresh grants without rotation, and revokes immediately on `tether oauth revoke`.
- [x] `POST /mcp` serves Streamable HTTP JSON-RPC (`2025-06-18` / `2025-11-25`) behind Bearer auth and publishes the exact 12 tools with accurate `readOnlyHint` / `destructiveHint` flags.

### `EPIC-003` (`TASK-007`–`TASK-008`)
- [x] `workspace_list`, `fs_read`, `fs_edit`, and `term_exec` resolve short project aliases and enforce `realpath` containment under `workspace_roots` (rejecting `..` and symlink escapes).
- [x] `term_exec` inherits login `PATH`/`mise`, blocks unauthorized raw `git commit` inside Aquarium roadmap repositories (`COMMIT_GATE_DENIED`), and `aquarium_load` reads live `SKILL.md` and `references/*.md` safely.

### `EPIC-004` (`TASK-009`–`TASK-010`)
- [x] `herdr_list`, `herdr_open`, `herdr_read`, `herdr_send`, and `herdr_close` support `runtime: "tui"` (default, enforcing `--no-focus`, explicit pane IDs, `HERDR_*` scrubbing, and ownership-ledger write isolation) and `runtime: "core"` (`hc`, `--bg --no-parent --no-notify --label owner=tether`), leaving panes alive across `tether` restarts.

### `EPIC-005` (`TASK-011`–`TASK-012`)
- [x] `room_turn`, `room_wait`, and UDS `tether room` CLI support multi-round Gemini ↔ Gemini and Gemini ↔ Host AI debates with SHA-256 idempotent retries, `25s` `"peer_thinking"` heartbeats, and `max_rounds` auto-conclusion.
- [x] `skills/use-tether` passes standalone link containment and `tide-tree-sha256/v1` parity, and `TMPDIR=/tmp tide check ./bin/tether --cli --source-root .` passes in `make test-deploy`.
