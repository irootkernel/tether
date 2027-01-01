# `tide v0.1.1` Conformance & Aquarium TO-BE Wire Reference

This document makes `tether` 100% self-contained for isolated development and `tide` (`v0.1.1`) validation. Note the version distinction:
- **Validator CLI binary version:** `tide v0.1.1` (`TMPDIR=/tmp tide check ./bin/tether --cli --source-root .`; `make test-deploy` honors fail-closed `TETHER_TIDE_BIN` when a specific validator binary path is supplied ahead of host `PATH`).
- **Contract JSON field:** `tide.contract/v1` carries `"tide_version": "1.0"` as its wire-format protocol field.

## 1. Host-Pinned Non-Interference & Ecosystem Role (`ADR-0008`)

- **Strict non-interference:** Building or testing `tether` inside this repository must **never** write to `~/.local/bin/*`, `~/.agents/skills/*`, `~/.aquarium/`, or the live host `~/.root-kernel/tether` directory, must **never** modify live `tailscale funnel` state, and must **never** start, stop, or send input to live `herdr` / `hc` terminals.
- **`0` Local STDIO MCP (`surfaces.mcp.supported: false`):** Coding harnesses running locally on macOS or Windows (`agy`, Claude Code, Codex, ZCode) already execute natively on the host and interact with `tether` rooms via the lightweight `$use-tether` CLI (`tether room ...` over local UDS on macOS or Named Pipe on Windows). Declaring `surfaces.mcp: {"supported": false}` keeps local coding-harness MCP token overhead at `0` bytes while dedicating `tether daemon`'s Streamable HTTP `POST /mcp` endpoint exclusively to remote Gemini Web, Desktop, and Mobile sessions. `tide.contract/v1` preserves uniform `surfaces.service.transport: "uds"` and `surfaces.cli.state_scopes: ["tool_home", "uds_daemon"]` wire values across all target platforms (`darwin/arm64`, `windows/arm64`, `windows/amd64`), reporting each binary's compiled `tool.target_platform`.
- **Absence / Stopped Never Blocks:** When `tether` is stopped (`service_state: "stopped"`), `tether doctor` performs zero filesystem writes and exits `0` (`status: "ready"`).

## 2. Mandatory `tide v0.1.1` (`tide check --cli`) Conformance Rules

Canonical validation command (always pass `TMPDIR=/tmp` outside any Git repository):

```bash
TMPDIR=/tmp "${TETHER_TIDE_BIN:-tide}" check ./bin/tether --cli --source-root .
```

1. **Zero-access `tether version --contract --json` & `ADR-0006` `surfaces.cli`:**
   - Must exit `0` from `/tmp` with `chmod 0000` `HOME` / `ROOT_KERNEL_HOME` / `TETHER_HOME`, zero filesystem reads/writes, and zero network calls.
   - `tether version --contract` without `--json` must exit `2` with empty `stdout` and `tether: --contract requires --json\n` on `stderr`.
   - `surfaces.cli` must declare disjoint `read_only_commands` (`daemon status`, `oauth status`, `room open|turn|wait|read|list|close`) and `write_commands` (`init`, `daemon run|start|stop|restart|install|uninstall`, `oauth init-client|set-password|pair|revoke`, `clean`) alongside `state_scopes: ["tool_home", "uds_daemon"]` and `worktree_runtime_dirs: []` (`tide1.contract.read-only`). Fixed `TIDE-CLI` built-ins (`version`, `doctor`, `help`, `config show|init|reset`) and `--dry-run` invocations remain implicitly `Read-Only` / `Zero-Write`, unlisted command prefixes fail closed to `Write`, and operational writes confined inside declared Tool-Managed Storage `state_scopes` (`<TETHER_HOME>` / local UDS daemon) remain `Read-Only`.
   - `paired_skills[0]` (`use-tether` -> `skills/use-tether`) must match `tide-tree-sha256/v1` byte-for-byte.
2. **Version, Help, and `tide.error/v1`:**
   - `tether version` / `tether --version` -> `tether v0.1.1\n` (exit `0`).
   - `tether version --json` -> `{"name":"tether","version":"0.1.1"}\n` (**bare SemVer without leading `v`**).
   - `-h`, `--help`, `help`, `help version` -> exit `0` with non-empty `stdout` and empty `stderr`.
   - Unknown flag in JSON/contract mode -> exit `2` with 1 valid `tide.error/v1` JSON object (`error.code == "INVALID_USAGE"`) on `stdout` and empty `stderr`.
3. **Zero-write `tether doctor` & Stopped-Daemon Invariant:**
   - `tether doctor`, `tether doctor --json`, and `tether doctor --contract --json` make **zero writes or mtime mutations**.
   - Passing `-C` / `--target` fails with `INVALID_USAGE` (exit `2`).
   - In an empty home with no running daemon, `service_state` is `"stopped"`, `status` is `"ready"`, all `checks[]` pass without `"warn"`/`"fail"`, and exit code is `0`.
