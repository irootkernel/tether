# Deferred Feedback

This index owns **TO-BE** small actionable findings intentionally postponed from current work. It is not a competing roadmap, completion history, or runtime evidence store.

## Active Findings

| ID | Summary & Actionable Scope | Owning Area | Deferral Reason | Re-Entry Condition |
| --- | --- | --- | --- | --- |
| `DF-001` | Document macOS AC-power system-sleep prevention (`pmset -c sleep 0` vs. display sleep) in `docs/ops/daemon-funnel-and-oauth-runbook.md` and evaluate an optional `caffeinate -i` / `caffeinate -s` power-assertion toggle on `tether daemon` so remote Tailscale Funnel sessions do not lose connectivity when the host Mac idles with terminals open. | `internal/daemon/`, `docs/ops/` | Postponed by Master during `v0.1.0` core roadmap delivery (`EPIC-001`–`EPIC-005`) to keep initial daemon supervision scope focused on the adopted MVP specification. | Re-enter after `v0.1.0` roadmap completion or when Master schedules remote always-on host ergonomics work. |
| `DF-002` | Establish repeatable post-`EPIC-010` Windows native regression and managed VM verification gates across `TESTING.md`, `tests/`, and `docs/ops/release-policy.md` once ecosystem-level Windows UTM guest orchestration (`haepari`) is defined. | `TESTING.md`, `tests/`, `docs/ops/release-policy.md` | Postponed by Master during `EPIC-010` planning because `haepari` currently supports only `local`, `utm-macos`, and `lock` resources (no managed Windows UTM guest runner yet); `EPIC-010` keeps its Windows 11 UTM VM verification strictly inside its temporary execution dossier rather than introducing ad-hoc non-`haepari` SSH test wrappers into permanent repository gates. | Re-enter when `haepari` adopts managed Windows UTM guest support or when Master schedules ongoing cross-OS VM verification integration. |
