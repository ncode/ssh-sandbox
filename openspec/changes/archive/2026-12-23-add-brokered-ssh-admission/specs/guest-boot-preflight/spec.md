## MODIFIED Requirements

### Requirement: Only one bounded private key enters the boot archive

Host-key loading SHALL accept one parseable private key in a file at most 64 KiB long, allow surrounding whitespace, and in relay mode pass only the validated PEM block to guest preparation. Brokered mode SHALL retain the service signer on the host and put only a fresh guest host private key subject to the same size and format limits in each guest archive.

#### Scenario: Single key

- **WHEN** a valid key has surrounding whitespace
- **THEN** the same signing identity is loaded and only in relay mode does its PEM block enter the guest input

#### Scenario: Unexpected contents

- **WHEN** there is other text, an extra PEM block, or more than 64 KiB
- **THEN** the canonical key is rejected without replacement or logging its contents

#### Scenario: Invalid pending key

- **WHEN** an invalid pending file exists without a canonical key
- **THEN** existing recovery regenerates a valid private candidate

### Requirement: Validate the complete login public-key file

The service SHALL accept precisely one nonblank OpenSSH public-key record per configured file without options, with an optional inline comment and surrounding blank whitespace. It SHALL reject malformed or extra nonblank records on either side before embedding a key or creating a host identity.

#### Scenario: Damaged or extra record

- **WHEN** a valid key has an additional malformed line, standalone comment or second key before or after it
- **THEN** startup reports the public-key configuration error

#### Scenario: Ordinary key file

- **WHEN** a valid key with an inline comment uses LF or CRLF and surrounding blank whitespace
- **THEN** relay mode embeds the same public key and brokered mode retains that key for host verification only

#### Scenario: Options or malformed input

- **WHEN** the single record contains key options or cannot be decoded
- **THEN** startup rejects the key file

### Requirement: Login-key selection precedes image resolution

With valid kernel and backend inputs the service SHALL validate all configured login public keys before issuing a registry request or publishing a root archive. The service SHALL use the selected keys without reopening their paths. Relay mode SHALL embed the selected login key. Brokered mode SHALL embed only the fresh per-worker public key for inner login.

#### Scenario: Invalid key on cold startup

- **WHEN** the configured key is missing or malformed and the image registry is unavailable
- **THEN** startup reports the login-key setting, makes zero registry requests and does not publish an image or create a host identity

#### Scenario: Key replacement during preparation

- **WHEN** the configured file is replaced after validation while the service prepares the image
- **THEN** the running generation uses the originally selected key for authentication

#### Scenario: Invalid additional principal

- **WHEN** a later enrolled key fails validation after the first succeeds
- **THEN** the service rejects the entire configuration before registry or provider access and creates no host identity
