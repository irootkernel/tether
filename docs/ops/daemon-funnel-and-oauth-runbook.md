# Daemon, Tailscale Funnel, and OAuth Runbook

## Target, Environment, and Symptoms

- **Target:** `tether` local UDS (`~/.root-kernel/tether/run/tether.sock`) + loopback Streamable HTTP daemon (`127.0.0.1:47502`) behind Tailscale Funnel (`:8443`).
- **Supported environment:** Apple Silicon macOS (`darwin/arm64`) single-user developer workstation running Tailscale and `herdr-core` (`hc 0.1.23+`, backing `Herdr.app` / Herdr Mobile).
- **Owner:** Local workstation operator (`Master`).
- **Covered workflows & symptoms:**
  1. First-time setup and OAuth 2.1 (`PKCE S256`) pairing with Gemini Web Custom Connected Apps (`+ Custom` / `+ 맞춤`).
  2. `403 PAIRING_WINDOW_CLOSED` during Gemini linking or `401 Unauthorized` after token revocation.
  3. Emergency external cut-off (`tailscale funnel` disable or `tether oauth revoke`) without killing running `herdr-core` (`hc`) terminals.
  4. Permission drift (`!= 0700` / `!= 0600`) or stale `tether.sock` cleanup after an unclean reboot.
  5. `TAKEOVER_LOCKED` on `herdr_send` / `herdr_close` while `Airlock` holds an active takeover lock on a terminal.

## Prerequisites, Authority, and Expected Impact

- **Required authority:** Separate operator approval is required before starting/stopping `tether daemon`, enabling `tailscale funnel`, opening `tether oauth pair`, or revoking tokens.
- **Expected impact:** Stopping `tether` or revoking OAuth tokens disconnects remote Gemini MCP sessions immediately while leaving 100% of `herdr-core` (`hc`), `Herdr.app`, `Gul`, `Airlock`, and `sorage` processes running undisturbed.

## Safe Read-Only Diagnosis

```bash
tether version
tether doctor --contract --json
tether daemon status
tether oauth status
tailscale funnel status
```

## Bounded Procedures

### Procedure A — First-Time Setup (`tether init`), `launchd` Auto-Start, and Gemini `+ Custom` (`+ 맞춤`) Pairing

1. Run the interactive onboarding wizard (`Tab` autocompletes multiple `workspace_roots` directories, auto-detects Tailscale MagicDNS and occupied Funnel ports, installs `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` for macOS login/boot auto-start, starts the daemon, and activates Tailscale Funnel on `:8443` without touching `Gul` `:443`):
   ```bash
   tether init
   ```
   *(Re-run `tether init` anytime to inspect current values, edit settings, or switch Funnel ports with automatic `tether daemon restart`, or run `tether daemon restart --funnel-port 10000` directly.)*
2. In Gemini Web Connectors settings, click **`+ 맞춤` (`+ Custom`)**, paste `<your-tailscale-funnel-origin-on-8443>/mcp`, expand **Additional settings**, and copy the generated Google OAuth redirect URI (`<copied-google-redirect-uri>`).
3. Register the static single-owner OAuth client and open a 10-minute (`<= 600s`) pairing window on the Mac:
   ```bash
   tether oauth init-client --redirect-uri "<copied-google-redirect-uri>"
   tether oauth pair
   ```
4. Paste the printed `Client ID` and `Client Secret` into Gemini's dialog, click **Next**, enter your **Tether pairing password** (configured during `tether init` or `tether oauth set-password`, hashed in-browser via WebCrypto `PBKDF2-HMAC-SHA256` + single-use `HMAC-SHA256` challenge proof) on `/oauth/authorize`, and click **Connect**.

### Procedure B — Emergency External Shutoff & Token Revocation

1. Revoke all active access/refresh tokens immediately: `tether oauth revoke`.
2. Optionally turn off external Funnel ingress on `:8443`: `tailscale funnel --https=8443 off` and/or `tether daemon stop`.

### Procedure C — Stale Socket or Permission Repair

1. Run `tether clean --all --dry-run` to inspect stale sockets/logs, then `tether clean --all` (which preserves `config.yaml` and `oauth/client.json`).
2. Restore `chmod 0700 ~/.root-kernel/tether ~/.root-kernel/tether/run ~/.root-kernel/tether/oauth` and `chmod 0600 ~/.root-kernel/tether/config.yaml ~/.root-kernel/tether/oauth/client.json`, then verify `tether doctor`.

