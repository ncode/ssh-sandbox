## 1. Pin the regression

- [x] 1.1 Construct real brokers in host tests. Decode events after draining and demonstrate that a remote revision currently differs from the model sent to the recording HTTPS endpoint.
- [x] 1.2 Cover two static connections with distinct connection IDs, a fresh static generation, remote restart with an unchanged pin, changed decisions under one pin and startup with a replacement pin.

## 2. Attribute the existing event stream

- [x] 2.1 Choose the validated remote model or a fresh static generation in `newBroker`. Keep the shared event encoder, identifiers, Check format and authorization path intact.
- [x] 2.2 Verify attribution for verified login, grants, renewals, stream start and end and teardown, including denial, provider error and timeout. Check that failed authentication has empty owner fields and makes zero Checks.
- [x] 2.3 Assert the existing JSON field set and redaction with distinct synthetic model, store, endpoint, credential and payload values. Recheck queue saturation, write failures, recovery and bounded shutdown.

## 3. Document and verify

- [x] 3.1 Update the README audit guidance with the meaning of each revision, private handling, tuple history limits, mixed-version interpretation and rollback.
- [x] 3.2 Run focused broker, audit and OpenFGA tests, then `go test -race ./...`, `go vet ./...` and `openspec validate complete-access-audit-attribution --strict`. Review the final diff and resolve confirmed findings.
