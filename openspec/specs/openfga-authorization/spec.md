# openfga-authorization Specification

## Purpose
Team membership and service access change independently of daemon deployments. A removed relationship must stop new access and bound existing access.

## Requirements

### Requirement: Pinned relationship decisions

OpenFGA mode SHALL check the host-derived user against can_login on the configured sandbox and can_connect on the specific sandbox-scoped service. Every check SHALL specify the configured store and model and request higher consistency. A service relation alone SHALL never permit login.

#### Scenario: Inherited access

- **WHEN** team membership grants both relationships
- **THEN** login and a matching service succeed under the pinned model

#### Scenario: Scope collision

- **WHEN** the same service alias is granted only in another sandbox
- **THEN** access is denied here even if the user can log in

### Requirement: Remote failure semantics

Remote mode SHALL require authenticated HTTPS, bounded checks and explicit successful allow responses. It SHALL reject mixed static and remote policy and never reuse a previous allow on error.

#### Scenario: Outage or invalid result

- **WHEN** a request times out, is redirected, returns an HTTP error or lacks a valid decision
- **THEN** no new authority is granted and affected renewals fail closed without exposing credentials

#### Scenario: Relationship deletion

- **WHEN** an operator removes membership while a stream is active and the deletion is visible to checks
- **THEN** new attempts fail and active access ends within the 30-second lease bound

### Requirement: Bounded policy traffic

The host SHALL bound concurrent requests and response size, cancel checks with their owner and isolate policy traffic from guest data. It SHALL omit guest-supplied tuples and context.

#### Scenario: Slow provider

- **WHEN** one guest floods opens while responses stall
- **THEN** pending checks remain bounded and cancellation frees capacity without retry storms
