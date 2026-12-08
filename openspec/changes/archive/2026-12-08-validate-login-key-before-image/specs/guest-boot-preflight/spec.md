## ADDED Requirements

### Requirement: Login-key selection precedes image resolution

With valid kernel and backend inputs the service SHALL validate the login public key before issuing a registry request or publishing a root archive. Guest boot preparation SHALL use that selected key without reopening its pathname.

#### Scenario: Invalid key on cold startup

- **WHEN** the configured key is missing or malformed and the image registry is unavailable
- **THEN** startup reports the login-key setting, makes zero registry requests and does not publish an image or create a host identity

#### Scenario: Key replacement during preparation

- **WHEN** the configured file is replaced after validation while the service prepares the image
- **THEN** the running generation uses the originally selected key for authentication
