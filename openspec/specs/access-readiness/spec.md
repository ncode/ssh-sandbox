# access-readiness Specification

## Purpose
Let an operator verify a specific access configuration and expected policy decisions on the serving host before opening an SSH listener.

## Requirements

### Requirement: Explicit access expectations

The host SHALL support `check-access` with the existing configuration selection, a required `--principal` and `--expect-login allow|deny`. It SHALL accept `--service` and `--expect-connect allow|deny` only together and only with an expected login allow. It SHALL validate the same access configuration, local enrollment, policy, trust material and offline and relay conflicts as serving. Only enrolled principal aliases and configured service aliases SHALL be accepted. Invalid input SHALL stop before any provider request.

#### Scenario: Login only

- **WHEN** an enrolled principal has an explicit static login grant and the operator expects login allow with no service
- **THEN** the command evaluates login only and succeeds without contacting a policy provider

#### Scenario: Invalid request

- **WHEN** a principal or service is unknown, expectations are missing or inconsistent, or a decision value is invalid
- **THEN** the command fails locally without querying identity or policy providers

#### Scenario: Invalid deployment

- **WHEN** the selected configuration is relay-only, offline, ambiguous, or has invalid access fields, key enrollment, token permissions or trust material
- **THEN** the command reports a local configuration failure and performs no live check

### Requirement: Bounded provider checks

The host SHALL require exactly one usable matching X.509 workload identity within ten seconds whenever the configuration uses SPIFFE. It SHALL skip that probe when SPIFFE is absent. It SHALL check login first and evaluate a requested service only after an expected and observed login allow. Each decision SHALL use the serving policy and a two-second budget including queueing. Remote checks SHALL use the configured store, pinned model, higher consistency and check-only credentials. Live probes together SHALL have a fifteen-second deadline and honor cancellation.

#### Scenario: Allowed login with denied service

- **WHEN** the operator expects login allow and service deny and both match the pinned provider's explicit decisions
- **THEN** the command succeeds after one login Check on the configured sandbox and one connect Check on its scoped service

#### Scenario: Expected or unexpected login denial

- **WHEN** policy explicitly denies login
- **THEN** the command skips the service check and succeeds only when login denial was requested and all other required checks passed

#### Scenario: Identity unavailable

- **WHEN** no usable matching identity arrives in time or the selected identity is unavailable at completion
- **THEN** the command fails even for an expected denial and cancels outstanding work

#### Scenario: Policy failure during a negative check

- **WHEN** a request times out, is cancelled, fails authentication, selects an unavailable model or yields an invalid response
- **THEN** the command returns failure without interpreting the error as denial, retrying the decision or falling back to another policy

### Requirement: Isolated and reportable preflight

The command SHALL return zero only when all required probes and comparisons succeed. For each completed invocation it SHALL emit one versioned JSON result on standard output with bounded statuses for configuration, workload, login, connect and overall outcome. It SHALL distinguish a mismatch, a skipped step and a provider failure. Diagnostics SHALL exclude input values, identifiers, paths, credentials and provider text. The command SHALL release its provider resources on every exit and SHALL create no authority or persistent service state.

#### Scenario: Standalone invocation

- **WHEN** a host with valid access inputs lacks a guest image, kernel and virtualization backend
- **THEN** the check can complete without preparing a guest or dotfiles, writing host keys, listening, dialing service upstreams, mutating policy, issuing leases or emitting grant events

#### Scenario: Mismatch or interruption

- **WHEN** a requested allow receives a denial, a requested denial receives an allow, or an active probe is cancelled
- **THEN** the command returns nonzero with a sanitized result, closes the workload watch and ends any policy request

#### Scenario: Subsequent admission

- **WHEN** a successful preflight is followed by a policy change
- **THEN** the next real login uses a fresh decision and cannot reuse the preflight result
