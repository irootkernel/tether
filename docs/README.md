# Tether Documentation

This index establishes the canonical `single-scope` documentation model for the Tether repository (`tether` CLI / Remote MCP & UDS daemon and paired `$use-tether` skill).

## Audience and Version Scope

This tree is written for Tether maintainers and ecosystem integrators. The root [`README.md`](../README.md) is the user-facing product overview, and [`README.ko.md`](../README.ko.md) is its maintained Korean translation.

The Go binary version constant (`internal/cli`) and paired skill digest own the shipped artifact identity, the root [`CHANGELOG.md`](../CHANGELOG.md) owns cumulative release history and the one open candidate when present, and [`docs/roadmap/README.md`](roadmap/README.md) owns active and planned delivery work. Maintainer documents strictly separate **AS-IS** current contracts and implemented behavior from **TO-BE** planned work by role directory without duplicating release or roadmap lifecycle state.

## Profile and Scope

- Profile: `single-scope`
- Delivery scope: `Tether`
- Canonical roadmap: [`docs/roadmap/README.md`](roadmap/README.md)
- Roadmap namespace: `docs/roadmap/README.md`

## Role Ownership

| Role | Canonical owner | Boundary | Purpose |
| --- | --- | --- | --- |
| Specifications | [`docs/specs/README.md`](specs/README.md) | **AS-IS** | `tide v0.1.1` (`tide.contract/v1`, `ADR-0006` `surfaces.cli`) contracts, macOS & Windows native CLI/daemon/config surfaces, Tailscale Funnel + OAuth 2.1 (`PKCE S256`) & two-track `Standalone` (11-tool) / `Aquarium` (12-tool) Streamable HTTP MCP catalog, 2-tier workspace + single `herdr-core` + Aquarium/5-Mode `Sorage` bridge, and Rendezvous `room` protocol |
| Architecture | [`docs/architecture/README.md`](architecture/README.md) | **AS-IS** | Cross-platform macOS (`UDS` + `launchd`) & Windows native (`Named Pipe` + `Task Scheduler`) + loopback HTTP (Tailscale Funnel `:8443`) topology, package layout, and isolation boundaries across `Gul`, `herdr-core`, `Airlock`, `Aquarium`, and `Sorage` |
| Architecture decision records | [`docs/architecture-decision-records/README.md`](architecture-decision-records/README.md) | **AS-IS** | Accepted, superseded, deprecated, and rejected architectural decisions with durable rationale |
| Implementation tips | [`docs/implementation-tips/README.md`](implementation-tips/README.md) | **AS-IS** | Non-normative maintainer guidance for `< 103`-byte UDS / ephemeral loopback testing, fake `hc`/`herdr-app` harnesses, `race` safety, and releases |
| Operations | [`docs/ops/README.md`](ops/README.md) | **AS-IS** | Local `~/.root-kernel/tether` daemon, Tailscale Funnel (`:8443`), and OAuth pairing/revocation runbooks plus normative release policy |
| Roadmap | [`docs/roadmap/README.md`](roadmap/README.md) | **TO-BE / Delivery State** | Adopted `EPIC-NNN` and `TASK-NNN` identity, ordering, dependencies, lifecycle vocabulary, and current status |
| TODO and work dossiers | [`docs/todo/README.md`](todo/README.md) | **TO-BE** | Future epic-sized candidates plus temporary execution SOT dossiers for adopted epics (promoted and deleted at closeout) |
| Deferred feedback | [`docs/deferred-feedback/README.md`](deferred-feedback/README.md) | **TO-BE** | Small actionable findings intentionally postponed from current work |

## Maintainer Navigation

- Start with [Specifications](specs/README.md) for the [`tide v0.1.1` (`tide.contract/v1`) wire reference](specs/tide-and-aquarium-tobe.md), [CLI, daemon, and config contract](specs/cli-daemon-and-config-contract.md), [OAuth 2.1, Tailscale Funnel, and 12-tool MCP catalog](specs/oauth-funnel-and-mcp-tools.md), [Workspace, `herdr-core`, and Aquarium bridge](specs/workspace-herdr-and-aquarium-bridge.md), and [Rendezvous `room` debate protocol](specs/rendezvous-room-protocol.md).
- Read [Architecture](architecture/README.md) for the transport and ownership boundaries connecting Gemini Web/App, Tailscale Funnel, `tether`, `herdr-core` (`hc`), `Airlock`, Aquarium, and `sorage`.
- Review [Architecture decision records](architecture-decision-records/README.md) (`ADR-0001`–`ADR-0005`) for why `tether` combines local host IPC (`0600` UDS on macOS / Protected SDDL Named Pipe on Windows) with a loopback-only Tailscale Funnel HTTP server, closed-by-default OAuth pairing, single `herdr-core` (`[C]` dual naming + `airlock` guard), two-track `Standalone` vs `Aquarium` MCP profiles, 5-Mode `Sorage` orchestration, and bounded-longpoll Rendezvous rooms.
- Follow [Implementation tips](implementation-tips/README.md) and [Testing and releasing](implementation-tips/testing-and-releasing.md) when modifying OAuth, MCP, `herdr`, or `room` handlers.
- Use [Operations](ops/README.md) for the [Daemon, Tailscale Funnel, and OAuth runbook](ops/daemon-funnel-and-oauth-runbook.md) and the normative [Release policy](ops/release-policy.md).
- Check the [Roadmap](roadmap/README.md) for delivery state, [TODO and work dossiers](todo/README.md) for active execution dossiers, and [Deferred feedback](deferred-feedback/README.md) for postponed minor items.

