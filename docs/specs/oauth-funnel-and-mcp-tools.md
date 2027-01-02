# OAuth 2.1, Tailscale Funnel, and 12-Tool Streamable HTTP MCP Catalog

*(Implemented `v0.1.1` normative contract across `internal/oauth` and `internal/mcp`.)*

## 1. Tailscale Funnel Topology and `Gul` Port Separation

1. **Loopback-only daemon bind:** `tether daemon run` binds HTTP exclusively on `listen_addr` (default `127.0.0.1:47502`).
2. **Dedicated Funnel HTTPS port (`8443` default) & Managed Port Switching:** Because `Gul` Cockpit serves on `:443` and Gemini Custom Connected Apps (`+ Custom` / `+ 맞춤`) reject registering two MCP servers on different paths of the same `host:port` origin, `tether` exposes its loopback listener on a dedicated Funnel port (`8443` default, or `10000` / `443`):
   ```bash
   tailscale funnel --bg --https=8443 47502
   ```
   `tether init` and `tether daemon <start|restart|install> [--funnel-port <443|8443|10000>]` inspect `tailscale status --json` and `tailscale funnel status --json` automatically, refuse with `FUNNEL_PORT_IN_USE` if the target HTTPS port already forwards to another local service (protecting `Gul` on `:443`), cleanly disable only `tether`'s prior Funnel port on port migrations, and synchronize `tailscale funnel --bg --https=<funnel_port> <listen_port>` whenever `public_base_url` is configured.

## 2. Closed-by-Default Single-Owner OAuth 2.1 (`PKCE S256`)

Gemini Custom Connected Apps discover OAuth metadata at `/.well-known/oauth-authorization-server`, enforce `PKCE (S256)`, and expect Refresh Tokens to remain stable across refreshes.

### 2.1 Endpoints Served on `listen_addr`

- **`GET /.well-known/oauth-authorization-server`:** Returns RFC 8414 JSON (`issuer`, `authorization_endpoint` at `<public_base_url>/oauth/authorize`, `token_endpoint` at `<public_base_url>/oauth/token`, `response_types_supported: ["code"]`, `grant_types_supported: ["authorization_code", "refresh_token"]`, `code_challenge_methods_supported: ["S256"]`, `token_endpoint_auth_methods_supported: ["client_secret_post", "client_secret_basic"]`). Omit `registration_endpoint` so third parties cannot perform open Dynamic Client Registration (`DCR`).
- **`GET /oauth/authorize` & `POST /oauth/authorize`:**
  - **Closed by default (`403 PAIRING_WINDOW_CLOSED`):** Whenever no unexpired local pairing lease exists in `<TETHER_HOME>/oauth/client.json` (`0600`), `/oauth/authorize` refuses all requests immediately with `403` and renders zero login form.
  - **10-minute disk-persisted pairing window (`tether oauth pair`) & WebCrypto Password Challenge-Response:** Running `tether oauth pair` opens a `<= 600s` (`10m`) pairing window persisted in `oauth/client.json` (surviving daemon restarts and displaying local timezone expiry). When an owner pairing password (`>= 12` chars with uppercase, lowercase, digit, and special character, stored as a salted `210,000`-iteration `PBKDF2-HMAC-SHA256` derived key in `0600` `oauth/password.json` via `tether init` or `tether oauth set-password`) is configured, `GET /oauth/authorize` issues a single-use `challenge_nonce` + KDF salt under a per-response CSP nonce; the browser derives the PBKDF2 key via WebCrypto (`crypto.subtle`), signs `HMAC-SHA256(derivedKey, challenge_nonce + ":" + client_id + ":" + code_challenge)`, wipes the password `<input>` before `POST` (sending zero plaintext password bytes over HTTP), and `POST /oauth/authorize` verifies the proof in constant time before consuming the pairing window and issuing a single-use `60s` authorization `code` (falling back to an 8-group one-time pairing code only when no password is configured).
