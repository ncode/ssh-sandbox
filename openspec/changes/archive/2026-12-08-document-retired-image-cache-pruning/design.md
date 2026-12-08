## Context

Each resolved image digest can leave a completed archive in the host cache. The existing recovery instructions address interrupted writes but do not explain how an operator can reclaim space after retiring an image.

## Decisions

Document how to locate the service account’s cache under macOS and Linux, recognize a completed digest-named archive, select retired images using resolved platform digests, and remove only a confirmed archive with publishers stopped. Document re-fetch and rebuild expectations and the identity and coordination files to preserve.

## Verification

- **Select a retired image.** When an operator needs to reclaim disk space after a deployment, the guide identifies the cache under the service account on each supported OS and tells the operator to retain current and rollback image digests.
- **Prune and resume.** When the operator has stopped users of the shared cache and selected a retired completed archive, the guide identifies the individual file to remove, preserves SSH identity, lock and recovery entries, and explains how startup rebuilds a missing archive.
