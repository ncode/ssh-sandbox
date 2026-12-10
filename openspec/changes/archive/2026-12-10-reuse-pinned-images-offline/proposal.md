## Why

A registry outage prevents startup even after a digest-pinned image has been downloaded and flattened. An OCI index digest may identify different manifests on different architectures.

## What Changes

Record successful resolution of immutable pins by repository and platform. Reopen the corresponding archive without network access on a warm restart. Resolve mutable tags online on every start.

## Capabilities

### Modified Capabilities

- `oci-layer-index` gains the requirement “Offline reuse of a verified pinned OCI image”.

## Impact

A warm pin can operate while credentials or the registry are unavailable. Operators control access through the service account’s local storage. Read-only legacy caches may serve a successfully resolved image online without gaining offline metadata.
