## MODIFIED Requirements

### Requirement: Decision evidence

The host SHALL emit bounded structured events for verified login, authorization outcomes, renewals, stream start and end and teardown, with time, connection ID, principal alias, configured service where applicable, policy revision, reason code and outcome. It SHALL exclude payloads, untrusted raw fields and credentials. It SHALL populate connection and principal fields only after successful authentication. Every event SHALL carry the broker's policy revision in the existing `Revision` field. For static policy this SHALL be an opaque generation chosen once per broker startup. For OpenFGA it SHALL be the exact configured authorization model ID used for checks, including when a check fails or an event needs no check.

#### Scenario: Untrusted failure

- **WHEN** a provider returns a diagnostic containing token material or a guest supplies control characters
- **THEN** events remain parseable and contain only approved fields

#### Scenario: Audit pressure

- **WHEN** the event sink stops draining
- **THEN** cleanup and lease expiry still run, memory stays bounded and dropped event counts are observable

#### Scenario: Static generation

- **WHEN** two connections use the same static broker and a replacement broker starts with identical grants
- **THEN** the first two connections share one nonempty revision, retain distinct connection IDs and the replacement uses a fresh revision

#### Scenario: Remote decision lifecycle

- **WHEN** an OpenFGA broker records a verified login, login and service grants, stream open and close, renewals and teardown
- **THEN** all revisions match the authorization model ID sent on every Check, including records for policy denials, timeouts and provider errors

#### Scenario: Restart and policy changes

- **WHEN** relationships change under the same model or the broker restarts with that model
- **THEN** the revision remains the same even if the decision changes
- **AND** a replacement broker pinned to a different model emits that model's ID from its first event

#### Scenario: Authentication fails before a decision

- **WHEN** the broker records a failed SSH handshake before verifying the principal
- **THEN** the record identifies the configured revision, leaves principal and connection empty and triggers no policy request
