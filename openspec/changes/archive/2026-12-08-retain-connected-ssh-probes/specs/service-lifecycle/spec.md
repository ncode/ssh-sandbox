## ADDED Requirements

### Requirement: Keep an established SSH probe through the boot deadline

An established SSH readiness probe SHALL retain its connection while awaiting the identification prefix through the remaining boot budget. It SHALL preserve buffered bytes for relay, retry a closed or invalid endpoint while time remains, and promptly stop when the worker exits or the boot context ends.

#### Scenario: Slow healthy endpoint

- **WHEN** a connected endpoint sends its banner after one second within a two-second boot budget
- **THEN** the original connection becomes ready and the relay reads the complete banner exactly once

#### Scenario: Early close

- **WHEN** an endpoint closes without a valid prefix and the next endpoint is ready
- **THEN** the service retries and relays the replacement connection

#### Scenario: Silent endpoint

- **WHEN** a connected endpoint stays silent until cancellation, worker exit, or the boot deadline
- **THEN** the service closes the probe and returns the corresponding cause
