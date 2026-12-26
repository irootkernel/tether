# ADR-0002: Enforce Closed-by-Default OAuth 2.1 Pairing, Dual `herdr-tui`/`core` Isolation, Hybrid Aquarium Execution, and `0` Local STDIO MCP

- **Status:** `Partially Superseded` (clause 3 superseded by [`ADR-0004`](0004-single-herdr-core-c-prefix-and-sorage-orchestration.md); clauses 1, 2, and 4 remain `Accepted`)
- **Date:** `2026-12-24`

## Context

Exposing No-sandbox host command execution (`term_exec`), file mutation (`fs_edit`), and `herdr` terminal control over a Tailscale Funnel HTTPS endpoint requires strong defense-in-depth. In addition:
- Gemini Custom MCP clients require `PKCE (S256)` and expect Refresh Tokens to remain valid across refreshes without rotation-induced invalidation;
- The operator primarily works inside **`herdr-tui`** while occasionally running background jobs on **`herdr-core` (`hc`)**, which use incompatible sockets and wire protocols; and
- Running 100-step Aquarium delivery workflows (`epic-handler`, `epic-squad`) directly inside a single Gemini chat turn hits per-turn tool-step limits and repeated manual write-confirmation prompts.

## Decision

1. **Closed-by-Default Single-Owner OAuth 2.1 (`PKCE S256`) & Stable Refresh Tokens:** Refuse Open Dynamic Client Registration (`DCR`) and lock `GET/POST /oauth/authorize` (`403 PAIRING_WINDOW_CLOSED`) by default. Authorization succeeds only when the operator opens a one-time pairing lease via local `tether oauth pair` (`<= 600s` currently; originally `<= 300s`) and presents static single-owner client credentials bound to the configured Google OAuth callback URI (`https://oauth-redirect.googleusercontent.com/r/user_bound_custom-mcp-...`). Keep issued Refresh Tokens non-rotating until explicit `tether oauth revoke`.
2. **Two-Tier Workspace Containment & Built-In `task-commit` Guard:** Restrict every file and `cwd` argument to `realpath`-verified `workspace_roots` (resolvable via short project aliases from `workspace_list`), inherit the user's login `PATH`/`mise` environment in `term_exec`, and block raw `git commit` inside Aquarium roadmap repositories unless `AQUARIUM_COMMIT_GATE=task-commit-v1` is authorized.
3. **Dual `herdr-tui` (Default) & `herdr-core` (`hc`) Runtime Adapter *(superseded by [ADR-0004](0004-single-herdr-core-c-prefix-and-sorage-orchestration.md))*:** Originally implemented a unified `internal/herdr.Runtime` interface defaulting to `tui` (`herdr` CLI) with per-call `runtime: "tui" | "core"` selection, `--no-focus`, explicit `pane_id`/`workspace_id` targeting, `HERDR_PANE_ID`/`HERDR_TAB_ID` scrubbing, and an ownership ledger on `tui`. Superseded in `EPIC-009` by the single `herdr-core` (`hc`) runtime with label-only ownership and advisory `airlock.sock` takeover locking.
4. **Hybrid Aquarium Bridge & `0` Local STDIO MCP:** Expose `aquarium_load` (`readOnlyHint: true`) to stream live host Aquarium `SKILL.md`/`references/*.md` files so Gemini executes planning/diagnosis skills directly while delegating long-running handlers (`task-handler`, `epic-handler`, `epic-squad`, `release-handler`) to `herdr` panes. Declare `surfaces.mcp.supported: false` in `tide.contract/v1` so local coding hosts never mount `tether` as a local STDIO MCP server.

## Rejected Alternatives

- **Enable public OAuth Dynamic Client Registration (`registration_endpoint`) with always-open `/oauth/authorize`:** Rejected because an internet-reachable Funnel port should never allow third parties to register OAuth clients or render login prompts against a developer workstation.
- **Target `herdr-tui` without explicit `pane_id` / `--no-focus`:** Rejected because omitting targets in `herdr` splits or types into the operator's currently focused TUI pane.
- **Vendor or duplicate Aquarium's 34/21 skills into Gemini User Skills:** Rejected because static copies drift immediately on Aquarium upgrades, whereas a 30-line Gemini router skill calling `aquarium_load` always reads the live host source of truth.

## Consequences

- Read-only MCP tools (`workspace_list`, `fs_read`, `herdr_list`, `herdr_read`, `aquarium_load`, `room_*`) carry `readOnlyHint: true`, while every host-mutating tool (`fs_edit`, `term_exec`, `herdr_open`, `herdr_send`, `herdr_close`) carries `readOnlyHint: false` so Gemini's UI confirmation card gates every mutation.
- Asynchronous host `sorage` CLI workflows (`sorage inbox`, `get`, `fetch`, `send --to <project>`, `comment set`, `processing start|complete`, `accept|decline`, and `memo list|show|add --project <project>`) work natively from Gemini Web and Desktop through `term_exec` operating in the registered `architect` Project directory (`workspace: "architect"`) with zero `sorage` code coupling.
