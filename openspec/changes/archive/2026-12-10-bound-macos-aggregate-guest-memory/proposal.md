## Why

The macOS capacity check considers one guest even when the daemon can start several. A valid per-VM setting can exceed the physical host budget at the configured connection count.

## What Changes

Check aggregate guest allocations against physical RAM on macOS before listening while retaining the virtualization framework’s single-VM limits.

## Capabilities

### Modified Capabilities

- `guest-boot-preflight` gains the requirement “Aggregate startup memory capacity on macOS”.

## Impact

Installed RAM is an upper bound. The operator must also budget memory for the OS, virtualization overhead and other processes. A discovery error must identify the failed lookup before startup accepts clients.
