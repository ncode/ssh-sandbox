## ADDED Requirements

### Requirement: Document offline pruning of retired image archives

The operator guide SHALL describe offline removal of selected retired canonical image archives, including cache discovery, digest identification, service shutdown, identity preservation and the effect of using a pruned image again.

#### Scenario: Select a retired image

- **WHEN** an operator needs to reclaim disk space after a deployment
- **THEN** the guide identifies the cache under the service account on each supported OS and tells the operator to retain current and rollback image digests

#### Scenario: Prune and resume

- **WHEN** the operator has stopped users of the shared cache and selected a retired completed archive
- **THEN** the guide identifies the individual file to remove, preserves SSH identity, lock and recovery entries, and explains how startup rebuilds a missing archive
