## Why

Giving a shell an X.509 workload credential also gives exportable signing authority. Some upstreams require authenticated workload connections.

## What Changes

- Consume a local Workload API on the host and verify exact client and server SPIFFE identities.
- Bind new and active mTLS streams to credential and trust lifetimes.
- Keep all workload key material out of guest delivery paths.

## Capabilities

### New Capabilities

- `host-spiffe-egress` — Consume a local Workload API on the host and verify exact client and server SPIFFE identities.

### Modified Capabilities

None.

## Impact

Add a pinned host Go SPIFFE client dependency and an optional operator-managed SPIRE agent. No guest agent or changes to SSH authentication.

Prerequisites — [add-scoped-service-egress](../archive/2026-12-23-add-scoped-service-egress/proposal.md).
See the [delivery sequence](../../brokered-access.md).
