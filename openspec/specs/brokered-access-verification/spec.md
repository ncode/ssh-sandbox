# brokered-access-verification Specification

## Purpose
Mocks cannot establish worker isolation, actual channel behavior or cleanup under host loss. Enabling external access deserves repeatable adversarial evidence.

## Requirements

### Requirement: Hardware acceptance matrix

The opt-in suite SHALL exercise Apple silicon and Linux KVM in RAM and ext4 modes with simultaneous allowed and denied principals, controlled upstreams and both static and remote policy. It SHALL report missing prerequisites as incomplete coverage.

#### Scenario: Supported combination

- **WHEN** a platform and root mode complete the suite
- **THEN** the report identifies backend, storage, policy and transport, positive bytes, denied dial counts and teardown results

#### Scenario: Absent hardware

- **WHEN** a requested backend or provider cannot start
- **THEN** the explicit run fails with a sanitized cause and no passing claim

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
