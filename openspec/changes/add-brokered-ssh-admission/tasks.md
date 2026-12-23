## 1. Configuration and trust

- [ ] 1.1 Add strict access parsing to the existing verified config read. Test absent, null, duplicate, mixed, offline and malformed inputs before any network call.
- [ ] 1.2 Reuse login key validation for principal enrollment. Test key aliases, options, certificate rejection and username mismatch. Verify a malformed later principal blocks all external work and file replacement cannot change the selected keys.
- [ ] 1.3 Isolate the persistent access signer using existing recovery and locking rules. Test cold start, rotation and read-only reuse independently of relay keys.

## 2. Connection ownership

- [ ] 2.1 Split the host admission path before preboot buffering. Test absolute timeout, connection cap, unsigned probes, wrong signatures and repeated offered keys.
- [ ] 2.2 Bind the verified principal to a new owner and check the static login list before worker creation. Assert zero launches for denial.
- [ ] 2.3 Construct per-worker boot credentials and pin the inner session on the existing readiness socket. Test wrong peers and archive cleanup on partial failure and abrupt exit.

## 3. Bridge and compatibility

- [ ] 3.1 Implement bounded session bridging with reply propagation, ordered drains, EOF and independent channel cancellation. Reject unsupported opens and requests in both directions.
- [ ] 3.2 Exercise shell, exec, failed start, multiplexing, PTY resize and modes, slow stderr, exit signals, blocked disconnect and interrupted boot against both transports.
- [ ] 3.3 Document new fingerprint enrollment, plaintext visibility and rollback. Run existing relay lifecycle tests and Go race tests for admission and bridging.
