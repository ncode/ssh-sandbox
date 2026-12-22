## MODIFIED Requirements

### Requirement: Offline reuse of a verified pinned OCI image

The service SHALL start from its complete, previously resolved digest-pinned archive for the same repository and Linux architecture without contacting the registry. Mutable references SHALL resolve online by default. Only explicit `microvm.offline: true` SHALL permit tag reuse without registry access. In this mode startup SHALL make no registry requests and require a validated mapping and archive for the exact repository, requested reference and platform. Online preparation SHALL atomically record the selected platform digest after archive validation when writable and preserve the previous mapping on failure.

#### Scenario: Manifest pin and index pin

- **WHEN** a direct manifest or multi-platform index was successfully prepared and its registry becomes unavailable
- **THEN** the same configured pin selects the previously verified platform archive and follows normal admission

#### Scenario: Tag or unverified platform

- **WHEN** offline mode is disabled and either the reference is a tag or the pin lacks a verified mapping for this repository and architecture
- **THEN** startup consults the registry and propagates resolution failures

#### Scenario: Pruned or damaged cache

- **WHEN** a mapped archive was pruned or a mapping or archive is malformed
- **THEN** a missing archive can be rebuilt online and malformed input cannot redirect archive access or skip validation

#### Scenario: Read-only and concurrent reuse

- **WHEN** a prepared cache is mounted read-only or multiple services prepare the same pin concurrently
- **THEN** a complete mapping and archive remain usable and readers observe only complete associations

#### Scenario: Offline tag

- **WHEN** offline mode selects a previously resolved tag
- **THEN** the last matching valid mapping and archive pass through normal admission even if the tag has moved upstream

#### Scenario: Offline miss

- **WHEN** offline mode lacks the correct mapping or its validated archive for a pin or tag
- **THEN** startup fails locally without trying the registry or another mapping

#### Scenario: Read-only online tag hit

- **WHEN** the registry resolves a tag to a valid archive in a read-only cache
- **THEN** startup reuses it without writes and warns if the offline mapping is absent or outdated
