# Tether Operations

This directory owns **AS-IS** operator runbooks for Tether's local host IPC (`0600` UDS on macOS / Protected SDDL Named Pipe on Windows) + loopback Streamable HTTP daemon, Tailscale Funnel (`:8443`) integration, and OAuth 2.1 pairing lifecycle, alongside the normative repository release policy designated by root [`AGENTS.md`](../../AGENTS.md).

## Current Operational Surface

`tether` runs as an optional single-user background daemon on macOS (`darwin/arm64`) or Windows (`windows/arm64`, `windows/amd64`) (`tether daemon run`, `surfaces.service: {"supported": true, "transport": "uds"}`):

- **State & runtime home:** `${TETHER_HOME:-${ROOT_KERNEL_HOME:-~/.root-kernel}/tether}` (`mode 0700` on macOS; NTFS Protected DACL current user + `SYSTEM` only on Windows).
- **Local control-plane endpoint:** `<TETHER_HOME>/run/tether.sock` (`mode 0600`, ~`50` bytes <= macOS `103`-byte `sun_path` limit, `peer_check: "uid"`) on macOS, or `\\.\pipe\tether-<hash16>` (Protected SDDL DACL + client SQOS/owner-SID verified) on Windows.
- **Loopback HTTP endpoint:** `127.0.0.1:47502` (forwarded externally via `tailscale funnel --bg --https=8443 47502`, isolated from `Gul` `:443`).
- **Auto-start supervision:** macOS `launchd` LaunchAgent `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` or UAC-free per-user Windows Task Scheduler logon task `\RootKernel\Tether` (`conhost.exe --headless <tether.exe> daemon run --home <home> --daemon-log`).
- **OAuth 2.1 credential store:** `<TETHER_HOME>/oauth/client.json` (`0600` / Protected NTFS DACL, hashed `client_secret` and active token digests).
- **Redacted audit log:** `<TETHER_HOME>/logs/audit.jsonl` (`0600` / Protected NTFS DACL, recording OAuth, MCP tool, `herdr-core`, and `room` events with zero raw secrets or bearer tokens).

## Operations Runbooks and Policy

| Document | Scope and Ownership |
| --- | --- |
| [Daemon, Tailscale Funnel, and OAuth runbook](daemon-funnel-and-oauth-runbook.md) | First-time Gemini `+ Custom` (`+ 맞춤`) pairing, Tailscale Funnel `:8443` setup/shutoff, permission repair, and instant OAuth token revocation |
| [Release policy](release-policy.md) | Normative repository release policy designated by root `AGENTS.md`: SemVer rules, `CHANGELOG.md` settlement, `make test` + `make test-deploy` + `tide check` (`tide v0.1.1`) gates |

## Runbook Requirements

Every runbook states its target, supported environment, symptoms, prerequisites/authority, safe read-only diagnosis, bounded recovery steps, verification checks, and rollback/escalation path. Never record live `client_secret`, pairing codes, or OAuth tokens in documentation.
