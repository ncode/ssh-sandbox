## Why

Each resolved image digest can leave a completed archive in the host cache. The existing recovery instructions address interrupted writes but do not explain how an operator can reclaim space after retiring an image.

## What Changes

The operator guide will describe offline removal of selected retired canonical image archives, including cache discovery, digest identification, service shutdown, identity preservation and the effect of using a pruned image again.

## Capabilities

### Modified Capabilities

- `disposable-ssh-guests` gains the acceptance cases described in this proposal.

## Impact

Document the offline procedure and validate the resulting specification.
