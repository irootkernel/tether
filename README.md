# Tether

**Tether** (`tether`) is a Mac-local Remote MCP (`Streamable HTTP`) and Unix domain socket (`UDS`) infrastructure daemon and CLI in Go (`1.27.1+`) that connects **Gemini Web, Desktop, and Mobile** directly to your live macOS host environment, **`herdr-tui` / `herdr-core` (`hc`)** terminal multiplexers, **Aquarium** workflows, and **Rendezvous `room`** multi-agent debates over **Tailscale Funnel**.

Like a deep-sea ROV umbilical cable (**tether**) linking a surface vessel (Gemini) to underwater workspaces and terminal panes (`herdr`), `tether` eliminates local sandbox limitations while preserving strict single-owner OAuth 2.1 security, workspace path containment, `herdr` focus/ownership safety, and Aquarium `task-commit` governance.

> Korean overview: [`README.ko.md`](README.ko.md) | Maintainer documentation index: [`docs/README.md`](docs/README.md)

## Key Capabilities

- **No-Sandbox Host Execution & Two-Tier Workspace Targeting:** Runs natively under your macOS user session (inheriting login `PATH` and `mise` toolchains) while confining file reads/edits (`fs_read`, `fs_edit`) and command execution (`term_exec`) to `realpath`-verified `workspace_roots` with convenient short project aliases (`workspace_list`).
- **Multi-Session `herdr-tui` (`0.9.5+`) & Herdr Desktop `herdr-core` (`hc 0.1.20+`) Control:** Exposes `herdr_list` (`runtime: "all"` unified discovery across named TUI sessions and Herdr Desktop), `herdr_open`, `herdr_read`, `herdr_send`, and `herdr_close` with fail-closed `HERDR_SESSION_REQUIRED` ambiguity checks, project-`cwd` `tab create` / `workspace create --no-focus` placement, `<session>/<pane_id>` ownership-ledger isolation on `tui`, and `--label owner=tether` + `HERDR_PANE_BLOCKED` safety on `core`.
- **Aquarium Hybrid Execution & `Sorage` `architect`-Project Compatibility:** Streams live installed Aquarium `SKILL.md` and `references/*.md` files on demand (`aquarium_load`), enforces Aquarium's roadmap `git commit` gate inside `term_exec`, runs planning/diagnosis skills directly from Gemini, delegates long-running `task-handler` / `epic-handler` / `epic-squad` sessions to `herdr` panes, and lets Gemini exchange `sorage` Handoffs and Project Memos natively on the host from a dedicated registered `architect` Project directory (`workspace: "architect"`).
- **Rendezvous `Room` Live Debate Broker:** Connects two Gemini sessions (Gemini ↔ Gemini) or Gemini and a host-resident coding agent (`tether room ...` CLI via `$use-tether`) in multi-round debates using 25-second bounded-longpoll heartbeats, `readOnlyHint: true` turn passing, and `max_rounds` caps.
- **Interactive `tether init`, macOS `launchd` Auto-Start, & Managed Tailscale Funnel + OAuth 2.1 (`PKCE S256`):** Interactive `tether init` provides pure-Go `Tab` directory completion for multi-directory `workspace_roots`, masked OAuth pairing password setup (`>= 12` chars with upper/lower/digit/special stored via `PBKDF2-HMAC-SHA256`), re-run edit prompts, `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` login/boot supervision, and collision-safe Tailscale Funnel port switching (`443` / `8443` / `10000`, protecting `Gul` `:443`) while keeping `/oauth/authorize` locked (`403`) outside a 10-minute `tether oauth pair` window.
- **`tide v0.1.0` (`TIDE-CLI` / `TIDE-1`) Native Compliance (`0` Local STDIO MCP):** Implements `version`, zero-write `doctor` (`service_state: "running" | "stopped"`), `config`, `clean`, `daemon`, and `skills/use-tether` (`tide-tree-sha256/v1`) while keeping `surfaces.mcp.supported: false` so local coding hosts incur zero duplicate STDIO MCP overhead.

