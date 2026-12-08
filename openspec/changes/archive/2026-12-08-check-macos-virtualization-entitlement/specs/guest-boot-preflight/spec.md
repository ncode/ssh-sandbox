## ADDED Requirements

### Requirement: macOS service validates its effective virtualization entitlement

On Apple silicon the service SHALL verify the running process has the boolean com.apple.security.virtualization entitlement set to true before resolving an image or listening. Failure SHALL identify the entitlement and the signing remedy.

#### Scenario: Re-signed executable

- **WHEN** an otherwise valid package has been signed without the virtualization entitlement and starts with a compatible kernel
- **THEN** startup fails with a signing diagnostic before any registry request or listener announcement

#### Scenario: Normal package

- **WHEN** the same service is signed with the required entitlement
- **THEN** it can proceed to image resolution and boot a guest on a supported Mac
