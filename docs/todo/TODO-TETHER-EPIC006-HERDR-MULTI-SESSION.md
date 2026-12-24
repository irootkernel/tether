# TODO-TETHER-EPIC006-HERDR-MULTI-SESSION: Live Multi-Session `herdr-tui` (`0.9.5+`) and Herdr Desktop `herdr-core` (`hc 0.1.20+`) Execution Dossier

- **Consumers:** [`EPIC-006`](../roadmap/README.md#epic-006-align-multi-session-herdr-tui-095-and-herdr-desktop-herdr-core-hc-0120-runtime-adapters)
- **Lifecycle Authority:** Owned solely by [`docs/roadmap/README.md`](../roadmap/README.md).
- **AS-IS Baseline:** [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](../specs/workspace-herdr-and-aquarium-bridge.md#3-dual-herdr-tui-default-and-herdr-core-hc-runtime-contract-internalherdr) and [`docs/specs/oauth-funnel-and-mcp-tools.md`](../specs/oauth-funnel-and-mcp-tools.md#3-streamable-http-mcp-endpoint-post-mcp--normative-12-tool-catalog) remain AS-IS `v0.1.0` contracts until `EPIC-006` implementation lands and promotes durable TO-BE behavior.
- **Closeout Rule:** Retain until `EPIC-006` reaches `Completed`, promote durable contracts to [`docs/specs/`](../specs/README.md), [`docs/ops/`](../ops/README.md), and `skills/use-tether/`, replace `Detailed SOT` with `Canonical Outcomes` in [`docs/roadmap/README.md`](../roadmap/README.md), and delete under Master's explicit deletion grant.

## 1. Context, Host Topology, and Problem Statement

1. **Single-Daemon Tailscale Funnel Constraint (`:8443`):**
   - Tailscale Funnel permits only three external HTTPS ports (`443`, `8443`, `10000`), and `Gul` already occupies `:443`.
   - Running one `tether` daemon per Herdr session is operationally unnecessary and depletes Funnel ports. A single `tether` daemon (`127.0.0.1:47502` behind Funnel `:8443`) must address multiple `herdr-tui` sessions and Herdr Desktop (`herdr-core`) concurrently through per-call runtime and session selectors.
2. **Side-by-Side Host Herdr Runtimes (`herdr-tui` vs. `Herdr.app` / `herdr-core`):**
   - **`herdr-tui` (`runtime: "tui"`, `herdr 0.9.5+`):** Runs independent named TUI server sessions (`herdr --session <name>`, e.g., `rk-aquarium` and `rk-product`) simultaneously on the same Mac. Each session contains a `Workspace (w1, w2...) -> Tab (w1:t1...) -> Pane (w1:p1...)` hierarchy scoped **per TUI server session**, meaning `rk-aquarium` and `rk-product` can both expose an active pane named `w1:p1`. In addition, `v0.1.0` wired a flat prototype CLI (`herdr list|open|read|send|close --json`) rather than live `herdr 0.9.5+` nested command groups (`session`, `workspace`, `tab`, `pane`, `agent`).
   - **Herdr Desktop (`Herdr.app` -> `herdr-core`, `runtime: "core"`, `hc 0.1.20+`):** `Herdr.app` (Desktop and Mobile companion) runs exclusively on `herdr-core` (`hc`), completely separate from `herdr-tui` panes. While `hc` supports isolated daemon sessions via `HC_SESSION` (`--session`), `Herdr.app` currently attaches only to the `default` `hc` session (upstream `herdrdev/herdr-app#475`) and separates projects inside `default` using GUI **Spaces** and **Space Folders** matched by terminal `cwd`. In addition, `v0.1.0` wired prototype flag verbs (`hc list`, `hc run --command`, `hc read --target`, `hc send --target --input`, `hc close --target`) rather than live `hc 0.1.20+` positional subcommands (`hc ls`, `hc get`, `hc run ... [-- <argv>...]`, `hc read <terminal>`, `hc send <terminal> <text>`, `hc kill`, `hc rm`).

## 2. Additive 5-Tool `herdr_*` MCP, Unified Discovery, Ambiguity Guard, and Ownership Contract (TO-BE)

Preserve the normative 12-tool MCP catalog count and existing `readOnlyHint` / `destructiveHint` annotations while extending `herdr_list`, `herdr_open`, `herdr_read`, `herdr_send`, and `herdr_close` additively:

1. **Unified Multi-Runtime Discovery on `herdr_list` (`runtime: "all"` default):**
   - `herdr_list` accepts `runtime` in `{"all", "tui", "core"}` and defaults to **`"all"`** whenever `runtime` is omitted (`""`).
   - Under `"all"`, `herdr_list` inspects **both** all active `herdr-tui` sessions (`herdr session list --json` -> per-session `pane list` / `agent list`, filtered to `req.Session` if provided) **and** `herdr-core` (`hc ls --json` on `firstNonEmpty(req.Session, config.HCSession, "default")`), returning a single aggregated `ListResult` with `sessions[]` (`{runtime, session, reachable, pane_count}`) and `panes[]` (`{runtime, session, workspace_id, tab_id, id, ...}`).
   - Under `"all"`, if one runtime's daemon/binary is stopped or absent while the other is live, `herdr_list` degrades gracefully by marking that runtime unreachable in `sessions[]` without failing discovery; explicit `runtime: "tui"` or `runtime: "core"` queries only the requested runtime and surfaces direct errors as before.
2. **Optional Per-Call `session` Parameter & Fail-Closed Ambiguity Confirmation (`HERDR_SESSION_REQUIRED`):**
   - Accepted on all five `herdr_*` tools; when non-empty, validated against `^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$` (rejecting leading `-`, whitespace, `/` or `\`, and control bytes before any `os/exec` invocation).
   - **Targeted calls (`herdr_open`, `herdr_read`, `herdr_send`, `herdr_close`) when unspecified:**
     - Effective `tui` session is `firstNonEmpty(req.Session, config.TUISession)`; effective `core` session is `firstNonEmpty(req.Session, config.HCSession)` (where empty `core` session targets `"default"`, the session rendered by `Herdr.app` Desktop).
     - **Fail-closed ambiguity rule (`HERDR_SESSION_REQUIRED`):**
       1. On `herdr_open` when **both** `req.Runtime == ""` and `req.Session == ""` (and `config.TUISession == ""` when `config.DefaultRuntime == "tui"`): `tether` enumerates active candidate environments across live `herdr-tui` sessions and live `herdr-core` (`default`). If two or more candidate environments are active (e.g., `tui:rk-aquarium`, `tui:rk-product`, `core:default`), `herdr_open` refuses to guess or spawn a phantom unnamed session and returns `HERDR_SESSION_REQUIRED` listing the exact active `(runtime, session)` candidates so Gemini asks Master which target to use.
       2. On any `runtime: "tui"` call (`herdr_open`, `herdr_read`, `herdr_send`, `herdr_close`) when `effective_session == ""`: `tether` queries `herdr session list --json`. If zero sessions exist, fail closed (`HERDR_UNAVAILABLE`); if `>= 2` TUI sessions exist (e.g., `rk-aquarium` and `rk-product`), fail closed with `HERDR_SESSION_REQUIRED` listing the active session names; if exactly one active TUI session exists (and `req.Runtime == "tui"` was explicit, or `core` is not simultaneously active on an omitted-runtime `herdr_open`), bind to that sole session automatically.
3. **Existing Pane vs. New Owned Tab/Workspace Lifecycle:**
   - **Inspection (`herdr_read`):** Attaches directly to any existing pane (owned or Master-opened external) whose `cwd` / `foreground_cwd` falls inside `workspace_roots` without opening new panes.
   - **Delegated execution (`herdr_open` -> subsequent `herdr_send` / `herdr_read`):** Opens a `tether`-owned non-focused tab/workspace (on `tui`) or background terminal (on `core`), records ownership, and reuses that owned pane across follow-up turns instead of proliferating duplicate panes or injecting text into Master's active panes.
   - **Workspace placement inside a `herdr-tui` session (`herdr_open`):** Never split an existing pane (`pane split`). Accept an optional `workspace_id` (`^w[0-9]+$`) when callers target a specific TUI workspace explicitly; otherwise query `herdr [--session <s>] workspace list` (and `pane list` when needed):
     - **Matching project workspace exists:** If an existing workspace in that session already matches the resolved canonical project `cwd`, create a non-focused tab inside it via `herdr [--session <s>] tab create --workspace <matched_workspace_id> --cwd <resolved_cwd> [--label <name>] --no-focus`.
     - **No matching project workspace exists:** Rather than polluting an unrelated workspace (such as `w1`), create a dedicated non-focused project workspace via `herdr [--session <s>] workspace create --cwd <resolved_cwd> --label <name_or_project_slug> --no-focus` (extracting `.result.workspace.workspace_id`, `.result.tab.tab_id`, and `.result.root_pane.pane_id`).
   - **External pane protection (`herdr_send`, `herdr_close`):** Mutations on non-owned panes (`owned_by_tether: false`) fail closed with `HERDR_OWNERSHIP_DENIED` unless Master explicitly directs existing-pane interaction via `allow_external: true` (paired with Gemini's UI confirmation card) and the pane's `cwd` lies inside `workspace_roots`.
4. **Composite `(session, pane_id)` Ownership Ledger (`<TETHER_HOME>/state/herdr-owned.json`):**
   - Key `herdr.Ledger` entries by `(session, pane_id)` so owning `w1:p1` inside `rk-aquarium` never grants implicit write authority to `w1:p1` inside `rk-product`.
   - Maintain backward compatibility when loading legacy `v0.1.0` `herdr-owned.json` files: bare string entries map to `(session: "", pane_id: "<entry>")`.

## 3. Live Upstream CLI & Wire Mapping

### 3.1 `herdr-tui` (`herdr 0.9.5+`, `TETHER_HERDR_BIN` seam)

- **Environment hygiene:** Strip `AQUARIUM_CONTEXT`, `HERDR_PANE_ID`, `HERDR_TAB_ID`, and `HERDR_WORKSPACE_ID` on every invocation. Never execute bare `herdr` without a subcommand.
- **Subcommand grammar (`--session <name>` placed before `<group>` when non-empty):**

| Operation | Live `herdr 0.9.5+` Invocation | Wire Notes |
| --- | --- | --- |
| Discover sessions | `herdr session list --json` | Enumerates active named/default TUI server sessions for `herdr_list` (`runtime: "all" \| "tui"`) and `HERDR_SESSION_REQUIRED` ambiguity detection |
| Resolve or create project workspace (`herdr_open`) | `herdr [--session <s>] workspace list` -> match `cwd` ? `herdr [--session <s>] tab create --workspace <wN> --cwd <resolved_cwd> [--label <name>] --no-focus` : `herdr [--session <s>] workspace create --cwd <resolved_cwd> --label <name_or_slug> --no-focus` | Both `tab create` and `workspace create` return `.result.tab.tab_id` and `.result.root_pane.pane_id` (`workspace create` also returns `.result.workspace.workspace_id`); record `(session, pane_id)` in `herdr-owned.json` and run `herdr [--session <s>] pane run <pane_id> <command>` when `command` is non-empty |
| List panes (`herdr_list`) | `herdr [--session <s>] pane list` (+ `herdr [--session <s>] agent list` best-effort enrichment) | JSON output by default; map `runtime: "tui"`, `session`, `workspace_id` (`w1`), `tab_id` (`w1:t1`), `pane_id` (`w1:p1`), `cwd`/`foreground_cwd`, title/label, agent status (`idle`, `working`, `blocked`, `done`, `unknown`), and `(session, pane_id)` ledger ownership |
| Read scrollback (`herdr_read`) | `herdr [--session <s>] pane read --source recent-unwrapped --lines <lines> <pane_id>` | Pre-verify visibility via `pane list` / `pane get <pane_id>` unless `(session, pane_id)` is already in the ownership ledger; clamp `lines` to `[1, 500]` (default `80`) |
| Send command / prompt (`herdr_send`) | Single-line without control newlines: `herdr [--session <s>] pane run <pane_id> <input>` • Multiline prompt: `herdr [--session <s>] pane send-text <pane_id> <bracketed_or_literal_text>` + `herdr [--session <s>] pane send-keys <pane_id> enter` | Require `(session, target)` ledger ownership (or `allow_external: true` + `workspace_roots` containment); refuse when agent state is `blocked` unless explicitly recovering with Master's approval; submit multiline prompts without premature line execution |
| Close pane (`herdr_close`) | `herdr [--session <s>] pane close <pane_id>` | Require `(session, target)` ledger ownership (or `allow_external: true` + `workspace_roots` containment); remove `(session, target)` from `herdr-owned.json` (`herdr` auto-removes empty created tabs when their last pane closes) |

### 3.2 `herdr-core` / Herdr Desktop (`hc 0.1.20+`, `TETHER_HC_BIN` seam)

- **Environment hygiene & Desktop Space routing:** Strip `AQUARIUM_CONTEXT` and `HERDR_*`; set `HC_SESSION=<effective_session>` when non-empty (omitting `HC_SESSION` targets `"default"`, placing terminals under the matching `<resolved_cwd>` **Space** in `Herdr.app` Desktop); forward `HC_SOCKET` when configured. Never invoke `hc server start|stop|restart`.
- **Subcommand grammar:**

| Operation | Live `hc 0.1.20+` Invocation | Wire Notes |
| --- | --- | --- |
| List terminals (`herdr_list`) | `hc ls --json` | Map `runtime: "core"`, `session` (`effective_session` or `"default"`), `id`/`address`, `name`, `cwd`, `state` (`live`/`finished`), OSC 7501 `status`, `labels`, and `owned_by_tether` (`labels["owner"] == "tether"`) |
| Inspect single terminal | `hc get --json <terminal>` | Used by `herdr_read`, `herdr_send`, and `herdr_close` to verify `owner=tether` label, `workspace_roots` containment, and non-`blocked` state |
| Open owned terminal (`herdr_open`) | `hc run --bg --json --no-parent --no-notify --label owner=tether --cwd <resolved_cwd> [--name <slug>] [-- /bin/zsh -lc <command>]` | Sanitize/validate optional `--name` (`^[a-z0-9_-]{1,32}$`); omit `-- /bin/zsh -lc <command>` when `command` is empty so `hc` launches the default login shell in `<resolved_cwd>` |
| Read scrollback (`herdr_read`) | `hc read --json --lines <lines> <terminal>` | Positional `<terminal>`; clamp `lines` to `[1, 500]` (default `80`) |
| Send command / prompt (`herdr_send`) | `hc send --json [--wait --timeout 25] <terminal> <input>` | Positional `<terminal>` and `<input>`; never pass `--force` so `blocked` confirmation prompts escalate safely to Master |
| Close terminal (`herdr_close`) | `hc kill --json <terminal>` followed by best-effort `hc rm --json <terminal>` | Terminates live process and cleans up finished terminal record without disturbing unrelated `Herdr.app` terminals |

## 4. Explicit Exclusions

- Modifying `Herdr.app` Desktop to display non-`default` `HC_SESSION` servers (tracked upstream in `herdrdev/herdr-app#475`).
- Splitting existing panes (`herdr pane split`), auto-focusing newly created tabs/workspaces, adding new MCP tool names beyond the normative 12-tool catalog, or auto-starting `herdr` / `hc` server daemons from `tether`.
- Mutating live user `herdr` or `Herdr.app` sessions from automated tests (`TETHER_HERDR_BIN` / `TETHER_HC_BIN` fake harnesses remain mandatory across `make test`).

## 5. Task Breakdown and Acceptance Checklists (`EPIC-006`)

### `TASK-019` — Multi-Session `herdr-tui` (`0.9.5+`) Adapter, Workspace Placement, Ambiguity Guard, and `(session, pane_id)` Ledger
- [x] Extend `internal/domain` and `internal/mcp` `herdr_*` schemas with optional `session` (`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`), optional `workspace_id` (`^w[0-9]+$`) on `herdr_open`, `runtime: "all"` (default on `herdr_list`), `session`/`workspace_id`/`tab_id` output fields on `PaneInfo` and `OpenResult`, and `sessions[]` discovery metadata on `ListResult`.
- [x] Upgrade `internal/herdr/ledger.go` to key ownership by `(session, pane_id)` with backward-compatible reading of legacy bare `pane_id` entries (`session: ""`), preventing cross-session `w1:p1` collisions between `rk-aquarium` and `rk-product`.
- [x] Rewrite `internal/herdr/tui.go` to invoke live `herdr 0.9.5+` subcommands (`session list --json`, `workspace list`, `tab create --workspace ... --cwd ... --no-focus` when a matching-`cwd` workspace exists else `workspace create --cwd ... --label ... --no-focus`, `pane list`, `agent list`, `pane run` / `pane send-text` + `pane send-keys enter`, `pane read --source recent-unwrapped --lines`, `pane close`) and enforce `HERDR_SESSION_REQUIRED` whenever unspecified session/runtime resolution spans 2+ active candidate environments.
- [x] Cover flag-injection rejection on `session`/`workspace_id`, `HERDR_SESSION_REQUIRED` ambiguity responses, matching-`cwd` `tab create` vs. new-project `workspace create` placement, cross-session `(session, w1:p1)` ownership isolation, and multiline `herdr_send` handling with Ginkgo (`-race`) unit specs.

### `TASK-020` — Herdr Desktop `herdr-core` (`hc 0.1.20+`) Positional CLI Adapter, `HC_SESSION` Routing, and Unified `herdr_list`
- [x] Rewrite `internal/herdr/core.go` to invoke live `hc 0.1.20+` subcommands (`hc ls --json`, `hc get --json <terminal>`, `hc run --bg --json --no-parent --no-notify --label owner=tether --cwd <dir> [--name <slug>] [-- /bin/zsh -lc <cmd>]`, `hc read --json --lines <n> <terminal>`, `hc send --json [--wait --timeout 25] <terminal> <input>`, `hc kill --json <terminal>` + best-effort `hc rm --json <terminal>`).
- [x] Route optional per-call `session` (`firstNonEmpty(req.Session, config.HCSession)`) via `HC_SESSION` while defaulting to `"default"` (`Herdr.app` Desktop session), validate `--name` slugs (`^[a-z0-9_-]{1,32}$`), refuse `herdr_send` when `hc` reports `status: "blocked"` (zero `--force`), and wire `internal/herdr.Router` unified `herdr_list` (`runtime: "all"` default) + cross-runtime `HERDR_SESSION_REQUIRED` checks on `herdr_open`.
- [x] Cover positional argument safety, `owner=tether` label isolation, `workspace_roots` containment, `HC_SESSION` forwarding, and graceful degraded `runtime: "all"` discovery (when either `herdr` or `hc` is offline) with Ginkgo (`-race`) unit specs.

### `TASK-021` — `0.9.5+`/`0.1.20+` Fake Harnesses, Multi-Session + Desktop Core E2E Qualification, AS-IS Spec Promotion, and Host Sync
- [x] Upgrade `tests` fake `herdr` and `hc` binaries/scripts to speak exact `herdr 0.9.5+` and `hc 0.1.20+` subcommand grammars (rejecting deprecated `v0.1.0` flat verbs so regressions fail immediately) and verify unified `herdr_list` (`rk-aquarium` + `rk-product` + `core:default`), `HERDR_SESSION_REQUIRED` ambiguity guard, `w1:p1` cross-session isolation, and `cwd`-matched `tab create` vs. `workspace create` flows across `make test` and `make test-deploy`.
- [x] Promote durable AS-IS contracts across `docs/specs/oauth-funnel-and-mcp-tools.md`, `docs/specs/workspace-herdr-and-aquarium-bridge.md`, `docs/ops/daemon-funnel-and-oauth-runbook.md`, `skills/use-tether/` + `tether-aquarium` Router template (keeping `tide-tree-sha256/v1` parity), and `README.md` / `README.ko.md`.
- [x] Reinstall `~/.local/bin/tether` and `~/.agents/skills/use-tether` once Master authorizes host refresh and confirm `tide check` exits `0` with `0 [fail]`.
