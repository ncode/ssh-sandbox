## Context

The guest sets the kernel hostname before extraction. Image files can disagree with it. The account setup already validates the guest etc directory and replaces bounded regular files.

## Goals / Non-Goals

Make local IPv4 lookups work in each writable root. Keep IPv6 aliases and existing networking isolation. External name services remain outside scope.

## Decisions

Share the rooted file replacement path with account provisioning. Create new inodes before login so image hard links cannot redirect writes. Generate one IPv4 record per managed name. Remove those names case-insensitively from existing IPv4 records while retaining other aliases, comments and IPv6 lines. Use the existing kernel argument as the single source of truth.

## Risks / Trade-offs

Images using special files at these paths will fail early. The same 1 MiB input bound as account records keeps bootstrap memory bounded. Rollback requires restarting with the previous bootstrap because each root is disposable.
