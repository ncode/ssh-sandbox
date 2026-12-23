## Context

The host currently buffers raw TCP through boot and relays it to guest SSH. A shared initramfs contains the service signer. The guest’s verified-key callback can establish identity only within that VM.

Prerequisites — None.

## Goals / Non-Goals

Keep an ordinary SSH client, a single non-root account and one disposable VM per admitted transport. Exclude guest assertions, transparent forwarding, keyboard authentication and per-channel elevation.

## Decisions

### Separate entry paths

Validate the original YAML mapping before defaults or case folding can obscure duplicate keys or nulls. Reuse the single verified config read and raw public key parser. See the [complete configuration](../../../brokered-access.md). Until the lease component lands, permit only explicit static login entries with zero services. Reject unsupported fields at each stage. Do not mix relay and access on one listener.

Reserve an existing admission slot on accept. In access mode use the SSH server on the host instead of the raw preboot reader. Enforce an absolute handshake deadline. Match account and enrolled key during queries, derive the principal from the actual verified key after successful handshake and only then check login. Never let a query callback mutate the connection owner. Bound queued channel opens during boot and tie the boot context to transport loss. Start the existing boot budget after admission. The guest's own readiness probes and authentication timeout still apply to the inner connection.

### Two independent SSH legs

Reuse the durable publication and locking logic in a distinct access identity directory. A relay guest may already have seen its server key. Never copy that key into the new namespace. Generate fresh Ed25519 guest host and inner client pairs per launch. Build a private per-worker archive with the guest signer and inner authorized public key using the existing ownership and cleanup rules. Pass only necessary descriptors to the worker. Pin the guest public key when consuming the existing readiness connection and buffered banner. Discard disposable signers after use. An inner key establishes transport continuity, never user identity.

### Bridge session channels

Use the low-level SSH channel interfaces. Accept only session opens with empty extra data and cap concurrent sessions at 16 per connection. Forward pty-req, window-change, shell and exec in order, preserving want-reply and guest results. Carry exit-status and exit-signal back and reject other requests in both directions. Pump data and extended data independently with bounded buffers and propagate half-close after both output drains. Monitor outer socket loss independently of blocked channel writes. Reaping either leg cancels its peer and the worker through existing ownership paths.

## Risks / Trade-offs

Host termination exposes plaintext and adds parser load. Never log commands or input. Bound pending handshakes, queued opens and output. A trusted host is now essential. The original guest-side relay remains available only as a separate deployment.

## Migration Plan

Enroll the access fingerprint on a distinct listener before switching clients. Drain and stop it before restoring relay configuration. Never suppress host verification for migration.
