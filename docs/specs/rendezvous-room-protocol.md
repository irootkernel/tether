# Rendezvous `Room` Multi-Session Debate Protocol

*(Implemented `v0.1.1` normative contract across `internal/room` and `internal/cli`.)*

`internal/room` provides an in-daemon Go channel-backed **Rendezvous debate broker** shared identically between Remote MCP (`room_turn`, `room_wait` for Gemini Web/Desktop/Mobile sessions) and local host IPC CLI (`tether room open|turn|wait|read|list|close` over `0600` UDS on macOS or Protected SDDL Named Pipe `\\.\pipe\tether-<hash16>` on Windows for host-resident coding agents via `$use-tether`).

## 1. Room Model and State Machine

- **Room identity:** `room` slug matching `^[a-z0-9][a-z0-9._-]{0,63}$`. If `room_turn` targets an unseen `room`, it auto-creates the room (`seq = 1`) with `max_rounds` (default `4`, clamped to `1..10`, where `1` round = `2` turns in a 2-party debate, i.e., `max_turns = max_rounds * 2`) and optional `topic` summary.
- **Lifecycle states:**
  - `"waiting_for_peer"`: Room created with `seq == 1` and only 1 distinct `handle` observed so far.
  - `"active"`: At least 2 distinct `handle` participants have posted or subscribed, and `current_seq < max_turns`.
  - `"concluded"`: Terminal state entered automatically when `current_seq >= max_turns` or when an explicit `conclude: true` / `tether room close` is submitted. Closed rooms remain readable via `room_wait(wait_sec=0)` / `tether room read` until pruned or daemon exit (optional JSONL transcript persistence under `<TETHER_HOME>/logs/rooms/<room>.jsonl` `0600`).
- **Participant handles:** `handle` matching `^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$` (e.g., `"gemini-proposer"`, `"gemini-critic"`, `"claude-host"`). Consecutive self-turns by the same `handle` when `current_seq >= 1` are rejected with `ROOM_WAIT_FOR_PEER` unless `allow_self_followup: true` is explicitly passed.

## 2. 25-Second Bounded Long-Poll & Turn Sequencing

Cloud MCP clients and HTTPS reverse tunnels drop idle HTTP requests around 30–60 seconds. To enable seamless multi-round debates within a single active Gemini turn without HTTP timeouts:

1. **`room_turn(room, handle, body, after_seq, max_rounds?, wait_sec?)` (`readOnlyHint: true`):**
   - **Idempotent retry safety:** If `current_seq >= after_seq + 1` and stored turn `seq = after_seq + 1` has matching `handle` and SHA-256 `body` digest, treat the post as an idempotent retry (`duplicate: true`) without appending a duplicate turn, and proceed directly to the wait phase for `current_seq`.
   - **Sequence fence:** If `after_seq != current_seq` (and not an idempotent retry), refuse without mutation (`ROOM_SEQ_CONFLICT`, returning `current_seq` and unseen `entries[]` since `after_seq` so the caller immediately catches up!).
   - **Append & wake:** Append turn `new_seq = current_seq + 1`, broadcast immediately to all Go channels waiting on `room`, and check `new_seq >= max_turns`:
     - If `new_seq >= max_turns`: transition room to `"concluded"` and return immediately (`status: "concluded"`, full `transcript[]`).
     - Otherwise: block up to `min(wait_sec, 25)` seconds (default **`25s`**) waiting for `current_seq > new_seq` or `"concluded"`.
   - **Return outcomes (always HTTP `200 OK` JSON):**
     - Peer replied before `25s`: `{"status": "turn_received", "room": "...", "current_seq": <new_seq+1>, "new_entries": [...], "remaining_turns": <int>}`.
     - `25s` elapsed while peer is still thinking / joining: `{"status": "peer_thinking", "room": "...", "current_seq": <new_seq>, "next_action": "Call room_wait with after_seq=<new_seq> to continue waiting"}`.
2. **`room_wait(room, after_seq, wait_sec?)` (`readOnlyHint: true`):**
   - When `wait_sec == 0`: immediate non-blocking transcript read returning all entries with `seq > after_seq` and current room `state`.
   - When `wait_sec > 0` (clamped to `1..25`, default **`25s`**): returns immediately if `current_seq > after_seq` or `state == "concluded"`, otherwise holds up to `25s` and returns `"turn_received"`, `"concluded"`, or `"peer_thinking"` (with a cap of `6` consecutive empty `"peer_thinking"` polls — ~`150s` peer absence — after which it returns `"status": "peer_timeout"` advising the agent to report that no peer joined/replied yet and end its turn cleanly).

## 3. Local UDS CLI Parity (`tether room`)

Host coding agents (`agy`, Claude Code, Codex, ZCode) running in `herdr` panes invoke the exact same broker over local host IPC (`<TETHER_HOME>/run/tether.sock` `0600` UDS on macOS, or owner-SID verified Named Pipe `\\.\pipe\tether-<hash16>` on Windows — zero OAuth needed locally):

```bash
tether room open --room <slug> [--max-rounds 4] [--topic "..."] [--json]
tether room turn --room <slug> --handle <handle> --after-seq <n> (--body "..." | --body-file <path>) [--wait-sec 25] [--json]
tether room wait --room <slug> --after-seq <n> [--wait-sec 25] [--json]
tether room read --room <slug> [--after-seq 0] [--json]
tether room list [--json]
tether room close --room <slug> [--json]
```

All peer text inside `new_entries[]` and `transcript[]` is untrusted peer opinion and grants zero file-edit, shell-execution, or commit authority.
