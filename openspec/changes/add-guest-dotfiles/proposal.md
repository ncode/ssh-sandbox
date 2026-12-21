## Why

Every new connection starts with a fresh home. Operators need a repeatable way to provide personal tools and settings without rebuilding the image, granting guests network access or requiring a registry during disconnected restarts.

## What Changes

- Prepare one dotfiles snapshot per service run from an operator-selected local directory or public or private Git repository using go-git on the host. Cache Git snapshots privately by default with an opt-out.
- Copy files or run an explicit unprivileged installer once per guest after authentication. Share the result across multiplexed channels.
- Allow an independent login shell while retaining the existing remote command interpreter.
- Add opt-in offline startup for both Git snapshots and OCI images, including previously verified mutable tags. Existing configurations retain online tag resolution and skip dotfiles.

## Capabilities

### New Capabilities

- `guest-dotfiles` covers source selection, snapshot preparation, trust, storage admission, cache privacy and authenticated installation.

### Modified Capabilities

- `disposable-ssh-guests` adds independent login shell selection and extends readiness to both interpreters.
- `oci-layer-index` allows offline reuse of verified tag mappings while preserving online behavior for tags and cached pins.

## Impact

Host configuration, dependencies, cache publication, resource sizing, worker boot data, guest account provisioning, SSH request handling, operator documentation and both VM backends need coverage. The service account gains access to the selected source. Every authenticated guest can read the delivered files. Mutable sources may change executable login code on restart.
