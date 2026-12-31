# Implementation Tips

This index owns **AS-IS** non-normative maintainer guidance for developing, testing, and releasing Tether. Root [`AGENTS.md`](../../AGENTS.md), [`docs/specs/`](../specs/README.md), and executable authorities ([`Makefile`](../../Makefile), [`TESTING.md`](../../TESTING.md)) take precedence if any tip conflicts.

## Guides

| Guide | Focus |
| --- | --- |
| [Testing and releasing](testing-and-releasing.md) | `< 103`-byte macOS UDS `sun_path` + `127.0.0.1:0` test sandboxes, injected `Clock` seams for 10-minute OAuth pairing & 25-second `room` heartbeats, fake `hc`/`herdr-app` fixtures, and `darwin/arm64` releases |

## Starting Point

Read [`AGENTS.md`](../../AGENTS.md) and the directory guides in [`cmd/AGENTS.md`](../../cmd/AGENTS.md), [`internal/AGENTS.md`](../../internal/AGENTS.md), [`scripts/AGENTS.md`](../../scripts/AGENTS.md), [`skills/AGENTS.md`](../../skills/AGENTS.md), and [`tests/AGENTS.md`](../../tests/AGENTS.md) before modifying packages. Select the narrowest verification stage from [`TESTING.md`](../../TESTING.md) while iterating, then run full `make test` before review.
