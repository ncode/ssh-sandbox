## 1. Agent boundary

- [ ] 1.1 Pin and review the host SPIFFE dependency. Check the guest build dependency graph and packaged artifacts for unintended inclusion.
- [ ] 1.2 Validate the local endpoint, exact client and peer IDs, shared domain and mutually exclusive TLS settings. Reject ambiguous identities and missing prerequisites.
- [ ] 1.3 Implement bounded initial load, source health, full snapshot replacement, cancellation and reconnect. Test empty, duplicate, malformed and stale updates.

## 2. Transport lifecycle

- [ ] 2.1 Implement per-route mTLS and pair verification. Test wrong identity with valid issuer, wrong root, expired peer, missing client and failed handshake without fallback.
- [ ] 2.2 Bind streams to trust generations and expiry. Race chain replacement against handshake completion and blocked traffic.
- [ ] 2.3 Exercise real agent issuance, seamless overlapping rotation, removal, disconnect and recovery. Confirm independent policy expiry still wins.
- [ ] 2.4 Inspect logs, descriptors, worker arguments, guest archives and endpoints for credential exposure using test markers. Document least-privilege registration and incident rotation.
