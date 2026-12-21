## Why

A first boot can create the entire configuration directory tree. Flushing the host key and its containing directory alone leaves new directory entries in their parents outside the publication barrier. A crash could then discard the identity clients trusted.

## What Changes

Synchronize the directories containing new path components before first publication. Abort on a failed barrier. Keep an existing canonical key usable without write access.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `disposable-ssh-guests` extends durable publication to the persistent storage path.

## Impact

Only service identity initialization changes. Existing key format, migration, recovery and cache handling remain unchanged.
