# scoped-service-egress Specification

## Purpose
A sandbox needs to reach selected services without acquiring arbitrary network connectivity. Guest root can forge every request on the guest side.

## Requirements

### Requirement: Bounded guest interface

An honest bootstrap SHALL bind only configured guest loopback ports for service access after successful setup and before reporting first process success. Even against guest root, the host SHALL reject activation until it forwards the first valid shell or exec request on an authorized login and SHALL require activation and a separate service grant before dialing. Guest readiness SHALL NOT count as independent evidence of setup completion. No guest input SHALL select a destination address, upstream identity or policy.

#### Scenario: Probe or installer

- **WHEN** an honest bootstrap runs a readiness probe or setup script before initial shell startup
- **THEN** no service listener is usable and the bootstrap withholds activation

#### Scenario: Forged readiness

- **WHEN** a hostile guest claims readiness before the host forwards the first valid shell or exec request
- **THEN** the host rejects activation and makes zero upstream dials even for an entitled user
- **AND** after forwarding that request, the host can accept a new readiness claim during setup but still denies every ungranted route

#### Scenario: Port collision

- **WHEN** one configured port is occupied at activation
- **THEN** all partial listeners close, the process start fails and the connection is retired

#### Scenario: Guest forgery

- **WHEN** a guest sends an address, extra bytes, unknown service, oversized selector or service channel before host activation
- **THEN** the request is rejected without dialing

### Requirement: Fixed authenticated upstream

Every accepted stream SHALL reach only its host-configured literal address and port using TLS with the configured server identity and trust roots. The broker SHALL ignore proxy environment settings and never follow redirects, resolve guest names or offer general forwarding.

#### Scenario: Positive route

- **WHEN** an authorized guest connects to a configured port and the upstream proves its identity
- **THEN** bytes flow both ways only on that stream, including response bytes after client write EOF

#### Scenario: Untrusted endpoint

- **WHEN** server identity or chain validation fails
- **THEN** no application data is sent and no plaintext retry occurs

### Requirement: Resource isolation

The broker SHALL limit each connection to 16 concurrent pending plus active service streams and 32 opens per second with burst 32. It SHALL bound queues, handshake time and buffers and close both ends on cancellation independently of guest cooperation.

#### Scenario: Saturation

- **WHEN** a guest holds 16 opens or exceeds its rate budget
- **THEN** further requests are rejected before authorization or dial and another worker remains usable

#### Scenario: Blocked stream

- **WHEN** either side stops reading and the owner disconnects
- **THEN** pending operations and both endpoints are released within five seconds without waiting for input
