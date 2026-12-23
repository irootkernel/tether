# Workspace Containment, Dual `Herdr` Runtimes, and Aquarium Bridge

*(Implemented `v0.1.0` normative contract across `internal/workspace` and `internal/herdr`.)*

## 1. Two-Tier Workspace Directory Resolution (`internal/workspace`)

1. **Tier 1 — Configured `workspace_roots` Allowlist (`realpath` Containment):**
   - `<TETHER_HOME>/config.yaml` defines `workspace_roots` as comma-separated canonical absolute directories (e.g., `"/Users/demo/Projects"`).
   - If `workspace_roots` is empty (`""`), every `workspace_list`, `fs_read`, `fs_edit`, `term_exec`, and `herdr_open` call fails closed with `WORKSPACE_NOT_CONFIGURED`.
   - Every target path is resolved with `filepath.EvalSymlinks` (existing ancestor + lexical child check on new file creation) and verified to lie strictly beneath at least one canonical `workspace_roots` entry (`403 WORKSPACE_OUTSIDE_ROOTS` on `..` traversal or symlink escape).
2. **Tier 2 — Short Project Alias Resolution (`workspace` selector):**
   - `workspace_list` scans `workspace_roots` (up to depth `3`, skipping `.git`, `node_modules`, `.venv`, target build dirs) to index Git repositories by unique directory basename (`"aquarium"`, `"airlock"`, `"sorage"`, `"tether"`).
   - Callers on Web or Mobile may pass `workspace: "tether"` (short alias), `workspace: "aquarium-tools/tether"` (root-relative path), or `workspace: "/Users/demo/Projects/aquarium-tools/tether"` (absolute path). Ambiguous duplicate basenames return `WORKSPACE_ALIAS_AMBIGUOUS` naming the matching relative paths.

## 2. No-Sandbox `term_exec`, Built-In `task-commit` Guard, and `Sorage` Interop

- **Host login environment:** `term_exec` executes `/bin/zsh -lc <command>` (or explicit `argv[]`) in the resolved `workspace` `cwd`, preserving the real macOS user's `$HOME`, login `PATH` (`mise` shims, `/opt/homebrew/bin`, `~/.local/bin`), and stripping `AQUARIUM_CONTEXT` + `HERDR_PANE_ID`/`HERDR_TAB_ID`, bounded by `timeout_sec` (default `60s`, max `300s`, process-group `SIGTERM` -> `SIGKILL` cleanup on timeout).
- **Daemon-enforced Aquarium Commit Gate:** Before spawning a command inside a repository that contains `docs/roadmap/README.md` (an Aquarium roadmap repository), `internal/workspace` inspects the command for direct `git commit` invocations using the same token rules as Aquarium's `task_commit_gate.py`. Unless `allow_task_commit: true` is explicitly passed alongside valid `[HEADER]` + `Aquarium-Workflow:` / `Aquarium-Epic:` / `Aquarium-Task:` trailer formatting, `term_exec` refuses the commit with `COMMIT_GATE_DENIED` directing the caller to follow `$aquarium:task-commit` (`aquarium_load(skill="task-commit")`).
- **Native `Sorage` Messaging Compatibility:** Because `term_exec` runs as the real macOS user on the host, Gemini Web and Desktop sessions can send and read asynchronous `sorage` messages (`sorage --as-user send`, `sorage --as-user get`, `sorage outbox --as-user`, `sorage inbox --as <slug>`, `sorage memo add|list|show`, `sorage comment show`) directly with `--json` output, requiring zero `Consultation` schema or public tunnel inside `sorage`.

## 3. Dual `herdr-tui` (Default) and `herdr-core` (`hc`) Runtime Contract (`internal/herdr`)

`herdr-tui` (`~/.config/herdr/herdr.sock`) and `herdr-core` (`~/.local/state/herdr-core/...`, `hc`) are separate runtimes with distinct wire formats. `tether` implements both behind `internal/herdr.Runtime`, selecting `config.default_runtime` (`"tui"` by default) whenever a tool call omits `runtime`.

