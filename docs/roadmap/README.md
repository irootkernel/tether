# Tether Roadmap

This file alone owns Tether's adopted epic and task identity, ordering, dependencies, lifecycle vocabulary, and current delivery status. Linked work dossiers in [`docs/todo/`](../todo/README.md) own temporary detailed implementation scope and acceptance criteria without becoming a second status authority.

## Identity Contract

- Epic IDs match `EPIC-[0-9]{3,}` and task IDs match `TASK-[0-9]{3,}`.
- Epic and task sequences are independent and monotonic in this roadmap namespace (including any future `archive/README.md`).
- Task numbering never restarts per epic, and no number is reused after deletion, deferral, completion, archival, or cancellation.
- IDs do not encode execution order; task tables and explicit `Depends On` fields define order.
- `EPIC-000` is the reserved standing home for independent tasks outside numbered delivery epics.

## Lifecycle

| Status | Meaning |
| --- | --- |
| Planned | Adopted but implementation has not started |
| In Progress | Implementation is active |
| In Review | Implementation is complete and acceptance evidence is under review |
| Completed | The work unit passed explicit acceptance and closeout |
| Deferred | Adopted work is intentionally postponed with a named re-entry condition |
| Cancelled | Adopted work is withdrawn; its ID and decision remain reserved |
| Blocked | Progress cannot continue until a named condition changes |

Epic status is independent of child task status. Completing every child task does not complete an epic without explicit epic acceptance. `EPIC-000` stays `In Progress` permanently.

## Epic Summary

| Epic | Title | Status |
| --- | --- | --- |
| EPIC-000 | Independent tasks | In Progress |
| EPIC-001 | Establish TIDE-CLI/TIDE-1 surface, ~/.root-kernel/tether home, dual UDS/loopback daemon lifecycle, and Ginkgo/pytest harness | Completed |
| EPIC-002 | Implement closed-by-default single-owner OAuth 2.1 (PKCE S256), Tailscale Funnel compatibility, and Streamable HTTP MCP transport | Completed |
| EPIC-003 | Implement 2-tier workspace_roots containment, fs_read/fs_edit, login-shell term_exec, task-commit guard, and aquarium_load bridge | Completed |
| EPIC-004 | Implement dual herdr-tui (default) and herdr-core (hc) terminal adapters with focus safety and ownership-ledger isolation | Completed |
| EPIC-005 | Implement Rendezvous room multi-session debate broker (MCP + UDS CLI), finalize paired use-tether skill, and qualify v0.1.0 | Completed |
| EPIC-006 | Align multi-session herdr-tui (0.9.5+) and Herdr Desktop herdr-core (hc 0.1.20+) runtime adapters | Completed |
| EPIC-007 | Implement interactive tether init (Tab path completion), macOS launchd auto-start, and managed Tailscale Funnel port switching | Completed |
| EPIC-008 | Optimize MCP discovery metadata and Gemini Web/App deferred-tool fast loading | Completed |
| EPIC-009 | Unify on single herdr-core runtime, [C] non-focus agent panes, and 5-Mode Sorage orchestration | Completed |
| EPIC-010 | Deliver Windows native host support and two-track Standalone vs Aquarium MCP profiles | Completed |
| EPIC-011 | Deliver lightweight Tether-native Gemini skill suite, paired use-tool lookup, and Aquarium contract sync gates | Completed |

## EPIC-000: Independent Tasks

**Status:** `In Progress`