## Directory Agent Guidance Coverage

This repository explicitly adopts whole-repository directory `AGENTS.md` coverage, keeping the distributed skill tree (`skills/use-tether/`) free of maintainer-only guides so standalone `~/.agents/skills/use-tether` installations preserve deterministic `tide-tree-sha256/v1` digests:

| Implementation Area | Guide Path | Coverage Status | Notes |
| --- | --- | --- | --- |
| CLI and daemon binary entrypoint (`cmd/*`) | [`cmd/AGENTS.md`](../cmd/AGENTS.md) | Complete | Thin process composition root (`cmd/tether`) delegating to `internal/app` |
| Core `app`, `domain`, CLI, config, daemon, OAuth, MCP, workspace, `herdr`, `room`, and `tide` packages (`internal/*`) | [`internal/AGENTS.md`](../internal/AGENTS.md) | Complete | Covers all eleven internal package boundaries |
| Verification preflight, Markdown link checker, and release packaging scripts (`scripts/*`) | [`scripts/AGENTS.md`](../scripts/AGENTS.md) | Complete | Covers non-installing `mise` wrapper, link/containment checker, release preflight, and archive packaging |
| Distributed paired Agent Skill (`skills/use-tether/*`) & Gemini User Skill suite (`skills/gemini/*`) | [`skills/AGENTS.md`](../skills/AGENTS.md) | Complete | Covers `embed.go`, `skills/use-tether/*`, and `skills/gemini/*`; placed at `skills/` (outside `skills/use-tether/`) so maintainer guidance and Gemini User Skills never enter the packaged `use-tether` digest |
| UDS/HTTP integration, black-box E2E, deploy conformance, and release soak suites (`tests/*`) | [`tests/AGENTS.md`](../tests/AGENTS.md) | Complete | Covers shared `_support.py`, Go Ginkgo integration + fake `hc`/`launchctl`/`tailscale` harnesses, and disjoint `pytest` `e2e/`, `deploy/`, and `release/` tiers |

- **Declared coverage:** Whole repository (`cmd/`, `internal/`, `scripts/`, `skills/`, `tests/`).
- **Remaining gaps:** None. Root [`AGENTS.md`](../AGENTS.md) is the sole repository-wide governance instruction file; zero root or nested `CLAUDE.md` or `GEMINI.md` files exist.

## Source-of-Truth Precedence

- [`docs/roadmap/README.md`](roadmap/README.md) alone owns delivery identity (`EPIC-*`, `TASK-*`) and lifecycle status; [`docs/todo/README.md`](todo/README.md) and [`docs/deferred-feedback/README.md`](deferred-feedback/README.md) never act as competing status authorities.
- Temporary `docs/todo/TODO-*.md` execution dossiers govern detailed implementation checklists for active/planned epics until closeout, when accepted durable contracts are promoted to AS-IS owners and settled dossiers are deleted.
- [`docs/specs/README.md`](specs/README.md) catalogs normative specifications and points to their owning Go packages (`cmd/`, `internal/`) and paired skill files (`skills/use-tether/`).
- [`docs/architecture/README.md`](architecture/README.md) and [ADRs](architecture-decision-records/README.md) own structural boundaries and accepted design rationale.
- [`docs/ops/README.md`](ops/README.md) owns operator runbooks, and [`docs/ops/release-policy.md`](ops/release-policy.md) (designated by root [`AGENTS.md`](../AGENTS.md)) owns normative release prerequisites and publication order.
- [`Makefile`](../Makefile), [`TESTING.md`](../TESTING.md), and [`.gaori/tester.yaml`](../.gaori/tester.yaml) own executable verification behavior under `aquarium-test-contract/v2`.
- [`CHANGELOG.md`](../CHANGELOG.md) owns cumulative release notes; [`README.md`](../README.md), [`README.ko.md`](../README.ko.md), and [`LICENSE`](../LICENSE) own public product and licensing contracts.

## Roadmap Identity

- Epic IDs match `EPIC-[0-9]{3,}` and task IDs match `TASK-[0-9]{3,}`.
- Epic and task sequences are independent and monotonic across [`docs/roadmap/README.md`](roadmap/README.md) and any future archive (`docs/roadmap/archive/README.md`).
- Task numbering never restarts per epic, and no ID is reused after deletion, deferral, completion, archival, or cancellation.
- IDs do not encode execution order; task tables and explicit `Depends On` columns define ordering.
- `docs/roadmap/README.md` is the roadmap namespace.

## Language

English is canonical for repository code, comments, documentation, CLI output, schemas, and artifacts. [`README.ko.md`](../README.ko.md) is the maintained Korean translation of the public product overview and stays synchronized with [`README.md`](../README.md).

## Documentation Checks

Run these self-contained, non-writing checks from the canonical Git root:

```bash
python3 -I -B scripts/check_markdown_links.py --repository "$(pwd -P)"
python3 -I -B scripts/check_aquarium_skill_sync.py --repository "$(pwd -P)" --if-present
if command -v seachart >/dev/null 2>&1; then seachart check --repository "$(pwd -P)"; fi
if command -v tide >/dev/null 2>&1 && [ -x ./bin/tether ]; then TMPDIR=/tmp tide check ./bin/tether --cli --source-root "$(pwd -P)"; fi
git --no-pager diff --check
```
