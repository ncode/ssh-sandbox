## ADDED Requirements

### Requirement: Require isolation evidence for each storage mode

Native release acceptance SHALL require a passing writable-root-isolation child for both ext4 and RAM from the selected microVM package, in addition to kernel preflight, suite and mode passes and a successful test process.

#### Scenario: Parent passes without isolation

- **WHEN** either mode passes but its isolation child was omitted or skipped
- **THEN** the runner fails and reports the missing qualified test name

#### Scenario: Both children pass

- **WHEN** all mandatory cases pass in the selected package and the process succeeds
- **THEN** the runner succeeds

#### Scenario: Wrong source or failed process

- **WHEN** a required pass exists only in another package or the test process fails
- **THEN** the runner fails
