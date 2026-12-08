## Why

A service package that loses its virtualization entitlement during re-signing opens its listener. Every subsequent connection then fails in the worker.

## What Changes

Require the running macOS service to have its virtualization entitlement before registry resolution or listener startup. Identify the missing entitlement and how to obtain a properly signed executable.

## Capabilities

### Modified Capabilities

- `guest-boot-preflight` adds the requirement “macOS service validates its effective virtualization entitlement”.

## Impact

macOS daemon startup gains a Security framework query. Packagers can detect a stripped entitlement by starting the service with local fixtures before deploying it.
