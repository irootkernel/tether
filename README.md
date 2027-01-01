# Tether

**Tether** (`tether`) is a Mac-local Remote MCP (`Streamable HTTP`) and Unix domain socket (`UDS`) daemon and CLI written in Go (`1.27.5+`). Over **Tailscale Funnel**, it connects **Gemini Web, Desktop, and Mobile** to your live macOS host environment, **`herdr-core` (`hc 0.1.23+`, backing `Herdr.app` and Herdr Mobile)**, **Aquarium** workflows, 5-Mode **`Sorage`** orchestration, and **Rendezvous `room`** debates.

Tether removes Gemini's local sandbox limits while enforcing single-owner OAuth 2.1, `realpath` workspace containment, label-only `herdr-core` ownership, advisory `airlock.sock` takeover checks, and Aquarium `task-commit` gating.

> Korean overview: [`README.ko.md`](README.ko.md) | Maintainer documentation index: [`docs/README.md`](docs/README.md)

## Key Capabilities

- **No-Sandbox Host Execution & Two-Tier Workspace Targeting:** Runs under your macOS user session (inheriting login `PATH`, `mise` shims, and `~/go/bin` after `~/.local/bin`) while confining file reads/edits (`fs_read`, `fs_edit`) and shell execution (`term_exec`) to `realpath`-verified `workspace_roots` with short project aliases (`workspace_list`).
- **Single `herdr-core` (`hc 0.1.23+`) Control & `[C]` Non-Focus Adoption:** Exposes `herdr_list`, `herdr_open`, `herdr_read`, `herdr_send`, and `herdr_close` against `herdr-core` (`Herdr.app` / Mobile) with a non-starting `AF_UNIX` readiness probe, `[C] <role>-<id>` / `c-<role>-<id>` dual naming, non-focus Space/Tab adoption on the `default` session, label-only `subagent_pane=1` / `owner=tether` visibility and ownership, `HERDR_PANE_BLOCKED` protection, and advisory `airlock.sock` `TAKEOVER_LOCKED` checks.
- **Aquarium Hybrid Execution & 5-Mode `Sorage` Orchestration:** Streams live host Aquarium `SKILL.md` and `references/*.md` files on demand (`aquarium_load`, accepting canonical or `$aquarium:`-prefixed slugs, explicit `ref_path: "SKILL.md"`, and returning `available_refs` discovery lists), blocks raw roadmap `git commit` inside `term_exec`, runs fast Mode 1 Direct checks with `gaori --json` (`<= 25s` / `timeout_sec: 30`), delegates single-repo work via Mode 2 Level-1 `Sorage Channel` (`[C] co-<id>`), coordinates multi-project Mode 3 `Sorage Exchange` (`[C] ex-<short8>`), handles Mode 4 async Handoffs/Memos (`workspace: "architect"`), and runs Mode 5 live Rendezvous debates.
- **Rendezvous `Room` Live Debate Broker:** Connects two Gemini sessions (Gemini ↔ Gemini) or Gemini and a host-resident coding agent (`tether room ...` CLI via `$use-tether`) in multi-round debates using 25-second bounded-longpoll heartbeats, `readOnlyHint: true` turn passing, and `max_rounds` caps.
- **Interactive `tether init`, macOS `launchd` Auto-Start, & Managed Tailscale Funnel + OAuth 2.1 (`PKCE S256`):** Interactive `tether init` provides pure-Go `Tab` directory completion for multi-directory `workspace_roots`, masked OAuth pairing password setup (`>= 12` chars with upper/lower/digit/special stored via `PBKDF2-HMAC-SHA256`), re-run edit prompts, `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` login/boot supervision, and collision-safe Tailscale Funnel port switching (`443` / `8443` / `10000`, protecting `Gul` `:443`) while keeping `/oauth/authorize` locked (`403`) outside a 10-minute `tether oauth pair` window.
- **`tide v0.1.1` (`TIDE-CLI` / `TIDE-1`, `ADR-0006`) Native Compliance (`0` Local STDIO MCP):** Implements `version` (7-surface `tide.contract/v1` with `surfaces.cli` Read-Only / Write & `state_scopes` metadata), zero-write `doctor` (`service_state: "running" | "stopped"`), `config`, `clean`, `daemon`, and `skills/use-tether` (`tide-tree-sha256/v1`) while keeping `surfaces.mcp.supported: false` so local coding hosts incur zero duplicate STDIO MCP overhead.

