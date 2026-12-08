## Context

The guest replaces the image’s /dev with a private filesystem. Programs expecting /dev/fd or the standard stream aliases cannot open them.

## Decisions

During boot, create conventional symbolic links inside the fresh guest /dev pointing at the calling process’s procfs descriptors. Use the existing guest proc mount and propagate setup errors before opening SSH. The SSH server creates non-PTY pipes before dropping privileges. Assign each pipe inode to the login UID and GID before starting the command so the child can reopen it through procfs. Close the parent input writer at direct command exit to wake a blocked relay. Verify through a non-PTY shell using a new fd and all three standard paths in each root mode.

## Verification

- **User-opened descriptor.** When a non-root user opens a file on descriptor 3 in an ext4 or RAM guest, reading /dev/fd/3 yields that file’s contents.
- **Standard streams.** When a non-PTY command uses the standard input, output and error aliases in either root mode, the command receives its SSH input and delivers distinguishable expected bytes on stdout and stderr.
