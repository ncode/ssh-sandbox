## ADDED Requirements

### Requirement: Validate the complete login public-key file

The service SHALL accept precisely one nonblank OpenSSH public-key record without options, with an optional inline comment and surrounding blank whitespace. It SHALL reject malformed or extra nonblank records on either side before embedding a key or creating a host identity.

#### Scenario: Damaged or extra record

- **WHEN** a valid key has an additional malformed line, standalone comment or second key before or after it
- **THEN** startup reports the public-key configuration error

#### Scenario: Ordinary key file

- **WHEN** a valid key with an inline comment uses LF or CRLF and surrounding blank whitespace
- **THEN** the same public key is embedded

#### Scenario: Options or malformed input

- **WHEN** the single record contains key options or cannot be decoded
- **THEN** startup rejects the key file
