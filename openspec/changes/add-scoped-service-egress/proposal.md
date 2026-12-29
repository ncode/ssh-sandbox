## Why

A sandbox needs to reach selected services without acquiring arbitrary network connectivity. Guest root can forge every request on the guest side.

## What Changes

- Expose fixed loopback ports after session setup using private inner SSH channels over vsock.
- Resolve opaque service names to host-configured TLS destinations and enforce stream limits.
- Close streams with their grants and reject forwarding outside this protocol.

## Capabilities

### New Capabilities

- `scoped-service-egress` — Expose fixed loopback ports after session setup using private inner SSH channels over vsock.

### Modified Capabilities

None.

## Impact

Update guestbootstrap, the host SSH bridge, config and transport tests on both backends. Upstreams must enforce application permissions.

Prerequisites — [add-connection-access-leases](../archive/2026-12-23-add-connection-access-leases/proposal.md).
See the [delivery sequence](../../brokered-access.md).
