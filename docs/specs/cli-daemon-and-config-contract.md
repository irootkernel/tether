# CLI, Daemon, and Config Contract

*(Implemented `v0.1.1` normative contract across `internal/cli`, `internal/config`, and `internal/daemon`.)*

## 1. Home Directory, Permissions, and Socket Path Budget

- **User-global home (`<TETHER_HOME>`):** Resolves `TETHER_HOME` first (when non-empty), then `${ROOT_KERNEL_HOME:-~/.root-kernel}/tether`.
  - Created lazily with mode `0700` **only** by mutating commands (`tether config init`, `tether config reset --yes`, `tether oauth init-client`, `tether daemon run|start|restart`). Read-only commands (`version`, `doctor`, `config show`, `config reset --dry-run`, `daemon status`, `oauth status`, `room list|read`, `clean --dry-run`) NEVER create directories or files.
  - Every path segment inside `<TETHER_HOME>` (`run/`, `logs/`, `oauth/`, `config.yaml`, `tether.sock`) is verified via `lstat` and rejected if symlinked or group/world-accessible (`mode & 0o077 != 0`).
- **Local UDS socket:** `<TETHER_HOME>/run/tether.sock` (`mode 0600` inside `0700` `run/`, ~`50` bytes on `/Users/<user>/.root-kernel/tether/run/tether.sock` — strictly `<= 103` UTF-8 bytes, enforcing macOS `LOCAL_PEERCRED` same-UID peer check).
- **Loopback HTTP listener:** Configured by `listen_addr` (default `"127.0.0.1:47502"`). `tether` rejects any non-loopback IP (`!ip.IsLoopback()`) at config validation and daemon startup (`exit 1`) so external traffic can enter **only** via Tailscale Funnel TLS termination.
- **Lock & audit files:** `<TETHER_HOME>/run/tether.lock` (`0600`, `flock(LOCK_EX|LOCK_NB)`), `<TETHER_HOME>/oauth/client.json` (`0600`, argon2id/SHA-256 secret digest + issued token hashes), and `<TETHER_HOME>/logs/audit.jsonl` (`0600`, redacted tool/OAuth/room event log).

## 2. Strict Flat `config.yaml` Grammar (`<TETHER_HOME>/config.yaml`)

Uses the strict flat `key: value` subset (no nested YAML blocks, no duplicate keys, mode `0600`):

| Key | Type & Bounds | Default | Purpose |
| --- | --- | --- | --- |
| `listen_addr` | Loopback `host:port` (`127.0.0.1:<0..65535>` or `[::1]:<port>`) | `"127.0.0.1:47502"` | Local HTTP bind target forwarded by `tailscale funnel --bg --https=<funnel_port>` |
| `funnel_port` | `443 \| 8443 \| 10000` | `8443` | Recommended Tailscale Funnel external HTTPS port (defaults to `8443` to avoid `Gul` `:443` collision) |
| `public_base_url` | `https://...` URL or `""` | `""` | Canonical external HTTPS base URL (e.g., `"https://mac.tailnet.ts.net:8443"`) advertised in `/.well-known/oauth-authorization-server` |
| `workspace_roots` | Comma-separated canonical absolute paths (`/...`) | `""` | Allowed filesystem roots for `workspace_list`, `fs_*`, `term_exec`, and `herdr_*` (`""` denies all workspace file/exec calls fail-closed until configured) |
| `aquarium_plugin_root` | Canonical absolute path or `""` | `""` | Host Aquarium plugin root (`.../plugins/aquarium`) for `aquarium_load` (`""` probes `~/.gemini/config/plugins/aquarium` read-only) |
| `scrollback_lines` | Integer `64..10000` | `500` | Default bounded line count returned by `herdr_read` |
| `audit_retention_days` | Integer `1..365` | `14` | Default retention age used by `tether clean` recommendations |

> **Upgrade compatibility:** Deprecated keys `default_runtime` and `tui_session` are silently accepted and ignored when loading an existing `config.yaml` (unknown keys still fail closed). Neither key is written by `tether config init` or `tether init`.