| Invariant | `runtime: "tui"` (`herdr` CLI, `TETHER_HERDR_BIN` seam) | `runtime: "core"` (`hc` CLI, `TETHER_HC_BIN` seam) |
| --- | --- | --- |
| **Environment hygiene** | Scrub inherited `HERDR_PANE_ID`, `HERDR_TAB_ID`, `HERDR_WORKSPACE_ID`; pass `--session <tui_session>` when configured | Scrub `AQUARIUM_CONTEXT` & `HERDR_*`; forward `HC_SESSION` / `HC_SOCKET` when configured; never run `hc server start\|stop` |
| **Focus & creation safety** | **Never** omit target IDs (which would split/type into the user's focused pane); always pass explicit `workspace_id`/`pane_id` and **`--no-focus`** | Launch with `hc run --bg --no-parent --no-notify --label owner=tether --json` in resolved `workspace` `cwd` |
| **Scoped read (`herdr_list`, `herdr_read`)** | Expose only panes whose `cwd` / `foreground_cwd` falls inside `workspace_roots` or panes recorded in `tether`'s ownership ledger | Expose only panes inside `workspace_roots`, `owner=tether` panes, or `aq:*` / `subagent_pane` agent panes |
| **Ownership write isolation (`herdr_send`, `herdr_close`)** | Permitted by default **only** on `pane_id` entries recorded in `tether`'s ownership ledger; non-owned panes require explicit `allow_external: true` | Permitted by default **only** on terminals carrying label `owner=tether`; external terminals require explicit `allow_external: true` |
| **Daemon restart survival** | Restarting `tether` leaves 100% of `herdr-tui` tabs and panes running undisturbed | Restarting `tether` leaves 100% of `hc` background terminals running (`hc attach <addr>` ready on Mac) |

## 4. Hybrid Aquarium Bridge (`aquarium_load` & 2-Mode Execution)

1. **`aquarium_load(skill, ref_path)` (`readOnlyHint: true`):**
   - Resolves `<aquarium_plugin_root>` (`config.yaml` or `~/.gemini/config/plugins/aquarium`), validates `skill` against `^[a-z][a-z0-9-]{0,63}$` and optional `ref_path` (`references/...` inside the skill or shared `references/...` inside `<aquarium_plugin_root>`), rejects symlinks and path escapes, and returns the exact UTF-8 Markdown source.
2. **Gemini Router User Skill (`tether-aquarium`):**
   - Operators save one ~30-line User Skill in Gemini teaching two modes:
     - **Direct Mode (Planning, Design, Diagnosis, Status, Single Review):** For `status`, `version`, `new-project`, `new-feature`, `refactor`, `war-room`, `docs-setup`, `mulgae-review`, and `task-commit`, call `aquarium_load` to read the live `SKILL.md` and required `references/*.md`, then execute directly via `fs_read`, `fs_edit`, and `term_exec`.
     - **Herdr-Delegated Mode (Long-Horizon Delivery & Release):** For multi-hour, high-step handlers (`task-handler`, `epic-handler`, `epic-squad`, `epic-validator`, `release-handler`, `initiative-commander`), launch an installed coding harness (`agy`, `claude`, `codex`, `zcode`) in a dedicated `herdr-tui` (or `core`) pane via `herdr_open` / `herdr_send`, monitor checkpoints via `herdr_read` (or `room_wait`), summarize `P06` plans / `blocked` prompts / final closeout diffs to Master in Gemini chat, and relay Master's explicit decisions back to the `herdr` pane.

### Canonical `tether-aquarium` Gemini User Skill Template

```markdown
---
name: tether-aquarium
description: Route Aquarium workflows across live host SKILL.md loading (Direct Mode) and herdr-delegated coding sessions (Herdr Mode) over Tether Remote MCP.
---
# Tether Aquarium Router

1. Discover workspaces first with `workspace_list` and respect `workspace_roots` containment and Master's approval boundaries.
2. **Direct Mode** (`status`, `version`, `new-project`, `new-feature`, `refactor`, `war-room`, `docs-setup`, `mulgae-review`, `task-commit`):
   - Call `aquarium_load(skill="<skill>")` and load any referenced `references/*.md` via `aquarium_load(skill="<skill>", ref_path="references/...")`.
   - Inspect and edit files via `fs_read` / `fs_edit` and run checks or `sorage` CLI commands via `term_exec`.
   - Inside Aquarium roadmap repos (`docs/roadmap/README.md`), never run raw `git commit`; load `task-commit` and pass `allow_task_commit: true` with compliant `[HEADER]` + `Aquarium-Workflow:` / `Aquarium-Epic:` / `Aquarium-Task:` trailers.
3. **Herdr-Delegated Mode** (`task-handler`, `epic-handler`, `epic-squad`, `epic-validator`, `release-handler`, `initiative-commander`):
   - Open or reuse a `tether`-owned `herdr` pane (`herdr_open` / `herdr_send`, default `runtime: "tui"` with `--no-focus`), launch the host coding harness, and poll progress via `herdr_read` or `room_wait`.
   - Summarize plans, blockers, and closeout diffs to Master in chat before relaying Master's explicit approvals back to the pane.
```
