# Paired Agent Skill Maintainer Guidance (`skills/`)

This directory guide covers the distributed Agent Skill subtree under `skills/use-tether/`. It sits one level above `skills/use-tether/` so maintainer instructions never ship inside `~/.agents/skills/use-tether/` or alter its `tide-tree-sha256/v1` digest.

Repository-wide workflow, approval, commit-attribution, and release rules remain in root [`AGENTS.md`](../AGENTS.md).

## Area-to-Canonical-Document Map

| Path under `skills/` | Responsibility | Canonical Authorities |
| --- | --- | --- |
| `embed.go` | Read-only Go `embed.FS` handle over `use-tether/` for zero-filesystem `tide-tree-sha256/v1` contract reporting | [`tide v0.1.1` (`tide.contract/v1`) wire reference](../docs/specs/tide-and-aquarium-tobe.md) |
| `use-tether/SKILL.md` | Concise (`< 10,000` B) Agent Skill entrypoint teaching host coding agents read-only `tether` diagnostics, single `herdr-core` `[C]` / `airlock.sock` isolation, Mode 2–5 `Sorage` orchestration (`Channel`, `Exchange`, `Handoff`/`Memo`, `tether room`), and two-tier provenance | [CLI, daemon, and config contract](../docs/specs/cli-daemon-and-config-contract.md), [Workspace, `herdr-core`, and Aquarium bridge](../docs/specs/workspace-herdr-and-aquarium-bridge.md), [Rendezvous room protocol](../docs/specs/rendezvous-room-protocol.md), [ADR-0004](../docs/architecture-decision-records/0004-single-herdr-core-c-prefix-and-sorage-orchestration.md) |
| `use-tether/references/commands.md` | `TIDE-CLI` subcommand reference (`init`, `version`, `doctor`, `config`, `clean`, `daemon`, `oauth`, `room`) | [CLI, daemon, and config contract](../docs/specs/cli-daemon-and-config-contract.md) |
| `use-tether/references/room-and-security.md` | Local UDS `tether room` debate loop, Mode 2–5 `Tether × Sorage` (`architect`) coordination, two-tier provenance & untrusted-peer rules, and OAuth/workspace/`herdr-core`/`airlock.sock` security boundaries | [Rendezvous room protocol](../docs/specs/rendezvous-room-protocol.md), [Workspace, `herdr-core`, and Aquarium bridge](../docs/specs/workspace-herdr-and-aquarium-bridge.md), [OAuth, Tailscale Funnel, and MCP tools](../docs/specs/oauth-funnel-and-mcp-tools.md) |

## Local Working Rules

- **Standalone link containment:** Every relative link inside `skills/use-tether/**` must resolve strictly within `skills/use-tether/` (enforced by [`scripts/check_markdown_links.py`](../scripts/check_markdown_links.py)).
- **LF line endings & zero symlinks:** Enforced by [`.gitattributes`](../.gitattributes) for cross-platform `tide-tree-sha256/v1` reproducibility.
