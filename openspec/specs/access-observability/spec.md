# access-observability Specification

## Purpose
Give operators bounded, aggregate evidence of broker behavior, workload availability and audit loss without exposing individual activity.

## Requirements

### Requirement: Opt-in private metrics

With `serve --access-metrics` the broker SHALL emit a versioned JSON snapshot distinguishable from audit events on private standard error at startup and every 30 seconds while the sink drains. Metrics SHALL be off by default. Relay mode SHALL reject an explicit request for access metrics before listening. The output SHALL use a fixed field set independent of principal, connection, service and provider cardinality. It SHALL exclude aliases, addresses, identifiers, paths, credentials, payloads and raw errors.

#### Scenario: Default behavior

- **WHEN** serving either mode without the metrics flag
- **THEN** the host emits no metrics and continues the existing audit behavior for that mode

#### Scenario: Enabled broker

- **WHEN** numerous users access distinct services through one instrumented broker
- **THEN** snapshots have the same bounded dimensions, no user or provider labels and no additional network listener

### Requirement: Authorization and lease accounting

The broker SHALL count final decisions by login or service, initial grant or renewal, and bounded result category. It SHALL record one latency observation per dispatched check from dispatch through the broker's final decision, including capacity waits. It SHALL distinguish policy denial, provider failure, timeout, cancellation and expiry. It SHALL expose active login and service lease counts separately. Renewing a lease SHALL NOT increase either active count.

#### Scenario: Lease lifecycle

- **WHEN** a login and two service leases are active and one service renewal is denied
- **THEN** the broker counts one denied service renewal, retains one active login and one service lease, and returns both gauges to zero after teardown

#### Scenario: Timed out or expired

- **WHEN** a check times out and its late response arrives, or a lease expires before a renewal can dispatch
- **THEN** the timed-out check has one result and one latency sample, the separate expiry is observable without a fabricated latency, and neither case retains a lease

### Requirement: Credential and audit health

Each snapshot SHALL distinguish unconfigured, unavailable and usable workload identity. A usable source SHALL report whole seconds remaining until the selected verified client chain expires, clamped at zero. The broker SHALL expose the cumulative number of lost audit events from queue overflow and failed writes for its lifetime. Reading metrics SHALL NOT consume the pending drop count on ordinary audit events.

#### Scenario: Credential rotation or loss

- **WHEN** a replacement client credential is selected and later becomes unusable
- **THEN** new snapshots reflect the replacement's effective expiry and then report unavailable with no stale lifetime

#### Scenario: Sink recovery

- **WHEN** the sink recovers after queue overflow and repeated audit write failures
- **THEN** a later snapshot counts each lost audit event once and the next delivered audit event still reports the accumulated pending losses

### Requirement: Bounded delivery

Metrics SHALL tolerate skipped snapshots and failed writes without adding unbounded work, changing authorization decisions, delaying lease cancellation or extending the existing bounded audit shutdown. A missed metrics record SHALL NOT count as a dropped audit event.

#### Scenario: Stalled output

- **WHEN** standard error stops draining across multiple sampling periods while sessions are closing
- **THEN** memory and writer count stay bounded, the broker can reclaim sessions and shutdown retains the existing 250-millisecond audit wait limit
