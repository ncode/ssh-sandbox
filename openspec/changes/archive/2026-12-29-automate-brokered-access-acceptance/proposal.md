## Why

The current hardware matrix relies on hand-built SPIRE and OpenFGA fixtures and passes the store administrator's credential to the service under test. A repeatable release check needs to exercise the broker with check-only access and distinguish a complete candidate run from isolated passing tests.

## What Changes

- Add an opt-in `make verify-access` path that provisions pinned disposable providers, runs the packaged matrix on one native backend, verifies cleanup and produces a sanitized result. Keep `make test-access` available for operators with isolated fixtures.
- Separate fixture administration from the broker on both paths. Give the broker and readiness command a fresh, enforced check-only credential for one test store.
- Exercise the new readiness, audit attribution and metrics contracts alongside the existing real-provider, guest, interruption and rollback checks.
- Require matching Linux KVM and Apple silicon results for the same candidate before claiming complete coverage. Add a manually triggered Linux job and a documented native Mac procedure.
- Keep ordinary pull request tests, offline builds, `test-vm` and `release-check` independent of the provider fixtures.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `brokered-access-verification` — Specify managed fixture ownership, check-only operation, required observations and validation of paired hardware reports.

## Impact

Changes are confined to test helpers, the packaged test runner, Make targets, opt-in CI, fixture pins and release instructions. Operators still provide suitable hardware and pinned VM inputs. Provider administration stays outside the shipped binary. Historical results remain a record of the earlier run.

Apply this third, after `complete-access-audit-attribution` and `add-access-readiness-and-observability`. Acceptance depends on their observable behavior.
