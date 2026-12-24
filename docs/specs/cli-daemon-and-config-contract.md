# CLI, Daemon, and Config Contract

*(Implemented `v0.1.0` normative contract across `internal/cli`, `internal/config`, and `internal/daemon`.)*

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
| `default_runtime` | `"tui" \| "core"` | `"tui"` | Default `herdr` runtime when MCP `herdr_*` calls omit `runtime` |
| `tui_session` | Session slug or `""` | `""` | Target `herdr-tui` `--session` name (`""` targets the default `herdr` TUI session) |
| `aquarium_plugin_root` | Canonical absolute path or `""` | `""` | Host Aquarium plugin root (`.../plugins/aquarium`) for `aquarium_load` (`""` probes `~/.gemini/config/plugins/aquarium` read-only) |
| `scrollback_lines` | Integer `64..10000` | `500` | Default bounded line count returned by `herdr_read` |
| `audit_retention_days` | Integer `1..365` | `14` | Default retention age used by `tether clean` recommendations |

## 3. `tether` Subcommands and `tether.envelope/v1`

Non-`TIDE` operational commands emit `tether.envelope/v1` when `--json` is passed:
- Success: `{"schema":"tether.envelope/v1","ok":true,"data":<object>,"request_id":"<id>"}`
- Error: `{"schema":"tether.envelope/v1","ok":false,"error":{"code":"<CODE>","message":"<msg>","retryable":false},"request_id":"<id>"}`

1. **`tether version [--json | --contract --json]`** and **`tether doctor [--json | --contract --json]`**: Conform strictly to [`tide-and-aquarium-tobe.md`](tide-and-aquarium-tobe.md) (human first line `"tether v0.1.0 — <status> (service: <state>)"`).
2. **`tether config <show | init | reset [--dry-run | --yes]> [--json]`** and **`tether clean (--older-than <Nd> | --all) [--dry-run] [--json]`**: Conform strictly to [`tide-and-aquarium-tobe.md`](tide-and-aquarium-tobe.md).
3. **`tether daemon <run | start | stop | restart | status> [--json]`**:
   - `run`: Acquires `flock` on `run/tether.lock`, strips `AQUARIUM_CONTEXT`, unlinks stale `run/tether.sock`, binds `0600` UDS + loopback `listen_addr`, and drains cleanly on `SIGINT`/`SIGTERM` without touching `herdr`, `hc`, or `tailscale` processes.
   - `start` / `stop` / `restart` / `status`: Idempotent background lifecycle supervision (`status` exits `0` in both `running` and `stopped` states, printing `"tether daemon: <running|stopped> (socket: <path>[, pid: <pid>])"` in human mode).
4. **`tether oauth <init-client | pair | status | revoke> [--json]`**: Specified in [`oauth-funnel-and-mcp-tools.md`](oauth-funnel-and-mcp-tools.md).
5. **`tether room <open | turn | wait | read | list | close> [--json]`**: Communicates with the running daemon over local `0600` UDS (`run/tether.sock`), specified in [`rendezvous-room-protocol.md`](rendezvous-room-protocol.md).
