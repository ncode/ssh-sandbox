# connection-access-leases Specification

## Purpose
Authentication identifies a caller but says nothing about service entitlement or how long that entitlement survives. A stale decision must have a finite lifetime even during a provider outage.

## Requirements

### Requirement: Exact grant scope

The host SHALL require an explicit login grant before boot and an independent principal and service grant on every stream open. Static policy SHALL reject unknown references and wildcard grants. All SSH channels on one connection SHALL share one principal and cancellation lifetime.

#### Scenario: Login only

- **WHEN** an admitted principal requests a configured service without a service grant
- **THEN** no upstream dial occurs and the shell remains usable

#### Scenario: Wrong connection

- **WHEN** a guest claims an authorized sibling’s ID or a retired worker's slot
- **THEN** the host applies only its own live binding and never transfers a grant

#### Scenario: New stream

- **WHEN** a second stream requests the same service
- **THEN** it gets an independent decision even if the first stream remains authorized

### Requirement: Bounded renewal and cancellation

Each positive decision SHALL expire no later than 30 seconds from check start. The host SHALL renew active login and stream decisions before expiry, stop forwarding on denial, error or expiry, and reject late results. Lost login, disconnect, shutdown or worker exit SHALL cancel all subordinate work. Loss of one service grant SHALL spare unrelated grants.

#### Scenario: Provider stalls

- **WHEN** a renewal hangs or a previous allow arrives after cancellation
- **THEN** the affected transport closes by its deadline and no stale result reopens it

#### Scenario: Login revoked

- **WHEN** login renewal denies during boot, setup or active service traffic
- **THEN** the VM attempt and all dials and streams are cancelled even under backpressure

#### Scenario: Partial revocation

- **WHEN** one service loses access while another remains authorized
- **THEN** only the affected streams close and the shell survives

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
