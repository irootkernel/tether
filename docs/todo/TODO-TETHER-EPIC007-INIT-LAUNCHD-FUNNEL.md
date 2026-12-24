# TODO-TETHER-EPIC007-INIT-LAUNCHD-FUNNEL: Interactive `tether init`, macOS `launchd` Auto-Start, and Managed Tailscale Funnel Execution Dossier

- **Consumers:** [`EPIC-007`](../roadmap/README.md#epic-007-implement-interactive-tether-init-tab-path-completion-macos-launchd-auto-start-and-managed-tailscale-funnel-port-switching)
- **Lifecycle Authority:** Owned solely by [`docs/roadmap/README.md`](../roadmap/README.md).
- **AS-IS Baseline:** [`docs/specs/cli-daemon-and-config-contract.md`](../specs/cli-daemon-and-config-contract.md), [`docs/specs/oauth-funnel-and-mcp-tools.md`](../specs/oauth-funnel-and-mcp-tools.md), and [`docs/ops/daemon-funnel-and-oauth-runbook.md`](../ops/daemon-funnel-and-oauth-runbook.md) remain AS-IS contracts until `EPIC-007` implementation lands and promotes durable TO-BE updates.
- **Closeout Rule:** Retain until `EPIC-007` reaches `Completed`, promote durable contracts to [`docs/specs/`](../specs/README.md), [`docs/architecture-decision-records/`](../architecture-decision-records/README.md), and [`docs/ops/`](../ops/README.md), replace `Detailed SOT` with `Canonical Outcomes` in [`docs/roadmap/README.md`](../roadmap/README.md), and delete under Master's explicit deletion grant.

## 1. Goal and Four Operator Outcomes

Eliminate manual YAML editing, manual `tailscale status`/`tailscale funnel` shell commands, and post-reboot manual daemon startups while preserving 100% `tide v0.1.0` (`TIDE-CLI` / `TIDE-1`) conformance and `Gul` (`:443`) safety:

1. **Interactive `tether init` Wizard with Re-Run Edit Mode & Pure-Go `Tab` Directory Completion:**
   - Top-level `tether init` (separate from non-interactive `tether config init`, preserving `tide check` `cli.config.init` and `cli.config.no-clobber`).
   - Built-in `CGO_ENABLED=0` raw-TTY line editor supporting `Tab` directory completion (`~/` expansion, Longest Common Prefix completion, trailing `/`, directory candidate preview on ambiguous `Tab`, and iterative multi-directory `workspace_roots` entry).
   - **Re-run behavior when `<TETHER_HOME>/config.yaml` already exists:** Displays each existing setting clearly (`workspace_roots`, `funnel_port`, `public_base_url`, `listen_addr`, `default_runtime`, `tui_session`, `aquarium_plugin_root`) and asks whether to keep or update it (`Enter` keeps existing value), showing a before/after summary prior to atomic `0600` save.
2. **Multi-Directory `workspace_roots` Guardrails & Auto-Suggestion:**
   - Supports adding, keeping, or removing multiple canonical directories stored as comma-separated absolute paths in `config.yaml`.
   - Auto-suggests candidate parent directories from existing `config.yaml`, live `herdr`/`hc` workspace paths, or `sorage project list`, previews discovered Git repository alias counts immediately, and warns/refuses dangerous raw `$HOME` root or `<TETHER_HOME>/oauth` / `~/.ssh` selections.
3. **Managed Tailscale Funnel Execution & Safe Port Switching (`443` | `8443` | `10000`):**
   - Automatically discovers the host's Tailscale MagicDNS hostname (`tailscale status --json`) and active Funnel port table (`tailscale funnel status --json`).
   - Executes `tailscale funnel --bg --https=<funnel_port> <listen_port>` automatically during `tether init`, `tether daemon start`, `tether daemon restart [--funnel-port <443|8443|10000>]`, and `tether daemon install` whenever `public_base_url` is configured (or `--funnel` / `--funnel-port` is requested).
   - **Port-change & `Gul` protection:** Before binding `<funnel_port>`, refuses with `FUNNEL_PORT_IN_USE` if that port already forwards to a different local port (such as `Gul` on `:443`). When changing `tether`'s `funnel_port` (e.g. `8443` -> `10000`), turns off `<old_port>` (`tailscale funnel --https=<old_port> off`) **only** if `<old_port>` was forwarding to `tether`'s `listen_addr` port, updates `funnel_port` and `public_base_url` in `config.yaml`, and activates `<new_port>`.
4. **macOS `launchd` LaunchAgent Auto-Start (`xyz.rootkernel.tether`) & Config-Change `daemon restart`:**
   - `tether daemon install` / `tether daemon uninstall` (and optional setup inside `tether init`) manages `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` (`RunAtLoad: true`, `KeepAlive: true`, explicit login `PATH` including `~/.local/share/mise/shims`, `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin` so `herdr`, `hc`, `tailscale`, `sorage`, and `git` work immediately after macOS boot).
   - `tether daemon restart [--funnel-port <port>]` coordinates seamlessly with `launchd` (`launchctl kickstart -k gui/<uid>/xyz.rootkernel.tether` when the LaunchAgent is loaded for `<TETHER_HOME>`, otherwise `StopBackground` + `StartBackground`), waits for fresh UDS `/v1/status` readiness, and syncs Tailscale Funnel. When `tether init` modifies `config.yaml` while the daemon is running, it offers (or with `--restart` executes) an immediate `tether daemon restart`.

## 2. Test Isolation & `tide v0.1.0` Invariants

- **Zero live host mutation in automated tests (`ADR-0008`):** Inject `TETHER_TAILSCALE_BIN`, `TETHER_LAUNCHCTL_BIN`, and `TETHER_LAUNCHAGENTS_DIR` seams across unit, integration, and `pytest` E2E tests. Never touch real `~/Library/LaunchAgents` or live `tailscale funnel` during `make test` or `make test-deploy`.
- **Non-TTY fail-fast:** Calling `tether init` when `stdin` is not a TTY (unless driving the unit/E2E editor seam) exits `2` immediately without blocking or mutating files, directing automated callers to `tether config init`.
- **`tide check` preservation:** Keep `tether config <show|init|reset>`, `tether doctor`, and `tether daemon status` human/JSON outputs 100% conformant with `tide check --cli`.

## 3. Task Breakdown and Acceptance Checklists (`EPIC-007`)

### `TASK-022` — Interactive `tether init` Wizard, Re-Run Edit Mode, and Pure-Go `Tab` Path Autocomplete
- [x] Implement pure-Go (`CGO_ENABLED=0`) raw-TTY line editor with `Tab` directory completion (`~/`, Longest Common Prefix, trailing `/`, directory candidate listing on ambiguous prefix, Backspace/Ctrl+U/Ctrl+W/Ctrl+C handling) and deterministic non-TTY / injected-reader testing seams.
- [x] Implement `tether init [--restart] [--no-launchd] [--no-funnel]` supporting multi-directory `workspace_roots` addition/removal, live Git repository alias count preview, dangerous-root rejection (`$HOME`, `~/.ssh`, `<TETHER_HOME>`), MagicDNS `public_base_url` + `funnel_port` selection, and `aquarium_plugin_root` discovery.
- [x] Support re-running `tether init` on an existing `config.yaml`: display current values, prompt to keep or change each field, preview diff/summary before atomic `0600` write, and trigger `tether daemon restart` when configuration changes and Master confirms (or passes `--restart`).

### `TASK-023` — Managed Tailscale Funnel Execution and Safe Port Switching (`443` | `8443` | `10000`)
- [x] Build `internal/funnel` (`TETHER_TAILSCALE_BIN` seam) parsing `tailscale status --json` and `tailscale funnel status --json` to detect MagicDNS hostnames and per-port local proxy targets.
- [x] Enforce `FUNNEL_PORT_IN_USE` collision refusal when a requested `funnel_port` already routes to another local service (protecting `Gul` `:443`), cleanly disable only `tether`'s prior Funnel port on port changes, and activate `tailscale funnel --bg --https=<funnel_port> <listen_port>`.
- [x] Wire Funnel synchronization and `--funnel-port <443|8443|10000>` / `--no-funnel` options into `tether daemon start`, `tether daemon restart`, `tether daemon stop [--funnel-off]`, and `tether init` (skipping automatic Funnel calls when `public_base_url` is empty and no Funnel flag was passed).

### `TASK-024` — macOS `launchd` LaunchAgent (`xyz.rootkernel.tether`), Full E2E Qualification, and AS-IS Spec Promotion
- [x] Implement `tether daemon install` and `tether daemon uninstall` (`TETHER_LAUNCHAGENTS_DIR` and `TETHER_LAUNCHCTL_BIN` seams) writing `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` (`RunAtLoad`, `KeepAlive`, login/mise `PATH`, `TETHER_HOME`) and supervising via `launchctl bootstrap` / `bootout` / `kickstart -k`.
- [x] Make `tether daemon start|stop|restart|status` `launchd`-aware when the LaunchAgent is installed for `<TETHER_HOME>` while keeping `tether daemon status` human/JSON outputs 100% compatible with `tide check`.
- [x] Add fake `tailscale` and `launchctl` binaries, pass `make test` and `make test-deploy` (`tide check` `0 [fail]`), promote durable AS-IS updates across `docs/specs/*`, `ADR-0002`, `docs/ops/*`, `skills/use-tether/`, `README*.md`, and `CHANGELOG.md`, and refresh `~/.local/bin/tether` + `~/.agents/skills/use-tether` on Master's confirmation.
