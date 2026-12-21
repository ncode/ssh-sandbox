## Context

See [proposal](proposal.md) and the [snapshot](../../../docs/adr/0001-dotfiles-snapshot.md), [installation](../../../docs/adr/0002-guest-dotfiles-installation.md) and [offline](../../../docs/adr/0003-offline-startup.md) decisions. The host already prepares one anonymous boot archive per service run. Guests authenticate inside the VM and multiplex channels over one transport.

## Goals / Non-Goals

**Goals**

Keep Git operations out of the guest and the connection path. Preserve the existing guest isolation, key validation order, readiness checks and default command behavior.

**Non-Goals**

No per-client source selection, persistent guest writes, host mounts, guest network, privilege elevation, submodule recursion or LFS downloads. Do not promise compatibility with every Git CLI configuration or a performance improvement without measurements.

## Decisions

### Resolve Git on the host with go-git

Use [go-git](https://pkg.go.dev/github.com/go-git/go-git/v5) for remote discovery, fetch and commit tree traversal. This keeps Git operations in Go and avoids spawning a Git client for clone or checkout. The host pins v5.19.5. Keep the dependency outside the guest build. Measure preparation separately for cold fetch, unchanged ref, cached commit and offline startup using identical trees and a controlled remote.

Accept HTTPS and SSH only for remote acquisition. Reject embedded secrets, allow SSH usernames, verify TLS and SSH known hosts and never forward credentials across origins. Adapt the service account’s SSH agent and noninteractive HTTPS credential helper to the transports explicitly. Use only host-configured helpers scoped to the requested URL. Disable prompts, redact errors and keep auth material out of boot data. A helper may require an installed host executable. Offline selection must bypass even credential discovery.

Resolve the requested branch, tag (peeling annotated tags), remote HEAD or full commit to an immutable commit. Reject ambiguous short names. Fetch the selected commit, verify identity before publication and fail clearly if the server cannot supply it. Request a shallow fetch when supported. Decode objects in memory without a worktree or persistent object database. Limit the transfer and decoded objects to 64 MiB each and 50,000 objects per pack. Bound fetch time, temporary storage and decoding independently of the final tree size. Cancel on shutdown and clean up on every exit. A moved ref must never label different contents with an earlier commit.

### Produce one filtered archive

Own the SSH connection for the entire go-git upload-pack exchange so cancellation can interrupt negotiation. Limit ref advertisements before decoding and preflight both inflated pack instructions and reconstructed object sizes. Sync cache directories after renaming new records into place.

Keep SSH channel replies in request order during setup. Apply window changes immediately and defer replies until the startup result. Close an overloaded channel after 64 outstanding follow-up replies. Check for queued channel closure before launching a process.

Walk Git tree entries or a rooted local directory without following source links. Exclude Git metadata before serialization. Use a bounded archive of normalized relative names, file modes, contents and safe link targets. Validate the entire tree, including link chains, duplicate paths, parent types and installer membership. Recheck cached bytes and hold the validated snapshot through boot preparation. The operator must trust all selected files, including untracked local files and executable login profiles.

Use a separate private Git cache with 0700 directories and 0600 records and archives. Key by credential-free repository identity and requested ref, distinguishing default HEAD from explicit refs. Bind records to the resolved commit and content digest. Validate owner, permissions and contents before use. Atomically rename one completed record containing the resolved commit, snapshot bytes and a checksum bound to its cache key. Keep older data when bypassing caching. Document clearing the dedicated cache with all users of it stopped.

### Preserve independent image and Git caches

Extend existing OCI pin lookup with distinct tag mappings scoped to repository and platform. Check offline mode before constructing remote clients. Online mutable tags still require registry resolution. Reuse matching read-only hits without writes and warn if the current tag mapping cannot be recorded on a read-only hit. Independent publication avoids a cross-cache transaction and preserves valid updates after partial failure. Pin both revisions for a reproducible pair.

### Reuse the private boot archive

Add the filtered payload as a single private entry outside the image root in the existing anonymous initramfs. This avoids a new device or host mount. Include peak boot and extraction memory, temporary copies, directory entries, blocks and inodes in admission before listening. Revalidate guest configuration and keep the payload inaccessible to login processes until authenticated setup.

Use a VM-owned setup result shared by shell and exec requests. Start once after validation of the first authenticated request. Let waiters detach on channel close without cancelling siblings. Use a short-lived guest helper running with the account credentials inside the guest root to consume the payload over a private descriptor. Apply rooted, no-follow writes and replace regular files by directory entry. Create the installer directory exclusively. Invoke the script by explicit relative file path with closed input and bounded, separate diagnostics. Supervise descendants and reap on cancellation or timeout. Transport loss ends the VM. Keep ordinary command cleanup channel-scoped.

Probe both required interpreters before authentication with the existing bounded command probe. Pass the configured absolute login shell path to account provisioning and login requests alone. Profiles installed later can still fail at login.

## Risks / Trade-offs

- Large histories behind small trees → constrain transfer and resource use and test cancellation before trusting payload limits.
- A mutable ref can change executable code → document trust, pinning and the exposure of source contents to every authenticated guest.
- Offline cache entries can be stale or missing → report which source needs online preparation without exposing credentials.
- Host credential mechanisms differ → exercise noninteractive private HTTPS and SSH fixtures on both supported hosts and document supported mechanisms.

## Migration Plan

Existing configurations require no changes. Prepare mutable tags and Git sources online once with the new service before enabling offline mode. Test a disconnected restart. To roll back, remove the new configuration keys and restore the previous binary. Preserve existing pin records, image archives and host identity. Clear the separate Git cache only when intentionally retiring its contents.
