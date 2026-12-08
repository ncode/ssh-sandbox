## Why

A missing or invalid login key can cause a whole image download and cache publication before startup reports the configuration error. A registry outage can mask the error altogether.

## What Changes

Read and validate the configured public key before contacting the registry. Use the resulting key for the boot archive even if the configured file changes while image preparation is running.

## Capabilities

### Modified Capabilities

- `guest-boot-preflight` adds the requirement “Login-key selection precedes image resolution”.

## Impact

The serve command selects the login key earlier. Initramfs construction receives the validated key. Existing key files and cached host identities remain compatible.
