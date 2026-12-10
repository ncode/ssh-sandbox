## ADDED Requirements

### Requirement: Aggregate startup memory capacity on macOS

macOS startup SHALL enforce both the single-VM framework limits and a total configured guest-memory ceiling of installed physical RAM before listening, for either writable root mode.

#### Scenario: Aggregate exceeds physical RAM

- **WHEN** each guest fits the framework limit but the slot count exceeds the number of such guests that physical RAM can hold
- **THEN** startup rejects admission and reports the allocation, slot count, physical ceiling and largest fitting slot count

#### Scenario: Exact fit and automatic memory

- **WHEN** the total resolved automatic or explicit allocation fits physical RAM and each guest meets the framework limits
- **THEN** admission permits the configuration including the exact boundary

#### Scenario: Single guest or discovery failure

- **WHEN** a guest exceeds the framework limit, or physical capacity cannot be read
- **THEN** startup fails with the limiting source or the underlying discovery error