### Procedure D — Bootstrapping the Dedicated `architect` Sorage Project

1. Create a Git-initialized `architect` folder inside `workspace_roots` so `workspace_list` discovers short alias `"architect"`, and register it in `sorage`:
   ```bash
   mkdir -p <workspace_roots>/architect && git -C <workspace_roots>/architect init
   sorage project add --name "Architect" --slug architect --dir <workspace_roots>/architect
   ```
2. Verify `workspace_list` from Gemini includes `"architect"` and `term_exec(workspace="architect", command="sorage inbox --json")` returns `ok: true`.

### Procedure E — Operating `herdr-core` (`Herdr.app`), `airlock.sock` Takeover Guard, and Upgrades

1. **Single `herdr-core` runtime:** `tether` targets only `herdr-core` (`hc 0.1.23+`). Session selection follows explicit `session` arg > inherited `HC_SESSION` > `"default"` (with explicit `HC_SOCKET` taking precedence on socket probing); targeting `Herdr.app`'s `default` session enables non-focus Space/Tab adoption and `[C] <role>-<id>` / `c-<role>-<id>` dual naming. `tether doctor` reports `herdr_core.readiness` via a non-starting `AF_UNIX` probe (`pass` even when Core is stopped).
2. **`Airlock` takeover guard:** If `herdr_send` or `herdr_close` returns `TAKEOVER_LOCKED`, release the takeover lock in `Airlock` before retrying (when `airlock.sock` is absent or stopped, mutations proceed normally).
3. **Upgrading from pre-`EPIC-009` installs:**
   - Existing `config.yaml` files containing deprecated `default_runtime` or `tui_session` continue to load with no manual edits (both keys are silently ignored; unknown keys still fail closed).
   - Re-run `tether daemon install` once after upgrading so `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` refreshes its `PATH` to include `~/go/bin` after `~/.local/bin`.

### Procedure F — Gemini Web & App Fast-Load Tuning, Front-Prefix Invocation, and MCP Metadata Cache Refresh

Gemini Web (`gemini.google.com`) and Gemini App (macOS Desktop and Android/iOS Mobile) share the Google-account Connected Apps (`Cloud MCP`) registry; final eager- vs. deferred-tool routing remains controlled by Gemini's client-side policy. To maximize first-turn routing hit rate and eliminate avoidable retry turns:

1. **Lead first-turn prompts with `"Tether: "` (or `@Tether`):** Placing `"Tether: "` at the front of the opening message (followed by a colon or whitespace so word-boundary matching against the Connected App name succeeds cleanly, especially in non-English prompts that attach grammatical particles without spaces) guarantees Turn-1 routing across Web, Desktop, and Mobile.
2. **Reduce schema contention:** Disable or remove unused Connected Apps on the shared Google account across Web and App, and verify Tether is enabled in the chat's `+` / Tools / Connected Apps drawer.
3. **Install the canonical `tether-aquarium` User Skill (plus optional localized trigger shim):** Copy the canonical English template from [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](../specs/workspace-herdr-and-aquarium-bridge.md#canonical-tether-aquarium-gemini-user-skill-template) so the first routed turn unlocks all 12 Tether tools in one batch (allowing subsequent terse follow-up turns to execute directly, while unrouted desktop turns with Connected Folders still handle simple local file reads and edits without demanding Tether). Operators prompting primarily in Korean may additionally install the thin `tether-aquarium-ko` companion trigger skill in [`README.ko.md`](../../README.ko.md), which co-loads `tether-aquarium` in Turn 1 without duplicating workflow rules.
4. **Keep the daemon and Funnel warm:** Keep `xyz.rootkernel.tether` (`launchd`) and Tailscale Funnel running so discovery does not stall on reconnects.
5. **Refresh cached MCP metadata after upgrading `tether`:** When updated `initialize` instructions or `tools/list` titles/descriptions do not appear immediately in Gemini, toggle the Custom Connected App off/on or re-save its connection in Gemini Settings → Connected Apps.

## Success Verification, Rollback, and Escalation

- **Success checks:** `tether doctor` reports `ready (service: running)`, `tether oauth status` shows 1 active paired client while `pairing_window` is `closed`, and `@Tether` in a regular Gemini chat lists workspaces cleanly via `workspace_list`.
- **Escalation:** Escalate Tailscale MagicDNS/Funnel ACL enablement or `herdr` runtime upgrades directly to `Master`.
