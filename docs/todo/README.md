# TODO and Work Dossiers

This directory stores future epic-sized candidates and temporary execution SOT dossiers for adopted Epics in [`docs/roadmap/README.md`](../roadmap/README.md). It never acts as a competing delivery-status authority.

## Active Execution Dossiers

| Dossier | Consumers | Purpose |
| --- | --- | --- |
| [TODO-HERDR-CORE-C-PREFIX-AND-SORAGE-ORCHESTRATION.md](TODO-HERDR-CORE-C-PREFIX-AND-SORAGE-ORCHESTRATION.md) | [`EPIC-009`](../roadmap/README.md#epic-009-unify-on-single-herdr-core-runtime-c-non-focus-agent-panes-and-5-mode-sorage-orchestration) | Pre-`v0.1.0` dogfooding and Sync Window 1 release execution dossier retiring `herdr-tui` (`tui.go`, `ledger.go`), enriching `~/go/bin` login/LaunchAgent `PATH`, standardizing `[C] <role>-<id>` <-> `c-<role>-<id>` (`rev`, `co`, `ee`, `te`, `to`, `so`, `ex-<short8>`, `tether`) non-focus `Herdr.app` Space/Tab adoption with non-starting `AF_UNIX` socket readiness probing and optional `airlock.sock` takeover checks, updating `$use-tether` for `herdr-core` `[C]` + `Sorage`/`Room` interop, and upgrading `tether-aquarium` to Gaori-first Mode 1 Direct verification and 25s-bounded 5-Mode `Sorage` (`Channel` / `Exchange` / `Handoff` / `Memo` / `Room`) orchestration with 2-tier `[ORCHESTRATOR]` / `[MASTER APPROVAL RELAY]` provenance. |

## Unadopted TODO Candidates

None currently open.

## Lifecycle Rule

When all consumer Epics of a work dossier reach `Completed`, promote durable contracts to [`docs/specs/`](../specs/README.md), [`docs/architecture/`](../architecture/README.md), and [`docs/ops/`](../ops/README.md), replace `Detailed SOT` links in [`docs/roadmap/README.md`](../roadmap/README.md) with `Canonical Outcomes`, and delete the consumed dossier under Master's explicit approval.
