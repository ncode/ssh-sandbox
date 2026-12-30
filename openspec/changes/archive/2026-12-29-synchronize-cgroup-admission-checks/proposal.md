## Why

The Linux cgroup test treats a closed socket as evidence that the worker has released its only connection slot. An immediate second request can be refused before the test gate runs, leaving no mount to remove and no evidence of the intended memory decision.

## What Changes

- Give each prepared memory rejection an independent single-slot service and fresh evidence.
- Check the reason for rejection, cleanup and absence of backend launches before checking recovery on that same service.
- Use the existing bounded replacement dial for the expected successful connections.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

None. The existing guest boot requirements already cover rejection, cleanup and recovery.

## Impact

Only the Linux live cgroup test changes. The packaged service, admission rules, configuration and CI prerequisites stay the same.
