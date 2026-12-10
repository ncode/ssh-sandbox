## ADDED Requirements

### Requirement: Persistent service identity across cache eviction

The service SHALL keep its active SSH host key, recovery candidate and publication lock in persistent per-user application storage. Migration SHALL preserve the trusted fingerprint and the existing publication guarantees.

#### Scenario: Upgrade with a legacy identity

- **WHEN** persistent storage is empty and a readable, valid canonical key exists in the legacy cache
- **THEN** startup imports that key, including from a read-only cache, and retains the legacy key for rollback

#### Scenario: Cold start and cache eviction

- **WHEN** the service initializes on a clean account and its entire image cache is later removed and rebuilt
- **THEN** the next startup presents the original fingerprint and a clean installation creates no private key in the cache

#### Scenario: Recovery and concurrent startup

- **WHEN** concurrent starts find a legacy pending candidate or an interrupted destination publication
- **THEN** successful starts converge on one validated identity and a valid pending key is recovered

#### Scenario: Invalid identity or rotated persistent key

- **WHEN** legacy validation fails during first migration, or a persistent canonical key already exists
- **THEN** migration propagates validation errors without silently rotating trust, and an existing valid persistent key takes precedence over legacy state

## MODIFIED Requirements

### Requirement: Startup cancellation interrupts host-key coordination
A service waiting to create or recover its SSH identity SHALL honor startup cancellation while the publisher still holds its lock. A cancelled waiter SHALL preserve the publisher’s files and the stable identity.

#### Scenario: Cold or pending identity

- **WHEN** startup is cancelled during lock contention with an absent canonical key or a pending publication
- **THEN** the waiter exits promptly with a cancellation cause before listener startup and the holder can finish with the same identity

#### Scenario: Contention clears normally

- **WHEN** the active publisher finishes while another uncancelled startup is waiting
- **THEN** both use the winning canonical key and its fingerprint

#### Scenario: Read-only warm reuse

- **WHEN** a valid canonical key exists in a read-only identity directory and no pending publication requires recovery
- **THEN** startup reuses it without requiring a writable lock

### Requirement: Cold host-key publication is recoverable
First initialization SHALL publish exactly one service-created name for the active private host key. Concurrent starts, process interruption and subsequent rotation SHALL preserve the operator’s canonical identity and keep private bytes out of diagnostics.

#### Scenario: Interrupted before publication

- **WHEN** the first initializer exits while writing a candidate or after completing it but before publication
- **THEN** no partial canonical key is visible and the next start recovers or replaces the unpublished candidate and publishes one valid private key

#### Scenario: Interrupted immediately after publication

- **WHEN** the first initializer terminates immediately after the canonical name becomes visible
- **THEN** the key is complete and private, its pending name is absent immediately, and the next service presents the same fingerprint

#### Scenario: Concurrent cold starts

- **WHEN** two servers initialize the same empty identity directory concurrently and one is interrupted at a publication boundary
- **THEN** each successful server uses the same canonical identity and recovery preserves that identity

#### Scenario: Existing key and operator rotation

- **WHEN** a valid canonical key exists or the operator replaces it while servers using the old key are stopped
- **THEN** a fresh server uses the existing or replacement key and stale pending state cannot supersede it

#### Scenario: Unexpected cache entry

- **WHEN** a canonical file is malformed, has insecure permissions, or a pending path is an unexpected link or file type during recovery
- **THEN** the service fails safely with a diagnostic and preserves unrelated files and any existing canonical identity

### Requirement: Key-bearing boot images follow their owners
The service SHALL reclaim per-run and per-worker copies of the key-bearing initramfs on normal shutdown, failed preparation, or abrupt loss of the serving process. Recovery SHALL also work with no active workers and without requiring a restart.

#### Scenario: Parent loss during preparation or idle service

- **WHEN** the parent exits abruptly after key material enters the archive, either during preparation or before any worker starts
- **THEN** no named key-bearing temporary archive survives that server

#### Scenario: Parent loss during boot or relay

- **WHEN** the server exits abruptly while a worker is opening the boot image or has an active SSH relay
- **THEN** its workers and private boot artifacts disappear within the existing bounded worker teardown interval

#### Scenario: Independent server and stable key

- **WHEN** two servers use the same persistent host identity and one exits
- **THEN** the other can finish an active session and boot a new guest with the pinned host key, and the persistent identity remains usable after restart

#### Scenario: Startup failure and normal shutdown

- **WHEN** a launch fails partway, or a server stops normally after serving multiple guests
- **THEN** all transient archive descriptors and named private copies owned by the failed launch or ended server are released

### Requirement: A warm cache permits read-only reuse of the canonical host key
When a complete cached image and valid canonical host key are readable and the reserved pending name is absent, the service SHALL use the existing validated identity without requiring or attempting a write to either directory.

#### Scenario: First start with a provisioned identity

- **WHEN** an unprivileged service starts with a complete cache, a private read-only identity directory, a mode-0400 valid key, and no lock or pending file
- **THEN** a guest accepts a login pinned to the preprovisioned public fingerprint and neither directory gains entries

#### Scenario: Existing lock on read-only storage

- **WHEN** the same identity directory already contains a private lock from an earlier run
- **THEN** the service starts without opening it for writing and a restart presents the same fingerprint

#### Scenario: Recovery needs a write

- **WHEN** a candidate requires recovery in read-only storage or the canonical key is absent
- **THEN** startup fails with the relevant filesystem or recovery cause and preserves the entries for a later writable start

#### Scenario: Unexpected or unreadable entries

- **WHEN** an identity is invalid or insecure, a reserved pending entry is unexpected, or pending absence cannot be established
- **THEN** startup reports the failure and preserves the canonical identity and unrelated entries

### Requirement: Durable host-key publication
Before returning a newly published identity, the service SHALL flush the candidate and the directory entry using the platform filesystem synchronization operations. Concurrent starts and retries SHALL honor the publication boundary.

#### Scenario: New or recovered candidate

- **WHEN** a valid candidate is created or recovered for publication
- **THEN** the candidate is synchronized before promotion and the directory is synchronized before the identity is used

#### Scenario: Synchronization fails

- **WHEN** a file or directory flush fails
- **THEN** startup reports the cause and a later successful attempt can recover the same valid identity

#### Scenario: Read-only warm identity

- **WHEN** the service opens a fully provisioned private read-only identity directory
- **THEN** it can reuse the canonical fingerprint without mutating the identity directory
