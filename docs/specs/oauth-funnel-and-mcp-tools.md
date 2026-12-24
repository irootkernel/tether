# OAuth 2.1, Tailscale Funnel, and 12-Tool Streamable HTTP MCP Catalog

*(Implemented `v0.1.0` normative contract across `internal/oauth` and `internal/mcp`.)*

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
  - **Closed by default (`403 PAIRING_WINDOW_CLOSED`):** Whenever no unexpired local pairing lease exists in `internal/oauth`, `/oauth/authorize` refuses all requests immediately with `403` and renders zero login form.
  - **5-minute local pairing lease (`tether oauth pair`):** Running `tether oauth pair` over local `0600` UDS mints a `32`-byte CSPRNG one-time pairing secret expiring in `<= 300s` (`5m`) and prints the exact 8-group human pairing code to the operator's local terminal. During that `<= 300s` window, `/oauth/authorize` verifies `client_id`, exact `redirect_uri` match against the registered Google OAuth callback URI (`<registered-oauth-redirect-uri>`), `code_challenge_method == "S256"`, and constant-time match of the operator-submitted one-time pairing code, immediately consuming the pairing window and issuing a single-use `60s` authorization `code`.
- **`POST /oauth/token`:**
  - Verifies constant-time `client_id` + `client_secret` (`<TETHER_HOME>/oauth/client.json` `0600` SHA-256 digest).
  - On `grant_type=authorization_code`: consumes single-use `code`, verifies `BASE64URL(SHA256(code_verifier)) == code_challenge` (`PKCE S256`), and issues a short-lived `access_token` (`3600s`) plus a persistent `refresh_token` (stored only as SHA-256 digest in `oauth/client.json`).
  - **Stable Refresh Token rule (`grant_type=refresh_token`):** Issues a fresh `access_token` (`3600s`) and **returns the exact same `refresh_token` without invalidating it** so Gemini never drops the linked Custom App across token refreshes.
- **Instant revocation (`tether oauth revoke`):** Clears all stored access and refresh token digests immediately (`401 invalid_token` on any subsequent `/mcp` or `/oauth/token` call).

## 3. Streamable HTTP MCP Endpoint (`POST /mcp`) & Normative 12-Tool Catalog

- **Transport & protocol:** Standard MCP **Streamable HTTP** (`POST /mcp`, accepting `application/json` and `text/event-stream`, MCP protocol revisions `2025-06-18` and `2025-11-25`). Rejects unauthenticated calls with `401 Unauthorized` + `WWW-Authenticate: Bearer`.
- **UI Confirmation Alignment (`readOnlyHint`):** Gemini prompts for manual user confirmation before invoking tools where `readOnlyHint` is `false`. `tether` marks inspection, live Aquarium skill reads, and non-host-mutating `room_*` debate tools `readOnlyHint: true`, while marking every file edit, host command, and `herdr` session mutation `readOnlyHint: false`.

| # | Tool Name | `readOnlyHint` | `destructiveHint` | Purpose |
| --- | --- | --- | --- | --- |
| 1 | `workspace_list` | `true` | `false` | List configured `workspace_roots`, discovered Git repository aliases (`slug`, `path`, `branch`, `dirty`), and optional directory entries |
| 2 | `fs_read` | `true` | `false` | Read UTF-8 file lines (`workspace`, `rel_path`, `start_line`, `end_line`) or directory entries inside `workspace_roots` |
| 3 | `fs_edit` | `false` | `false` | Create a regular non-symlink file or atomically replace an exact target block (`workspace`, `rel_path`, `target`, `replacement`, `create`) |
| 4 | `term_exec` | `false` | `true` | Run a one-shot host command (`workspace`, `command`, `timeout_sec`) with login `PATH`/`mise` and `task-commit` guard |
| 5 | `herdr_list` | `true` | `false` | List discovered sessions (`sessions[]`), workspace-scoped panes/terminals, `OSC 7501` states, and `owned_by_tether` flags (`runtime`: `"all"` default, `"tui"`, or `"core"`, plus optional `session`) |
| 6 | `herdr_open` | `false` | `false` | Open a new `tether`-owned pane/terminal (`runtime`, `session`, `workspace`, `workspace_id`, `name`, `command`) using project-`cwd` `tab create`/`workspace create --no-focus` on `tui` or `--label owner=tether` on `core`, failing closed with `HERDR_SESSION_REQUIRED` when ambiguous |
| 7 | `herdr_read` | `true` | `false` | Read bounded unwrapped scrollback (`runtime`, `session`, `target`, `lines`) from an existing workspace-scoped `herdr` or `hc` pane |
| 8 | `herdr_send` | `false` | `false` | Send command or multiline prompt input (`runtime`, `session`, `target`, `input`, `wait`, `allow_external`) to an owned (or explicitly authorized) pane |
| 9 | `herdr_close` | `false` | `true` | Close/terminate a `tether`-owned pane/terminal (`runtime`, `session`, `target`, `allow_external`) cleanly |
| 10 | `aquarium_load` | `true` | `false` | Read live host Aquarium `SKILL.md` or `references/*.md` (`skill`, `ref_path`) from `aquarium_plugin_root` |
| 11 | `room_turn` | `true` | `false` | Open/join a Rendezvous debate room, post the caller's turn (`after_seq`), and hold up to `25s` for the peer's reply |
| 12 | `room_wait` | `true` | `false` | Continue waiting up to `25s` after `"peer_thinking"` (or read the current room transcript immediately when `wait_sec == 0`) |
