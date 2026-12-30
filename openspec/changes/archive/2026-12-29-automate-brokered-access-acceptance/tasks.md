## 1. Separate provider administration from the broker

- [x] 1.1 Add fixture tests that distinguish the controller's inputs from packaged `check-access` and `serve` launch data. Cover missing separation, equal credentials and redaction on both output streams.
- [x] 1.2 Split store administration from broker configuration in `access_matrix_test.go`. Issue a fresh private check token and test issuer per store. Restrict a test-only HTTPS handler to the selected store's pinned higher-consistency Check and preserve actual provider results.
- [x] 1.3 Test the handler with a local recorder for exact request routing, bounded I/O, invalid input rejection, unchanged responses and an outage independent of controller reads and cleanup. Keep the helper out of release artifacts.
- [x] 1.4 Restrict subprocess environments and descriptors in the packaged launcher and fixture builds. Verify that controller-only paths and material never reach packaged processes and the manual `test-access` interface remains usable.

## 2. Automate one native run

- [x] 2.1 Record supported provider and helper image pins, artifact digests and a reproducible bundle preparation recipe. Test missing inputs, unsupported architectures, digest mismatches and managed-mode rejection of external fixture overrides.
- [x] 2.2 Add `make verify-access` with expected revision, attempt, local bundle, native VM inputs and a fresh output destination. Reuse verified kernel staging, pinned image checks and the native package build. Verify the Mac signature and digest the binary actually executed.
- [x] 2.3 Launch the disposable Linux providers with private state, throwaway TLS and bearer material, unique stores and the existing model and tuples. Verify bounded readiness of both workload identities and a real pinned decision.
- [x] 2.4 Automate the isolated local Linux helper lifecycle on Apple silicon. Test private socket and TLS forwarding and prove the candidate and guest suite still execute on the native Mac backend.
- [x] 2.5 Register bounded cleanup for every acquisition. Test partial startup, repeat runs, test failures, interruption, stuck children and failed cleanup while preserving the original cause, caller-owned fixtures and unrelated resources.

## 3. Extend the packaged matrix

- [x] 3.1 Prepare a single configuration per row for preflight and serving. Check positive and negative expectations, deliberate mismatch and unavailable-provider behavior with no key creation or upstream traffic during preflight.
- [x] 3.2 Measure actual returned bytes and denied TCP accepts separately for each transport in each root and policy row. Keep paired positive controls, simultaneous principals, terminals, commands and independent identity verification.
- [x] 3.3 Test direct, inherited and alternate grants and same-name services in separate sandboxes with isolated data. Confirm visibility of the final service grant removal independently and measure last client data and closure against the 30-second limit.
- [x] 3.4 Verify private event revisions, correlation and teardown. Observe periodic metrics after renewal for both policies, verify the disabled default and retain only sanitized outcomes.
- [x] 3.5 Preserve the real rotation check, synthetic source faults, policy outage, login loss, existing guest and process controls, capacity recovery and offline relay rollback. Require all named controls to pass.

## 4. Validate evidence

- [x] 4.1 Replace free-form access output with a versioned set of typed observations. Require the exact package, unique mandatory passes and successful test exit in `scripts/test-vm.py`. Preserve the ordinary VM path.
- [x] 4.2 Assemble a per-backend report with pinned inputs, four rows, eight transport observations and control results. Validate the allowlist and publish atomically only after cleanup. Test that failure cannot leave a passing or overwritten report.
- [x] 4.3 Add `make check-access-reports` to validate two matching native reports against the expected candidate, attempt and fixture definitions offline. Verify architecture-specific inputs independently.
- [x] 4.4 Add ordinary synthetic tests for matching reports, wrong package, skipped or duplicate controls, incomplete rows, duplicate fields, unknown versions, stale inputs, invalid values, timing boundaries, failed cleanup and accidental inclusion of private data.

## 5. Integrate and demonstrate

- [x] 5.1 Add a manual Linux workflow for trusted revisions using pinned fixtures, read-only permissions, bounded execution and cleanup. Run the synthetic report checks in normal CI without live provider requirements.
- [x] 5.2 Document managed and manual inputs, the test-only permission boundary, native Mac procedure, paired verification, private diagnostics, failure recovery and retry. Preserve prior evidence as historical.
- [x] 5.3 Run the runner tests, `go test -race ./...`, `go vet ./...`, package checks and `openspec validate --all --strict`. Review the final diff, resolve confirmed findings and verify ordinary VM and release checks stay independent.
- [x] 5.4 Exercise the revised manual target on isolated fixtures. Run the managed suite on both native backends for one clean candidate and attempt, check the pair offline and record sanitized results. Keep this task open if either backend, any control or cleanup is unverified.
