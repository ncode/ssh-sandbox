## Why

Operators currently need a running listener and a real login to check how enrollment, workload identity and policy fit together. Individual audit lines also leave them to reconstruct check latency, lease counts, failed renewals, credential lifetime and lost events during an incident.

## What Changes

- Add a host-only `check-access` command for one enrolled principal, an expected login result and an optional expected service decision. Reuse the serving configuration and provider clients without starting a listener or a guest.
- Return a bounded, machine-readable result that distinguishes a genuine policy denial from a failed check. Support static policy and configurations without SPIFFE.
- Add an opt-in `serve --access-metrics` flag for periodic aggregate JSON records on the private diagnostic stream. Keep default operation and existing audit events unchanged.
- Document how to run positive and negative checks before rollout, interpret the measurements and recognize missing or stale data.

## Capabilities

### New Capabilities

- `access-readiness` — Validate access configuration and compare a bounded set of live decisions with explicit expectations.
- `access-observability` — Report fixed-size broker statistics with bounded delivery and no per-identity dimensions.

### Modified Capabilities

None.

## Impact

The CLI, access enrollment helpers, provider lifecycle, lease and audit instrumentation, tests and operator guide change. The command needs the same local file permissions and provider access as the broker. It requires no VM hardware or administrative API. Metrics use the existing private standard error destination. No new listener, dependency, persistent data or configuration key is required.

Plan this second, after `complete-access-audit-attribution`, to exercise event compatibility. The command is an explicit operator check. Normal startup and per-connection authorization remain independent of it.
