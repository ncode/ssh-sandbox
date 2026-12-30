## 1. Share access validation

- [x] 1.1 Add table tests for the existing access parser and enrollment path covering valid static and remote configurations, duplicate fields and keys, offline type and value, relay conflicts, invalid aliases, grants, trust files, sockets and token permissions.
- [x] 1.2 Extract only the local access checks shared by `serve` and `check-access` in `cmd`. Preserve existing configuration selection, relay behavior, guest initialization order and serving diagnostics.
- [x] 1.3 Add the command with required principal and login expectation, paired service options and local alias resolution. Reject malformed, repeated or inconsistent arguments before provider calls. Cover help, explicit and default config selection and invalid input.

## 2. Run bounded preflight

- [x] 2.1 Reuse the workload watch with a ten-second initial bound, final usability check and explicit cancellation and completion on every command exit. Test missing, ambiguous, expired, disconnected and valid sources and a configuration with no source.
- [x] 2.2 Resolve login and optional service through `Access.check` with fresh check capacity, the serving two-second budget per decision and a 15-second live deadline. Test the full expected and observed allow/deny table and assert skipped calls.
- [x] 2.3 Use the existing HTTPS fixture to verify method, pin, consistency, relation, object, bounded waits and no retries or admin calls. Exercise failed TLS, unavailable model, malformed responses, cancellation and timeout during an expected denial.
- [x] 2.4 Emit the versioned result and fixed diagnostics. Test exit status, output write failure and redaction on both streams, including argument parsing and local file errors.
- [x] 2.5 Run packaged command tests without VM prerequisites. Verify no persistent key, listener, worker, guest preparation, upstream traffic, grants or surviving watch, and prove a later login checks policy afresh.

## 3. Measure broker health

- [x] 3.1 Wire `serve --access-metrics` into broker construction. Test the disabled default, explicit relay rejection and a snapshot with fixed fields and no identifying dimensions.
- [x] 3.2 Count final check outcomes and latency in `lease.go`. Use controlled timing for inclusive bucket boundaries, queue waits, late responses, cancellation, failure, renewal and expiry without dispatch.
- [x] 3.3 Track each live lease once across setup, renewal and teardown. Test concurrent logins and streams, failed setup, partial revocation, owner loss and return to zero.
- [x] 3.4 Sample configured workload status and remaining verified chain lifetime. Test rotation, shorter issuer expiry, lost trust, unconfigured source and expiration without extending a stream.
- [x] 3.5 Add lifetime audit loss accounting separate from pending `Dropped`. Verify exact totals after queue overflow, repeated failed encodes, recovery and failed metrics writes.
- [x] 3.6 Emit an initial snapshot and coalesced 30-second samples through the existing writer. Test concurrent production, blocked output, shutdown within the existing drain budget, event schema compatibility and ticker cleanup with controlled ticks.

## 4. Document and verify

- [x] 4.1 Document example checks, privileges, exit codes, result enums, limitations, measurement units, histogram semantics, resets, missing samples, collector filtering and rollback in the operator guide.
- [x] 4.2 Run focused CLI and broker tests, `make build`, `go test -race ./...`, `go vet ./...` and `openspec validate add-access-readiness-and-observability --strict`. Review the final diff and resolve confirmed findings.
