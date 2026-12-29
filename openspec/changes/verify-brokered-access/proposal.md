## Why

Mocks cannot establish worker isolation, actual channel behavior or cleanup under host loss. Enabling external access deserves repeatable adversarial evidence.

## What Changes

- Exercise real guests, real policy and identity providers and a controlled upstream.
- Check denial, revocation, key confinement, overload and compatibility across supported platforms.
- Document rollout, observable limits and recovery with a release checklist.

## Capabilities

### New Capabilities

- `brokered-access-verification` — Exercise real guests, real policy and identity providers and a controlled upstream.

### Modified Capabilities

None.

## Impact

Extend scripts, Makefile, packaged verification and documentation with an opt-in suite isolated from default builds. No changes to normal hardware test prerequisites.

Prerequisites — [add-host-spiffe-egress](../archive/2026-12-23-add-host-spiffe-egress/proposal.md) and [add-openfga-authorization](../archive/2026-12-23-add-openfga-authorization/proposal.md).
See the [delivery sequence](../../brokered-access.md).
