## ADDED Requirements

### Requirement: Durable host identity directory creation

Before publishing the first persistent key the service SHALL synchronize the parent entries of newly created identity storage directories. A failed synchronization SHALL prevent the caller from publishing a key and identify the affected directory.

#### Scenario: Nested cold configuration

- **WHEN** a new service account has no configuration tree
- **THEN** the service synchronizes each directory containing a newly created child on the path to the key before publishing it

#### Scenario: Directory synchronization fails

- **WHEN** synchronization of the directory containing the identity directory fails
- **THEN** initialization returns the underlying error without creating a key
- **AND** a later attempt repeats the barrier before publishing

#### Scenario: Warm read-only service

- **WHEN** persistent storage already contains a valid canonical key and no pending candidate
- **THEN** the service reuses it without requiring directory synchronization or writes
