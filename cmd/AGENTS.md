# CLI and Daemon Entrypoint Guidance (`cmd/`)

This directory guide covers the process composition root under `cmd/tether/`. Repository-wide workflow, approval, commit-attribution, and release rules remain in root [`AGENTS.md`](../AGENTS.md).

## Area-to-Canonical-Document Map

| Path under `cmd/` | Responsibility | Canonical Authorities |
| --- | --- | --- |
| `tether/main.go` | Thin CLI and daemon process composition root binding `os.Args`, `os.Stdout`, `os.Stderr`, and exit status (`0`/`1`/`2`) to `internal/cli` | [CLI, daemon, and config contract](../docs/specs/cli-daemon-and-config-contract.md), [Architecture](../docs/architecture/README.md#package-responsibilities) |

## Local Working Rules

- **Thin composition root:** Keep `cmd/tether/main.go` free of socket/HTTP binds, global singletons, or hardcoded `$HOME` reads so `internal/...` suites test all daemon, OAuth, MCP, `herdr`, and `room` behavior in-process (`AQTEST-004`).
- **Zero `0.0.0.0` binds & zero local STDIO MCP (`ADR-0001`, `ADR-0002`):** Never bind wildcard network addresses (`0.0.0.0` / `::`) or expose a local STDIO MCP server from `cmd/tether`.
