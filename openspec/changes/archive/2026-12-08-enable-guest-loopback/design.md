## Context

A developer can start a local server in a guest, but a client in the same guest gets a network-unreachable error because Linux leaves the loopback interface down at boot.

## Decisions

The guest bootstrap owns its network namespace. Set the up flag on the existing loopback interface with Linux socket ioctls, preserving other flags. Do this as init before starting the unprivileged shell. This works with images that contain only a shell and requires no network management utilities.

## Operational considerations

Report interface configuration errors through the existing guest boot error path. Bringing up loopback requires IPv4 support in the guest kernel. It adds no guest network adapter or external route.

## Verification

Add a packaged guest probe that exchanges data over IPv4 loopback and checks the guest interfaces. Exercise the probe as the login user in ext4 and RAM guests.
