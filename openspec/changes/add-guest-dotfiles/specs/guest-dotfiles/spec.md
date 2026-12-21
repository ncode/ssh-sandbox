## Purpose

Give each disposable guest a private home setup from a single operator-selected snapshot without adding guest networking or host mounts.

## ADDED Requirements

### Requirement: Operator-selected source

The service SHALL skip personalization when `microvm.dotfiles` is absent. Otherwise it SHALL require exactly one of `directory` and `repository`, prepare one snapshot before listening and reuse it for the run. Git SHALL support public and private HTTPS and SSH repositories, a default branch when `ref` is omitted, branches, tags and full commit IDs. Authentication SHALL use noninteractive host credentials with server identity verification. Fetch credentials SHALL stay out of configuration, diagnostics, snapshots and cache records.

#### Scenario: Local source changes

- **WHEN** a local directory changes after startup, including in offline mode
- **THEN** later guests see the original snapshot until restart and the next startup rereads the directory without persistent caching

#### Scenario: Invalid configuration

- **WHEN** the block selects both sources, neither source, a numeric timeout without duration units or credentials embedded in a repository URL
- **THEN** startup rejects the configuration before fetching and reports the setting without exposing secrets

#### Scenario: Private source

- **WHEN** a private repository requires HTTPS credentials or SSH agent authentication
- **THEN** the service prepares the requested revision using the host identity and fails startup on invalid credentials or unverified server identity

### Requirement: Bounded snapshot and admission

The service SHALL exclude every `.git` file or directory recursively before caching or delivery in both modes. It SHALL preserve executable bits and safe relative links within the filtered tree, reject absolute or escaping links, special files and privileged bits, and never fetch submodules or LFS objects. It SHALL validate fresh and cached snapshots before use and enforce 32 MiB uncompressed and 10,000 entries at most.

#### Scenario: Bounded Git acquisition

- **WHEN** acquisition is canceled during SSH negotiation or transfer, a ref advertisement exceeds 4 MiB, or decoded Git objects including reconstructed deltas exceed 64 MiB
- **THEN** preparation stops without publishing the partial result

#### Scenario: Populated local submodule

- **WHEN** a selected directory includes a checked-out submodule
- **THEN** its files are included after metadata filtering, while a Git source skips submodule entries

#### Scenario: Unsafe or oversized input

- **WHEN** a link chain escapes the snapshot, an entry is unsafe or either limit is exceeded
- **THEN** startup fails before listening without replacing a valid cached snapshot

#### Scenario: Capacity is lower than snapshot limits

- **WHEN** delivery, staging and copying exceed peak guest memory or target filesystem capacity including inodes, blocks and directory overhead
- **THEN** admission fails before listening with a capacity diagnostic in either storage mode

### Requirement: Private persistent Git snapshots

The service SHALL cache Git snapshots by default in service-owned storage separate from OCI archives with owner-only directories and files. It SHALL reject unsafe storage permissions, ownership and symlinks. Online startup SHALL check mutable refs upstream, reuse unchanged snapshots and permit reuse of validated exact commits without network access. Successful validated entries SHALL publish atomically per source independently of OCI. Temporary fetch data SHALL be removed on success and failure.

#### Scenario: Bypass persistent caching

- **WHEN** Git has `cache: false` online
- **THEN** preparation bypasses persistent snapshot reads and writes, leaves prior entries intact and shares the new snapshot only for this run

#### Scenario: Failed refresh

- **WHEN** an online Git refresh fails after a successful image update
- **THEN** startup fails and the previous valid Git mapping remains usable alongside the new image

#### Scenario: Explicit offline Git

- **WHEN** `microvm.offline` is true with a Git source
- **THEN** startup makes no Git network request and uses only the last validated snapshot matching the repository and requested ref, even if stale
- **AND** disabled Git caching or missing, mismatched or invalid data fails startup

### Requirement: Guest home setup

The guest SHALL perform setup as the unprivileged account after authentication. By default it SHALL copy the filtered snapshot into the home, replacing regular files without changing other hard links. Both modes SHALL reject destination symlink traversal, unsafe paths and file/directory conflicts.

#### Scenario: Guest isolation

- **WHEN** a user edits a copied file
- **THEN** the change is visible to sibling sessions only in that guest and leaves other guests, the source and the cache unchanged

#### Scenario: Explicit installer

- **WHEN** `install` names a regular file in the filtered snapshot
- **THEN** the guest stages only that snapshot in a newly created `~/.dotfiles` and runs the script there with `/bin/sh`, the guest account environment and no interactive input instead of copying into the home
- **AND** installer output stays separate from command output and failures reach authenticated clients without raw installer logs

#### Scenario: Wrong installer

- **WHEN** the selected path is missing, absolute, contains parent traversal or symlink components, or names a nonregular entry, even on a cache hit
- **THEN** startup rejects the selection before listening

#### Scenario: Existing staging path

- **WHEN** the image already contains any entry at the installer staging path
- **THEN** setup fails without merging, deleting or executing existing content

### Requirement: One setup per authenticated VM

The first valid authenticated shell or command request SHALL trigger setup once per VM. All channels SHALL wait for its result. Failure SHALL reject pending and future requests without retrying within that VM.

#### Scenario: Concurrent shell and command

- **WHEN** a shell and command arrive together after successful authentication
- **THEN** neither starts before setup succeeds and the installer runs exactly once
- **AND** if setup fails, both requests and any later requests fail without a second attempt

#### Scenario: Initiator closes

- **WHEN** the initiating channel closes during setup while another channel waits
- **THEN** setup continues and the remaining channel starts its requested operation on success

#### Scenario: Transport closes

- **WHEN** the SSH transport closes during setup
- **THEN** setup is cancelled and the guest is torn down

#### Scenario: Installer deadline

- **WHEN** the installer exceeds the configured positive `timeout` duration, defaulting to 30 seconds
- **THEN** the guest terminates the installer and its descendants and the service discards that VM
