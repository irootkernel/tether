# Tether

**Tether** (`tether`) is a cross-platform (`darwin/arm64`, `windows/arm64`, `windows/amd64`, `CGO_ENABLED=0`, zero WSL2) Remote MCP (`Streamable HTTP`) and local host IPC (`0600` UDS on macOS / Protected SDDL Named Pipe on Windows) daemon and CLI written in Go (`1.27.5+`). Over **Tailscale Funnel**, it connects **Gemini Web, Desktop, and Mobile** to your live macOS or Windows host environment, **`herdr-core` (`hc 0.1.23+`, backing Herdr Desktop and Herdr Mobile)**, two-track **`Standalone` (11-tool Pure Herdr)** vs **`Aquarium` (12-tool + 5-Mode `Sorage`)** MCP profiles, and **Rendezvous `room`** debates.

Tether removes Gemini's local sandbox limits while enforcing single-owner OAuth 2.1, `realpath` / Windows `GetFinalPathNameByHandleW` NTFS junction workspace containment, label-only `herdr-core` ownership, advisory `airlock` takeover checks, and roadmap `git commit` gating.

> Korean overview: [`README.ko.md`](README.ko.md) | Maintainer documentation index: [`docs/README.md`](docs/README.md)

## Key Capabilities

- **No-Sandbox Host Execution (macOS & Windows Native) & Two-Tier Workspace Targeting:** Runs natively under your macOS (`/bin/zsh -lc` with `mise` and `~/go/bin` after `~/.local/bin`) or Windows (hidden UTF-8 `pwsh.exe` / `powershell.exe` bound to a kill-on-close Win32 Job Object with `%USERPROFILE%\go\bin`, Scoop, and WinGet on `PATH`, zero WSL2) user session while confining `fs_read`, `fs_edit`, and `term_exec` to canonical `workspace_roots` (blocking symlinks and Windows `mklink /J` NTFS junctions) with short project aliases (`workspace_list`).
- **Two-Track MCP Profiles (`Standalone` 11-Tool vs `Aquarium` 12-Tool) & Paired `use-{tool}` Lookup:** Automatically serves a clean **11-tool `Standalone`** Pure Herdr catalog (omitting `aquarium_load` and all Aquarium/Sorage tokens) on unconfigured hosts, or the full **12-tool `Aquarium`** catalog (including `aquarium_load` with symlink/junction-safe `<userHome>/.agents/skills/` paired `use-{tool}` fallback, `gaori --json` Mode 1 Direct checks, and 5-Mode orchestration with an `Explicit-Only` Mode 2 pipeline gate) whenever `aquarium_plugin_root` is configured (even if an external volume is unmounted at boot) or detected.
- **Single `herdr-core` (`hc 0.1.23+`) Control & `[C]` Non-Focus Adoption:** Exposes `herdr_list`, `herdr_open`, `herdr_read`, `herdr_send`, and `herdr_close` against `herdr-core` (Herdr Desktop / Mobile) with non-starting `AF_UNIX` or Windows Named Pipe (`core.json` -> `\\.\pipe\herdr-core-<user>-<sess>.sock`) readiness probes, `[C] <role>-<id>` / `c-<role>-<id>` dual naming, non-focus Space/Tab adoption on the `default` session, label-only `subagent_pane=1` / `owner=tether` visibility and ownership, `HERDR_PANE_BLOCKED` protection, and advisory `airlock` `TAKEOVER_LOCKED` checks.
- **Rendezvous `Room` Live Debate Broker:** Connects two Gemini sessions (Gemini ↔ Gemini) or Gemini and a host-resident coding agent (`tether room ...` CLI via `$use-tether` over `0600` UDS or Windows Named Pipe) in multi-round debates using 25-second bounded-longpoll heartbeats, `readOnlyHint: true` turn passing, and `max_rounds` caps.
- **Interactive `tether init`, Auto-Start (`launchd` / Windows Task Scheduler), & Managed Tailscale Funnel + OAuth 2.1 (`PKCE S256`):** Interactive `tether init` provides pure-Go `Tab` directory completion (`~/`, `~\`, `C:\`), masked OAuth pairing password setup (`>= 12` chars stored via `PBKDF2-HMAC-SHA256`), re-run edit prompts, macOS `launchd` (`xyz.rootkernel.tether`) or UAC-free per-user Windows Task Scheduler (`\RootKernel\Tether` via `conhost.exe --headless`) login auto-start (`--no-autostart`, with `--no-launchd` alias), and collision-safe Tailscale Funnel port switching (`443` / `8443` / `10000`, protecting `Gul` `:443`) while keeping `/oauth/authorize` locked (`403`) outside a 10-minute `tether oauth pair` window.
- **Multi-Target Releases & `tide v0.1.1` Native Compliance (`0` Local STDIO MCP):** Ships `CGO_ENABLED=0` static builds for `darwin/arm64` (`.tar.gz`), `windows/arm64` (`.zip` / `.exe`), and `windows/amd64` (`.zip` / `.exe`) with one consolidated `SHA256SUMS` manifest, implementing `version` (7-surface `tide.contract/v1` with `ADR-0006` `surfaces.cli`), zero-write `doctor` (`service_state: "running" | "stopped"`), `config`, `clean`, `daemon`, and OS-neutral LF-locked `skills/use-tether` (`tide-tree-sha256/v1`) while keeping `surfaces.mcp.supported: false`.

## Installation & Quick Start

**Prerequisites:** Apple Silicon macOS (`darwin/arm64`) or Windows (`windows/arm64`, `windows/amd64` — native, no WSL2), Go `1.27.5+` (if building from source), Tailscale signed in with Funnel enabled on your tailnet, and (optional) `herdr-core` (`hc 0.1.23+` / Herdr Desktop), `airlock`, `gaori`, and `sorage`.

### 1. Build and Install `tether` + Paired Host Skill

**macOS:**
```bash
make build
install -m 0755 ./bin/tether ~/.local/bin/tether
rm -rf ~/.agents/skills/use-tether && cp -R skills/use-tether ~/.agents/skills/use-tether
tether version
```

**Windows (PowerShell — or extract `tether-v<version>-windows-<arch>.zip`):**
```powershell
$env:CGO_ENABLED = "0"
go build -trimpath -o "$env:USERPROFILE\.local\bin\tether.exe" ./cmd/tether
Remove-Item -Recurse -Force "$env:USERPROFILE\.agents\skills\use-tether" -ErrorAction SilentlyContinue
Copy-Item -Recurse -Force skills\use-tether "$env:USERPROFILE\.agents\skills\use-tether"
tether.exe version
```

### 2. Run Interactive Setup (`tether init`), Auto-Start (`launchd` / Task Scheduler), and Funnel

```bash
tether init
```

`tether init` walks through four prompts and handles daemon supervision and Tailscale Funnel setup:

1. **Multi-directory `workspace_roots` (`<Tab>` path autocomplete):** Type a path prefix (supports `~/`, `~\`, and `C:\`) and press `<Tab>` to autocomplete directories or view matching folder candidates. Add one or more project parent directories — each entry previews how many Git repositories were found and rejects unsafe roots (`$HOME`, `~/.ssh`, `%USERPROFILE%\AppData`, `<TETHER_HOME>`) — then press `Enter` on an empty line to finish.
2. **Tailscale Funnel port (`443`, `8443`, or `10000`):** Inspects `tailscale status --json` and `tailscale funnel status --json`. Any port already forwarding to another local service (such as `Gul` on `:443`) is marked protected and refused (`FUNNEL_PORT_IN_USE`); choose an unused port (`8443` default or `10000`) and press `Enter` to accept the detected MagicDNS `public_base_url`.
3. **Aquarium plugin root:** Accept the auto-detected `aquarium` plugin directory, `<Tab>`-complete a custom path, or enter `-` to skip (running Tether in 11-tool `Standalone` mode).
4. **OAuth pairing password:** Enter a masked pairing password (`>= 12` characters including uppercase, lowercase, digit, and special character). `tether` stores only a salted `PBKDF2-HMAC-SHA256` (`210,000` iterations) derived key in `<TETHER_HOME>/oauth/password.json` (`0600` on macOS / NTFS Protected DACL on Windows).

After writing `<TETHER_HOME>/config.yaml`, confirm `[Y/n]` to install login auto-start (**`~/Library/LaunchAgents/xyz.rootkernel.tether.plist`** on macOS or UAC-free per-user Task Scheduler task **`\RootKernel\Tether`** on Windows; pass `--no-autostart` to skip) and run `tailscale funnel --bg --https=<funnel_port> <listen_port>`.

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
- **Gemini Web & App Fast-Load, `"Tether: "` Front-Prefixing, and Metadata Refresh:** Tether publishes standard English MCP `serverInfo.title` (`"Tether"`), concise `instructions` (`<= 400` chars), top-level `Tool.title`, and mid-sentence-period-free front-loaded descriptions (`"Tether: ..."` + developer & Aquarium workflow triggers) within a `16 KiB` `tools/list` metadata budget (Gemini's client-side router still owns final eager vs. deferred placement). On the macOS Gemini Desktop App, simple local file and document reads or edits covered by Connected Folders proceed directly without requiring Tether; for CLI, Git, host shell, Herdr, or Rendezvous room workflows (and for Windows, Web, Mobile, or remote sessions), lead opening prompts with `"Tether: ..."` (followed by a colon or space) or `@Tether`, verify Tether is enabled in the chat's Tools drawer, disable unused Connected Apps, install the matching Gemini User Skill bundle from [`skills/gemini/`](#5-optional--standalone-gemini-user-skill-template-tether-host) (also shipped inside release archives), keep `xyz.rootkernel.tether` / `\RootKernel\Tether` warm, and toggle/re-save the Custom Connected App in Gemini Settings after upgrading `tether` to refresh cached MCP metadata.

### 5. Optional — Standalone Gemini User Skill Template (`tether-host`)

All 8 LF-locked Gemini User Skills are checked in directly under `skills/gemini/` (and bundled under `skills/gemini/` inside every macOS `.tar.gz` and Windows `.zip` release archive) across the `2×2` `(macOS / Windows × Standalone 11-tool / Aquarium 12-tool)` boundary — with **zero duplicated inline prose** in docs:

- **Shared Review Core (both `Standalone` and `Aquarium`, macOS & Windows, each `<= 4,096` B):**
  - [`skills/gemini/tether-herdr-review/SKILL.md`](skills/gemini/tether-herdr-review/SKILL.md) — report-only static Herdr review (`1`-reviewer default, `Zero-Finding Legitimacy`, anti-over-verification / anti-over-immersion, dual-OS `.omc/` cleanup)
  - [`skills/gemini/tether-herdr-review-repeat/SKILL.md`](skills/gemini/tether-herdr-review-repeat/SKILL.md) — pre-edit `git diff --` guard, `converge` (Deadlock Circuit Breaker) & `apply-and-close`
  - [`skills/gemini/tether-review-triage/SKILL.md`](skills/gemini/tether-review-triage/SKILL.md) — anti-bloat `Accept`/`Defer`/`Reject` triage for both Tether reviewers and pasted non-Tether chat critiques (`Surface absence != valid defect`, `>= 5` `Reject == 0` auto-recheck, `Zero-Bloat Remedy`)
- **Standalone Bundle (`w/o Aquarium`, 11-tool profile — `0` skills required, optional install):**
  - [`skills/gemini/tether-host/SKILL.md`](skills/gemini/tether-host/SKILL.md) (+ optional Korean [`tether-host-ko`](skills/gemini/tether-host-ko/SKILL.md), see [`README.ko.md`](README.ko.md#6-선택-사항--standalone-사용자용-한국어-호출-보조-스킬-tether-host-ko)) plus the 3 shared review skills above.
- **Aquarium Bundle (`w/ Aquarium`, 12-tool profile):**
  - [`skills/gemini/tether-aquarium/SKILL.md`](skills/gemini/tether-aquarium/SKILL.md) (+ optional Korean [`tether-aquarium-ko`](skills/gemini/tether-aquarium-ko/SKILL.md)), [`skills/gemini/tether-task-commit/SKILL.md`](skills/gemini/tether-task-commit/SKILL.md) (dual-OS POSIX + PowerShell commit-guard leaf), plus the 3 shared review skills above (see [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](docs/specs/workspace-herdr-and-aquarium-bridge.md#canonical-tether-aquarium-gemini-user-skill-template) for full contract details).

> **Mutually Exclusive Router Families:** Never enable both `tether-host` / `tether-host-ko` and `tether-aquarium` / `tether-aquarium-ko` simultaneously in the same Gemini account. Enable `tether-host*` only for Standalone (`11`-tool) setups; enable `tether-aquarium*` + `tether-task-commit` only for Aquarium (`12`-tool) setups.

## CLI Surface (`v0.1.1`)

```bash
# Interactive onboarding & re-configuration wizard (Tab directory autocomplete)
tether init [--restart] [--no-autostart] [--no-launchd] [--no-funnel]

# TIDE-CLI & TIDE-1 introspection
tether version [--json | --contract --json]
tether doctor [--json | --contract --json]
tether config <show | init | reset [--dry-run | --yes]> [--json]
tether clean (--older-than <Nd> | --all) [--dry-run] [--json]

# Daemon, auto-start (macOS launchd / Windows Task Scheduler \RootKernel\Tether), Funnel switching, & OAuth 2.1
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
