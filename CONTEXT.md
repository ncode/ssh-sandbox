# SSH Sandbox

Each SSH connection gets a disposable guest. Sessions sharing that connection share the same home directory.

## Language

**Dotfiles source**:
The Git repository or local directory the operator selects to personalize the guest account.

**Dotfiles snapshot**:
The fixed set of files selected from a dotfiles source for one run of the service. Each guest receives a private copy during setup.

**Dotfiles cache**:
Private host storage for Git dotfiles snapshots retained across service restarts, independent of the image cache.

**Offline mode**:
A service setting that requires locally available images and dotfiles. Cached versions of mutable references may be stale.

**Dotfiles installer**:
An optional script from the dotfiles snapshot that takes responsibility for setting up the guest account’s home directory in place of the default copy.