- **`POST /oauth/token`:**
  - Verifies constant-time `client_id` + `client_secret` (`<TETHER_HOME>/oauth/client.json` `0600` SHA-256 digest).
  - On `grant_type=authorization_code`: consumes single-use `code`, verifies `BASE64URL(SHA256(code_verifier)) == code_challenge` (`PKCE S256`), and issues a short-lived `access_token` (`3600s`) plus a persistent `refresh_token` (stored only as SHA-256 digest in `oauth/client.json`).
  - **Stable Refresh Token rule (`grant_type=refresh_token`):** Issues a fresh `access_token` (`3600s`) and **returns the exact same `refresh_token` without invalidating it** so Gemini never drops the linked Custom App across token refreshes.
- **Instant revocation (`tether oauth revoke`):** Clears all stored access and refresh token digests immediately (`401 invalid_token` on any subsequent `/mcp` or `/oauth/token` call).

## 3. Streamable HTTP MCP Endpoint (`POST /mcp`) & Two-Track Catalog (`Standalone` 11-Tool vs `Aquarium` 12-Tool)

- **Transport & protocol:** Standard MCP **Streamable HTTP** (`POST /mcp`, accepting `application/json` and `text/event-stream`, MCP protocol revisions `2025-06-18` and `2025-11-25`, negotiating `2025-11-25` when `2025-03-26` is requested). Rejects unauthenticated calls with `401 Unauthorized` + `WWW-Authenticate: Bearer`.
- **Deterministic Two-Track `HostProfile` Resolution (`ADR-0005`):** At daemon startup, `internal/app` resolves `HostProfile{GOOS, ShellLabel, Mode}` into `internal/mcp`:
  - **`Aquarium` Profile (12 tools, includes `aquarium_load`):** Selected unconditionally whenever `strings.TrimSpace(cfg.AquariumPluginRoot) != ""` (**Safeguard 1** — zero `stat` probe so boot-time unmounted external volumes never drop `aquarium_load`), **or** when `TETHER_IGNORE_LOCAL_CONFIG != "1"` and `<userHome>/.gemini/config/plugins/aquarium` exists on disk. On `darwin`, `ServerInstructions` and `tools/list` JSON are byte-identical to `v0.1.1` (pinned by SHA-256 in `internal/mcp/mcp_test.go`), while `serverInfo.title` is uniformly `"Tether"` across all profiles; on `windows`, host/shell wording adapts to `Windows` and `PowerShell (pwsh)`.
  - **`Standalone` Profile (11 tools, omits `aquarium_load`):** Selected when `aquarium_plugin_root` is empty and (`TETHER_IGNORE_LOCAL_CONFIG == "1"` or the default Aquarium plugin directory is absent). Calls to `aquarium_load` fail closed with JSON-RPC `-32602` (`unknown tool`). Emits zero Aquarium/Sorage/ecosystem CLI tokens and advertises OS-accurate (`macOS` `/bin/zsh -lc` or `Windows` `PowerShell (pwsh)`) repository, file, terminal, **Pure Herdr Delegation** (`herdr_open` `[C] co-<id>` -> `herdr_send(wait=true)` -> `herdr_read` `OSC 7501` -> `herdr_close`), and `room_turn`/`room_wait` workflows.
- **Standard MCP Discovery Metadata & `16 KiB` Budget:**
  - Across all 4 `(GOOS × Mode)` profiles, `initialize` returns the uniform short ASCII `serverInfo.title` (`"Tether"`) and OS-/profile-accurate concise `instructions` (`<= 400` ASCII runes, zero mid-sentence periods before the trailing period) using standard MCP fields only (`0` proprietary `_meta` keys).
  - `tools/list` publishes top-level `Tool.title` matching `annotations.title`, front-loads `"Tether: "` plus English developer action verbs in each tool description's opening clause, omits mid-sentence periods (`.`) before the trailing period across every `Tool.description` (so Gemini first-sentence deferred-tool indexers never truncate trigger clauses), and enforces a serialized JSON ceiling of `<= 16,384` bytes (`16 KiB`). This ceiling is Tether's internal schema-bloat budget, not a hard guarantee against Gemini client-side deferred-tool routing or budget eviction.
