## Why

A developer can start a local server in a guest, but a client in the same guest gets a network-unreachable error because Linux leaves the loopback interface down at boot.

## What Changes

Enable IPv4 loopback before accepting SSH sessions in both storage modes. Keep the existing vsock transport and guest device configuration.

## Capabilities

### Modified Capabilities

- `disposable-ssh-guests` adds the requirement “Guest-local IPv4 connections”.

## Impact

Both host backends embed the same Linux bootstrap. Custom guest kernels need built-in IPv4 support. The host requires no new privileges or networking setup.
