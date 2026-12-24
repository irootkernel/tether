# Changelog

All notable release changes to **Tether** (`tether` CLI/Remote MCP host bridge daemon and paired `$use-tether` skill) are recorded in this file.

## v0.1.0 - Unreleased

### Added

- **Remote Streamable HTTP MCP & Local UDS Host Bridge (`tether`)**: Single static Go binary (`darwin/arm64`) binding `~/.root-kernel/tether/run/tether.sock` (`mode 0600`, `peer_check: "uid"`) for local CLI/agent callers and `127.0.0.1:47502` behind Tailscale Funnel (`:8443`, isolated from `Gul` `:443`) for Gemini Web, Desktop, and Mobile Custom MCP (`+ Custom`) connections.
- **Closed-by-Default OAuth 2.1 (`PKCE S256`) & Stable Refresh Tokens**: Single-owner static OAuth client credentials unlocked for authorization strictly during operator-initiated `<= 300s` local `tether oauth pair` windows (`403 PAIRING_WINDOW_CLOSED` otherwise), with persistent non-rotating Refresh Tokens and `0600` redacted audit logging.
- **Two-Tier Workspace Containment, No-Sandbox `term_exec`, & Aquarium Bridge**: `realpath`-verified `workspace_roots` + short project alias resolution (`workspace_list`), login-shell/`mise`-aware `term_exec` with daemon-enforced Aquarium `task-commit` gating, and `aquarium_load` live `SKILL.md`/`references/*.md` loading for hybrid Gemini direct execution and `herdr`-delegated delivery handlers.
- **Multi-Session `herdr-tui` (`0.9.5+`) & Herdr Desktop `herdr-core` (`hc 0.1.20+`) Runtime Control**: Unified 5-tool `herdr_*` surface with `herdr_list` (`runtime: "all"` default) discovering named `herdr-tui` sessions and Herdr Desktop terminals simultaneously, fail-closed `HERDR_SESSION_REQUIRED` ambiguity guards, project-`cwd` `tab create`/`workspace create --no-focus` placement, `<session>/<pane_id>` ownership-ledger write isolation, and `hc 0.1.20+` positional CLI (`--label owner=tether`, zero `--force` `HERDR_PANE_BLOCKED` protection, optional `HC_SESSION` routing).
- **Rendezvous `Room` Multi-Session Debate Broker**: Go channel-backed `room_turn` / `room_wait` (`readOnlyHint: true`, 25-second bounded-longpoll heartbeat, `max_rounds` cap) + local UDS `tether room` CLI enabling live multi-round debates between two Gemini sessions or between Gemini and host-resident coding agents (`agy`, Claude Code, Codex, ZCode).
- **`tide v0.1.0` (`TIDE-CLI` / `TIDE-1`), Interactive `tether init`, & macOS `launchd` Supervision (`0` Local STDIO MCP)**: Unified `version` (`--contract --json`), zero-write `doctor` (`status: "ready"` vs. `service_state: "running" | "stopped"`), `config`, `clean`, interactive `tether init` (pure-Go `Tab` multi-directory completion + re-run edit mode), `daemon <install|uninstall|restart --funnel-port>` (`xyz.rootkernel.tether` LaunchAgent + collision-safe Tailscale Funnel sync), and paired `skills/use-tether` (`tide-tree-sha256/v1`).
