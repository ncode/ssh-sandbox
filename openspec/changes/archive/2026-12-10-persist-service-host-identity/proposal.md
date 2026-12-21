## Why

Clearing rebuildable OCI archives currently discards the SSH server key. A restart can then break strict host-key verification for every client.

## What Changes

Keep the host identity in the service account’s persistent application configuration directory. Import the previous identity on first use and preserve its fingerprint through cache eviction.

## Capabilities

### Modified Capabilities

- `disposable-ssh-guests` gains the requirement “Persistent service identity across cache eviction”.

## Impact

The service account needs writable persistent storage on first use, or a preprovisioned valid identity. Back up the private identity separately from image data. Operators rolling back after cache removal or key rotation must provision the intended fingerprint for older releases.
