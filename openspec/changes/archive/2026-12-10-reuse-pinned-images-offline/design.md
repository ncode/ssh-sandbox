## Context

A registry outage prevents startup even after a digest-pinned image has been downloaded and flattened. An OCI index digest may identify different manifests on different architectures.

## Goals

Record successful resolution of immutable pins by repository and platform. Reopen the corresponding archive without network access on a warm restart. Resolve mutable tags online on every start.

## Decisions

Associate each verified pin and linux architecture with the selected platform manifest digest after archive publication. Keep the association separate from the archive so pruning actually releases its bytes. Validate the association before constructing a cache path. Route warm hits through normal cache recovery and archive admission. Resolve online on a miss, including older caches without a verified mapping. Concurrent publishers must agree on immutable mappings.

## Risks and trade-offs

A warm pin can operate while credentials or the registry are unavailable. Operators control access through the service account’s local storage. Read-only legacy caches may serve a successfully resolved image online without gaining offline metadata.
