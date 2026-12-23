# Tether CLI, Daemon, OAuth, and Room Commands

| Command | Flags | Output Schema | Notes |
| --- | --- | --- | --- |
| `tether version` | `[--json]` or `[--contract --json]` | `tether v0.1.0` / bare SemVer `{"name":"tether","version":"0.1.0"}` / `tide.contract/v1` | Zero writes, zero home/network reads (`--contract` requires `--json`) |
| `tether doctor` | `[--json]` or `[--contract --json]` | `TIDE-CLI` text / `tide.doctor/v1` | Read-only; `target` is `{"kind":"none","root":null}` (rejects `-C`/`--target`); `service_state` is `"running"` or `"stopped"` |
| `tether config` | `<show \| init \| reset> [--json]` | YAML or `tether.envelope/v1` | `show` is read-only; `init` writes `<TETHER_HOME>/config.yaml` (`0600`, exits `2` if present); `reset` restores defaults |
| `tether daemon` | `<run \| start \| stop \| restart \| status> [--listen-addr <loopback>] [--json]` | Text / `tether.envelope/v1` | Binds `<TETHER_HOME>/run/tether.sock` (`0600` UDS) + `127.0.0.1:47502` loopback HTTP; strips `AQUARIUM_CONTEXT`; never kills `herdr`/`hc` |
| `tether oauth` | `init-client --redirect-uri <uri>` / `pair [--ttl-sec 300]` / `status` / `revoke` `[--json]` | Text / `tether.envelope/v1` | Manages static single-owner OAuth 2.1 credentials and opens a `<= 300s` local `/oauth/authorize` pairing window |
| `tether room` | `open --room <slug> [--max-rounds 4] [--topic "..."]` / `turn --room <slug> --handle <h> --after-seq <n> (--body "..." \| --body-file <p>) [--wait-sec 25] [--conclude] [--allow-self-followup]` / `wait --room <slug> --after-seq <n> [--wait-sec 25]` / `read --room <slug> [--after-seq 0]` / `list` / `close --room <slug>` `[--json]` | Text / `tether.envelope/v1` | Connects over local `0600` UDS (`LOCAL_PEERCRED`) to exchange live debate turns with Gemini sessions |
| `tether clean` | `(--older-than <Nd> \| --all) [--dry-run] [--json]` | Text / `tether.envelope/v1` (`tide.error/v1` on invalid usage with `--json`) | Global-only scope (rejects `-C`/`--target` with exit `2`); prunes audit/room logs & dead sockets while preserving `config.yaml` and OAuth client records |
