## Why

Help and shell completion inherit service configuration discovery. A new installation therefore cannot generate completions or inspect serve through the help command.

## What Changes

Service configuration will be loaded by the public serve command. Help, shell completion generation and the private worker will operate independently of service configuration.

## Capabilities

### Modified Capabilities

- `service-lifecycle` gains the acceptance cases described in this proposal.

## Impact

Narrow configuration loading to serve and verify existing service and worker diagnostics.
