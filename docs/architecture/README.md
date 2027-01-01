# Architecture

Tether is a standalone cross-platform (`darwin/arm64`, `windows/arm64`, `windows/amd64`, `CGO_ENABLED=0`, zero WSL2, zero Session-0 SCM) host infrastructure daemon and CLI (`tether`, Go `1.27.5+`, `0` local STDIO MCP) paired with `skills/use-tether`. It provides a secure, No-sandbox remote control cable connecting **Gemini Web, Desktop, and Mobile** (via Custom Connected Apps / Remote MCP over Tailscale Funnel) to the live macOS or Windows host environment, the single **`herdr-core` (`hc 0.1.23+`)** runtime backing **Herdr Desktop** and **Herdr Mobile**, two-track **`Standalone` (11-tool Pure Herdr)** vs **`Aquarium` (12-tool + 5-Mode `Sorage`)** MCP profiles, and **Rendezvous `room`** multi-session debates.

## Core Architectural Topology

```text
[Gemini Web / Desktop / Mobile (+ Custom MCP)]
        |  HTTPS: https://<node>.<tailnet>.ts.net:8443/mcp (Tailscale Funnel, disjoint from Gul :443)
        |  Auth: Closed-by-default OAuth 2.1 (PKCE S256, <= 600s local `tether oauth pair`, stable Refresh Token)
        v
[Loopback Listener: 127.0.0.1:47502] -----> [Tether Daemon (`tether daemon run`)] <----- [Local IPC: UDS (0600, LOCAL_PEERCRED) | Win Named Pipe (SDDL + owner-SID)]
                                              |  1. Two-tier `workspace_roots` + alias containment (`fs_*`, `term_exec` + commit guard; `/bin/zsh` or Job-Object `pwsh.exe`)
                                              |  2. Two-track MCP profile: `Standalone` (11-tool Pure Herdr) vs `Aquarium` (12-tool + `aquarium_load` + 5-Mode `Sorage`)
                                              |  3. Single `herdr-core` (`hc 0.1.23+`, non-starting AF_UNIX / Named Pipe probe, `[C]`/`c-`, `subagent_pane=1`/`owner=tether`, `airlock` guard)
                                              |  4. Rendezvous `room` broker (25s bounded-longpoll, `max_rounds`, `readOnlyHint: true`)
                                              v
                     [Real macOS or Windows Host Session (`mise`, Git, `herdr-core` / Herdr Desktop, optional `airlock` & `sorage`)]
```

1. **Dual Transport Isolation (`ADR-0001`, `ADR-0005`):**
   - **External Remote MCP path:** Binds strictly to loopback `127.0.0.1:47502` behind a dedicated Tailscale Funnel port (`8443` or `10000`, never colliding with `Gul` on `:443` and never binding `0.0.0.0`). Every `/mcp` request requires an OAuth 2.1 Bearer token.
   - **Local host CLI / AI path:** On macOS, binds `<TETHER_HOME>/run/tether.sock` (`mode 0600`, `<= 103`-byte `sun_path`, kernel `LOCAL_PEERCRED` same-UID verification). On Windows, binds `\\.\pipe\tether-<hash16>` (`CreateNamedPipeW` with `FILE_FLAG_FIRST_PIPE_INSTANCE`, `PIPE_REJECT_REMOTE_CLIENTS`, and Protected SDDL DACL `O:<CurrentUserSID>D:P(A;;GA;;;SY)(A;;GA;;;<CurrentUserSID>)`; clients open with `SECURITY_SQOS_PRESENT | SECURITY_IDENTIFICATION` and verify owner SID via `GetSecurityInfo`). Local CLI and `tether room` calls require zero network ports or Bearer tokens.
2. **Closed-by-Default OAuth 2.1 Pairing & Zero Local STDIO MCP (`ADR-0002`):**
   - `/oauth/authorize` refuses all external traffic (`403 PAIRING_WINDOW_CLOSED`) unless unlocked for `<= 600s` (`10m`) by `tether oauth pair` on the local host. Refresh Tokens remain non-rotating across refreshes so Gemini never triggers repeated re-linking prompts.
   - `tide.contract/v1` declares `surfaces.mcp.supported: false` so local coding harnesses (`agy`, Claude Code, Codex, ZCode) incur zero duplicate STDIO MCP prompt overhead.
3. **Compile-Time OS Adapters & Two-Track MCP Profiles (`ADR-0005`):**
   - Platform-specific IPC, NTFS Protected DACL / POSIX `0700`/`0600` security, `flock` / `LockFileEx`, `launchd` (`xyz.rootkernel.tether`) / Windows Task Scheduler (`\RootKernel\Tether` via `conhost.exe --headless`), `/bin/zsh -lc` / Win32 Job Object UTF-8 `pwsh.exe`, `filepath.EvalSymlinks` / `GetFinalPathNameByHandleW` junction containment, shell-specific commit guards, `herdr-core` Named Pipe + `AF_UNIX` probes, and raw TTY / Win32 Console VT live in `*_darwin.go` and `*_windows.go` files.
   - `internal/app` resolves `HostProfile{GOOS, ShellLabel, Mode}` into `internal/mcp`: configured `aquarium_plugin_root` (even if unmounted at boot) or detected default plugin dir (when `TETHER_IGNORE_LOCAL_CONFIG != "1"`) serves the 12-tool **`Aquarium`** catalog (byte-identical on `darwin`); unconfigured or isolated hosts serve the 11-tool **`Standalone`** catalog (`aquarium_load` omitted) tailored to Pure Herdr delegation.
