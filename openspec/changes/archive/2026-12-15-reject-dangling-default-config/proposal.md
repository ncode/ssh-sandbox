## Why

A missing symlink target can make a service start with obsolete settings during upgrades. Operators need a diagnostic at the preferred path before an old image or login key can take effect.

## What Changes

Stop default discovery on a dangling link. Keep supported format order, explicit selection and fallback for genuinely absent files.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `service-lifecycle` must distinguish an absent entry from a broken preferred link.

## Impact

Only implicit service configuration discovery changes. Repair or remove stale links to resume startup. No new flags or file formats.
