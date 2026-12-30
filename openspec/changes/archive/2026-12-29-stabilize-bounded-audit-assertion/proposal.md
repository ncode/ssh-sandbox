## Why

`TestBoundedAudit` can report no backpressure after the queue has overflowed. The writer may already have moved the pending drop count into an event when the test reads it.

## What Changes

- Check the cumulative drop count after filling the queue.
- Keep the separate check that a delivered event reports drops.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

None.

## Impact

Only `TestBoundedAudit` changes. Audit delivery, metrics and dependencies stay the same.
