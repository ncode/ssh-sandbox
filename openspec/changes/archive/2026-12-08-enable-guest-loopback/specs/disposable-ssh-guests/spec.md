## ADDED Requirements

### Requirement: Guest-local IPv4 connections

Each Linux guest SHALL bring up its loopback interface before SSH readiness so the login user can exchange data over IPv4 loopback in either writable-root mode. The service SHALL keep guest networking confined to the VM.

#### Scenario: Local service in a disposable guest

- **WHEN** a non-root session listens on an ephemeral IPv4 loopback port and connects to it in the same guest
- **THEN** a byte written by the client reaches the accepted socket in both ext4 and RAM guests

#### Scenario: Network isolation

- **WHEN** loopback becomes available
- **THEN** the only network interface supplied to the guest is loopback and SSH continues over vsock
