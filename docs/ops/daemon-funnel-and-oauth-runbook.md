# Daemon, Tailscale Funnel, and OAuth Runbook

## Target, Environment, and Symptoms

- **Target:** `tether` local host IPC (`~/.root-kernel/tether/run/tether.sock` on macOS or `\\.\pipe\tether-<hash16>` on Windows) + loopback Streamable HTTP daemon (`127.0.0.1:47502`) behind Tailscale Funnel (`:8443`).
- **Supported environment:** Single-user developer workstation on Apple Silicon macOS (`darwin/arm64`) or Windows (`windows/arm64`, `windows/amd64`, native `CGO_ENABLED=0` without WSL2) running Tailscale and optional `herdr-core` (`hc 0.1.23+`, backing Herdr Desktop / Herdr Mobile).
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

### Procedure A — First-Time Setup (`tether init`), Auto-Start (`launchd` / Windows Task Scheduler), and Gemini `+ Custom` (`+ 맞춤`) Pairing

1. Run the interactive onboarding wizard (`Tab` autocompletes multiple `workspace_roots` directories including `~/`, `~\`, and `C:\`, auto-detects Tailscale MagicDNS and occupied Funnel ports, installs `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` on macOS or UAC-free per-user Task Scheduler logon task `\RootKernel\Tether` on Windows (`--no-autostart` / `--no-launchd` skips auto-start), starts the daemon, and activates Tailscale Funnel on `:8443` without touching `Gul` `:443`):
   ```bash
   tether init
   ```
   *(Re-run `tether init` anytime to inspect current values, edit settings, or switch Funnel ports with automatic `tether daemon restart`, or run `tether daemon restart --funnel-port 10000` directly. On Windows, `\RootKernel\Tether` launches via `conhost.exe --headless`, which exits `0` regardless of child exit code, so automatic crash-restart via Task Scheduler `<RestartOnFailure>` is not guaranteed under `conhost.exe --headless` — logon auto-start and manual `tether daemon start|restart` remain authoritative. Optional system sleep prevention via `SetThreadExecutionState` can be evaluated by setting `TETHER_PREVENT_SLEEP=1` before starting `tether daemon run` — see [`DF-001`](../deferred-feedback/README.md).)*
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

1. Run `tether clean --all --dry-run` to inspect stale sockets/PIDs/logs, then `tether clean --all` (which preserves `config.yaml` and `oauth/client.json`).
2. **macOS:** Restore `chmod 0700 ~/.root-kernel/tether ~/.root-kernel/tether/run ~/.root-kernel/tether/oauth` and `chmod 0600 ~/.root-kernel/tether/config.yaml ~/.root-kernel/tether/oauth/client.json`, then verify `tether doctor`.
3. **Windows (PowerShell):** Repair drifted NTFS owner/DACLs directly so ownership returns to the current user SID (works on both workgroup and domain hosts), explicit ACEs are reset, inheritance is disabled (`SE_DACL_PROTECTED`), and only the current user SID and `SYSTEM` have access (with no reparse points or `Users`/`Everyone` ACEs):
   ```powershell
   $root = "$env:USERPROFILE\.root-kernel\tether"
   $sid = [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
   icacls $root /setowner "*$sid" /T /Q
   icacls $root /reset /T /Q
   icacls $root /inheritance:r /grant:r "*${sid}:(OI)(CI)F" "*S-1-5-18:(OI)(CI)F" /Q
   Get-ChildItem -LiteralPath $root -Recurse -Force | ForEach-Object {
       if ($_.PSIsContainer) {
           icacls $_.FullName /inheritance:r /grant:r "*${sid}:(OI)(CI)F" "*S-1-5-18:(OI)(CI)F" /Q
       } else {
           icacls $_.FullName /inheritance:r /grant:r "*${sid}:F" "*S-1-5-18:F" /Q
       }
   }
   ```
   *(Alternatively, back up `config.yaml` and `oauth/`, remove `<TETHER_HOME>`, and recreate it cleanly via `tether config init`.)* Then verify `tether doctor`.

### Procedure D — Bootstrapping the Dedicated `architect` Sorage Project

1. Create a Git-initialized `architect` folder inside `workspace_roots` so `workspace_list` discovers short alias `"architect"`, and register it in `sorage`:
   ```bash
   mkdir -p <workspace_roots>/architect && git -C <workspace_roots>/architect init
   sorage project add --name "Architect" --slug architect --dir <workspace_roots>/architect
   ```
2. Verify `workspace_list` from Gemini includes `"architect"` and `term_exec(workspace="architect", command="sorage inbox --json")` returns `ok: true`.

### Procedure E — Operating `herdr-core` (`Herdr.app`), `airlock.sock` Takeover Guard, and Upgrades

1. **Single `herdr-core` runtime:** `tether` targets only `herdr-core` (`hc 0.1.23+`). Session selection follows explicit `session` arg > inherited `HC_SESSION` > `"default"` (with explicit `HC_SOCKET` taking precedence on socket probing); targeting `Herdr.app`'s `default` session enables non-focus Space/Tab adoption and `[C] <role>-<id>` / `c-<role>-<id>` dual naming. `tether doctor` reports `herdr_core.readiness` via a non-starting `AF_UNIX` (macOS) or `core.json` / Named Pipe (owner-SID verified against `<CurrentUserSID>`, `SYSTEM`, or `BUILTIN\Administrators`) / `AF_UNIX` (Windows) probe (`pass` even when Core is stopped).
2. **`Airlock` takeover guard:** If `herdr_send` or `herdr_close` returns `TAKEOVER_LOCKED`, release the takeover lock in `Airlock` before retrying (when `airlock.sock` is absent or stopped, mutations proceed normally).
3. **Upgrading from pre-`EPIC-009` installs:**
   - Existing `config.yaml` files containing deprecated `default_runtime` or `tui_session` continue to load with no manual edits (both keys are silently ignored; unknown keys still fail closed).
   - Re-run `tether daemon install` once after upgrading so `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` refreshes its `PATH` to include `~/go/bin` after `~/.local/bin`.

### Procedure F — Gemini Web & App Fast-Load Tuning, Front-Prefix Invocation, and MCP Metadata Cache Refresh

Gemini Web (`gemini.google.com`) and Gemini App (macOS Desktop and Android/iOS Mobile) share the Google-account Connected Apps (`Cloud MCP`) registry; final eager- vs. deferred-tool routing remains controlled by Gemini's client-side policy. To maximize first-turn routing hit rate and eliminate avoidable retry turns:

1. **Lead first-turn prompts with `"Tether: "` (or `@Tether`):** Placing `"Tether: "` at the front of the opening message (followed by a colon or whitespace so word-boundary matching against the Connected App name succeeds cleanly, especially in non-English prompts that attach grammatical particles without spaces) guarantees Turn-1 routing across Web, Desktop, and Mobile.
2. **Reduce schema contention:** Disable or remove unused Connected Apps on the shared Google account across Web and App, and verify Tether is enabled in the chat's `+` / Tools / Connected Apps drawer.
3. **Choose the matching Gemini User Skill bundle from `skills/gemini/` (also bundled in GitHub release archives; router families are mutually exclusive):**
   - **Aquarium hosts (12-tool profile):** Install [`tether-aquarium`](../../skills/gemini/tether-aquarium/SKILL.md) (plus optional Korean [`tether-aquarium-ko`](../../skills/gemini/tether-aquarium-ko/SKILL.md)), [`tether-task-commit`](../../skills/gemini/tether-task-commit/SKILL.md), and the shared review core ([`tether-herdr-review`](../../skills/gemini/tether-herdr-review/SKILL.md), [`tether-herdr-review-repeat`](../../skills/gemini/tether-herdr-review-repeat/SKILL.md), [`tether-review-triage`](../../skills/gemini/tether-review-triage/SKILL.md)) so Turn 1 unlocks all 12 tools without loading monolithic upstream review/commit workflows. Paired `use-{tool}` skills resolve automatically via `<userHome>/.agents/skills/` fallback.
   - **Standalone hosts (11-tool Pure Herdr profile):** Works with **zero installed Gemini User Skills** via `ServerInstructions` alone; optionally install [`tether-host`](../../skills/gemini/tether-host/SKILL.md) (plus optional Korean [`tether-host-ko`](../../skills/gemini/tether-host-ko/SKILL.md)) and the same shared review core (`tether-herdr-review`, `tether-herdr-review-repeat`, `tether-review-triage`). **Never** enable `tether-host`/`tether-host-ko` and `tether-aquarium`/`tether-aquarium-ko` simultaneously in the same Gemini account.
4. **Keep the daemon and Funnel warm:** Keep `xyz.rootkernel.tether` (`launchd` on macOS) or `\RootKernel\Tether` (Task Scheduler logon auto-start on Windows; run `tether daemon start|restart` manually after an unexpected crash because `conhost.exe --headless` masks non-zero child exits from `<RestartOnFailure>`) and Tailscale Funnel running so discovery does not stall on reconnects.
5. **Refresh cached MCP metadata after upgrading `tether`:** When updated `initialize` instructions or `tools/list` titles/descriptions do not appear immediately in Gemini, toggle the Custom Connected App off/on or re-save its connection in Gemini Settings → Connected Apps.

## Success Verification, Rollback, and Escalation

- **Success checks:** `tether doctor` reports `ready (service: running)`, `tether oauth status` shows 1 active paired client while `pairing_window` is `closed`, and `@Tether` in a regular Gemini chat lists workspaces cleanly via `workspace_list`.
- **Escalation:** Escalate Tailscale MagicDNS/Funnel ACL enablement or `herdr` runtime upgrades directly to `Master`.
