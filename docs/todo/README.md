# TODO and Work Dossiers

This directory stores future epic-sized candidates and temporary execution SOT dossiers for adopted Epics in [`docs/roadmap/README.md`](../roadmap/README.md). It never acts as a competing delivery-status authority.

## Active Execution Dossiers

| Dossier | Consumers | Purpose |
| --- | --- | --- |
| [TODO-TETHER-V010-MVP.md](TODO-TETHER-V010-MVP.md) | [`EPIC-001`](../roadmap/README.md#epic-001-establish-tide-clitide-1-surface-root-kerneltether-home-dual-udsloopback-daemon-lifecycle-and-ginkgopytest-harness) through [`EPIC-005`](../roadmap/README.md#epic-005-implement-rendezvous-room-multi-session-debate-broker-mcp--uds-cli-finalize-paired-use-tether-skill-and-qualify-v010) | Detailed acceptance checklists for Tether `v0.1.0` (`tide v0.1.0` CLI, Tailscale Funnel + OAuth 2.1, 2-tier workspace + `task-commit` guard, dual `herdr-tui`/`core`, Aquarium hybrid bridge, and Rendezvous `room` debates) |
| [TODO-TETHER-EPIC006-HERDR-MULTI-SESSION.md](TODO-TETHER-EPIC006-HERDR-MULTI-SESSION.md) | [`EPIC-006`](../roadmap/README.md#epic-006-align-multi-session-herdr-tui-095-and-herdr-desktop-herdr-core-hc-0120-runtime-adapters) | TO-BE execution dossier for unified `herdr_list` (`runtime: "all"`), fail-closed `HERDR_SESSION_REQUIRED` ambiguity guard, project-`cwd` TUI workspace/tab placement (`herdr 0.9.5+`, composite `(session, pane_id)` ledger), and Herdr Desktop `herdr-core` (`hc 0.1.20+`) |
| [TODO-TETHER-EPIC007-INIT-LAUNCHD-FUNNEL.md](TODO-TETHER-EPIC007-INIT-LAUNCHD-FUNNEL.md) | [`EPIC-007`](../roadmap/README.md#epic-007-implement-interactive-tether-init-tab-path-completion-macos-launchd-auto-start-and-managed-tailscale-funnel-port-switching) | TO-BE execution dossier for interactive `tether init` (re-run edit prompts + pure-Go `Tab` multi-directory completion), macOS `launchd` LaunchAgent (`xyz.rootkernel.tether`) auto-start, and managed Tailscale Funnel port switching (`443`/`8443`/`10000`) |
| [TODO-TETHER-EPIC008-GEMINI-FAST-LOAD.md](TODO-TETHER-EPIC008-GEMINI-FAST-LOAD.md) | [`EPIC-008`](../roadmap/README.md#epic-008-optimize-mcp-discovery-metadata-and-gemini-webapp-deferred-tool-fast-loading) | TO-BE execution dossier for MCP `initialize` `instructions`/`serverInfo.title`, front-loaded 12-tool discovery keywords within Tether's 16 KiB `tools/list` budget, parallel/sequential deferred expansion + full bridge/ADR schema-drift & `/bin/zsh -lc` quoting cleanup, and Gemini Web & App fast-load / metadata-refresh guidance |

## Lifecycle Rule

When all consumer Epics of a work dossier reach `Completed`, promote durable contracts to [`docs/specs/`](../specs/README.md), [`docs/architecture/`](../architecture/README.md), and [`docs/ops/`](../ops/README.md), replace `Detailed SOT` links in [`docs/roadmap/README.md`](../roadmap/README.md) with `Canonical Outcomes`, and delete the consumed dossier under Master's explicit approval.
