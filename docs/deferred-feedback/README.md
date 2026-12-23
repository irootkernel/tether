# Deferred Feedback

This index owns **TO-BE** small actionable findings intentionally postponed from current work. It is not a competing roadmap, completion history, or runtime evidence store.

## Active Findings

| ID | Summary & Actionable Scope | Owning Area | Deferral Reason | Re-Entry Condition |
| --- | --- | --- | --- | --- |
| `DF-001` | Document macOS AC-power system-sleep prevention (`pmset -c sleep 0` vs. display sleep) in `docs/ops/daemon-funnel-and-oauth-runbook.md` and evaluate an optional `caffeinate -i` / `caffeinate -s` power-assertion toggle on `tether daemon` so remote Tailscale Funnel sessions do not lose connectivity when the host Mac idles with terminals open. | `internal/daemon/`, `docs/ops/` | Postponed by Master during `v0.1.0` core roadmap delivery (`EPIC-001`–`EPIC-005`) to keep initial daemon supervision scope focused on the adopted MVP specification. | Re-enter after `v0.1.0` roadmap completion or when Master schedules remote always-on host ergonomics work. |
