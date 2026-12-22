## MODIFIED Requirements

### Requirement: Readiness proves command interpretation by the login shell

Before accepting SSH authentication in either storage mode, the guest SHALL run a bounded command probe as the configured account through `/bin/sh` and, if different, through the configured login shell. It SHALL verify each probe’s output and exit status.

#### Scenario: Placeholder executable

- **WHEN** the image shell exits zero for every invocation without executing its arguments
- **THEN** the guest reports shell readiness failure, ends boot before authentication and releases the attempt

#### Scenario: Partial evidence

- **WHEN** a shell returns the expected status with incorrect output or prints the expected marker with the wrong status
- **THEN** the guest fails readiness and reports the shell initialization stage

#### Scenario: Usable shell

- **WHEN** a valid shell reached through a supported guest symlink executes the probe
- **THEN** the guest can authenticate and execute a subsequent command as the configured UID

#### Scenario: Stalled shell

- **WHEN** the shell probe exceeds the readiness deadline
- **THEN** the guest fails readiness and cleans up the probe and its descendants

#### Scenario: Only one interpreter works

- **WHEN** the login shell works but /bin/sh fails its probe, or the reverse
- **THEN** boot fails before authentication and no dotfiles installer runs

## ADDED Requirements

### Requirement: Independent login shell

The guest SHALL use `microvm.shell` for the login shell and account record, defaulting to `/bin/sh` independently of dotfiles. Remote commands SHALL continue to use `/bin/sh -c`.

#### Scenario: Alternate shell without dotfiles

- **WHEN** the configured shell is a usable alternative in the image and dotfiles are omitted
- **THEN** shell sessions start that interpreter as a login shell and command sessions retain the existing command interpreter
