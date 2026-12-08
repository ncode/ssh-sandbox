## Context

The authorized_keys parser can skip malformed records preceding a valid key. A corrupted file can therefore select a later record while the opposite ordering fails.

## Decisions

Treat the configured file as a single public key record. Permit surrounding blank space, CRLF line endings and an inline OpenSSH key comment. Reject embedded record separators, extra nonblank lines (including standalone comments), options and malformed key text. Keep the existing size bound and regular-file descriptor checks.

## Verification

- **Damaged or extra record.** When a valid key has an additional malformed line, standalone comment or second key before or after it, startup reports the public-key configuration error.
- **Ordinary key file.** When a valid key with an inline comment uses LF or CRLF and surrounding blank whitespace, the same public key is embedded.
- **Options or malformed input.** When the single record contains key options or cannot be decoded, startup rejects the key file.
