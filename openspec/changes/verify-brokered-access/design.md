## Context

The existing hardware tests exercise real SSH against disposable guests. Additional checks require a controlled upstream, a real workload agent and an isolated relationship store.

Prerequisites — [add-host-spiffe-egress](../archive/2026-12-23-add-host-spiffe-egress/proposal.md) and [add-openfga-authorization](../archive/2026-12-23-add-openfga-authorization/proposal.md).

## Goals / Non-Goals

Produce repeatable deployment evidence for both virtualization paths. Exclude production credentials, public endpoints, raw traffic captures and implicit provider downloads.

## Decisions

### Test topology

Extend the existing hardware harness with an explicit test-access target. Provision short-lived fixture keys and an isolated service IP reachable from the host only. Use separate fixture services for ordinary TLS and SPIFFE mTLS, with counters for TCP accepts, completed handshakes, peer identity and application bytes. Use unique random markers per connection. Require dedicated test provider configuration and throwaway policy data. Never modify a shared store. Pin tested provider versions in the harness instructions.

Run relay regression plus the cross product of static and remote policy with ordinary TLS and SPIFFE routes on each backend and storage mode. Require a positive control before interpreting zero accepts. Use a test-only guest peer built separately to generate invalid channel opens and inspect boot contents. Verify the release binary excludes that peer. Exercise normal clients against packaged binaries too.

### Observation and fault injection

Correlate host events with independent service counters and monotonic timestamps. Remove a unique relationship and confirm denial with a direct consistent check. Compare traffic at the broker boundary against the deadline, allowing already dispatched data at the receiver. Simulate stalled readers, hung checks, trust replacement, concurrent slot reuse, worker death and parent death. Verify descriptors, private state and capacity recover. Use bounded polling and explicit failure, never timing sleeps as proof of absence.

### Release record

Produce a sanitized matrix with platform class, architecture, root mode, policy, route type, outcomes, maximum measured close interval, denied dial count and cleanup result. Omit identifiers, paths, commands, provider data and raw diagnostics. Keep original failures local. Require every cell to pass before claiming full support. Preserve existing default test commands and make missing prerequisites fatal only to the explicit suite.

## Risks / Trade-offs

Hardware availability can delay acceptance. Exercise deterministic in-process failure cases in ordinary tests and report missing real coverage separately. Fixture cleanup must use test-owned handles and preserve unrelated resources.

## Migration Plan

Canary with a separate access listener and a disposable upstream. Verify rollback and incident shutdown before wider enrollment. Stop the broker, close upstream access and rotate exposed credentials if compromise is suspected.
