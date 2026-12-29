## Why

Team membership and service access change independently of daemon deployments. A removed relationship must stop new access and bound existing access.

## What Changes

- Implement remote checks for the same login and service decisions as local policy.
- Pin the store and model and fail closed on ambiguous or unavailable responses.
- Supply an executable relationship model fixture and revocation tests.

## Capabilities

### New Capabilities

- `openfga-authorization` — Implement remote checks for the same login and service decisions as local policy.

### Modified Capabilities

None.

## Impact

Extend host authorization configuration and tests. An operator manages the optional OpenFGA deployment and credentials independently of SPIRE.

Prerequisites — [add-scoped-service-egress](../archive/2026-12-23-add-scoped-service-egress/proposal.md).
See the [delivery sequence](../../brokered-access.md).
