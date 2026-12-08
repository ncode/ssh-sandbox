## Why

The guest replaces the image’s /dev with a private filesystem. Programs expecting /dev/fd or the standard stream aliases cannot open them.

## What Changes

Every guest will expose /dev/fd, /dev/stdin, /dev/stdout and /dev/stderr as aliases to its calling process’s open file descriptors. Setup errors will fail guest initialization before login.

## Capabilities

### Modified Capabilities

- `guest-ssh-sessions` gains the acceptance cases described in this proposal.

## Impact

Create the four guest device links and exercise both real storage modes.
