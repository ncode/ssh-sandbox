## Context

The chroot replaces the image device directory. Python shared-memory allocation and other POSIX shared-memory workloads fail because the expected directory is absent.

## Decisions

Mount a dedicated tmpfs at /dev/shm after preparing the guest device filesystem. Give the mount root mode 01777 and a 64 MiB limit, with nodev, nosuid and noexec. Linux allocates pages on demand. A dedicated mount keeps the 1 MiB device directory limit independent of application data.

## Operational considerations

Shared pages consume the guest's assigned RAM. The limit caps filesystem use and does not reserve 64 MiB at startup. Each VM creates its own mount and destroys it at teardown.

## Verification

Cover non-root object creation, visibility, cleanup, mount mode and capacity in packaged guest tests. Verify the behavior and separation across two real VMs in both storage modes.
