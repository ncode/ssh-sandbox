## ADDED Requirements

### Requirement: Allow CLI discovery before configuration

Service configuration SHALL be loaded by the public serve command. Help, shell completion generation and the private worker SHALL operate independently of service configuration.

#### Scenario: Fresh install

- **WHEN** a user invokes help serve or generates shell completions with no default configuration
- **THEN** each command succeeds and emits its requested content

#### Scenario: Broken explicit file

- **WHEN** a help or completion invocation specifies a malformed service config
- **THEN** the informational command still succeeds

#### Scenario: Service invocation

- **WHEN** serve selects an absent or malformed config or the private worker is started
- **THEN** serve retains its failing diagnostic and the worker uses its inherited inputs
