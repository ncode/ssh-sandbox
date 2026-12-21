## ADDED Requirements

### Requirement: Offline reuse of a verified pinned OCI image

The service SHALL start from its complete, previously resolved digest-pinned archive for the same repository and Linux architecture without contacting the registry. Mutable references SHALL continue to be resolved online.

#### Scenario: Manifest pin and index pin

- **WHEN** a direct manifest or multi-platform index was successfully prepared and its registry becomes unavailable
- **THEN** the same configured pin selects the previously verified platform archive and follows normal admission

#### Scenario: Tag or unverified platform

- **WHEN** the reference is a tag or the pin lacks a verified mapping for this repository and architecture
- **THEN** startup consults the registry and propagates resolution failures

#### Scenario: Pruned or damaged cache

- **WHEN** a mapped archive was pruned or a mapping or archive is malformed
- **THEN** a missing archive can be rebuilt online and malformed input cannot redirect archive access or skip validation

#### Scenario: Read-only and concurrent reuse

- **WHEN** a prepared cache is mounted read-only or multiple services prepare the same pin concurrently
- **THEN** a complete mapping and archive remain usable and readers observe only complete associations
