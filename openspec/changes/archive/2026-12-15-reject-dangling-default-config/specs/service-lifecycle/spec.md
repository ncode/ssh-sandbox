## ADDED Requirements

### Requirement: A broken default configuration link stops discovery

Default discovery SHALL skip missing directory entries but report an existing symlink with a missing target as a configuration error. The error SHALL include the candidate path and filesystem cause before any lower priority file is selected.

#### Scenario: Preferred link is dangling

- **WHEN** a preferred default link has no target and a legacy configuration is usable
- **THEN** service startup fails at discovery before reading legacy settings or preparing a guest

#### Scenario: Operator repairs or removes the link

- **WHEN** the link resolves to a regular file
- **THEN** discovery selects the link in normal format order
- **AND** removing the link restores fallback to the next available candidate

#### Scenario: Explicit selection bypasses discovery

- **WHEN** the preferred default link is dangling and the operator provides a valid explicit file
- **THEN** startup uses that explicit file
