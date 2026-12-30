## Why

OpenFGA checks already carry the configured authorization model ID, but the broker writes a fresh random value to `Revision` at each startup. Operators cannot match a remote decision to the model that evaluated it, especially across a restart or rollback.

## What Changes

- Set the existing audit `Revision` to the exact pinned model ID for a remote broker. Retain one opaque generation per static broker.
- Keep the revision consistent across authentication, grants, renewals, streams and teardown, including denials and provider failures.
- Verify the value against captured Check requests and document what an operator can infer after restarts, model changes and tuple edits.
- Preserve the event schema, private destination, field restrictions, queue limits and drop reporting.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `connection-access-leases` — Define policy attribution for each mode and preserve the distinction between verified identities and failed authentication.

## Impact

The change touches broker construction, host audit tests and the operator guide. Remote consumers that used `Revision` to count restarts must use independent process metadata. The model identifier stays in private audit records. Configuration, SSH, guest data, authorization requests and lease timing stay unchanged.

This is the first follow-up. It can ship independently. The later acceptance change verifies the same contract against a real provider.
