## 1. Policy and ownership

- [x] 1.1 Define immutable owner fields and typed decisions. Validate static login and service lists against principals and catalog, testing empty and dangling grants.
- [x] 1.2 Replace admission membership checks with the authorizer. Verify login denial before boot and independent stream grants using fake routes.
- [x] 1.3 Bind owner cancellation to SSH loss, worker exit, shutdown and launch failure. Race teardown against reused slots and late provider responses.

## 2. Renewal and evidence

- [x] 2.1 Implement generation-checked renewal, elapsed-time checks, independent expiry and cancellation for pending and active grants.
- [x] 2.2 Use a controllable clock and blocked provider to test the 20-second refresh, two-second timeout, 30-second ceiling, clock anomalies and expiry during idle or blocked I/O.
- [x] 2.3 Verify partial denial closes only affected streams and login denial cancels all operations, including boot and pending dials.
- [x] 2.4 Add bounded audit delivery with drop counts. Test redaction with secret markers, malformed responses, stalled sinks and concurrent shutdown.
- [x] 2.5 Document static restart semantics, deadline guarantees and residual buffered data. Run race tests across grant and worker lifecycle code.
