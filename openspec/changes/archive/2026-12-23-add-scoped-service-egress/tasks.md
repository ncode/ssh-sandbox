## 1. Catalog and activation

- [x] 1.1 Parse and validate aliases, unique guest ports, fixed unicast targets and dedicated trust roots. Test malformed addresses, duplicate bindings and missing trust.
- [x] 1.2 Pass only aliases and ports to the bootstrap. Implement atomic post-setup binding and a single acknowledged activation on the inner connection.
- [x] 1.3 Test setup failure, probe and installer ordering with an honest bootstrap, occupied ports, concurrent first commands and first-byte delivery without races.

## 2. Host enforcement

- [x] 2.1 Restrict the custom channel and activation to the correct inner owner. Fuzz malformed selectors and reject outer-client opens, forged IDs and preactivation traffic.
- [x] 2.2 Apply concurrency and rate budgets before policy work. Test burst exhaustion, blocked opens, slot reclamation and sibling progress.
- [x] 2.3 Check a fresh grant, dial directly under deadline and authenticate TLS. Test wrong roots, name mismatch, proxy variables and zero denied accepts.
- [x] 2.4 Implement bounded bidirectional copy with half-close, shutdown and expiry. Exercise backpressure, stalled TLS, large output, cancellation and repeated slot reuse under the race detector.
- [x] 2.5 Document catalog examples and application-layer restrictions. Verify working loopback access on both backends without adding NICs or host mounts.
