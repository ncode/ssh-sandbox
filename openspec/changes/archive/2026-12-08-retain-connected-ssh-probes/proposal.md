## Why

A guest that writes its banner one second after accept can miss a two-second boot deadline because every short read timeout opens another connection and restarts the delay.

## What Changes

An established SSH readiness probe will retain its connection while awaiting the identification prefix through the remaining boot budget. It will preserve buffered bytes for relay, retry a closed or invalid endpoint while time remains, and promptly stop when the worker exits or the boot context ends.

## Capabilities

### Modified Capabilities

- `service-lifecycle` gains the acceptance cases described in this proposal.

## Impact

Remove the per-read retry schedule and run the focused readiness tests.
