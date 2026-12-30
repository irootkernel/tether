# Tether Operations

This directory owns **AS-IS** operator runbooks for Tether's Mac-local UDS + loopback Streamable HTTP daemon, Tailscale Funnel (`:8443`) integration, and OAuth 2.1 pairing lifecycle, alongside the normative repository release policy designated by root [`AGENTS.md`](../../AGENTS.md).

## Current Operational Surface

`tether` runs as an optional single-user macOS background daemon (`tether daemon run`, `surfaces.service: {"supported": true, "transport": "uds"}`):

- **State & runtime home:** `${TETHER_HOME:-${ROOT_KERNEL_HOME:-~/.root-kernel}/tether}` (`mode 0700`).
- **Local UDS endpoint:** `<TETHER_HOME>/run/tether.sock` (`mode 0600`, ~`50` bytes <= macOS `103`-byte `sun_path` limit, `peer_check: "uid"`).
- **Loopback HTTP endpoint:** `127.0.0.1:47502` (forwarded externally via `tailscale funnel --bg --https=8443 47502`, isolated from `Gul` `:443`).
- **OAuth 2.1 credential store:** `<TETHER_HOME>/oauth/client.json` (`mode 0600`, hashed `client_secret` and active token digests).
- **Redacted audit log:** `<TETHER_HOME>/logs/audit.jsonl` (`mode 0600`, recording OAuth, MCP tool, `herdr-core`, and `room` events with zero raw secrets or bearer tokens).

## Operations Runbooks and Policy

| Document | Scope and Ownership |
| --- | --- |
| [Daemon, Tailscale Funnel, and OAuth runbook](daemon-funnel-and-oauth-runbook.md) | First-time Gemini `+ Custom` (`+ 맞춤`) pairing, Tailscale Funnel `:8443` setup/shutoff, permission repair, and instant OAuth token revocation |
| [Release policy](release-policy.md) | Normative repository release policy designated by root `AGENTS.md`: SemVer rules, `CHANGELOG.md` settlement, `make test` + `make test-deploy` + `tide check` (`tide v0.1.1`) gates |

## Runbook Requirements

Every runbook states its target, supported environment, symptoms, prerequisites/authority, safe read-only diagnosis, bounded recovery steps, verification checks, and rollback/escalation path. Never record live `client_secret`, pairing codes, or OAuth tokens in documentation.
