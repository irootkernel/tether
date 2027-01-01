# TODO and Work Dossiers

This directory stores future epic-sized candidates and temporary execution SOT dossiers for adopted Epics in [`docs/roadmap/README.md`](../roadmap/README.md). It never acts as a competing delivery-status authority.

## Active Execution Dossiers

| Dossier | Consumers | Purpose |
| --- | --- | --- |
| [TODO-WINDOWS-NATIVE-AND-STANDALONE-PROFILE.md](TODO-WINDOWS-NATIVE-AND-STANDALONE-PROFILE.md) | [`EPIC-010`](../roadmap/README.md#epic-010-deliver-windows-native-host-support-and-two-track-standalone-vs-aquarium-mcp-profiles) | Post-`v0.1.1` (`v0.2.0` target) execution dossier isolating macOS vs Windows native (`windows/amd64`, `windows/arm64`, `CGO_ENABLED=0`) OS adapters at compile time (`Named Pipe` + SDDL DACL, NTFS Protected DACL, `LockFileEx`, Win32 Job Object UTF-8 `pwsh.exe`, Task Scheduler logon supervision, Windows `herdr-core` bridge, and Win32 Console VT `tether init`) and introducing deterministic two-track `Standalone` (11-tool Pure Herdr) vs `Aquarium` (12-tool 5-Mode `Sorage`) MCP profiles and skills for paid Gemini subscribers. |

## Unadopted TODO Candidates

None currently open.

## Lifecycle Rule

When all consumer Epics of a work dossier reach `Completed`, promote durable contracts to [`docs/specs/`](../specs/README.md), [`docs/architecture/`](../architecture/README.md), and [`docs/ops/`](../ops/README.md), replace `Detailed SOT` links in [`docs/roadmap/README.md`](../roadmap/README.md) with `Canonical Outcomes`, and delete the consumed dossier under Master's explicit approval.