4. **Single `herdr-core` Non-Invasive Lifecycle, Airlock Guard & Optional 5-Mode `Sorage` (`ADR-0004`):**
   - Targets only `herdr-core` (`hc 0.1.23+`) with a non-starting `AF_UNIX` or Windows Named Pipe JSON-RPC 2.0 readiness probe (`hello` -> `server.status`), `[C] <role>-<id>` / `c-<role>-<id>` dual naming, non-focus Herdr Desktop Space/Tab adoption, label-only `subagent_pane=1` / `owner=tether` visibility and ownership, and an advisory `airlock` `TAKEOVER_LOCKED` check before mutations or closes. Restarting `tether` never kills `hc` terminals.
5. **Rendezvous `Room` Multi-Session Broker (`ADR-0003`):**
   - Bridges Gemini ↔ Gemini and Gemini ↔ host AI (`$use-tether` CLI) debates using 25-second bounded-longpoll heartbeats (`status: "peer_thinking"`), `readOnlyHint: true` turn progression, and `max_rounds` ceilings.

## Package Responsibilities

| Package / Directory | Responsibility |
| --- | --- |
| [`cmd/tether/`](../../cmd/tether/) | Thin `main` entrypoint binding `os.Args`, stdio streams, and `0`/`1`/`2` exit status into `internal/app` |
| [`internal/app/`](../../internal/app/) | Clean Architecture composition root (`BuildDaemonHooks`, `BuildDaemonHooksWithEnv`, `Run`) resolving `HostProfile` and wiring domain services (`workspace`, `herdr`, `room`, `oauth`) into MCP, local IPC (`/v1/room/*`, `/v1/oauth/*`), loopback HTTP, and `internal/cli` |
| [`internal/domain/`](../../internal/domain/) | Transport-neutral core errors (`*domain.Error`), inward ports (`WorkspacePort`), and process environment scrubbing |
| [`internal/cli/`](../../internal/cli/) | `TIDE-CLI` parser, cross-platform raw-TTY / Win32 Console VT 4-step `init` wizard (`termios_darwin.go`, `termios_windows.go`), `--no-autostart` (`--no-launchd` alias), and human/JSON formatters for `version`, `doctor`, `config`, `clean`, `daemon`, `oauth`, and `room` |
| [`internal/config/`](../../internal/config/) | `TETHER_HOME` / `ROOT_KERNEL_HOME` resolution, `< 103`-byte UDS / Named Pipe endpoint validation, `0700`/`0600` POSIX (`security_darwin.go`) & NTFS Protected DACL + `GetFinalPathNameByHandleW` (`security_windows.go`, `path_windows.go`) checks, and strict flat `config.yaml` loader |
| [`internal/daemon/`](../../internal/daemon/) | Foreground/background supervision, `flock` / `LockFileEx` locking (`lock_darwin.go`, `lock_windows.go`), `launchd` (`launchd.go`) & Windows Task Scheduler `\RootKernel\Tether` (`taskscheduler_windows.go`), detached spawning & Windows `TETHER_PREVENT_SLEEP=1` (`proc_darwin.go`, `proc_windows.go`), `AQUARIUM_CONTEXT` stripping, UDS / Named Pipe (`ipc_darwin.go`, `ipc_windows.go`) + loopback HTTP lifecycles, and global `clean.go` |
| [`internal/oauth/`](../../internal/oauth/) | Closed-by-default single-owner OAuth 2.1 (`PKCE S256`) split across stat-cached `store.go`, salted `PBKDF2-HMAC-SHA256` / WebCrypto `HMAC-SHA256` `password.go`, pure `service.go`, `http_adapter.go`, and `0600` / Protected-DACL `audit.go` |
| [`internal/mcp/`](../../internal/mcp/) | Streamable HTTP (`POST /mcp`) JSON-RPC server, Bearer middleware, `HostProfile` resolution (`profile.go`), two-track `Standalone` (11-tool) vs `Aquarium` (12-tool) schema/annotation catalog (`catalog.go`), and `tools_adapter.go` |
| [`internal/workspace/`](../../internal/workspace/) | Transport-free 2-tier `workspace_roots` + TTL-cached zero-subprocess alias resolution, atomic `fs_edit`, `/bin/zsh -lc` (`exec_darwin.go`) & Job-Object UTF-8 `pwsh.exe` (`exec_windows.go`) `term_exec`, POSIX & PowerShell commit guards (`commit_guard_*.go`), and `aquarium_load` |
| [`internal/herdr/`](../../internal/herdr/) | Transport-free single `herdr-core` (`hc 0.1.23+`) runtime adapter with non-starting `AF_UNIX` (`ipc_darwin.go`) & `core.json` / Named Pipe / `AF_UNIX` (`ipc_windows.go`) probes, `[C]`/`c-` dual naming, non-focus Herdr Desktop adoption, label-only visibility/ownership, and advisory `airlock` guard |
| [`internal/room/`](../../internal/room/) | Transport-free Rendezvous debate broker (`model.go`, out-of-lock `store.go`, `broker.go` with bounded concluded-room eviction) |
| [`internal/tide/`](../../internal/tide/) | `tide.contract/v1`, `tide.doctor/v1`, `tide.error/v1`, and build-embedded `tide-tree-sha256/v1` skill digest |
| [`skills/use-tether/`](../../skills/use-tether/) | OS-neutral distributed Agent Skill (`SKILL.md <= 5,939` B + `references/`) LF-locked and bound by `tide-tree-sha256/v1` |
