# ADR-0004: Standardize on Single `herdr-core` (`hc`), `[C]` Dual Naming, Airlock Guard, and 5-Mode `Sorage` Orchestration

- **Status:** `Accepted` (supersedes clause 3 of [`ADR-0002`](0002-closed-oauth-pairing-dual-herdr-and-hybrid-aquarium.md); clauses 1, 2, and 4 remain `Accepted`)
- **Date:** `2026-12-26`

## Context

The operator's Mac workstation now runs **`herdr-core` (`hc 0.1.23+`)** behind **Herdr Desktop (`Herdr.app`)** and **Herdr Mobile** as its sole terminal multiplexer. Keeping the dual `herdr-tui` / `herdr-core` adapter from `ADR-0002` required a local ownership ledger (`state/herdr-owned.json`), cross-session `HERDR_SESSION_REQUIRED` ambiguity checks, legacy `default_runtime` / `tui_session` config keys, and an extra `tether init` prompt.

At the same time, real Gemini-to-Mac sessions surfaced three practical needs:
1. Read-only `tether doctor` and `CoreRuntime` checks must never accidentally spawn a `herdr-core` daemon when none is running.
2. When `Airlock` holds an active takeover lock on a terminal, Tether must refuse mutations without coupling Tether to Airlock deployments.
3. Gemini Web/App sessions need a repeatable test-execution budget inside `term_exec` (below the ~30–60s Remote MCP HTTP proxy cutoff) and structured multi-repo `Sorage` orchestration alongside two-tier human-approval provenance.

## Decision

1. **Single `herdr-core` (`hc 0.1.23+`) Runtime (`herdr-core-bridge/v1`):**
   - Remove the `herdr-tui` adapter, `state/herdr-owned.json`, `TETHER_HERDR_BIN`, `workspace_id`, and `HERDR_SESSION_REQUIRED`.
   - Accept only `runtime: "core"` (default when omitted) on `herdr_*` MCP tools; fail closed with `UNSUPPORTED_RUNTIME` for any other value, including `null` or whitespace.
   - Silently accept and ignore deprecated `default_runtime` and `tui_session` keys in `config.yaml` so existing installs keep working without manual edits (unknown keys still fail closed).
   - Collapse `tether init` from 5 prompts to 4 (`workspace_roots`, loopback bind + Funnel port, `aquarium_plugin_root`, and OAuth pairing password).
2. **Non-Starting, Non-Blocking `AF_UNIX` Readiness Probe:**
   - Probe the resolved `herdr-core` session socket (`5`-level precedence: explicit `HC_SOCKET`, `$XDG_STATE_HOME/herdr-core/<sess>/<sess>.sock`, `~/.local/state/...`, `~/Library/Application Support/...`, and `$XDG_RUNTIME_DIR` or `os.TempDir()`) via bounded (`<= 500ms`) JSON-RPC 2.0 `hello` -> `server.status`.
   - Surface the result in `tether doctor` as `herdr_core.readiness` (`status: "pass"` even when stopped/unreachable).
   - Gate `CoreRuntime` operations with `HERDR_CORE_UNAVAILABLE` before invoking `hc` so read-only checks never auto-start a Core server.
3. **`[C]` Dual Naming & Non-Focus `Herdr.app` Adoption:**
   - Normalize caller-supplied terminal names into the pair **`c-<role>-<id>`** (`hc run --name`, `<= 32` chars, `^[a-z0-9_-]{1,32}$`) and **`[C] <role>-<id>`** (UI display name in `Herdr.app` / Mobile). Default role is `tether`; recognized roles are `rev`, `co`, `ee`, `te`, `to`, `so`, `ex` (UUIDs truncated to `<short8>`), and `tether`.
   - When opening on the `default` session and `herdr-app` is present, place the terminal in the matching workspace Space/Tab without stealing focus and rename both tab and pane (`<= 500ms` bounded retries). When `herdr-app` is absent, proceed headlessly without error.
