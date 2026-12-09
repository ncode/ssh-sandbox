## Why

The chroot replaces the image device directory. Python shared-memory allocation and other POSIX shared-memory workloads fail because the expected directory is absent.

## What Changes

Provide a bounded memory-backed shared-memory directory to the guest login user in both storage modes.

## Capabilities

### Modified Capabilities

- `guest-root-filesystem` adds the requirement “Guest-private POSIX shared memory”.

## Impact

The guest bootstrap creates the mount for ext4 and RAM roots. Operators sizing guest memory should account for application pages allocated through shared memory.
