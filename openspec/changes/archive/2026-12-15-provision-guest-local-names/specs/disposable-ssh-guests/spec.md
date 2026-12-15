## ADDED Requirements

### Requirement: Local guest names resolve over IPv4

Before SSH login each guest SHALL publish its kernel hostname in /etc/hostname and map both localhost and the generated hostname to IPv4 loopback in /etc/hosts. Setup SHALL preserve unrelated host aliases and comments without modifying the shared archive or following image links.

#### Scenario: Minimal image

- **WHEN** a memory-backed or disk-backed guest starts without an image hosts file
- **THEN** its resolver finds 127.0.0.1 for localhost and for the name returned by hostname
- **AND** /etc/hostname contains that name followed by a newline

#### Scenario: Image already supplies local names

- **WHEN** the image includes a stale hostname, custom aliases, comments and IPv6 localhost
- **THEN** the guest publishes its own name, retains unrelated entries and IPv6 localhost, and replaces conflicting IPv4 mappings for managed names

#### Scenario: Unsafe image paths

- **WHEN** either file is a symlink, special file or larger than 1 MiB
- **THEN** provisioning fails before SSH with the affected path
- **AND** replacing a regular file never alters another hard link to its original contents
