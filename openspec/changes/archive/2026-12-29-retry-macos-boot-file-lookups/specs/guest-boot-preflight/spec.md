## ADDED Requirements

### Requirement: Transient boot file lookup on macOS

Before VM creation, if a metadata lookup of the inherited kernel, initial RAM disk or read-only root archive reports a bad descriptor while that same file remains valid, the macOS worker SHALL retry the affected configuration operation once. It SHALL retain the already selected files and the existing boot deadline. It SHALL stop on cancellation, an invalid file, an unrelated error or a second failure.

#### Scenario: Concurrent starts with a transient lookup failure

- **WHEN** two workers start together and a single lookup of one worker's valid inherited boot file fails transiently
- **THEN** that worker can finish configuration with the original inputs and each connection starts exactly one guest

#### Scenario: Failure persists or the file is unavailable

- **WHEN** the affected configuration operation fails again or the inherited file is no longer valid
- **THEN** the worker reports the failure and releases the admission slot without selecting another file or starting a VM

#### Scenario: Cancellation or unrelated error

- **WHEN** the boot context is cancelled before retry or an error concerns another operation or file
- **THEN** the worker stops the attempt without retrying that operation or extending the deadline
