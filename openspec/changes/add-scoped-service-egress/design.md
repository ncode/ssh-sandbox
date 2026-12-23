## Context

The guest has IPv4 loopback and an authenticated SSH transport over a private worker endpoint. A second globally addressed vsock listener would require new routing and peer binding on two virtualization backends.

Prerequisites — [add-connection-access-leases](../archive/2026-12-23-add-connection-access-leases/proposal.md).

## Goals / Non-Goals

Support fixed byte streams with TLS initiated on the host. Exclude SOCKS, arbitrary TCP forwarding, redirects, destination discovery and application-level permission claims.

## Decisions

### Activation and wire format

Use one guest-initiated channel per stream on the existing inner SSH connection. This inherits the exact worker binding and SSH flow control. Never register this handler on the outer server. Place only service aliases and unprivileged ports in guest configuration. Reserve distinct ports from 1024 through 65535 on 127.0.0.1. Bind the entire set once after setup.wait succeeds, before launching the first process. Roll back partial binds and retire on failure. Serialize concurrent first starts.

The host arms activation only after forwarding a valid outer shell or exec request. After setup and binding, the bootstrap sends a single inner global request named sandbox-ready-v1 with empty payload and waits for acknowledgment before accepting traffic or launching. Reject unsolicited, malformed and repeated activation. This ordering avoids a race with the first command. A hostile kernel can simulate readiness once armed. Treat all guest code as entitled to the same checked capabilities from that point.

For each accept open sandbox-service-v1 with exactly one SSH string holding the alias. Reject trailing bytes, invalid length or alphabet before policy work. Refuse per-channel requests. Only acknowledge after policy, dial and TLS validation. Close the local socket on rejection. No caller-supplied metadata passes upstream before allow.

### Destination contract

Use an immutable table of literal unicast IP, numeric port, explicit certificate name and dedicated CA file for ordinary TLS. Reject unspecified, multicast, link-local, mapped and loopback targets. Operators must provision a dedicated upstream, exclude management services and forbid tunneling at that endpoint. Use direct TCP, no environment proxy, minimum TLS 1.2 and full name and chain verification. No guest-controlled SNI. A SPIFFE route later replaces the server verifier and adds client authentication.

### Budgets

Apply a host token bucket and acquire a nonblocking slot before parsing service opens or spawning work. Enforce the same concurrency cap in the honest guest. Limit dial plus handshake to five seconds under the owner context. Use fixed 32 KiB copy buffers per direction plus SSH windows, no unbounded pending list. Propagate write EOF with TLS close-write while allowing replies. Close network sockets on errors or lease loss. Terminate abusive transports that prevent control traffic from draining.

## Risks / Trade-offs

Guest root can bypass local listeners and manipulate plaintext. The host independently checks every open. A permitted upstream can enable onward access or data export. Grant only the full authority safe for every process in that VM.

## Migration Plan

Enable one least-privileged TLS test service. Observe denial and cleanup before adding routes. Drain and remove routes to return to login-only operation.