4. **Label-Only Visibility & Ownership:**
   - Tag spawned terminals with `--label subagent_pane=1 --label owner=tether`.
   - Expose terminals in `herdr_list` / `herdr_read` only when `cwd` lies inside `workspace_roots` or explicit `subagent_pane=1` / `owner=tether` labels are present. Bare `c-` or `[C] ` name prefixes never confer visibility or ownership.
   - Require `owner=tether` (or explicit `allow_external: true`) on `herdr_send` and `herdr_close`.
5. **Advisory `airlock.sock` Takeover Guard:**
   - Before `herdr_send` or `herdr_close`, query `GET /api/v1/panes/core:<session>:<addr>` on `${AIRLOCK_HOME:-${ROOT_KERNEL_HOME:-~/.root-kernel}/airlock}/run/airlock.sock` (`<= 200ms`). Return `TAKEOVER_LOCKED` only on HTTP `200` with `airlock.envelope/v1` `ok == true` and `data.pane.takeover.locked == true`. Missing sockets, errors, non-`200` responses, and timeouts never block.
6. **`~/go/bin` on `PATH`:**
   - Append `~/go/bin` immediately after `~/.local/bin` in both `term_exec` and generated `launchd` plists (`xyz.rootkernel.tether.plist`).
7. **Gaori-First Mode 1 Direct Testing (`<= 25s` Synchronous Budget):**
   - Run fast tests inside `term_exec(..., timeout_sec=30)` with `gaori --json` (`<= 25s` expected runtime, well below the ~30–60s Remote MCP proxy cutoff), without wrapping `Makefile` recipes in `gaori`. Route longer suites to `[C] tether-<id>` or Mode 2 delegation.
   - Treat Gaori's terminal `status` and child `exit_code` as authoritative; read `.summary.md` / `.summary.json` and `gaori excerpt` on failures rather than dumping full `.raw.log` files.
8. **5-Mode `Sorage` Orchestration & Two-Tier Provenance:**
   - Standardize Gemini-host workflows across Mode 1 Direct (plus `[C] rev-<id>` for `herdr-review`), Mode 2 Level-1 `Sorage Channel` (`[C] co-<id>`), Mode 3 Multi-Project `Sorage Exchange` (`[C] ex-<short8>` lease keeper), Mode 4 Async `Handoff` / `Project Memo` (`workspace: "architect"`), and Mode 5 Live Rendezvous `Room`.
   - Separate `[ORCHESTRATOR: Gemini Architect]` briefs (zero gate-approval authority) from `[MASTER APPROVAL RELAY]` messages (quoting Master's verbatim chat approval alongside verified `plan_sha256` or commit target).

## Rejected Alternatives

- **Keep the dual `herdr-tui` adapter:** Rejected because the workstation no longer runs `herdr-tui`; carrying two incompatible adapters doubled schema complexity and required a stateful ledger.
- **Keep a file-backed ownership ledger (`state/herdr-owned.json`):** Rejected because `hc` persists `--label owner=tether` and `--label subagent_pane=1` directly on each terminal.
- **Match visibility or ownership by bare `c-` or `[C] ` name prefixes:** Rejected because any user or external tool can name a terminal `c-foo`; explicit labels prevent accidental discovery or mutation.
- **Let `tether doctor` or `hc ls` auto-start `herdr-core`:** Rejected because read-only readiness probes must have zero side effects and stay fast when `herdr-core` is stopped.

## Consequences

- `internal/herdr` is stateless with respect to terminal ownership and exposes one runtime surface (`core`) behind `herdr-core-bridge/v1`.
- Existing `config.yaml` files with `default_runtime` or `tui_session` upgrade silently, and `tether doctor` remains read-only and exits `0` when either `tether` or `herdr-core` is stopped.
- Operators upgrading an existing `launchd` installation must re-run `tether daemon install` once to refresh `PATH` in `xyz.rootkernel.tether.plist` with `~/go/bin`.
- Paired `skills/use-tether` documents Mode 2–5 (`Channel`, `Exchange`, `Handoff`, `Memo`, `Room`), `[C]` naming, and two-tier provenance, while the canonical `tether-aquarium` Gemini User Skill template owns the Gaori-first Mode 1 Direct contract alongside Modes 2–5, `[C]` naming, and two-tier provenance.