## Installation & Quick Start

**Prerequisites:** Apple Silicon macOS (`darwin/arm64`), Go `1.27.1+`, Tailscale signed in with Funnel enabled on your tailnet, and (optional) `herdr` `0.9.5+`, Herdr Desktop (`hc 0.1.20+`), and `sorage`.

### 1. Build and Install `tether` + Paired Host Skill

```bash
make build
install -m 0755 ./bin/tether ~/.local/bin/tether
rm -rf ~/.agents/skills/use-tether && cp -R skills/use-tether ~/.agents/skills/use-tether
tether version
```

### 2. Run Interactive Setup (`tether init`), `launchd` Auto-Start, and Funnel

```bash
tether init
```

`tether init` walks through five prompts and handles daemon supervision and Tailscale Funnel setup automatically:

1. **Multi-directory `workspace_roots` (`<Tab>` path autocomplete):** Type a path prefix (supports `~/`) and press `<Tab>` to autocomplete directories or view matching folder candidates. Add one or more project parent directories—each entry previews how many Git repositories were discovered and rejects unsafe roots (`$HOME`, `~/.ssh`, `<TETHER_HOME>`)—then press `Enter` on an empty line to finish.
2. **Tailscale Funnel port (`443`, `8443`, or `10000`):** Automatically inspects `tailscale status --json` and `tailscale funnel status --json`. Any port already forwarding to another local service (such as `Gul` on `:443`) is marked protected and refused (`FUNNEL_PORT_IN_USE`); choose an unused port (`8443` default or `10000`) and press `Enter` to accept the detected MagicDNS `public_base_url`.
3. **Herdr runtime defaults:** Keep `default_runtime: tui` and leave `tui_session` empty so a single `tether` daemon discovers all named `herdr-tui` sessions and Herdr Desktop (`core`) terminals together.
4. **Aquarium plugin root:** Accept the auto-detected `aquarium` plugin directory, `<Tab>`-complete a custom path, or enter `-` to skip.
5. **OAuth pairing password:** Enter a masked pairing password (`>= 12` characters including uppercase, lowercase, digit, and special character). `tether` stores only a salted `PBKDF2-HMAC-SHA256` (`210,000` iterations) derived key in `~/.root-kernel/tether/oauth/password.json` (`0600`).

After writing `~/.root-kernel/tether/config.yaml` (`0600`), confirm `[Y/n]` to install and load **`~/Library/LaunchAgents/xyz.rootkernel.tether.plist`** (`RunAtLoad` + `KeepAlive` with `mise`/Homebrew login `PATH` so `tether` starts automatically whenever macOS boots or logs in) and automatically run `tailscale funnel --bg --https=<funnel_port> <listen_port>`.

### 3. Connect Gemini Web / Desktop / Mobile (`+ Custom` / `+ 맞춤`)

1. In Gemini **Settings → Connected Apps (`Cloud MCP`)**, click **`+ Custom` (`+ 맞춤`)**, enter `<your-tailscale-funnel-origin-on-8443>/mcp` (printed at the end of `tether init`) as the MCP Server URL, expand **Additional settings**, and copy Google's generated OAuth Redirect URI.
2. Register the single-owner OAuth 2.1 client and open a 10-minute (`<= 600s`) disk-persisted pairing window in your Mac terminal:
   ```bash
   tether oauth init-client --redirect-uri "<copied-google-redirect-uri>"
   tether oauth pair
   ```
3. Paste the printed `Client ID` and `Client Secret` into Gemini, proceed to the browser authorization prompt, and enter your **Tether pairing password** (hashed locally in the browser via WebCrypto `PBKDF2-HMAC-SHA256` + single-use `HMAC-SHA256` challenge proof over TLS 1.3—never transmitted in plaintext). Outside an active `tether oauth pair` window, `/oauth/authorize` remains closed (`403`).

### 4. Re-Configuration, Port Switching, and Day-2 Operations

