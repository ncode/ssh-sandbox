# host-spiffe-egress Specification

## Purpose
Giving a shell an X.509 workload credential also gives exportable signing authority. Some upstreams require authenticated workload connections.

## Requirements

### Requirement: Host-only credential delivery

The host SHALL use only the operator-selected local Workload API and exactly one matching X.509 workload identity for SPIFFE routes. It SHALL never pass workload keys, the API socket or signing facilities into a worker, guest, log or boot payload.

#### Scenario: Ambiguous source

- **WHEN** no matching credential exists or multiple credentials match
- **THEN** the route cannot open and no unrelated credential or anonymous fallback is used

#### Scenario: Privileged inspection

- **WHEN** guest root inspects the image, processes and exposed sockets
- **THEN** no host workload credential or general signing operation is available

### Requirement: Mutual service authentication

The broker SHALL present the configured workload identity and require a valid peer chain under the configured trust domain and exact expected SPIFFE ID before forwarding. Each route SHALL bind its identity pair independently of guest input.

#### Scenario: Wrong service

- **WHEN** a trusted issuer signs a certificate for a different workload
- **THEN** the handshake is rejected even when the network destination matches

#### Scenario: Authorized identity

- **WHEN** a valid matching pair completes mutual TLS
- **THEN** the upstream observes the expected workload and host audit links the stream to the initiating principal

### Requirement: Credential lifetime

New handshakes SHALL use current validated material. Revoked or removed trust, loss of a usable source, or expiry of either peer SHALL terminate affected access. Rotation SHALL never extend an existing connection past its original credential expiry.

#### Scenario: Planned rotation

- **WHEN** a replacement credential arrives for the same identity
- **THEN** new streams use the replacement and old streams end by their original expiry or earlier lease loss

#### Scenario: Trust removed

- **WHEN** an update removes an issuer or identity or the provider reports disconnect
- **THEN** affected streams close and new opens fail until a fresh valid update
