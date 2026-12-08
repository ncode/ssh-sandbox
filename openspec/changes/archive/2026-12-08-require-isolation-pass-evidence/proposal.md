## Why

A successful parent test can hide a filtered or skipped isolation subtest. A release must demonstrate that separate SSH connections actually get separate writable roots.

## What Changes

Native release acceptance will require a passing writable-root-isolation child for both ext4 and RAM from the selected microVM package, in addition to kernel preflight, suite and mode passes and a successful test process.

## Capabilities

### Modified Capabilities

- `release-build` gains the acceptance cases described in this proposal.

## Impact

Update the acceptance runner and release instructions and verify packaging checks.