## 3. `tether` Subcommands and `tether.envelope/v1`

Non-`TIDE` operational commands emit `tether.envelope/v1` when `--json` is passed:
- Success: `{"schema":"tether.envelope/v1","ok":true,"data":<object>,"request_id":"<id>"}`
- Error: `{"schema":"tether.envelope/v1","ok":false,"error":{"code":"<CODE>","message":"<msg>","retryable":false},"request_id":"<id>"}`

1. **`tether version [--json | --contract --json]`** and **`tether doctor [--json | --contract --json]`**: Conform strictly to [`tide-and-aquarium-tobe.md`](tide-and-aquarium-tobe.md) (human first line `"tether v0.1.1 — <status> (service: <state>)"`). `doctor` includes a non-starting, non-blocking `herdr_core.readiness` `AF_UNIX` JSON-RPC 2.0 probe (`hello` -> `server.status`, always `pass` when stopped) and checks optional `hc`, `herdr-app`, and `tailscale` binaries.
2. **`tether init [--restart] [--no-launchd] [--no-funnel]`**: Interactive 4-step TTY onboarding and re-configuration wizard (`[1/4]` `workspace_roots` with pure-Go `CGO_ENABLED=0` `Tab` directory completion, `[2/4]` loopback bind & Tailscale Funnel port `443` / `8443` / `10000` with MagicDNS discovery and `FUNNEL_PORT_IN_USE` collision protection, `[3/4]` `aquarium_plugin_root`, and `[4/4]` OAuth pairing password). Supports re-run current-value prompts (`Keep` vs `Change`), optional `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` auto-start installation, and automatic `tether daemon restart` + Tailscale Funnel sync on config edits. Non-TTY stdin exits `2` immediately directing automated callers to `tether config init`.
3. **`tether config <show | init | reset [--dry-run | --yes]> [--json]`** and **`tether clean (--older-than <Nd> | --all) [--dry-run] [--json]`**: Conform strictly to [`tide-and-aquarium-tobe.md`](tide-and-aquarium-tobe.md).
4. **`tether daemon <run | start | stop | restart | status | install | uninstall> [--funnel-port <443|8443|10000>] [--no-funnel] [--funnel-off] [--json]`**:
   - `run`: Acquires `flock` on `run/tether.lock`, strips `AQUARIUM_CONTEXT`, unlinks stale `run/tether.sock`, binds `0600` UDS + loopback `listen_addr`, and drains cleanly on `SIGINT`/`SIGTERM` without touching `herdr-core` (`hc`) or `tailscale` processes.
   - `install` / `uninstall`: Manages macOS `launchd` LaunchAgent `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` (`RunAtLoad: true`, `KeepAlive: true`, `PATH` including `~/.local/share/mise/shims`, `~/.local/bin`, **`~/go/bin`**, and `/opt/homebrew/bin`, plus `TETHER_HOME`) via `launchctl bootstrap` / `bootout` / `kickstart -k`. Re-running `tether daemon install` refreshes an existing plist's `PATH`.
   - `start` / `stop` / `restart` / `status`: `launchd`-aware background lifecycle supervision (`restart` reloads via `launchctl kickstart -k` when the LaunchAgent is installed for `<TETHER_HOME>`, updates `funnel_port` / `public_base_url` when `--funnel-port` is passed, and synchronizes `tailscale funnel --bg --https=<funnel_port>` whenever `public_base_url` is configured; `status` exits `0` in both `running` and `stopped` states, printing `"tether daemon: <running|stopped> (socket: <path>[, pid: <pid>])"` in human mode).
5. **`tether oauth <init-client | set-password | pair | status | revoke> [--json]`**: Specified in [`oauth-funnel-and-mcp-tools.md`](oauth-funnel-and-mcp-tools.md).
6. **`tether room <open | turn | wait | read | list | close> [--json]`**: Communicates with the running daemon over local `0600` UDS (`run/tether.sock`), specified in [`rendezvous-room-protocol.md`](rendezvous-room-protocol.md).
