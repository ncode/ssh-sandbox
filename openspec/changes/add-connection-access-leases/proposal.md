## Why

Authentication identifies a caller but says nothing about service entitlement or how long that entitlement survives. A stale decision must have a finite lifetime even during a provider outage.

## What Changes

- Authorize login and individual services with exact static grants.
- Track a bounded lease per login and active service stream under one connection owner.
- Record attributable, sanitized decisions and terminate expired access.

## Capabilities

### New Capabilities

- `connection-access-leases` — Authorize login and individual services with exact static grants.

### Modified Capabilities

None.

## Impact

Wire host admission and cancellation in internal/microvm to a host-only policy component. Local policy changes require restart.

Prerequisites — [add-brokered-ssh-admission](../archive/2026-12-23-add-brokered-ssh-admission/proposal.md).
See the [delivery sequence](../../brokered-access.md).
