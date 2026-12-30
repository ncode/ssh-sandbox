# brokered-ssh-admission Specification

## Purpose
The encrypted relay leaves the host unable to verify who is requesting external authority. A guest that controls its kernel must never be able to assert that another principal logged in.

## Requirements

### Requirement: Explicit admission mode

Only a valid microvm.access block SHALL enable brokered SSH. Invalid or ambiguous access configuration SHALL fail before listening. Offline operation SHALL reject access mode before external I/O.

#### Scenario: Default deployment

- **WHEN** the block is absent
- **THEN** the existing guest authenticates the client and no access provider or service endpoint starts

#### Scenario: Ambiguous configuration

- **WHEN** access is null, includes unknown fields, duplicates a key binding, coexists with the legacy login key or accompanies offline mode
- **THEN** startup fails without fetching images, contacting providers or reverting to relay mode

### Requirement: Host proof before boot

The host SHALL limit pending and active connections together, require the configured username and a valid signature from a uniquely mapped raw public key within 30 seconds, and authorize login before admitting a worker. It SHALL allocate a fresh connection ID and immutable principal on verified success.

#### Scenario: Unsigned query

- **WHEN** a client probes a listed key without signing or sends an invalid signature
- **THEN** no authorization check, worker or grant is created and timeout releases capacity

#### Scenario: Two principals

- **WHEN** different enrolled keys authenticate using the same account name
- **THEN** each authorized connection gets a separate guest and the host retains the correct principal even if the guest asserts another

#### Scenario: Unauthenticated flood

- **WHEN** all slots are awaiting signatures
- **THEN** excess connections close and existing deadlines do not move

### Requirement: Independent transport identities

Brokered SSH SHALL use a persistent host identity isolated from relay deployments, a unique guest host key pinned by the host and a unique host-held inner login signer per VM. Only disposable guest host private material and the inner login public key SHALL enter the SSH boot payload.

#### Scenario: Substituted worker

- **WHEN** an inner peer presents another worker’s key
- **THEN** the connection fails before forwarding any channel and the slot is reclaimed

#### Scenario: Restart and inspect

- **WHEN** two guests boot across restarts
- **THEN** the outer fingerprint stays pinned, differs from relay mode and neither guest can reuse the other's credentials

### Requirement: Session fidelity

The bridge SHALL preserve guest session semantics including truthful request replies, terminal modes and resizing, separate stderr, EOF, ordered final bytes, exit status and signals. It SHALL reject unsupported channels and forwarding and preserve existing disconnect and worker cleanup bounds.

#### Scenario: Multiplexed execution

- **WHEN** a blocked interactive channel closes while a sibling command emits output
- **THEN** the sibling finishes with correct bytes and status under the same principal

#### Scenario: Forbidden forwarding

- **WHEN** a client requests agent, TCP, custom service or reverse forwarding
- **THEN** the request fails without creating a host socket

#### Scenario: Boot interruption

- **WHEN** a verified client disconnects during boot or a ready worker dies during blocked output
- **THEN** both transports end and worker state and admission capacity are reclaimed within existing bounds
