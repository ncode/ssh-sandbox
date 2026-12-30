## Why

The encrypted relay leaves the host unable to verify who is requesting external authority. A guest that controls its kernel must never be able to assert that another principal logged in.

## What Changes

- Authenticate public keys on the host before VM admission in an explicit access mode.
- Bridge only SSH session channels to an independently authenticated inner SSH connection.
- Separate persistent and disposable keys and preserve legacy relay behavior.

## Capabilities

### New Capabilities

- `brokered-ssh-admission` — Authenticate public keys on the host before VM admission in an explicit access mode.

### Modified Capabilities

- `disposable-ssh-guests` — distinguish client authentication from inner guest login and permit only mediated service streams in access mode.
- `guest-boot-preflight` — retain bounded key validation and separate host enrollment from disposable guest key material.

## Impact

Change cmd/serve.go, host identity storage, internal/microvm admission, boot archive construction and SSH handling. Operators enabling access must enroll a distinct fingerprint.

Prerequisites — None.
See the [delivery sequence](../../../brokered-access.md).
