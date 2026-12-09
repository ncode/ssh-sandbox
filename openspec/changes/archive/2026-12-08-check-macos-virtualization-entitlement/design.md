## Context

A service package that loses its virtualization entitlement during re-signing opens its listener. Every subsequent connection then fails in the worker.

## Decisions

Use the system Security framework to query the effective entitlement of the current process. Require a boolean true result. Retain the Apple silicon architecture check and release Core Foundation objects. The check belongs to the packaged process because a test harness has its own signature.

## Operational considerations

A package built with the normal signing recipe must continue to boot. A package copy re-signed without the entitlement must fail locally. Linux keeps its KVM preflight.

## Verification

Add a negative packaged startup test with an independently re-signed executable. Verify the negative case and exercise the correctly signed package with a real guest.
