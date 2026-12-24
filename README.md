# Tether

**Tether** (`tether`) is a Mac-local Remote MCP (`Streamable HTTP`) and Unix domain socket (`UDS`) infrastructure daemon and CLI in Go (`1.27.1+`) that connects **Gemini Web, Desktop, and Mobile** directly to your live macOS host environment, **`herdr-tui` / `herdr-core` (`hc`)** terminal multiplexers, **Aquarium** workflows, and **Rendezvous `room`** multi-agent debates over **Tailscale Funnel**.

Like a deep-sea ROV umbilical cable (**tether**) linking a surface vessel (Gemini) to underwater workspaces and terminal panes (`herdr`), `tether` eliminates local sandbox limitations while preserving strict single-owner OAuth 2.1 security, workspace path containment, `herdr` focus/ownership safety, and Aquarium `task-commit` governance.

> Korean overview: [`README.ko.md`](README.ko.md) | Maintainer documentation index: [`docs/README.md`](docs/README.md)

## Key Capabilities

- **No-Sandbox Host Execution & Two-Tier Workspace Targeting:** Runs natively under your macOS user session (inheriting login `PATH` and `mise` toolchains) while confining file reads/edits (`fs_read`, `fs_edit`) and command execution (`term_exec`) to `realpath`-verified `workspace_roots` with convenient short project aliases (`workspace_list`).
- **Multi-Session `herdr-tui` (`0.9.5+`) & Herdr Desktop `herdr-core` (`hc 0.1.20+`) Control:** Exposes `herdr_list` (`runtime: "all"` unified discovery across named TUI sessions and Herdr Desktop), `herdr_open`, `herdr_read`, `herdr_send`, and `herdr_close` with fail-closed `HERDR_SESSION_REQUIRED` ambiguity checks, project-`cwd` `tab create` / `workspace create --no-focus` placement, `<session>/<pane_id>` ownership-ledger isolation on `tui`, and `--label owner=tether` + `HERDR_PANE_BLOCKED` safety on `core`.
- **Aquarium Hybrid Execution & `Sorage` `architect`-Project Compatibility:** Streams live installed Aquarium `SKILL.md` and `references/*.md` files on demand (`aquarium_load`), enforces Aquarium's roadmap `git commit` gate inside `term_exec`, runs planning/diagnosis skills directly from Gemini, delegates long-running `task-handler` / `epic-handler` / `epic-squad` sessions to `herdr` panes, and lets Gemini exchange `sorage` Handoffs and Project Memos natively on the host from a dedicated registered `architect` Project directory (`workspace: "architect"`).
- **Rendezvous `Room` Live Debate Broker:** Connects two Gemini sessions (Gemini ↔ Gemini) or Gemini and a host-resident coding agent (`tether room ...` CLI via `$use-tether`) in multi-round debates using 25-second bounded-longpoll heartbeats, `readOnlyHint: true` turn passing, and `max_rounds` caps.
- **Interactive `tether init`, macOS `launchd` Auto-Start, & Managed Tailscale Funnel + OAuth 2.1 (`PKCE S256`):** Interactive `tether init` provides pure-Go `Tab` directory completion for multi-directory `workspace_roots`, re-run edit prompts, `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` login/boot supervision, and collision-safe Tailscale Funnel port switching (`443` / `8443` / `10000`, protecting `Gul` `:443`) while keeping `/oauth/authorize` locked (`403`) outside a 5-minute `tether oauth pair` window.
- **`tide v0.1.0` (`TIDE-CLI` / `TIDE-1`) Native Compliance (`0` Local STDIO MCP):** Implements `version`, zero-write `doctor` (`service_state: "running" | "stopped"`), `config`, `clean`, `daemon`, and `skills/use-tether` (`tide-tree-sha256/v1`) while keeping `surfaces.mcp.supported: false` so local coding hosts incur zero duplicate STDIO MCP overhead.

## CLI Surface (`v0.1.0`)

```bash
# Interactive onboarding & re-configuration wizard (Tab directory autocomplete)
tether init [--restart] [--no-launchd] [--no-funnel]

# TIDE-CLI & TIDE-1 introspection
tether version [--json | --contract --json]
tether doctor [--json | --contract --json]
tether config <show | init | reset [--dry-run | --yes]> [--json]
tether clean (--older-than <Nd> | --all) [--dry-run] [--json]

# Daemon, macOS launchd auto-start, Funnel port switching, & OAuth 2.1 pairing
tether daemon <run | start | stop | restart | status | install | uninstall> [--funnel-port <443|8443|10000>] [--no-funnel] [--funnel-off] [--json]
tether oauth <init-client | pair | status | revoke> [--json]

# Host-side Rendezvous Room CLI (for local coding agents via $use-tether)
tether room <open | turn | wait | read | list | close> [--json]
```

## Local Development Quick Start

Required runtimes: Go `1.27.1+`, Git `2.39+`, and Python `3.11+` (`pytest`, `ruff` — see [`mise.toml`](mise.toml)).

```bash
make test-prepare   # Read-only gofmt, go vet, and Markdown relative-link/#anchor check
make test           # Full local test gate: prepare -> unit -> int -> e2e
make build          # Build ./bin/tether
```

See [`TESTING.md`](TESTING.md) for the `aquarium-test-contract/v1` stage map and [`docs/README.md`](docs/README.md) for specifications, ADRs, operations runbooks, and roadmap status.

## License

[MIT License](LICENSE) — Copyright (c) 2026 Root Kernel.
