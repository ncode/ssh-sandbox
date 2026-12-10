## Context

The macOS capacity check considers one guest even when the daemon can start several. A valid per-VM setting can exceed the physical host budget at the configured connection count.

## Goals

Check aggregate guest allocations against physical RAM on macOS before listening while retaining the virtualization framework’s single-VM limits.

## Decisions

Obtain installed physical memory from hw.memsize, round down to MiB and compare the configured slot count against physical MiB divided by resolved per-guest MiB. Keep the framework maximum as an independent single-VM check. Use the same resolved automatic or explicit allocation as the worker launch and preserve Linux cgroup-aware admission.

## Risks and trade-offs

Installed RAM is an upper bound. The operator must also budget memory for the OS, virtualization overhead and other processes. A discovery error must identify the failed lookup before startup accepts clients.
