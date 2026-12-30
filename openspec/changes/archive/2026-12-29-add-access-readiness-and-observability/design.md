## Context

`cmd/serve.go` opens the kernel and checks the VM backend before calling `accessConfig.enroll`. Starting the server also prepares an image and persistent keys. The access parser, enrollment logic, `Access.check` and workload watch can operate separately. In `internal/microvm/lease.go`, the broker already owns final check outcomes, the renewal loop and a bounded audit writer. Its pending drop counter resets during delivery.

## Goals / Non-Goals

**Goals**

- Run explicit deployment checks under the serving account with the same configuration, local permissions, identity selection and policy semantics.
- Measure authorization and provider health at their source, even when individual audit records are lost.

**Non-Goals**

- Prove possession of an SSH key, VM bootability, upstream reachability, policy completeness or a future authorization result.
- Add a mandatory startup dependency, readiness daemon, metrics server, external collector, policy editor, configuration reload or session control API.

## Decisions

### Run a separate one-shot command

Use the same platform constraints and persistent `--config` selection as `serve`. Reuse `initConfig`, `parseAccess` and `accessConfig.enroll`. Share the strict offline boolean and access/relay conflict checks. Keep guest preparation and validation of unrelated VM inputs out of this path. A separate command avoids side effects from entering the serving lifecycle and leaves normal startup unchanged.

An operator can run these examples against the same configuration using enrolled aliases.

```sh
ssh-sandbox check-access --principal reader --expect-login allow
ssh-sandbox check-access --principal other --expect-login allow --service app --expect-connect deny
```

Check expectation syntax and local enrollment before contacting either provider. Reject unknown names, positional arguments, absent required options and ambiguous repeated options. Use one signal-aware parent context. Start a 15-second deadline for live work after local validation. If configured, start the usual Workload API watch, require a valid selection within its existing ten-second limit, and recheck availability before reporting success. Cancel and join this command's watch and close the provider connection on every return. Reuse the watch's completion signal or add one to its existing cleanup path. Leave the serving watch long-lived.

Construct one host decision using the configured sandbox, enrolled alias and fresh per-owner check capacity. Use `Access.check` for login and then, only on an expected allow that matched, the selected service. Give each call the existing two-second limit including any queue wait. Check cancellation and elapsed time before accepting a result. The remote client already supplies the model, store, relation, object, TLS and consistency. An explicit false with no error can satisfy a deny expectation. Never infer denial from an error. Bypass `grant` so no lease, SSH principal binding, grant event or cached answer survives the check. Listing stores or reading models would require extra privileges and would not establish actual permissions.

### Make the command result safe to automate

Use a typed result with a numeric `version` of 1. Emit a single JSON line on standard output for a run, including input and provider failures. Keep help separate. Suppress automatic usage and replace raw parser, filesystem and provider diagnostics on this command with fixed messages before the root command prints errors. A failed result write also returns nonzero. Other commands retain existing diagnostics.

| Field | Allowed values |
| --- | --- |
| `result` | `pass`, `invalid_input`, `invalid_config`, `mismatch`, `unavailable`, `timeout`, `cancelled` |
| `config` | `skipped`, `valid`, `invalid` |
| `workload` | `skipped`, `ready`, `unavailable` |
| `login`, `connect` | `skipped`, `allow`, `deny`, `error` |

Keep the observed value on mismatch. Use `skipped` for unrequested or unreached steps. Only `pass` exits zero. For example, an expected service denial after a successful login with no workload source produces this result.

```json
{"version":1,"result":"pass","config":"valid","workload":"skipped","login":"allow","connect":"deny"}
```

In the same example, a failed policy request returns `connect=error` and an overall failure. Log no aliases, file names, endpoint details, keys, model IDs or response bodies.

### Count decisions where authority is finalized

Attach optional per-broker counters when `--access-metrics` is set. Reject this flag in relay mode before expensive startup. Use fixed-size state and a short synchronization boundary for updates and snapshots. Release it before encoding or writing. Audit sampling would undercount decisions precisely when the sink is congested.

| Snapshot field | Meaning |
| --- | --- |
| `kind`, `version`, `time` | `access_metrics`, 1, UTC sample time |
| `decisions` | Cumulative counts by `login` or `service`, `grant` or `renew`, then `allow`, `deny`, `unavailable`, `timeout`, `cancelled` or `expired` |
| `latency_ms` | Cumulative histogram per scope and phase, with inclusive upper bounds 50, 250, 1000, 2000 and all observations |
| `active_leases` | Current login and service lease counts |
| `workload`, `expires_in_seconds` | `disabled`, `unavailable` or `ready`, with null lifetime unless ready |
| `audit_dropped_total` | Lost audit records since this broker started |

Count each dispatched check once in `refresh`, using its start and the instant the broker finalizes the outcome. Include wait time. A late provider completion cannot increment a second counter. Distinguish parent cancellation from a missed check deadline without changing audit reason codes. Count expiry before dispatch as a renewal expiry with no latency observation. Failed renewals are the sum of denied, unavailable, timed out and expired renewals. Track owner cancellations separately.

Increment active leases only for an initial grant that starts a renewal loop. Release each count once when that loop retires, including failure during later setup. Count leases during setup even before service bytes flow. Sample the currently selected workload material, trust state and earliest verified chain expiry at emission time. Avoid storing certificates in metrics or changing existing stream deadlines.

### Share the bounded writer

Let the existing audit writer encode the first snapshot and service a 30-second ticker alongside its 256-event queue. Stop the ticker on shutdown and retain the 250-millisecond drain limit. Use a single writer with coalesced ticks so no snapshot queue, per-event goroutine or competing JSON encoder is needed. Leave the default audit record shape intact. Count each queue rejection or failed audit write once in a separate lifetime counter. When a write fails, restore the pending losses plus that record to the existing pending count. Copying that restored count into the lifetime counter would double-count prior losses. A metrics write never consumes pending losses.

## Risks / Trade-offs

- A check is a point-in-time observation → keep ordinary admission, renewal and independent real guest tests mandatory.
- A successful Check establishes only that the credential can read that decision → provision and verify the check-only role through the provider's administrative process. The command never probes for broader permissions.
- A stalled sink obscures both event types → alert on missing samples and use cumulative values after recovery. Process restarts reset counters. Delivery during permanent output failure is best effort.
- Mixed diagnostic lines can confuse existing parsers → document filtering by `kind` and enable only after verifying the collector. No historical event format changes.
- Workload state can change between samples → expose current chain lifetime and retain independent stream expiry enforcement.

## Migration Plan

Run the new command under the deployed service identity against a known allow and a known denial. Confirm the results before enabling a canary. Turn on metrics only for a collector that recognizes the versioned record. Verify a lease opens, renews and retires, then observe sample freshness. To roll back, remove the flag and preflight invocation before restoring the previous binary. No stored configuration or policy change is necessary.
