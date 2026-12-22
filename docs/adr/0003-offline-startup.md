---
status: proposed
---

# Use one offline setting for images and dotfiles

An air-gapped restart requires both the OCI image and any Git dotfiles to be available locally. With `microvm.offline: true`, startup makes no registry or Git network requests. The default is `false`, so an online refresh failure still stops startup.

## Online refresh

Resolve mutable OCI tags through the registry on every online startup. Check Git branches, tags and the default branch upstream and reuse unchanged snapshots. A valid cached OCI digest pin with its resolution record and archive still starts without registry access. A valid cached exact Git commit can likewise skip the remote check.

Record the selected image digest by repository, requested tag or digest, and platform. Keep [read-only cache hits](../../openspec/specs/oci-layer-index/spec.md) free of writes. If a tag resolves online to an already cached valid archive but the cache is read-only and lacks the current mapping, allow that online start and warn that offline resolution has not been updated. Never infer a tag from an archive alone.

## Offline selection

The [OCI requirement](../../openspec/specs/oci-layer-index/spec.md#requirement-offline-reuse-of-a-verified-pinned-oci-image) and its “Tag or unverified platform” scenario retain online resolution by default. Only explicit offline mode changes this behavior, allowing verified cached tags and failing locally on missing or unverified mappings.

Use the last recorded image matching the repository, requested tag or digest, and platform. Require a valid resolution record and its validated archive.

Use the last successful Git snapshot matching the repository and requested ref. Reject offline Git configuration with `microvm.dotfiles.cache: false`. Local directories remain usable without a cache.

Offline startup accepts stale mutable references but fails if any required record or content is missing or invalid. Never fall back to another repository, ref or platform.

## Independent publication

Publish each cache mapping atomically only after its content passes validation. A failed refresh preserves the previous successful entry for that source. The caches advance independently, so a successful image refresh followed by a failed Git fetch can yield a newer image with older dotfiles on the next offline startup. Pin both the image digest and the Git commit when the pair must be reproducible.
