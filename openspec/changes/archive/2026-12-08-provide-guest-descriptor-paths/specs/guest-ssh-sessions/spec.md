## ADDED Requirements

### Requirement: Provide conventional file-descriptor paths inside guests

Every guest SHALL expose /dev/fd, /dev/stdin, /dev/stdout and /dev/stderr as aliases to its calling process’s open file descriptors. Setup errors SHALL fail guest initialization before login.

#### Scenario: User-opened descriptor

- **WHEN** a non-root user opens a file on descriptor 3 in an ext4 or RAM guest
- **THEN** reading /dev/fd/3 yields that file’s contents

#### Scenario: Standard streams

- **WHEN** a non-PTY command uses the standard input, output and error aliases in either root mode
- **THEN** the command receives its SSH input and delivers distinguishable expected bytes on stdout and stderr
