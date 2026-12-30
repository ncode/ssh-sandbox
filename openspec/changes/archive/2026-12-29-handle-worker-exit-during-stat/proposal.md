## Why

Linux can reap a worker while the handoff test reads its process status. One of 100 runs of the exit-before-acknowledgment case failed when the read reported that the worker was already gone.

## What Changes

- Recognize a process that disappears during the status read as exited.
- Keep reporting other read failures and invalid status data.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

None.

## Impact

Only the Linux process observer in the microVM tests changes. Runtime behavior, dependencies and the worker handoff protocol stay the same.
