## MODIFIED Requirements

### Requirement: Non-root login in both storage modes

In relay mode the guest SHALL authenticate the configured username and public key. In brokered mode the host SHALL authenticate and authorize the external principal before boot and the guest SHALL authenticate the configured username with its per-VM inner login key after readiness. Both modes SHALL run the shell with the configured non-root UID and primary GID. Both ext4-backed and RAM-backed guests SHALL support command execution and an initial SSH terminal.

#### Scenario: Authenticated command

- **WHEN** the configured user authenticates in either storage mode and requests a command
- **THEN** the command starts in the configured home directory as that user
- **AND** an SSH terminal request can allocate a guest terminal

### Requirement: Guest-local IPv4 connections

Each Linux guest SHALL bring up its loopback interface before SSH readiness so the login user can exchange data over IPv4 loopback in either writable-root mode. The service SHALL keep guest networking confined to the VM. Only brokered mode MAY mediate approved application streams over the existing vsock transport without providing network interfaces or host mounts.

#### Scenario: Local service in a disposable guest

- **WHEN** a non-root session listens on an ephemeral IPv4 loopback port and connects to it in the same guest
- **THEN** a byte written by the client reaches the accepted socket in both ext4 and RAM guests

#### Scenario: Network isolation

- **WHEN** loopback becomes available
- **THEN** the only network interface supplied to the guest is loopback and SSH continues over vsock
