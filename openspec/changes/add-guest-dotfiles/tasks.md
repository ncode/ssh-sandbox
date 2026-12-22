## 1. Configuration and image selection

- [x] 1.1 Parse and validate optional shell, offline and dotfiles settings. Test unchanged defaults, exclusive sources, URL redaction, invalid durations and offline Git with caching disabled.
- [x] 1.2 Add separate atomic OCI tag mappings and offline lookup. Test zero network requests for offline hits and misses, repository and platform isolation, online tag refresh and unchanged digest-pin behavior.
- [x] 1.3 Test read-only archive hits, damaged records, failed refreshes and concurrent publishers without regressing existing cache recovery.

## 2. Shell readiness

- [x] 2.1 Validate the absolute guest shell path on both sides of boot configuration. Update the account record and login invocation while retaining /bin/sh for commands and installers.
- [x] 2.2 Extend bounded readiness checks to both interpreters. Test defaults, output and exit status mismatches, timeout cleanup, supported symlinks and failure of either interpreter.

## 3. Host snapshot preparation

- [x] 3.1 Pin a compatible go-git release for the host. Verify the guest dependency graph stays free of Git transport code.
- [x] 3.2 Implement noninteractive HTTPS helper and SSH agent authentication. Test public and private fixtures, failed identity checks, redirect isolation and secret-free diagnostics.
- [x] 3.3 Resolve and fetch default HEAD, branches, tags and exact commits. Test annotated tags, ambiguous names, moved refs, unavailable commits, bounded resources, cancellation and temporary cleanup.
- [x] 3.4 Feed Git trees and local directories through one filtered archive builder. Test nested Git metadata, executable bits, link chains, special entries, installer membership, size and entry limits at and above each boundary.
- [x] 3.5 Implement private cache publication and validation. Test unsafe storage, cache bypass, warm hits, stale offline reuse, mismatched records and partial refreshes across independent caches.
- [x] 3.6 Integrate startup preparation and resource admission before listening. Test peak memory and many small files on both RAM and disk roots.

## 4. Authenticated guest setup

- [x] 4.1 Deliver the validated snapshot via the private boot archive. Test that preparation preserves existing key checks and does not expose host paths, credentials or mutable shared state.
- [x] 4.2 Implement unprivileged home copying and exclusive installer staging. Test hard links, collisions, existing staging paths, symlink traversal and per-guest isolation.
- [x] 4.3 Run installers with bounded cleanup, isolated output and closed input. Test UID, working directory, timeout, descendants and failure reporting.
- [x] 4.4 Coordinate one result per VM for valid authenticated requests. Race-test multiplexed shell and exec, initiating channel closure, transport loss, failure without retry and no setup on authentication failure.

## 5. Acceptance and rollout

- [x] 5.1 Exercise online preparation followed by disconnected startup with network and credential calls forbidden. Cover stale tag and branch reuse, invalid cache entries and local-only dotfiles.
- [x] 5.2 Benchmark cold fetch, unchanged ref, pinned hit and offline preparation on the same fixtures. Compare against an equivalent Git CLI baseline before claiming a speedup.
- [x] 5.3 Run host and guest tests, build packaged binaries and verify both VM backends with default settings, alternate shell, copy and installer flows.
- [x] 5.4 Update operator documentation and example configuration for source trust, supported credentials, cache location and removal, first online preparation, offline failures, independent updates, pinning and rollback.
- [x] 5.5 Validate the change strictly and reconcile the three capability deltas with the proposed ADRs before archival.

## 6. Adversarial review

- [x] 6.1 Cancel SSH acquisition during handshake and transfer.
- [x] 6.2 Bound advertised refs and reconstructed delta sizes before allocation.
- [x] 6.3 Preserve channel reply order during setup.
- [x] 6.4 Reject closed channels when setup completes concurrently.
- [x] 6.5 Reject unitless numeric installer timeouts.
- [x] 6.6 Sync cache directories after publishing Git snapshots and OCI tags.
- [x] 6.7 Document and test populated local submodules.
