---
status: proposed
---

# Prepare dotfiles once at service startup

Guests have no external network access or host directory mounts, so the host prepares one snapshot at service startup. Each guest receives a private copy [after authentication](0002-guest-dotfiles-installation.md). Changes take effect on the next successful refresh.

Under `microvm.dotfiles`, configure exactly one of `repository` or `directory`. Read local directories afresh at startup without a persistent cache. HTTPS and SSH fetches use existing host Git credentials. Keep those credentials out of configuration, snapshots, cache keys and diagnostics. A failed fetch stops startup.

## Trust and snapshot contents

Only select a source whose contents every authenticated guest may read and execute. A local checkout can contain untracked secrets. Even without an installer, a login profile can execute code as the guest account. A branch, tag or default branch delegates that choice to upstream maintainers on each online restart. Pin a reviewed commit for reproducible contents.

The optional Git `ref` selects a branch, tag or commit and defaults to the repository’s default branch. Exclude every `.git` file and directory at any depth from both sources before caching or guest delivery. Direct copying and installer staging use this same filtered snapshot. Skip Git submodule entries and do not fetch Git LFS objects. Local directories include files in populated submodules, subject to the same metadata filter.

Limit each snapshot to 32 MiB uncompressed and 10,000 entries. Preserve executable permissions and relative symlinks that resolve within the filtered snapshot. Reject absolute or escaping links, special files and privileged permission bits. Validate fresh and cached snapshots before use.

## Private Git cache

Git caching defaults to enabled. With `cache: false`, bypass persistent reads and writes, keep the snapshot only for the current run and leave older entries untouched. Follow the [refresh and offline rules](0003-offline-startup.md).

Keep Git snapshots and their records in a dedicated service-account-owned cache tree separate from OCI archives. Use owner-only directories (0700) and data files (0600), storing executable bits as snapshot metadata. Reject symlinks, foreign ownership and unsafe permissions on cache storage. Remove temporary fetch data after preparation, including on failure.

Cached data survives shutdown. To clear it, stop all services sharing the cache and remove only the dedicated dotfiles cache tree. The next Git startup with caching enabled must be online to repopulate it.

## Capacity before listening

Include the snapshot in [guest filesystem admission](../../openspec/specs/guest-root-filesystem/spec.md) before accepting connections. Budget peak guest memory for delivery and copying, including the RAM-backed root when selected. Account for data blocks, directory overhead, inodes and staging paths in the target filesystem, including temporary copies that coexist. Reject insufficient capacity with a diagnostic even when the snapshot meets both limits. Extra files created by an installer remain subject to the guest’s available space.
