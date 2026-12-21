---
status: proposed
---

# Install dotfiles once after SSH authentication

Guests boot before authentication, so running an installer at boot would let unauthenticated clients trigger it. The first valid authenticated shell or command request starts setup as the unprivileged guest account. The VM owns setup and runs it once. Concurrent requests wait for the same result.

Closing a [session channel](../../openspec/specs/guest-ssh-sessions/spec.md) drops only that waiter, even if it triggered setup. Losing the SSH transport cancels setup and tears down the guest. Success releases all remaining waiters. Failure rejects pending and future shells and commands in that VM without retrying.

## Copy or install

By default, copy the [filtered snapshot](0001-dotfiles-snapshot.md) into the home directory. Replace regular files by replacing the directory entry so other hard links keep their contents. Reject unsafe paths, symlink traversal and file/directory conflicts in both modes.

With `install`, validate before listening that the source-relative path names a regular file in the filtered snapshot, including on cache hits. Reject absolute paths, parent traversal and symlink components. In the guest, create a fresh `~/.dotfiles` and fail setup if that name already exists. Stage only the snapshot there and let the script handle installation. Never fall back to an image-provided file.

Run the selected script as a file with `/bin/sh` from `~/.dotfiles`, using the guest account’s environment and no interactive input. Keep installer output separate from command output. Report failures to authenticated clients without exposing raw installer logs. The installer timeout defaults to 30 seconds and runs once for all waiters. On timeout, terminate the installer and its descendants and discard the guest.

## Login shell readiness

The login shell defaults to `/bin/sh`. Before authentication in either storage mode, run the [bounded readiness probe](../../openspec/specs/disposable-ssh-guests/spec.md) as the guest account for `/bin/sh` and, if different, the configured login shell. Check both output and exit status, clean up probe descendants and fail boot if either probe fails. These probes run before dotfiles setup and cannot verify user profiles. Use the selected shell for login and the account record. Remote commands retain `/bin/sh -c`.

## Proposed configuration

This example assumes the image includes Zsh. Omit `install` for direct copying or omit the entire `dotfiles` block to skip personalization.

```yaml
microvm:
  shell: /bin/zsh
  offline: false
  dotfiles:
    repository: https://example.com/dotfiles.git
    ref: main
    cache: true
    install: install.sh
    timeout: 30s
```
