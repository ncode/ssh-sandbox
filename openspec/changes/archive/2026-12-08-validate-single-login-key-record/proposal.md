## Why

The authorized_keys parser can skip malformed records preceding a valid key. A corrupted file can therefore select a later record while the opposite ordering fails.

## What Changes

The service will accept precisely one nonblank OpenSSH public-key record without options, with an optional inline comment and surrounding blank whitespace. It will reject malformed or extra nonblank records on either side before embedding a key or creating a host identity.

## Capabilities

### Modified Capabilities

- `guest-boot-preflight` gains the acceptance cases described in this proposal.

## Impact

Validate the complete bounded input and run the public-key tests.