- **UI Confirmation Alignment (`readOnlyHint`):** Gemini prompts for manual user confirmation before invoking tools where `readOnlyHint` is `false`. `tether` marks inspection, live Aquarium skill reads, and non-host-mutating `room_*` debate tools `readOnlyHint: true`, while marking every file edit, host command, and `herdr` session mutation `readOnlyHint: false`.

| # | Tool Name | `readOnlyHint` | `destructiveHint` | Purpose |
| --- | --- | --- | --- | --- |
| 1 | `workspace_list` | `true` | `false` | List configured `workspace_roots`, discovered Git repository aliases (`slug`, `path`, `branch`, `dirty`), and optional directory entries |
| 2 | `fs_read` | `true` | `false` | Read UTF-8 file lines (`workspace`, `rel_path`, `start_line`, `end_line`) or directory entries inside `workspace_roots` |
| 3 | `fs_edit` | `false` | `false` | Create a regular non-symlink file or atomically replace an exact target block (`workspace`, `rel_path`, `target`, `replacement`, `create`) |
| 4 | `term_exec` | `false` | `true` | Run a one-shot host command (`workspace`, `command`, `timeout_sec`) with login `PATH`/`mise` and `task-commit` guard |
| 5 | `herdr_list` | `true` | `false` | List discovered `herdr-core` sessions (`sessions[]`), workspace-scoped or `subagent_pane=1`/`owner=tether` terminals, `OSC 7501` states, and `owned_by_tether` flags (`runtime`: `"core"` default/only; other values return `UNSUPPORTED_RUNTIME`, plus optional `session`) |
| 6 | `herdr_open` | `false` | `false` | Open a new `tether`-owned `herdr-core` terminal (`runtime`, `session`, `workspace`, `name`, `command`) with `--label subagent_pane=1 --label owner=tether`, `c-<role>-<id>` / `[C] <role>-<id>` dual naming, and non-focus `Herdr.app` Space/Tab adoption on the `default` session (failing closed with `HERDR_CORE_UNAVAILABLE` if Core is stopped) |
| 7 | `herdr_read` | `true` | `false` | Read bounded unwrapped scrollback (`runtime`, `session`, `target`, `lines`) from an existing workspace-scoped or label-visible `herdr-core` (`hc`) terminal |
| 8 | `herdr_send` | `false` | `false` | Send command or multiline prompt input (`runtime`, `session`, `target`, `input`, `wait`, `allow_external`) to an `owner=tether` (or explicitly authorized) terminal after passing `HERDR_PANE_BLOCKED` and advisory `airlock.sock` `TAKEOVER_LOCKED` checks |
| 9 | `herdr_close` | `false` | `true` | Close/terminate an `owner=tether` (or explicitly authorized) `herdr-core` terminal (`runtime`, `session`, `target`, `allow_external`) cleanly after passing the advisory `airlock.sock` `TAKEOVER_LOCKED` check |
| 10 | `aquarium_load` | `true` | `false` | *(Aquarium profile only; omitted in Standalone)* Read live host Aquarium `SKILL.md` or `references/*.md` (`skill` accepting `<slug>` or `$aquarium:<slug>`, `ref_path` accepting `""`/`"SKILL.md"` or `"references/..."`) from `aquarium_plugin_root` or, for allowlisted paired tool skills, `<userHome>/.agents/skills/`, returning non-symlink `available_refs` on `SKILL.md` reads and `available_skill_refs`/`available_shared_refs` details on `AQUARIUM_REF_NOT_FOUND` |
| 11 | `room_turn` | `true` | `false` | Open/join a Rendezvous debate room, post the caller's turn (`after_seq`), and hold up to `25s` for the peer's reply |
| 12 | `room_wait` | `true` | `false` | Continue waiting up to `25s` after `"peer_thinking"` (or read the current room transcript immediately when `wait_sec == 0`) |
