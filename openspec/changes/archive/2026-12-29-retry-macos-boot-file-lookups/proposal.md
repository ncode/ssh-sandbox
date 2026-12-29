## Why

Concurrent guest starts on Apple silicon intermittently fail before the VM exists. The native library can report a bad descriptor while looking up an inherited boot file even though the worker can still read its metadata and an immediate lookup succeeds.

## What Changes

- Allow a single immediate retry of the affected boot loader or read-only disk configuration when its lookup fails in this specific way and the worker still holds the selected file.
- Preserve the original boot inputs, deadline and cancellation. Propagate persistent failures and errors outside this narrow case.
- Exercise the failure and recovery deterministically and repeat the real concurrent starts, release checks and broker verification.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `guest-boot-preflight` — Handle a transient lookup of a valid inherited file during macOS boot configuration, before VM creation.

## Impact

Only the macOS worker and its tests change. Linux, the signed package format, guest images, public commands and provider behavior stay unchanged. No new dependency is required.