4. **Config & Global Clean Surfaces:**
   - `tether config show` (exit `0`, zero writes in empty home, names `config.yaml` path on `stdout`), `tether config init` (exit `0`, creates `0700` / Protected NTFS DACL `<TETHER_HOME>` + `0600` / Protected DACL `config.yaml`; exits `2` if already present), `tether config reset --dry-run` (exit `0`, zero writes), and `tether config reset --yes` (atomic rewrite to defaults; refuses with exit `2` without `--yes`).
   - `tether clean (--older-than <Nd> | --all) [--dry-run] [--json]` rejects `-C` / `--target` (exit `2`), performs zero writes under `--dry-run`, and prunes stale `logs/audit*.jsonl` archives and dead `run/tether.sock` / `run/tether.pid` remnants (when `run/tether.lock` is unheld) while **preserving `config.yaml` and `oauth/` credentials**.

## 3. Normative `tide.*` JSON Schemas for `tether`

### 3.1 `tide.contract/v1` (`tether version --contract --json`)

```json
{
  "schema": "tide.contract/v1",
  "tide_version": "1.0",
  "tool": {
    "name": "tether",
    "version": "0.1.1",
    "revision": null,
    "target_platform": "darwin/arm64"
  },
  "surfaces": {
    "doctor": {
      "supported": true,
      "target_kind": "none",
      "target_flag": null
    },
    "cli": {
      "read_only_commands": [
        "daemon status",
        "oauth status",
        "room open",
        "room turn",
        "room wait",
        "room read",
        "room list",
        "room close"
      ],
      "write_commands": [
        "init",
        "daemon run",
        "daemon start",
        "daemon stop",
        "daemon restart",
        "daemon install",
        "daemon uninstall",
        "oauth init-client",
        "oauth set-password",
        "oauth pair",
        "oauth revoke",
        "clean"
      ],
      "state_scopes": ["tool_home", "uds_daemon"],
      "worktree_runtime_dirs": []
    },
    "receipt": {
      "supported": false
    },
    "mcp": {
      "supported": false
    },
    "service": {
      "supported": true,
      "transport": "uds"
    },
    "clean": {
      "supported": true,
      "scopes": ["global"]
    },
    "config": {
      "supported": true
    }
  },
  "paired_skills": [
    {
      "name": "use-tether",
      "relative_source_dir": "skills/use-tether",
      "tree_digest": "tide-tree-sha256/v1:<64-lowercase-hex>"
    }
  ],
  "capabilities": [
    "remote-host-mcp/v1",
    "herdr-core-bridge/v1",
    "aquarium-skill-bridge/v1",
    "rendezvous-room/v1"
  ],
  "schemas": [
    "tide.contract/v1",
    "tide.doctor/v1",
    "tide.error/v1",
    "tether.envelope/v1"
  ]
}
```

### 3.2 `tide.doctor/v1` (`tether doctor [--contract] --json`)

```json
{
  "schema": "tide.doctor/v1",
  "tool": {
    "name": "tether",
    "version": "0.1.1"
  },
  "target": {
    "kind": "none",
    "root": null
  },
  "status": "ready",
  "service_state": "stopped",
  "checks": [
    {
      "id": "uds.socket_path_budget",
      "status": "pass",
      "summary": "resolved socket path is 52 bytes (<= 103-byte macOS sun_path limit)"
    },
    {
      "id": "state.permissions",
      "status": "pass",
      "summary": "state root absent or mode 0700 (read-only probe)"
    },
    {
      "id": "runtime.optional_binaries",
      "status": "pass",
      "summary": "hc, herdr-app, and tailscale optional when stopped (or compatible when present)"
    },
    {
      "id": "herdr_core.readiness",
      "status": "pass",
      "summary": "herdr-core not running / unavailable (optional when stopped)"
    }
  ],
  "remediation": []
}
```

### 3.3 `tide.error/v1` & `tide-tree-sha256/v1` Golden Vectors

- `tide.error/v1`: `{"schema":"tide.error/v1","tool":{"name":"tether","version":"0.1.1"},"error":{"code":"<CODE>","message":"<msg <= 512 UTF-8 B>","retryable":false}}` using the closed 11-code enum (`INVALID_USAGE`, `REPOSITORY_SYMLINKED`, `NOT_A_GIT_REPOSITORY`, `WORKTREE_DIRTY`, `INDEX_UNMERGED`, `SUBJECT_CHANGED`, `RECEIPT_TARGET_EXISTS`, `RECEIPT_WRITE_FAILED`, `RECEIPT_TOO_LARGE`, `SKILL_TREE_UNSAFE`, `INTERNAL_ERROR`) and minimal raw-UTF-8 `QuoteJSON`.
- `tide-tree-sha256/v1`: Bytewise-sorted regular files under `skills/use-tether` (skipping regular `.DS_Store` files, failing closed with `SKILL_TREE_UNSAFE` on any symlink/FIFO/socket/device) hashed over `ASCII("tide-tree-sha256/v1") || 0x00 || [uint64_be(len(path)) || path || uint8(is_exec ? 1 : 0) || uint64_be(size) || sha256_32bytes]*`, verified in unit tests against the four official golden vectors (`f5b72e52...`, `a40ee5d9...`, `da11f0b9...`, `0e513b7f...`).