- **View or change settings anytime (with automatic restart):**
  ```bash
  tether init
  ```
  Re-running `tether init` displays your existing values section by section (`[y/N]` to keep or edit). When `config.yaml` changes while the daemon is running, `tether` restarts the daemon (`launchctl kickstart -k` under `launchd`) and syncs Tailscale Funnel automatically.
- **Switch Funnel ports (`8443` ↔ `10000`) or manage daemon & OAuth lifecycle:**
  ```bash
  tether daemon restart --funnel-port 10000   # Turns off tether's old Funnel port; leaves Gul :443 untouched
  tether daemon status                        # Inspect UDS socket, PID, and service_state
  tether doctor                               # Zero-write TIDE-1 health and 0700/0600 permission check
  tether oauth set-password                   # Rotate OAuth pairing password anytime (no daemon restart required)
  tether oauth status                         # Inspect OAuth client, password status, pairing window, and token counts
  tether oauth revoke                         # Immediately revoke all active access and refresh tokens
  tether daemon install                       # Re-install/reload macOS LaunchAgent (xyz.rootkernel.tether)
  tether daemon uninstall --funnel-off        # Unload LaunchAgent, delete plist, stop daemon, disable tether Funnel
  ```
- **Optional — Enable dedicated `architect` Sorage Handoff & Memo workspace:**
  ```bash
  mkdir -p <workspace_root>/architect && git -C <workspace_root>/architect init
  sorage project add --name "Architect" --slug architect --dir <workspace_root>/architect
  ```
  Once initialized inside one of your configured `workspace_roots`, Gemini resolves `workspace: "architect"` via `workspace_list` and can exchange `sorage` Handoffs and Project Memos with local coding agents. See [`docs/ops/daemon-funnel-and-oauth-runbook.md`](docs/ops/daemon-funnel-and-oauth-runbook.md) for troubleshooting and emergency procedures.
- **Gemini Web & App Fast-Load and Metadata Refresh:** Tether publishes standard MCP `serverInfo.title`, concise `instructions` (`<= 400` chars), top-level `Tool.title`, and front-loaded descriptions within a `16 KiB` `tools/list` metadata budget (Gemini's client-side router still owns final eager vs. deferred placement). For snappier tool loading across Web, Desktop, and Mobile, mention `Tether` early or check it is enabled in the chat's Tools drawer, disable unused Connected Apps, install the updated `tether-aquarium` template from [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](docs/specs/workspace-herdr-and-aquarium-bridge.md#canonical-tether-aquarium-gemini-user-skill-template), keep `xyz.rootkernel.tether` warm, and toggle/re-save the Custom Connected App in Gemini Settings after upgrading `tether` to refresh cached MCP metadata.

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
tether oauth <init-client --redirect-uri <uri> | set-password [--password-stdin] | pair [--ttl-sec <1..600>] | status | revoke> [--json]

# Host-side Rendezvous Room CLI (for local coding agents via $use-tether)
tether room <open | turn | wait | read | list | close> [--json]
```

## Local Development

Required runtimes: Go `1.27.1+`, Git `2.39+`, and Python `3.11+` (`pytest`, `ruff` — see [`mise.toml`](mise.toml)).

```bash
make test-prepare   # mise preflight, gofmt -w, go vet, ruff format/check, and Markdown link/#anchor check
make test           # Tier 1 everyday gate: test-prepare -> test-unit -> test-int -> test-e2e
make test-deploy    # Tier 2 disjoint gate: static binary conformance, tide check --cli, & negative sentinels
make test-release   # Tier 3 disjoint gate: 12-room MCP <-> UDS concurrency soak & public hygiene checks
make release        # Clean-tree release-preflight -> test -> test-deploy -> test-release -> release/ bundle
make build          # Build ./bin/tether
```

See [`TESTING.md`](TESTING.md) for the `aquarium-test-contract/v2` stage map and [`docs/README.md`](docs/README.md) for specifications, ADRs, operations runbooks, and roadmap status.

## License

[MIT License](LICENSE) — Copyright (c) 2026 Root Kernel.
