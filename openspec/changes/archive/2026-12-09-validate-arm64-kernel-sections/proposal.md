# Reject truncated EFI-stub ARM64 kernels

## Why

A partial download of the example ARM64 kernel retains its Linux magic and can pass startup. Clients then connect to a service with an unusable kernel.

## What Changes

Check the section table and the on-disk extent of each populated section when a Linux ARM64 Image advertises an EFI stub.

## Capabilities

### Modified Capabilities

- `guest-boot-preflight` gains the requirement “ARM64 file-backed kernel sections”.

## Impact

Kernel selection on both ARM64 hosts. No configuration or dependency changes.
