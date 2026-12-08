## Context

Help and shell completion inherit service configuration discovery. A new installation therefore cannot generate completions or inspect serve through the help command.

## Decisions

Attach configuration initialization directly to the public serve command. The worker continues to inherit boot inputs from its parent. Use subprocess tests against an isolated empty home so the user’s real configuration cannot affect results.

## Verification

- **Fresh install.** When a user invokes help serve or generates shell completions with no default configuration, each command succeeds and emits its requested content.
- **Broken explicit file.** When a help or completion invocation specifies a malformed service config, the informational command still succeeds.
- **Service invocation.** When serve selects an absent or malformed config or the private worker is started, serve retains its failing diagnostic and the worker uses its inherited inputs.