`EPIC-000` groups standalone tasks with independent scope and acceptance. Its status remains `In Progress` permanently; deliver member tasks individually without epic-wide closeout.

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-001 | Bootstrap repository environment, canonical 8-role `docs/` tree, and walking-skeleton `Makefile` | Establish root `AGENTS.md`, `TESTING.md` (`aquarium-test-contract/v1`), `.gaori/tester.yaml`, `.mulgae/config.yaml` (`security` required), `config.template.yaml`, `docs/` 8-role structure, directory `AGENTS.md` guides, paired `skills/use-tether` scaffold, and green `make test-prepare` / `make test-unit` / `make test-int` walking skeleton. | Completed | — |
| TASK-013 | Refactor internal packages to strict Clean Architecture and optimize hot-path I/O & locking | Introduce transport-neutral `internal/domain` and `internal/app` composition root, decouple `internal/workspace` / `internal/herdr` / `internal/room` from HTTP and MCP JSON transport types, split `oauth` and `room` responsibilities, and optimize workspace alias TTL caching, stat-validated OAuth token store reads, 1-subprocess owned `herdr-tui` mutations, and out-of-lock room JSONL persistence with bounded concluded-room eviction. | Completed | TASK-012 |
| TASK-014 | Fix `ginkgo` package target argument ordering in `Makefile` `test-unit` and `test-int` | Pass `-r ./internal` and `./tests/integration` as Ginkgo suite targets instead of trailing `--` binary pass-through flags so `make test` discovers all unit and integration suites when `ginkgo` is installed on host `PATH`. | Completed | TASK-013 |
| TASK-015 | Enforce fail-fast `set -eu` in `make test-deploy` and align `doctor`/`config`/`daemon status` human & `--yes` contracts with `tide check` | Add `set -eu` to `Makefile` `test-deploy` so intermediate `tide check` failures never return false-green exit `0`, align human `doctor`, `config show`, and `daemon status` output formats with `tide v0.1.0`, and enforce `--dry-run` / `--yes` guards on `tether config reset`. | Completed | TASK-014 |
| TASK-016 | Format `tether doctor` human check rows and `fix:` lines to match `tide check` `cli.doctor.human` | Emit unindented `[pass\|warn\|fail] <id>: <summary>` check rows and two-space indented `  fix: <text>` remediation lines in human `tether doctor` output, verified directly against `tide check --cli`. | Completed | TASK-015 |
| TASK-017 | Sync bilingual README CLI usage summary with `tether config reset` `--dry-run` / `--yes` flags | Update `README.md` and `README.ko.md` CLI surface blocks to match the `tide v0.1.0`-verified `tether config <show \| init \| reset [--dry-run \| --yes]> [--json]` signature. | Completed | TASK-016 |
| TASK-018 | Codify dedicated `architect`-Project Sorage Handoff/Memo interop across `use-tether`, `tether-aquarium` Gemini User Skill template, and specifications | Document bidirectional asynchronous `sorage` Handoff and Project Memo collaboration through a Git-initialized `architect` Project workspace (`workspace: "architect"` over `term_exec`) alongside live `tether room` debates across `skills/use-tether/`, `docs/specs/workspace-herdr-and-aquarium-bridge.md`, `ADR-0002`/`0003`, `docs/ops/daemon-funnel-and-oauth-runbook.md`, and bilingual READMEs. | Completed | TASK-017 |
| TASK-025 | Add step-by-step installation, `tether init`, Gemini OAuth pairing, and day-2 operations guide to bilingual READMEs | Document binary/skill installation, interactive `tether init` (`<Tab>` directory autocomplete, multi-root setup, `launchd` auto-start, `Gul`-safe Funnel port selection), Gemini `+ Custom` (`+ 맞춤`) OAuth 2.1 pairing, and re-configuration / port-switching workflows directly in `README.md` and `README.ko.md`. | Completed | TASK-018; TASK-024 |
| TASK-026 | Distinguish Tailscale Serve vs Funnel rules, auto-suggest free Funnel ports, and generalize `herdr-tui` session prompts | Clear both `tailscale funnel` and `tailscale serve` handlers on owned port switches, auto-select unused Funnel port defaults with live re-inspection in `tether init`, and replace internal `rk-*` session examples across CLI prompts, MCP schemas, and docs with generic session names. | Completed | TASK-025 |
| TASK-027 | Deduplicate repositories across overlapping parent and child `workspace_roots` | Deduplicate discovered Git repositories and root-relative directory matches by canonical `realpath` across overlapping `workspace_roots` (preferring the most specific root) so nested roots never trigger false `WORKSPACE_ALIAS_AMBIGUOUS` errors. | Completed | TASK-026 |
| TASK-028 | Implement WebCrypto password-based OAuth 2.1 pairing, 10-minute persistent pairing window, and CSP-safe callback redirect | Add `>= 12`-char (`A-Z`, `a-z`, `0-9`, special) salted `PBKDF2-HMAC-SHA256` (`210,000` iterations) pairing password storage (`0600` `oauth/password.json`, `tether init` Step 5 & `tether oauth set-password`), in-browser WebCrypto `HMAC-SHA256` challenge-response proof over `fetch` (`0` plaintext password bytes, omitting `form-action 'self'` so external OAuth callback redirects never stall), disk-persisted `600s` (`10m`) pairing windows with local timezone display, and synced specs/READMEs/`use-tether`. | Completed | TASK-027 |
| TASK-029 | Migrate repository verification and release packaging to `aquarium-test-contract/v2` (`AQTEST-001`..`015`) | Separate root `Makefile` into 3 pairwise-disjoint verification tiers (`make test`, `make test-deploy`, `make test-release`) + unified `make release` (`release-preflight`, `RELEASE_DIR ?= release`, retiring `/dist/`), wire `scripts/run_prepared.py` read-only `test-prepare`, convert Go unit/integration suites to canonical Ginkgo v2 + Gomega (`-race`, zero `time.Sleep` via `daemon.Hooks.OnReady`, zero waivers), add isolated `AQTEST-014` negative mutation sentinels and `TETHER_TEST_INSTALLED_BINARY` parity across `e2e`/`deploy`/`release`, and align `.gaori/tester.yaml` (`version: 2`, 7 required short IDs + `release`), `TESTING.md`, and docs. | Completed | TASK-028 |
| TASK-037 | Eliminate mid-sentence period truncation in MCP tool descriptions and harden canonical `tether-aquarium` router against local-sandbox bypass | Replace mid-sentence dotted tokens (`Herdr.app`, `SKILL.md`, `references/*.md`) across `internal/mcp/{catalog,server}.go` so Gemini's first-period deferred-tool indexer retains full Herdr/Aquarium trigger clauses, enforce a regression assertion forbidding internal periods across all 12 `ToolDefinition.Description` strings in unit/integration/E2E suites, and codify the strict no-local-sandbox-bypass and per-turn router-omission (`not-found`) stop rule in `docs/specs/workspace-herdr-and-aquarium-bridge.md` and `EPIC-009`'s target template. | Completed | TASK-029; TASK-032 |
| TASK-038 | Align `CheckAirlockTakeoverLock` response unwrapping with canonical `airlock.envelope/v1` (`data.pane.takeover.locked`) | Replace top-level `takeover.locked` JSON unmarshaling in `internal/herdr/airlock.go` with strict Gul `I1`/`I3` `airlock.envelope/v1` (`schema == "airlock.envelope/v1"`, `ok == true`, `data.pane.takeover.locked == true`) decoding (zero legacy flat-payload fallback), realign unit (`airlock_test.go`), integration (`harness_test.go`), and E2E (`test_epic004_herdr.py`) `airlock.sock` mocks plus negative `ok == false` / non-envelope assertions, and sync `docs/specs/workspace-herdr-and-aquarium-bridge.md`, `ADR-0004`, `skills/use-tether`, and `CHANGELOG.md`. | Completed | TASK-034; TASK-036 |
| TASK-039 | Enrich English MCP discovery triggers, harden Turn-1 full-catalog router unlocking with optional localized trigger shims, and accept normalized `aquarium_load` inputs | Front-load ASCII/English `"Tether: "` prefixes, developer action verbs (`sync`, `roadmap`, `dossier`, `commit`, `push`, `reviewer/worker/subagent`), and public Aquarium skills/CLIs (`sanho`, `podway`, `airlock`, `dolgorae`, `haepari`, `haeryong`, `gul`, `herdr-review-repeat`, `release-handler`, `tool-adoption`, `docs-setup`, `test-setup`) across `internal/mcp/{server,catalog}.go` within the `<= 400`-char / `<= 16 KiB` period-free budgets, normalize `$`/`aquarium:` prefixes and `ref_path: "SKILL.md"` while returning `available_refs` in `internal/workspace/aquarium.go`, and upgrade the canonical English `tether-aquarium` router template for Turn-1 full-catalog unlocking and `"Tether: "` front-prefix invocation alongside an optional thin Korean companion trigger skill (`tether-aquarium-ko` in `README.ko.md`) across `docs/specs/oauth-funnel-and-mcp-tools.md`, `docs/specs/workspace-herdr-and-aquarium-bridge.md`, `docs/ops/daemon-funnel-and-oauth-runbook.md`, `README.md`, `README.ko.md`, and `CHANGELOG.md`. | Completed | TASK-035; TASK-037; TASK-038 |
| TASK-040 | Align `TIDE-1A` `tide.contract/v1` with `tide v0.1.1` (`ADR-0006` `surfaces.cli`), add `TETHER_TIDE_BIN` deploy seam, and bump CLI version to `0.1.1` | Add closed 4-field `surfaces.cli` (`read_only_commands: ["daemon status", "oauth status", "room open", "room turn", "room wait", "room read", "room list", "room close"]`, `write_commands: ["init", "daemon run", "daemon start", "daemon stop", "daemon restart", "daemon install", "daemon uninstall", "oauth init-client", "oauth set-password", "oauth pair", "oauth revoke", "clean"]`, `state_scopes: ["tool_home", "uds_daemon"]`, `worktree_runtime_dirs: []`) to `internal/tide/tide.go`, advance `cli.Version` to `0.1.1`, add fail-closed `TETHER_TIDE_BIN` validator override in `tests/deploy/test_binary_conformance.py`, synchronize `skills/use-tether` (`tide-tree-sha256/v1` parity) and AS-IS specs/ops/READMEs/`CHANGELOG.md`, and verify `tide v0.1.1 check --cli`. | Completed | TASK-039 |
| TASK-050 | Remove Gemini skill scanner `ZIP_NOT_CLEAN` false-positive token from `tether-host` and enforce scanner-token regression guard | Replace the literal `Start-Process -WindowStyle Hidden` substring in `skills/gemini/tether-host/SKILL.md` (which tripped Google Gemini's `skills:save_skill` `ZIP_NOT_CLEAN` archive scanner during live Windows Standalone validation) with scanner-clean hidden-process wording, and enforce `BANNED_SCANNER_TOKENS` plus an `AQTEST-014` negative mutation sentinel across all 8 `skills/gemini/*/SKILL.md` files in `tests/deploy/test_gemini_skill_contracts.py`. | Completed | TASK-046; TASK-048 |
| TASK-051 | Focus bilingual READMEs on standalone macOS/Windows end-user onboarding and move developer build/test guides to `docs/` | Rewrite `README.md` and `README.ko.md` as approachable, skill-jargon-free standalone user guides covering everyday use cases, prerequisites, archive installation, `tether init`, and strict step-by-step Gemini `+ Custom` OAuth 2.1 10-minute pairing order, relocate local source-build and `Makefile` verification tier commands to `docs/implementation-tips/testing-and-releasing.md`, and scope `validate_doc_skill_sync` canonical `skills/gemini/*` link checks to `docs/ops/daemon-funnel-and-oauth-runbook.md` and `docs/specs/workspace-herdr-and-aquarium-bridge.md` while retaining inline-block drift sentinels across `README*.md`. | Completed | TASK-049; TASK-050 |

## EPIC-001: Establish TIDE-CLI/TIDE-1 Surface, ~/.root-kernel/tether Home, Dual UDS/Loopback Daemon Lifecycle, and Ginkgo/pytest Harness

**Status:** `Completed`

**Target Release:** `v0.1.0`

**Depends On:** None

Build the Go `1.27.5` CLI and daemon supervision foundation (`cmd/tether`, `internal/cli`, `internal/config`, `internal/daemon`, `internal/tide`) conforming to [`docs/specs/tide-and-aquarium-tobe.md`](../specs/tide-and-aquarium-tobe.md) and [`docs/specs/cli-daemon-and-config-contract.md`](../specs/cli-daemon-and-config-contract.md).

**Canonical Outcomes:** [`docs/specs/tide-and-aquarium-tobe.md`](../specs/tide-and-aquarium-tobe.md), [`docs/specs/cli-daemon-and-config-contract.md`](../specs/cli-daemon-and-config-contract.md), and [`TESTING.md`](../../TESTING.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-002 | Implement `TIDE-CLI` `version`, `doctor` (`service_state`), `config`, and `tide-tree-sha256/v1` skill digest | Deliver bare-SemVer `version --json`, 6-surface zero-access `version --contract --json` (`surfaces.service: uds`, `0` local STDIO MCP), zero-write `doctor` (`tide.doctor/v1`), strict flat `config <show/init/reset>` (enforcing loopback-only `listen_addr`), and `< 103`-byte `~/.root-kernel/tether` validation. | Completed | TASK-001 |
| TASK-003 | Implement `tether daemon <run/start/stop/restart/status>` and `tether clean` (`global` scope) | Build foreground/background supervision (`flock`, `AQUARIUM_CONTEXT` stripping, `0600` `run/tether.sock` `LOCAL_PEERCRED` UDS + loopback HTTP listener, graceful drain) and `global`-scope `clean` preserving `config.yaml` and `oauth/` credentials. | Completed | TASK-002 |
| TASK-004 | Establish Ginkgo v2 + Gomega (`-race`) unit/int suites and Python `pytest` E2E harness | Pin `ginkgo/v2` and `gomega`, verify the 4 `tide-tree-sha256/v1` golden vectors, add fake `herdr`/`hc` integration seams, and pass `make test`. | Completed | TASK-002; TASK-003 |

## EPIC-002: Implement Closed-by-Default Single-Owner OAuth 2.1 (PKCE S256), Tailscale Funnel Compatibility, and Streamable HTTP MCP Transport

**Status:** `Completed`

**Target Release:** `v0.1.0`

**Depends On:** EPIC-001

Implement `internal/oauth` and `internal/mcp` conforming to [`docs/specs/oauth-funnel-and-mcp-tools.md`](../specs/oauth-funnel-and-mcp-tools.md) so Gemini Web, Desktop, and Mobile Custom Connected Apps (`+ Custom`) authenticate cleanly over Tailscale Funnel (`:8443`).

**Canonical Outcomes:** [`docs/specs/oauth-funnel-and-mcp-tools.md`](../specs/oauth-funnel-and-mcp-tools.md) and [`docs/ops/daemon-funnel-and-oauth-runbook.md`](../ops/daemon-funnel-and-oauth-runbook.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-005 | Implement single-owner OAuth 2.1 (`PKCE S256`), 5-minute `tether oauth pair` window, and stable Refresh Tokens | Serve `/.well-known/oauth-authorization-server`, closed-by-default `/oauth/authorize` (`403` outside `<= 300s` `tether oauth pair` lease), `/oauth/token` (non-rotating Refresh Token), `tether oauth <init-client/pair/status/revoke>`, and `0600` redacted audit logging. | Completed | TASK-004 |
| TASK-006 | Implement Streamable HTTP `POST /mcp` JSON-RPC server, Bearer auth middleware, and 12-tool dispatcher | Support MCP revisions `2025-06-18` and `2025-11-25`, strict JSON-RPC validation, Bearer token verification, and `tools/list` publishing the exact 12 tool schemas with `readOnlyHint` / `destructiveHint` annotations. | Completed | TASK-005 |

## EPIC-003: Implement 2-Tier `workspace_roots` Containment, `fs_read`/`fs_edit`, Login-Shell `term_exec`, `task-commit` Guard, and `aquarium_load` Bridge

**Status:** `Completed`

**Target Release:** `v0.1.0`

**Depends On:** EPIC-002

Implement `internal/workspace` conforming to [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](../specs/workspace-herdr-and-aquarium-bridge.md) for No-sandbox host file, terminal, `sorage` CLI, and Aquarium live-skill execution.

**Canonical Outcomes:** [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](../specs/workspace-herdr-and-aquarium-bridge.md) and [`docs/architecture/README.md`](../architecture/README.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-007 | Implement 2-tier `workspace_roots` `realpath` containment, project alias discovery (`workspace_list`), `fs_read`, and atomic `fs_edit` | Enforce symlink-safe `realpath` containment across configured `workspace_roots`, index Git project aliases, read files/directories, and apply atomic block edits. | Completed | TASK-006 |
| TASK-008 | Implement login-shell/`mise` `term_exec`, daemon-side Aquarium `task-commit` guard, and `aquarium_load` live skill reader | Execute bounded process-group commands inheriting host login `PATH`/`mise`, block unauthorized raw `git commit` in Aquarium roadmap repos (`COMMIT_GATE_DENIED`), and stream live `SKILL.md`/`references/*.md` from `aquarium_plugin_root`. | Completed | TASK-007 |

## EPIC-004: Implement Dual `herdr-tui` (Default) and `herdr-core` (`hc`) Terminal Adapters with Focus Safety and Ownership-Ledger Isolation

**Status:** `Completed`

**Target Release:** `v0.1.0`

**Depends On:** EPIC-003

Implement `internal/herdr` conforming to [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](../specs/workspace-herdr-and-aquarium-bridge.md#3-dual-herdr-tui-default-and-herdr-core-hc-runtime-contract-internalherdr).

**Canonical Outcomes:** [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](../specs/workspace-herdr-and-aquarium-bridge.md) and [`ADR-0002`](../architecture-decision-records/0002-closed-oauth-pairing-dual-herdr-and-hybrid-aquarium.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-009 | Implement `herdr-tui` adapter (`--no-focus`, explicit pane targeting, `HERDR_*` scrubbing, and ownership ledger) | Wire `herdr` JSON CLI (`TETHER_HERDR_BIN` seam) for `herdr_list`, `herdr_open`, `herdr_read`, `herdr_send`, and `herdr_close`, protecting user focus and refusing non-owned mutations unless `allow_external: true` is supplied. | Completed | TASK-008 |
| TASK-010 | Implement `herdr-core` (`hc`) adapter (`--label owner=tether`) and unified runtime selector | Wire non-starting `hc` JSON CLI (`TETHER_HC_BIN` seam) with `--bg --no-parent --no-notify --label owner=tether`, `OSC 7501` status projection, and `default_runtime` + per-call `runtime` (`"tui"` or `"core"`) routing. | Completed | TASK-009 |

## EPIC-005: Implement Rendezvous `Room` Multi-Session Debate Broker (MCP + UDS CLI), Finalize Paired `use-tether` Skill, and Qualify `v0.1.0`

**Status:** `Completed`

**Target Release:** `v0.1.0`

**Depends On:** EPIC-004

Implement `internal/room` conforming to [`docs/specs/rendezvous-room-protocol.md`](../specs/rendezvous-room-protocol.md), complete `tether room` UDS CLI and `skills/use-tether`, and qualify the integrated `v0.1.0` release candidate.

**Canonical Outcomes:** [`docs/specs/rendezvous-room-protocol.md`](../specs/rendezvous-room-protocol.md), [`skills/use-tether/SKILL.md`](../../skills/use-tether/SKILL.md), and [`CHANGELOG.md`](../../CHANGELOG.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-011 | Implement Rendezvous `room` broker (`room_turn`, `room_wait`) with 25s bounded-longpoll heartbeats and `max_rounds` | Build Go channel-backed turn sequencing, SHA-256 idempotent retry handling, `25s` `"peer_thinking"` heartbeat responses, `max_rounds` auto-conclusion, and `tether room <open/turn/wait/read/list/close>` over `0600` UDS. | Completed | TASK-010 |
| TASK-012 | Finalize `skills/use-tether`, Gemini `tether-aquarium` router template, and `make test-deploy` `tide check` gates | Sync `skills/use-tether` (`tide-tree-sha256/v1` parity), enroll `TMPDIR=/tmp tide check ./bin/tether --cli --source-root .` and concurrent MCP ↔ UDS debate stress tests in `make test-deploy`, and reconcile bilingual READMEs / `CHANGELOG.md` for `v0.1.0`. | Completed | TASK-011 |

## EPIC-006: Align Multi-Session `herdr-tui` (`0.9.5+`) and Herdr Desktop `herdr-core` (`hc 0.1.20+`) Runtime Adapters

**Status:** `Completed`

**Depends On:** EPIC-004

Align `internal/herdr` and the five `herdr_*` MCP schemas with live upstream `herdr 0.9.5+` nested CLI grammar (supporting concurrent named TUI sessions such as `work-alpha` and `work-beta`, project-`cwd` `tab create` / `workspace create --no-focus` placement, fail-closed `HERDR_SESSION_REQUIRED` ambiguity detection, and composite `(session, pane_id)` ownership isolation) and live `hc 0.1.20+` positional CLI grammar (`Herdr.app` Desktop `default` session + `HC_SESSION` routing), unified under `herdr_list` (`runtime: "all"` default) behind a single `:8443` `tether` daemon.

**Canonical Outcomes:** [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](../specs/workspace-herdr-and-aquarium-bridge.md), [`docs/specs/oauth-funnel-and-mcp-tools.md`](../specs/oauth-funnel-and-mcp-tools.md), and [`skills/use-tether/SKILL.md`](../../skills/use-tether/SKILL.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-019 | Align `herdr-tui` adapter with `herdr 0.9.5+` nested CLI, project workspace placement, `HERDR_SESSION_REQUIRED` guard, and `(session, pane_id)` ledger | Add optional validated `session` and `workspace_id` parameters to `herdr_*` schemas, key `state/herdr-owned.json` by `(session, pane_id)` to isolate identical `w1:p1` IDs across named TUI sessions, match existing project `cwd` workspaces via `tab create --no-focus` or create dedicated workspaces via `workspace create --no-focus`, and fail closed with `HERDR_SESSION_REQUIRED` when target session selection is ambiguous. | Completed | TASK-013 |
| TASK-020 | Align `herdr-core` (`hc`) adapter with `hc 0.1.20+` (`Herdr.app` Desktop) positional CLI, `HC_SESSION` routing, and unified `herdr_list` (`runtime: "all"`) | Wire real `hc 0.1.20+` positional subcommands (`ls`, `get`, `run`, `read`, `send`, `kill`/`rm`) without `--force`, default to `Herdr.app`'s `default` session while honoring optional `HC_SESSION`, and aggregate live `tui` multi-session + `core` Desktop discovery under `herdr_list` (`runtime: "all"` default) with cross-runtime `HERDR_SESSION_REQUIRED` ambiguity checks. | Completed | TASK-013 |
| TASK-021 | Upgrade fake `herdr`/`hc` harnesses to `0.9.5+`/`0.1.20+` grammars, qualify multi-session TUI + Desktop Core E2E, and promote AS-IS specs & skill docs | Update `fakebins` to strict `herdr 0.9.5+` and `hc 0.1.20+` wire contracts, verify unified `herdr_list`, `HERDR_SESSION_REQUIRED` guard, `cwd`-matched `tab create`/`workspace create`, and cross-session `w1:p1` isolation across `make test` and `make test-deploy`, and promote updated AS-IS specs across `docs/specs/`, `docs/ops/`, `skills/use-tether/`, and bilingual READMEs. | Completed | TASK-019; TASK-020 |

## EPIC-007: Implement Interactive `tether init` (Tab Path Completion), macOS `launchd` Auto-Start, and Managed Tailscale Funnel Port Switching

**Status:** `Completed`

**Depends On:** EPIC-001; EPIC-002; EPIC-006

Deliver an interactive `tether init` onboarding and re-configuration wizard with pure-Go `Tab` directory completion for multi-directory `workspace_roots`, automatic `tailscale funnel` lifecycle and safe port switching (`443` / `8443` / `10000` with `Gul` port-collision protection), and macOS `launchd` LaunchAgent (`xyz.rootkernel.tether`) boot/login auto-start coordinated with `tether daemon install|uninstall|start|stop|restart`.

**Canonical Outcomes:** [`docs/specs/cli-daemon-and-config-contract.md`](../specs/cli-daemon-and-config-contract.md), [`docs/ops/daemon-funnel-and-oauth-runbook.md`](../ops/daemon-funnel-and-oauth-runbook.md), [`README.md`](../../README.md), and [`README.ko.md`](../../README.ko.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-022 | Implement interactive `tether init` wizard with re-run edit mode and pure-Go `Tab` directory completion | Add raw-TTY `Tab` directory completion, multi-directory `workspace_roots` builder with Git alias preview and `$HOME`/secret-path guards, re-run current-value prompts (`Keep` vs `Change`), atomic `0600` config save, and automatic `daemon restart` handoff on config edits. | Completed | TASK-015; TASK-021 |
| TASK-023 | Implement managed Tailscale Funnel lifecycle and safe port switching (`443` / `8443` / `10000`) | Add `internal/funnel` (`TETHER_TAILSCALE_BIN` seam) for MagicDNS discovery, `FUNNEL_PORT_IN_USE` collision checks protecting `Gul` (`:443`), clean old-port teardown on port migration, and automatic `--bg --https=<funnel_port>` sync across `tether init` and `tether daemon <start/restart/stop>`. | Completed | TASK-005 |
| TASK-024 | Implement macOS `launchd` LaunchAgent (`xyz.rootkernel.tether`) auto-start, `daemon <install/uninstall/restart>` coordination, and E2E qualification | Manage `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` (`RunAtLoad`, `KeepAlive`, login/mise `PATH`), coordinate `launchctl kickstart -k` on `daemon restart`, add fake `tailscale`/`launchctl` suites passing `make test` + `make test-deploy`, and promote AS-IS specs & runbooks. | Completed | TASK-022; TASK-023 |

## EPIC-008: Optimize MCP Discovery Metadata and Gemini Web/App Deferred-Tool Fast Loading

**Status:** `Completed`

**Depends On:** EPIC-002; EPIC-003; EPIC-005

Improve Turn-0 eager-load matching and reduce deferred-tool (`expand_tools`) round-trips toward a single parallel batch where supported across both Gemini Web and Gemini App (macOS Desktop and Android/iOS Mobile) by publishing standard MCP server-level discovery `instructions` and titles, front-loading high-signal domain triggers across the 12-tool `tools/list` catalog within Tether's 16 KiB schema size budget, upgrading the canonical `tether-aquarium` Gemini User Skill template and bridge spec to remove schema drift, and documenting Web/App fast-load and metadata-refresh practices.

**Canonical Outcomes:** [OAuth, Tailscale Funnel, and MCP tools](../specs/oauth-funnel-and-mcp-tools.md), [Workspace, Herdr, and Aquarium bridge](../specs/workspace-herdr-and-aquarium-bridge.md), [ADR-0002](../architecture-decision-records/0002-closed-oauth-pairing-dual-herdr-and-hybrid-aquarium.md), [Daemon, Tailscale Funnel, and OAuth runbook](../ops/daemon-funnel-and-oauth-runbook.md), [README.md](../../README.md), and [README.ko.md](../../README.ko.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-030 | Enrich MCP `initialize` discovery instructions/titles and front-load budget-bounded 12-tool catalog descriptions | Populate standard MCP (`2025-06-18` / `2025-11-25`) `InitializeResult.instructions`, `serverInfo.title`, and top-level `Tool.title` in `internal/mcp`, front-load high-signal domain triggers (`macOS`/local Mac Git repos, `Sorage` Handoffs/Memos/`architect`, `Herdr` `tui`/`core`/`hc` + coding harnesses, `Aquarium` skills + `gaori`/`mulgae`/`tide`/`seachart`, Rendezvous `room` debates) across `Catalog()`, and enforce Tether's 16 KiB `tools/list` JSON payload budget. | Completed | TASK-006; TASK-029 |
| TASK-031 | Upgrade canonical `tether-aquarium` Gemini User Skill template for parallel deferred expansion and repair bridge spec schema drift | Broaden `tether-aquarium` frontmatter `description` triggers beyond explicit `"Tether"` mentions, guide Turn-1 parallel `expand_tools` + `expand_skills` expansion only for unloaded targets (with sequential fallback when batching is unavailable), reconcile stale `fs_list`/`argv`/`path` references across `docs/specs/workspace-herdr-and-aquarium-bridge.md` (§2 prose and §4 template) and `ADR-0002`, and specify safe single-quoted `/bin/zsh -lc` argument handling for `sorage fetch` `localPath` reads. | Completed | TASK-018; TASK-030 |
| TASK-032 | Qualify MCP discovery contracts across test tiers and promote Gemini Web & App fast-load specs, runbook, and READMEs | Add Ginkgo/Gomega unit/integration and `pytest` E2E assertions for `initialize` and `tools/list` discovery metadata and Tether's 16 KiB catalog budget passing `make test` + `make test-deploy` (`tide check --cli`), and promote AS-IS updates (including Gemini Connected Apps metadata cache refresh notes) across `docs/specs/*`, `docs/ops/daemon-funnel-and-oauth-runbook.md`, `README.md`, and `README.ko.md`. | Completed | TASK-030; TASK-031 |

## EPIC-009: Unify on Single `herdr-core` Runtime, `[C]` Non-Focus Agent Panes, and 5-Mode `Sorage` Orchestration

**Status:** `Completed`

**Target Release:** `v0.1.0`

**Depends On:** EPIC-004; EPIC-006; EPIC-007; EPIC-008

Retire legacy `herdr-tui` (`internal/herdr/tui.go`) and stateful ownership-ledger (`internal/herdr/ledger.go`) complexity in favor of stateless single-runtime `herdr-core` (`hc 0.1.23+`) terminal management backed by a non-starting `AF_UNIX` JSON-RPC 2.0 (`hello` -> `server.status`) readiness probe, `[C] <role>-<id>` <-> `c-<role>-<id>` (`<= 32`-char) non-focus `Herdr.app` Space/Tab adoption, strict label-only `subagent_pane=1` / `owner=tether` visibility, optional read-only `airlock.sock` `TAKEOVER_LOCKED` advisory checks, and `~/go/bin` login/LaunchAgent `PATH` enrichment, while upgrading `skills/use-tether` for `herdr-core` `[C]` + `Sorage`/`Room` interop and upgrading the canonical `tether-aquarium` Gemini User Skill template to Gaori-first Mode 1 Direct test compression and 25s-bounded 5-Mode `Tether × Sorage` (`Channel` / `Exchange` / `Handoff` / `Memo` / `Room`) orchestration with 2-tier `[ORCHESTRATOR: Gemini Architect]` vs. `[MASTER APPROVAL RELAY]` provenance ahead of Sync Window 1's first official `tether v0.1.0` tag.

**Canonical Outcomes:** [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](../specs/workspace-herdr-and-aquarium-bridge.md), [`docs/specs/oauth-funnel-and-mcp-tools.md`](../specs/oauth-funnel-and-mcp-tools.md), [`docs/specs/cli-daemon-and-config-contract.md`](../specs/cli-daemon-and-config-contract.md), [`ADR-0004`](../architecture-decision-records/0004-single-herdr-core-c-prefix-and-sorage-orchestration.md), [`skills/use-tether/SKILL.md`](../../skills/use-tether/SKILL.md), [`README.md`](../../README.md), [`README.ko.md`](../../README.ko.md), and [`CHANGELOG.md`](../../CHANGELOG.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-033 | Retire `herdr-tui` adapter, ownership file ledger, and dual-runtime wizard prompts while enriching `~/go/bin` `PATH` and preserving seamless `config.yaml` upgrades | Delete `internal/herdr/{tui,ledger}.go` and `TETHER_HERDR_BIN` test fixtures, remove `"tui"`/`"all"` runtime branches across `internal/{config,cli,herdr,mcp,tide}` and update `internal/app` constructor wiring (retaining mandatory `HERDR_*` env scrubbing in `internal/domain`, renaming `internal/tide/tide.go` capability `"herdr-dual-bridge/v1"` -> `"herdr-core-bridge/v1"`, collapsing `internal/cli/init_cmd.go` from 5 to 4 steps, and silently ignoring deprecated `default_runtime` / `tui_session` keys on `ParseFlatYAML()` reads), add `~/go/bin` (`filepath.Join(home, "go", "bin")` in `internal/workspace/exec.go` `BuildLoginEnv` and `filepath.Join(cleanUserHome, "go", "bin")` in `internal/daemon/launchd.go` `BuildLaunchAgentPlist`) immediately after `~/.local/bin` so Go-installed ecosystem CLIs (`gaori`, `ginkgo`) resolve in `term_exec` and under `launchd`, and keep the 12-tool MCP catalog `<= 16 KiB` (`surfaces.mcp.supported: false`) with zero mid-sentence periods across `ToolDefinition.Description` (`TASK-037`). | Completed | TASK-029; TASK-032; TASK-037 |
| TASK-034 | Implement non-starting `AF_UNIX` `herdr-core` readiness probe, `[C] <role>-<id>` non-focus `Herdr.app` Space/Tab adoption, and `airlock.sock` takeover guard | Add `internal/herdr/core_probe.go` (`AF_UNIX` JSON-RPC 2.0 `hello` -> `server.status` matching `probe_herdr_core.py` 5-level socket precedence), enforce `[C] <role>-<id>` <-> `c-<role>-<id>` (`<= 32` chars, `<role>=tether` default, `c-ex-<short8>`) normalization with headless-safe `Herdr.app` Space/Tab adoption and bounded `tab.rename`/`pane.rename`, scope `isAquariumAgentPane` strictly to `subagent_pane=1` / `owner=tether` labels, and add bounded (`<= 200ms`) read-only `GET /api/v1/panes/core:<session>:<addr>` `TAKEOVER_LOCKED` checks on `${AIRLOCK_HOME:-${ROOT_KERNEL_HOME:-~/.root-kernel}/airlock}/run/airlock.sock` (*Absence Never Blocks*). | Completed | TASK-033 |
| TASK-035 | Upgrade paired `use-tether` skill and canonical `tether-aquarium` router to Gaori-first Direct Mode, 5-Mode `Sorage` orchestration, and 2-tier provenance | Update `skills/use-tether/` (`tide-tree-sha256/v1` parity for local coding agents: `herdr-core` `[C]` naming, Level-1 `Channel`, `Exchange`, `Handoff`/`Memo`, and `tether room`) and upgrade the canonical `tether-aquarium` Gemini User Skill template (preserving `TASK-037`'s period-free frontmatter `description`, strict no-local-sandbox-bypass boundary, and per-turn router-omission stop rule) for Mode 1 Direct (`[C] rev-<id>` plus Gaori-first `term_exec` verification within a `<= 25s` synchronous budget / `timeout_sec: 30` staying safely below `ADR-0003`'s `~30–60s` Remote MCP HTTP proxy cutoff, with `MaxTermExecTimeoutSec = 300` as local daemon cap: configured `gaori --json --repo . run <command-id>`, unconfigured/unmatched `gaori --json --repo . run --parser <parser> --tag <tag> --timeout-sec 25 -- <command...>` without auto-creating `.gaori/tester.yaml` while keeping `.gaori/runs/` untracked, disclosed native fallback for missing/pin-conflicting `gaori` plus direct execution for terse non-test checks, authoritative `status` + `exit_code` discipline with zero `.raw.log`/`.summary.md` reads on `"passed"` vs. `.summary.*` + `excerpt --summary` before bounded `.raw.log` on non-`"passed"` statuses `"failed"`/`"timed_out"`/`"killed"`/`"internal_error"`, and `[C] tether-<id>` or Mode 2 `herdr` routing for suites `> 25s`), Mode 2 Level-1 `Sorage Channel` (`--wait --timeout 25`, `timeout_sec: 30`, `$report-channel`/`$use-sorage` interop), Mode 3 `Sorage Exchange` (`[C] ex-<short8>` `--stdin-lifetime` keeper, 1-time `claimId` capture, `--pause-version`/`--confirm` resume across `active`/`paused`/`completed`), Mode 4 `Handoff`/`Memo`, Mode 5 Rendezvous `Room`, and `[ORCHESTRATOR: Gemini Architect]` vs. `[MASTER APPROVAL RELAY]` provenance. | Completed | TASK-034; TASK-037 |
| TASK-036 | Qualify single-core `[C]`, `~/go/bin` `PATH`, and `airlock`-lock suites across 3-tier verification gates and promote AS-IS specifications, ADR, runbook, and READMEs | Pass `make test`, `make test-deploy` (`TMPDIR=/tmp tide check ./bin/tether --cli --source-root .`), and `make test-release` via `$use-gaori`, author a new ADR superseding dual-Herdr clauses of `ADR-0002`, refresh `~/.local/bin/tether` + `tether daemon install` (`launchd` plist `PATH`) and installed `tether-aquarium` skill, and synchronize `AGENTS.md` (`<= 12,288` B), `internal/AGENTS.md`, `tests/AGENTS.md`, `TESTING.md`, `docs/README.md`, `docs/architecture/README.md`, `docs/implementation-tips/testing-and-releasing.md`, `docs/specs/*` (including Direct Mode Gaori-first contracts in `workspace-herdr-and-aquarium-bridge.md` while preserving `surfaces.mcp.supported: false` and zero `gaori` in `Makefile`), `docs/ops/daemon-funnel-and-oauth-runbook.md`, `README.md`, `README.ko.md`, and `CHANGELOG.md` (`v0.1.0 - Unreleased`). | Completed | TASK-034; TASK-035 |

## EPIC-010: Deliver Windows Native Host Support and Two-Track Standalone vs Aquarium MCP Profiles

**Status:** `Completed`

**Target Release:** `v0.1.1`

**Depends On:** EPIC-007; EPIC-008; EPIC-009

Deliver compile-time-isolated Windows native (`windows/amd64` and `windows/arm64`, `CGO_ENABLED=0`, zero WSL2) host execution, Windows `herdr-core` (`hc` / Herdr Desktop) terminal integration, and deterministic two-track (`Standalone` 11-tool Pure Herdr vs `Aquarium` 12-tool 5-Mode `Sorage`) MCP profiles so paid Gemini Web and Mobile subscribers on Windows and macOS can operate local repositories, shells, Herdr coding agents, and Rendezvous `room` debates over Tailscale Funnel (`443` / `8443` / `10000`) with zero macOS performance or structural regression and zero disruption to Stage 2 `tether v0.1.1`.

**Canonical Outcomes:** [`ADR-0005`](../architecture-decision-records/0005-windows-native-adapters-and-two-track-mcp-profiles.md), [`docs/specs/cli-daemon-and-config-contract.md`](../specs/cli-daemon-and-config-contract.md), [`docs/specs/oauth-funnel-and-mcp-tools.md`](../specs/oauth-funnel-and-mcp-tools.md), [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](../specs/workspace-herdr-and-aquarium-bridge.md), [`docs/architecture/README.md`](../architecture/README.md), [`docs/ops/daemon-funnel-and-oauth-runbook.md`](../ops/daemon-funnel-and-oauth-runbook.md), [`skills/use-tether/SKILL.md`](../../skills/use-tether/SKILL.md), [`README.md`](../../README.md), [`README.ko.md`](../../README.ko.md), and [`CHANGELOG.md`](../../CHANGELOG.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-041 | Extract compile-time OS adapter boundaries (`*_darwin.go`) and lock zero-regression macOS verification | Isolate local control-plane IPC/peer-auth, shared `config.VerifySecretFileReadOnly` secret-file permission verification (`internal/config` and `internal/oauth`), shared `ResolveRealPath`/`IsWithinRoots` path canonicalization (`internal/{config,workspace,herdr,cli}`, deduplicating `internal/herdr`'s local copy), file locking (including `daemon_test.go`), detached background daemon spawning, interactive session auto-start supervision, host shell/process-tree execution, POSIX `/bin/zsh` `commit_guard_darwin.go` tokenization, and raw TTY console helpers behind `//go:build darwin` files across `internal/{config,oauth,daemon,workspace,herdr,cli}` while keeping `tide.contract/v1` (`transport: "uds"`, `state_scopes: ["tool_home", "uds_daemon"]`) intact and passing `make test` and `make test-deploy` on `darwin/arm64` with zero behavioral changes. | Completed | TASK-040 |
| TASK-042 | Implement Windows native IPC, NTFS Protected DACL security, Win32 Job Object `pwsh` execution, and PowerShell commit guard (`*_windows.go`) | Build Named Pipe `\\.\pipe\tether-<hash16>` control-plane transport (`CreateNamedPipeW` with `<CurrentUserSID>` + `SYSTEM` SDDL DACL, `PIPE_REJECT_REMOTE_CLIENTS`, and `FILE_FLAG_FIRST_PIPE_INSTANCE`, paired with client-side `SECURITY_SQOS_PRESENT \| SECURITY_IDENTIFICATION` opens and `GetSecurityInfo` owner-SID verification against local pipe squatting), read-only/mutating NTFS Protected DACL checks across `internal/{config,oauth,workspace}` (`state.permissions`) with bounded atomic-rename sharing-violation retries, `LockFileEx` lockfile supervision, `DETACHED_PROCESS \| CREATE_NEW_PROCESS_GROUP` (`HideWindow: true`) daemon spawning, bounded synchronous UTF-8 `pwsh.exe` (`powershell.exe` fallback) `term_exec` bound to a `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` Job Object (`TerminateJobObject` on timeout plus close-on-exit grandchild reaping) with case-insensitive Windows `PATH`/`SystemRoot`/`PATHEXT` preservation, direct `CreateFileW(FILE_FLAG_BACKUP_SEMANTICS)` + `GetFinalPathNameByHandleW` `workspace_roots` containment (resolving symlinks, unprivileged `mklink /J` NTFS Junctions, mount points, and 8.3 names across `internal/{config,workspace,herdr,cli}` while rejecting drive/UNC roots, `%USERPROFILE%\AppData`, and `ResolveEditTarget` reparse segments), and dedicated PowerShell tokenization in `commit_guard_windows.go` (`\` literal paths, `` ` `` escapes, `""`, `@"..."@` / `@'...'@` here-strings, `$env:AQUARIUM_COMMIT_GATE`, and `git.exe`). | Completed | TASK-041 |
| TASK-043 | Implement Windows `herdr-core` (`hc`) bridge, Task Scheduler logon auto-start, and Win32 Console VT `tether init` | Add `ipc_windows.go` supporting both Named Pipe and Windows `AF_UNIX` (`%LOCALAPPDATA%` / `%APPDATA%` / `%USERPROFILE%\.local\state`) non-starting readiness and `airlock` takeover probes, replace hardcoded `/bin/zsh -lc` wrapping in `CoreRuntime.Open` with platform shell argv builders, implement UAC-free per-user Windows Task Scheduler logon registration (`\RootKernel\Tether`, `InteractiveToken`, `RestartOnFailure`, `--no-autostart` / `--no-launchd` alias, `TETHER_SCHTASKS_BIN` seam, and optional `DF-001` sleep-prevention evaluation), add Win32 Console VT raw mode (`termios_windows.go`) with `~`/`~\`/`C:\` `<Tab>` directory completion and `*` password masking, and verify `CGO_ENABLED=0 GOOS=windows` (`GOARCH=arm64` and `GOARCH=amd64`) `go vet` and binary cross-compilation alongside `make test` and `make test-deploy`. | Completed | TASK-042 |
| TASK-044 | Implement two-track `Standalone` (11-tool) vs `Aquarium` (12-tool) MCP profiles, OS-neutral `use-tether` skill, and `tether-host` templates | Thread injected `getenv` and `userHomeDir` through `internal/app.BuildDaemonHooks` into `HostProfile` resolution in `internal/mcp/{server,catalog}.go` so non-empty `aquarium_plugin_root` (even if an external volume disk is unmounted at boot) or an existing default `<userHome>/.gemini/config/plugins/aquarium` directory (when `TETHER_IGNORE_LOCAL_CONFIG!=1`) deterministically serves the 12-tool `Aquarium` catalog (`byte-identical` on `darwin`), while unconfigured or `TETHER_IGNORE_LOCAL_CONFIG=1` isolated hosts serve an 11-tool `Standalone` catalog (`aquarium_load` omitted) with OS-accurate Pure Herdr (`herdr_send(wait=true)` + `OSC 7501` `herdr_read`) `ServerInstructions` within the `<= 400`-char / `<= 16 KiB` period-free budgets; refactor `skills/use-tether/` in-place (`<= 5.8 KiB` `SKILL.md`, `.gitattributes` LF lock, `tide-tree-sha256/v1` parity, optional `Sorage` boundary) and provide mutually exclusive `tether-host` / `tether-host-ko` templates preserving the tiered desktop Connected-Folder simple file edit boundary. | Completed | TASK-041 |
| TASK-045 | Extend multi-target `.exe`/`.zip` release packaging, complete dossier-scoped `EPIC-010` verification, and promote AS-IS contracts | Update `scripts/package_release.py` (and `Makefile` `release-package`) for multi-target `darwin/arm64` `.tar.gz` plus `windows/arm64` and `windows/amd64` `.exe`/`.zip` archives with one consolidated `SHA256SUMS` manifest, pass full 3-tier macOS `gaori` gates (`make test`, `make test-deploy`, `make test-release`) and complete the dossier-scoped `EPIC-010` qualification (ongoing post-`EPIC-010` Windows VM test-gate integration deferred to `DF-002`, with Master accepting live Windows 11 ARM64 verification and retiring the temporary dossier), promote `ADR-0005` and AS-IS specs/architecture/ops/READMEs/`CHANGELOG.md`, and replace `Detailed SOT` with `Canonical Outcomes`. | Completed | TASK-042; TASK-043; TASK-044 |

## EPIC-011: Deliver Lightweight Tether-Native Gemini Skill Suite, Paired use-Tool Lookup, and Aquarium Contract Sync Gates

**Status:** `Completed`

**Target Release:** `v0.1.1`

**Depends On:** EPIC-008; EPIC-009; EPIC-010

Replace monolithic `aquarium_load` review and commit boilerplate (`100+ KB` `herdr-review`, `50+ KB` `task-commit`) with a repository-managed, LF-locked 8-skill Gemini User Skill suite (`skills/gemini/`) partitioned cleanly across the `2×2` `(macOS /bin/zsh vs Windows pwsh) × (Standalone 11-tool w/o Aquarium vs Aquarium 12-tool w/ Aquarium)` matrix — sharing an OS-neutral 3-skill review/triage core (`tether-herdr-review`, `tether-herdr-review-repeat`, `tether-review-triage`) across both `tether-host` and `tether-aquarium`, locking long-horizon Aquarium pipelines behind `Explicit-Only` user invocation, adding schema-preserving `<userHome>/.agents/skills/` paired `use-{tool}` fallback resolution in `internal/workspace/aquarium.go` (`pinnedDarwinAquariumCatalogV011SHA256` untouched), and enforcing two-tier Go-contract and live-Aquarium drift sync gates.

**Canonical Outcomes:** [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](../specs/workspace-herdr-and-aquarium-bridge.md), [`docs/specs/oauth-funnel-and-mcp-tools.md`](../specs/oauth-funnel-and-mcp-tools.md), [`docs/ops/daemon-funnel-and-oauth-runbook.md`](../ops/daemon-funnel-and-oauth-runbook.md), [`docs/ops/release-policy.md`](../ops/release-policy.md), [`skills/AGENTS.md`](../../skills/AGENTS.md), [`scripts/AGENTS.md`](../../scripts/AGENTS.md), [`tests/AGENTS.md`](../../tests/AGENTS.md), [`TESTING.md`](../../TESTING.md), [`README.md`](../../README.md), [`README.ko.md`](../../README.ko.md), and [`CHANGELOG.md`](../../CHANGELOG.md)

| Task | Title | Summary | Status | Depends On |
| --- | --- | --- | --- | --- |
| TASK-046 | Author canonical `skills/gemini/` 8-skill suite across the `2×2` `(macOS/Windows × Standalone/Aquarium)` boundary | Check in LF-locked `SKILL.md` files under `skills/gemini/` for the shared cross-profile review core (`tether-herdr-review`, `tether-herdr-review-repeat`, `tether-review-triage`, each `<= 4,096` B, zero `aquarium_load`/`Podway`/`Sorage`/POSIX-`/bin/` coupling, `1`-reviewer default, `Zero-Finding Legitimacy`, `>= 5`-finding `Reject == 0` recheck, `Surface absence != defect`, `Zero-Bloat Remedy`, pre-edit `git diff --` guard, OS-split `.omc/` cleanup across `/bin/zsh` and `pwsh`, 2-mode `converge`/`apply-and-close`, and non-Tether pasted-chat compatibility), Standalone `w/o Aquarium` routers (`tether-host`, `tether-host-ko` with period-free `tether-host` `description`, review-core hook, and macOS Connected-Folder vs Windows Web/Mobile `"Tether: "` boundary), and Aquarium `w/ Aquarium` routers plus commit leaf (`tether-aquarium`, `tether-aquarium-ko`, `tether-task-commit` `<= 4,096` B embedding `[FEAT]`..`[INT]`, `EPIC\|TASK\|INIT` subject ban, POSIX + PowerShell `AQUARIUM_COMMIT_GATE=task-commit-v1` forms, `Explicit-Only` Mode 2 pipeline lock, Mode 4 macOS `/bin/cat` + Windows `Get-Content -LiteralPath` `U+2018`–`U+201B` quoting, and `use-{tool}` composition). | Completed | TASK-045 |
| TASK-047 | Add schema-preserving `<userHome>/.agents/skills/` paired `use-{tool}` fallback to `internal/workspace/aquarium.go` | Extend `Manager.AquariumLoad` (`TETHER_AGENTS_SKILLS_ROOT` seam, zero edits to `internal/mcp/*` so `pinnedDarwinAquariumCatalogV011SHA256` and Standalone 11-tool `-32602` rejection remain byte-identical) so `AQUARIUM_NOT_FOUND` / `AQUARIUM_SKILL_NOT_FOUND` on allowlisted paired tool skills (`use-*`, `supervise-channel`, `report-channel`, `start-exchange`, `join-exchange`, `lore-commits`, `lore-query`, `create-podway-procedure`, `stack-diagram`) falls back safely to `~/.agents/skills/<skill>/` on macOS and `%USERPROFILE%\.agents\skills\<skill>\` on Windows (`SKILL.md` and skill-local `references/*.md`), enforcing `IsReparseOrSymlink`, `ResolveRealPath`, and `IsWithinRoots` against symlinks and Windows `mklink /J` NTFS junctions, verified via Ginkgo unit/integration and `pytest` E2E suites. | Completed | TASK-045 |
| TASK-048 | Implement two-tier Gemini skill contract & live Aquarium drift verification (`test_gemini_skill_contracts.py` & `check_aquarium_skill_sync.py`) | Add self-contained `tests/deploy/test_gemini_skill_contracts.py` in `make test-deploy` (plus isolated `AQTEST-014` negative mutation sentinels) validating all 8 `skills/gemini/*/SKILL.md` files against live `internal/workspace/commit_guard*.go` rules, `<= 4,096` B leaf budgets, period-free English router `description` fields, zero `aquarium_load`/`Podway`/`Sorage`/`/bin/` leakage in Standalone and shared review skills, dual-OS `.omc/` cleanup and Mode 4 `U+2018`–`U+201B` quoting, and `Explicit-Only` Mode 2 pipeline gating; add `skills/gemini/aquarium-sync.json` and `scripts/check_aquarium_skill_sync.py` (`--aquarium-root` / `--if-present`) failing closed on upstream Aquarium skill slug renames (`v0.2.0` transitions) or commit-attribution header/trailer drift. | Completed | TASK-046; TASK-047 |
| TASK-049 | Bundle `skills/gemini/` in multi-target release archives, pass 3-tier verification gates, and promote AS-IS contracts | Include `skills/gemini/` alongside `skills/use-tether/` in `scripts/package_release.py` (`darwin/arm64` `.tar.gz` and `windows/{arm64,amd64}` `.zip` archives while keeping `skills/embed.go` `UseTetherFS` and `tide.contract/v1` `paired_skills` unchanged), pass `make test`, `make test-deploy` (`tide check --cli`), `make test-release`, Windows `arm64`/`amd64` `go vet`/cross-compile, and `check_aquarium_skill_sync.py`, promote durable AS-IS contracts across `docs/specs/workspace-herdr-and-aquarium-bridge.md`, `docs/ops/daemon-funnel-and-oauth-runbook.md`, `skills/AGENTS.md`, `scripts/AGENTS.md`, `tests/AGENTS.md`, `docs/README.md`, `TESTING.md`, `README.md`, `README.ko.md`, and `CHANGELOG.md` (`AGENTS.md <= 12,288` B), replace `Detailed SOT` with `Canonical Outcomes`, and delete the temporary dossier. | Completed | TASK-048 |
