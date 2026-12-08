## ADDED Requirements

### Requirement: Guest-private POSIX shared memory

Each guest SHALL provide a private tmpfs at /dev/shm with mode 01777 and a 64 MiB size limit before SSH readiness. The login user SHALL be able to create, share and unlink objects in both root modes.

#### Scenario: Share an object across sessions

- **WHEN** one session creates a shared-memory object and another session on its SSH transport opens it
- **THEN** the second session can read its contents and unlink it as the login user

#### Scenario: Isolated mount

- **WHEN** a separate guest uses the same configured image while the first guest holds an object
- **THEN** the second guest has its own mount and cannot see the first guest's object
