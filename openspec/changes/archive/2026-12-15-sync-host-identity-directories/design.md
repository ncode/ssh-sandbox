## Context

The existing publication lock protects the candidate, recovery entry and canonical rename. Synchronizing the leaf directory persists its contents. Its own entry belongs to its parent.

## Goals / Non-Goals

Cover the cold path for both imports and key generation. Avoid changing the lock protocol, legacy cache or warm reads.

## Decisions

After creating and validating the private directory, check for a canonical key. On a miss, flush the configuration directory and its parent chain within the service home before entering publication. Retrying after a failed flush must work even when the directories remain. Use the same injectable file synchronization operation as existing publication tests.

## Risks / Trade-offs

A cold initialization can now fail on filesystems without directory synchronization. Propagate the path and cause. Test barrier order and failure injection instead of relying on destructive power interruption.
