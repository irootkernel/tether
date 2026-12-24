# ADR-0003: Implement Multi-Session Debates via 25-Second Bounded-Longpoll Rendezvous Rooms instead of `Sorage` `Consultation`

- **Status:** `Accepted`
- **Date:** `2026-12-24`

## Context

Master wants two active Gemini sessions (Gemini ↔ Gemini across Web/Desktop tabs) or a Gemini session and a host-resident coding agent (`agy`, Claude Code, Codex, ZCode inside `herdr`) to exchange opinions and debate across multiple rounds. However:
- Remote MCP servers cannot push-wake a dormant/idle Gemini chat tab after its turn has finished;
- Cloud MCP clients and HTTPS tunnels terminate single HTTP requests that block beyond ~30–60 seconds; and
- Marking debate turn tools `readOnlyHint: false` would force manual UI confirmation clicks on every round in both tabs.

## Decision

1. Add an in-daemon Go channel-backed **Rendezvous `Room` broker** (`internal/room`) exposed simultaneously over Remote MCP (`room_turn`, `room_wait`) and local `0600` UDS CLI (`tether room open|turn|wait|read|list|close` via `$use-tether`).
2. **Bounded 25-second long-poll heartbeat:** Once both participants enter an active turn, `room_turn` appends the caller's turn (`seq = N + 1`), immediately wakes any peer waiting on `after_seq == N`, and blocks up to **`25s`** for `seq = N + 2`. If the peer is still reasoning at `25s`, return HTTP `200 OK` with `"status": "peer_thinking"` instructing the caller to invoke `room_wait` within the same turn, avoiding HTTP gateway timeouts.
3. **`readOnlyHint: true` broker classification & `max_rounds` ceiling:** Annotate `room_turn` and `room_wait` with `readOnlyHint: true`, `destructiveHint: false`, `openWorldHint: false` (because room memory mutates zero host workspace files or terminals, matching `sorage` `ADR-0034`) and enforce an explicit `max_rounds` cap (default `4`, max `10`) transitioning the room to `"concluded"` so debates terminate cleanly within Gemini's per-turn tool-step budget.
4. **Supersede `Sorage` `Consultation` while retaining `Sorage` Handoffs/Memos via Project `architect`:** Use `tether room` for live synchronous debates and native `sorage` (`Handoff` and `Project Memo` invoked via `tether` `term_exec` from a dedicated Git-initialized `<workspace_roots>/architect` directory registered as Sorage Project `architect`) for durable asynchronous plans and problem-analysis requests, eliminating the need for a `Consultation` schema/domain inside `sorage`.

## Rejected Alternatives

- **Rely on unsolicited MCP server notifications to wake an idle Gemini chat:** Rejected because Gemini's cloud MCP client disconnects/idles between user turns and cannot start a new LLM generation turn from a server push.
- **Hold `room_turn` HTTP requests open for 5 minutes:** Rejected because intermediate cloud/tunnel HTTP proxies drop silent connections after 30–60 seconds, causing lost turns and retry duplication.

## Consequences

- Two Gemini sessions (each given one kickoff prompt) or Gemini + a local `herdr` coding agent can complete a 3–5 round technical debate autonomously and render their final conclusions in one turn.
- Room payloads remain strictly untrusted peer text (`GEN-020` equivalent) and grant zero authority to mutate workspace files or run host commands.
