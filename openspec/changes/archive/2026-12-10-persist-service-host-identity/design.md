## Context

Clearing rebuildable OCI archives currently discards the SSH server key. A restart can then break strict host-key verification for every client.

## Goals

Keep the host identity in the service account’s persistent application configuration directory. Import the previous identity on first use and preserve its fingerprint through cache eviction.

## Decisions

The current publisher already validates ownership and permissions, recovers pending candidates, serializes first use and synchronizes key publication. Use that protocol in the new directory. While holding its publication lock, look for a canonical or pending legacy identity. Reuse the legacy reader and recovery protocol before copying validated bytes into the destination candidate. Generate a fresh key directly in persistent storage when neither legacy entry exists. Once published, the persistent key is authoritative. Leave the old key available for coordinated rollback. Keep image archives in their existing location.

## Risks and trade-offs

The service account needs writable persistent storage on first use, or a preprovisioned valid identity. Back up the private identity separately from image data. Operators rolling back after cache removal or key rotation must provision the intended fingerprint for older releases.