## Installation & Quick Start

**Prerequisites:** Apple Silicon macOS (`darwin/arm64`), Go `1.27.5+`, Tailscale signed in with Funnel enabled on your tailnet, and (optional) `herdr-core` (`hc 0.1.23+` / `Herdr.app`), `airlock`, `gaori`, and `sorage`.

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

`tether init` walks through four prompts and handles daemon supervision and Tailscale Funnel setup:

1. **Multi-directory `workspace_roots` (`<Tab>` path autocomplete):** Type a path prefix (supports `~/`) and press `<Tab>` to autocomplete directories or view matching folder candidates. Add one or more project parent directories — each entry previews how many Git repositories were found and rejects unsafe roots (`$HOME`, `~/.ssh`, `<TETHER_HOME>`) — then press `Enter` on an empty line to finish.
2. **Tailscale Funnel port (`443`, `8443`, or `10000`):** Inspects `tailscale status --json` and `tailscale funnel status --json`. Any port already forwarding to another local service (such as `Gul` on `:443`) is marked protected and refused (`FUNNEL_PORT_IN_USE`); choose an unused port (`8443` default or `10000`) and press `Enter` to accept the detected MagicDNS `public_base_url`.
3. **Aquarium plugin root:** Accept the auto-detected `aquarium` plugin directory, `<Tab>`-complete a custom path, or enter `-` to skip.
4. **OAuth pairing password:** Enter a masked pairing password (`>= 12` characters including uppercase, lowercase, digit, and special character). `tether` stores only a salted `PBKDF2-HMAC-SHA256` (`210,000` iterations) derived key in `~/.root-kernel/tether/oauth/password.json` (`0600`).

After writing `~/.root-kernel/tether/config.yaml` (`0600`), confirm `[Y/n]` to install and load **`~/Library/LaunchAgents/xyz.rootkernel.tether.plist`** (`RunAtLoad` + `KeepAlive` with `mise`, `~/go/bin`, and Homebrew on `PATH` so `tether` starts automatically at login) and run `tailscale funnel --bg --https=<funnel_port> <listen_port>`.

*(Upgrading from an earlier install? Deprecated `default_runtime` and `tui_session` keys in `config.yaml` are silently ignored. Re-run `tether daemon install` once to add `~/go/bin` to your existing LaunchAgent plist `PATH`.)*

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
- **Gemini Web & App Fast-Load, `"Tether: "` Front-Prefixing, and Metadata Refresh:** Tether publishes standard English MCP `serverInfo.title`, concise `instructions` (`<= 400` chars), top-level `Tool.title`, and mid-sentence-period-free front-loaded descriptions (`"Tether: ..."` + developer & Aquarium workflow triggers) within a `16 KiB` `tools/list` metadata budget (Gemini's client-side router still owns final eager vs. deferred placement). On the macOS Gemini Desktop App, simple local file and document reads or edits covered by Connected Folders proceed directly without requiring Tether; for CLI, Git, host shell, Herdr, or Rendezvous room workflows (and for Web, Mobile, or remote sessions), lead opening prompts with `"Tether: ..."` (followed by a colon or space) or `@Tether`, verify Tether is enabled in the chat's Tools drawer, disable unused Connected Apps, install the canonical `tether-aquarium` skill from [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](docs/specs/workspace-herdr-and-aquarium-bridge.md#canonical-tether-aquarium-gemini-user-skill-template) so Turn 1 unlocks all 12 tools in one batch (see [`README.ko.md`](README.ko.md) for the optional Korean `tether-aquarium-ko` trigger companion skill), keep `xyz.rootkernel.tether` warm, and toggle/re-save the Custom Connected App in Gemini Settings after upgrading `tether` to refresh cached MCP metadata.

## CLI Surface (`v0.1.1`)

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

Required runtimes: Go `1.27.5+`, Git `2.39+`, and Python `3.11+` (`pytest`, `ruff` — see [`mise.toml`](mise.toml)).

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
