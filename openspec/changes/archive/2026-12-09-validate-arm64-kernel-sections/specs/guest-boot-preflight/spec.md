## ADDED Requirements

### Requirement: ARM64 file-backed kernel sections

For an EFI-stub ARM64 Image, startup SHALL reject an unreadable or malformed PE section table and any nonempty raw section extending past the pinned file before registry access or listener creation.

#### Scenario: Interrupted download

- **WHEN** the PE headers survive but a declared raw section ends beyond EOF
- **THEN** startup reports the kernel setting and a section error and makes zero registry requests

#### Scenario: Memory-only tail

- **WHEN** all declared raw bytes are present and a section has additional virtual space
- **THEN** preflight accepts the file extents

#### Scenario: Legacy Image

- **WHEN** an otherwise supported ARM64 Image has no EFI stub
- **THEN** the existing Linux header and payload checks apply
