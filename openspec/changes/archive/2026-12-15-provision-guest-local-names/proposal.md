## Why

A working IPv4 interface alone leaves common tools unable to find local services. Stock Debian slim lacks a hosts file and Alpine does not know the generated VM name. Both may retain a build-time hostname.

## What Changes

Install the generated hostname and IPv4 loopback mappings in each private root before SSH. Preserve image aliases and test name resolution through the guest resolver.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `disposable-ssh-guests` must resolve local names in both storage modes.

## Impact

The guest bootstrap and real VM tests change. The host archive, kernel arguments and networking model stay unchanged. No external DNS or additional packages are needed.
