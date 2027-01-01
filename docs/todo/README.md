# TODO and Work Dossiers

This directory stores future epic-sized candidates and temporary execution SOT dossiers for adopted Epics in [`docs/roadmap/README.md`](../roadmap/README.md). It never acts as a competing delivery-status authority.

## Active Execution Dossiers

| Dossier | Consumers | Purpose |
| --- | --- | --- |
| [TODO-GEMINI-SKILLS-USE-TOOL-AND-AQUARIUM-SYNC.md](TODO-GEMINI-SKILLS-USE-TOOL-AND-AQUARIUM-SYNC.md) | [`EPIC-011`](../roadmap/README.md#epic-011-deliver-lightweight-tether-native-gemini-skill-suite-paired-use-tool-lookup-and-aquarium-contract-sync-gates) | `v0.2.0`-targeted execution dossier establishing the repository-managed 8-skill `skills/gemini/` suite across the `2×2` `(macOS vs Windows) × (Standalone 11-tool w/o Aquarium vs Aquarium 12-tool w/ Aquarium)` boundary, schema-preserving `<userHome>/.agents/skills/` paired `use-{tool}` lookup in `internal/workspace/aquarium.go`, `Explicit-Only` Mode 2 pipeline gating, and two-tier Go-contract & upstream-Aquarium drift sync verification. |

## Unadopted TODO Candidates

None currently open.

## Lifecycle Rule

When all consumer Epics of a work dossier reach `Completed`, promote durable contracts to [`docs/specs/`](../specs/README.md), [`docs/architecture/`](../architecture/README.md), and [`docs/ops/`](../ops/README.md), replace `Detailed SOT` links in [`docs/roadmap/README.md`](../roadmap/README.md) with `Canonical Outcomes`, and delete the consumed dossier under Master's explicit approval.
