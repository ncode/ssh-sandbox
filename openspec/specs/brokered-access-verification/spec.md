# brokered-access-verification Specification

## Purpose
Mocks cannot establish worker isolation, actual channel behavior or cleanup under host loss. Enabling external access deserves repeatable adversarial evidence.

## Requirements

### Requirement: Hardware acceptance matrix

The opt-in suite SHALL exercise Apple silicon and Linux KVM in RAM and ext4 modes with simultaneous allowed and denied principals, controlled upstreams and both static and remote policy. It SHALL report missing prerequisites as incomplete coverage. Each native run SHALL exercise both ordinary TLS and SPIFFE mutual TLS in each root and policy combination. Complete acceptance SHALL require matching results from both native backends for one candidate and successful cleanup.

#### Scenario: Supported combination

- **WHEN** a platform and root mode complete the suite
- **THEN** the report identifies backend, storage, policy and transport, positive bytes, denied dial counts and teardown results

#### Scenario: Absent hardware

- **WHEN** a requested backend or provider cannot start
- **THEN** the explicit run fails with a sanitized cause and no passing claim

#### Scenario: Single backend completed

- **WHEN** a single native run passes all four combinations with both transports
- **THEN** the result records that backend's success and the combined acceptance check still fails until a matching second backend passes

#### Scenario: Incomplete execution

- **WHEN** filtering, a skipped case, a missing observation, failure or a timeout leaves any mandatory control unproven
- **THEN** the run fails even if the remaining tests or a parent suite report success

### Requirement: Adversarial release evidence

Verification SHALL cover credential confinement, cross-worker isolation, forged requests, stalled dependencies, rotation, revocation and cleanup using independent observations. It SHALL preserve ordinary offline and relay tests.

#### Scenario: Compromised guest

- **WHEN** a test-only hostile peer attempts unauthorized and cross-worker opens while another session is live
- **THEN** the independent upstream sees zero forbidden connections and the authorized session stays usable

#### Scenario: Revocation under load

- **WHEN** a real relationship is removed during continuous traffic
- **THEN** the harness measures last forwarded bytes and closure against the lease bound and checks subsequent denial

#### Scenario: Interrupted run

- **WHEN** the parent dies or the harness times out
- **THEN** test-owned resources are reclaimed, unrelated resources survive and the original failure remains visible

### Requirement: Operational readiness

Release instructions SHALL include enrollment, least privilege, provider outage behavior, residual guest authority, incident containment and a tested rollback that preserves the relay fingerprint.

#### Scenario: Rollback rehearsal

- **WHEN** an operator drains brokered sessions and restores the original isolated configuration
- **THEN** previously pinned relay clients work offline and no broker endpoint or provider connection remains

### Requirement: Disposable provider lifecycle

An explicit managed run SHALL verify native build and VM prerequisites and immutable fixture inputs before starting providers. It SHALL provision fresh isolated SPIRE and OpenFGA fixtures, issue short-lived test identities, use bounded readiness checks and run the packaged access suite. It SHALL reject external provider overrides and keep all administrative state local to the fixture. Ordinary builds, pull request tests, VM tests and package release checks SHALL retain their current provider-independent prerequisites.

#### Scenario: Repeated managed runs

- **WHEN** the same candidate runs twice with the same verified inputs
- **THEN** each run provisions independent temporary state and credentials, observes a real identity rotation and removes its own resources

#### Scenario: Invalid inputs

- **WHEN** an input is missing, unpinned, incompatible or differs from its expected digest, or provider readiness expires
- **THEN** the run fails with a bounded diagnostic, cleans up any partial setup and produces no passing report

#### Scenario: Interrupted setup or cleanup

- **WHEN** setup, testing or teardown is interrupted or a cleanup operation fails
- **THEN** the harness uses bounded cleanup for owned resources, preserves the first failure, reports remaining cleanup separately and never claims a pass

### Requirement: Separate fixture and broker permissions

For managed and manually provisioned runs, only the fixture controller SHALL administer stores, models and relationships. The packaged broker and its readiness command SHALL receive a distinct credential restricted to Check on the current fixture store. They SHALL receive no administrative token, administrative file reference or administrative channel in configuration, arguments, inherited environment or descriptors. Missing separation SHALL fail the suite before broker startup.

#### Scenario: Enforced check-only access

- **WHEN** the fixture controller installs the pinned model and grants and runs the packaged clients
- **THEN** the clients perform only authenticated Checks for the intended store and model, while only the controller changes relationships and deletes the store

#### Scenario: Incomplete separation

- **WHEN** the check-only path is unavailable during setup, the two credentials coincide or the launch inputs include fixture administration data
- **THEN** the harness stops without falling back to an administrative credential

#### Scenario: Independent policy observation

- **WHEN** the broker's policy path becomes unavailable during an outage control
- **THEN** the controller can still check fixture state and clean up independently while affected broker access ends within its existing bound

### Requirement: Operator checks against real providers

The suite SHALL evaluate preflight allow and deny expectations with the packaged binary and check their agreement with live outcomes. It SHALL compare private audit revisions with the selected policy, verify aggregate health output and keep independent upstream observations. It SHALL measure visibility of remote revocation separately from subsequent traffic and closure.

#### Scenario: Positive and negative controls

- **WHEN** an enrolled principal can use a service and a second logged-in principal cannot
- **THEN** preflight agrees with both decisions, positive probes bracket each denial, and the controlled upstream observes the expected bytes and zero denied TCP accepts

#### Scenario: Remote membership changes

- **WHEN** an independent higher-consistency Check observes removal of the final service grant during live traffic
- **THEN** a fresh check and open deny access, last observed client data and stream completion meet the 30-second bound, and unrelated access remains usable

#### Scenario: Private operational evidence

- **WHEN** a broker renews an active grant and the suite reads its private diagnostics
- **THEN** remote revisions agree with the pinned model, static revisions remain stable for the broker lifetime and versioned metrics show lease, decision, identity and audit health without exporting identifying values

### Requirement: Verifiable candidate reports

The managed runner SHALL create one versioned report per native backend only after successful controls and cleanup. An offline verifier SHALL require a matching candidate, fixture definitions and acceptance attempt, validate the exact required cases and measurements, and reject unknown, duplicate, inconsistent or missing data. Reports SHALL contain only approved provenance, enumerated outcomes and measured values. Diagnostics, credentials, raw provider and workload identifiers, host details, paths, payloads and audit lines SHALL remain private.

#### Scenario: Complete paired evidence

- **WHEN** matching native reports contain all eight root and policy rows, sixteen transport results, successful controls and cleanup
- **THEN** the verifier accepts the candidate without contacting either provider or requiring VM hardware

#### Scenario: Stale or invalid evidence

- **WHEN** reports differ by candidate or attempt, repeat a backend, omit a measurement, contain an unexpected field or show a failed control, forbidden dial or excessive closure time
- **THEN** the verifier returns nonzero and withholds a complete acceptance claim
