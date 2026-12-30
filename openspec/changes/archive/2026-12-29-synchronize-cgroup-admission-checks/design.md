## Context

The server closes the client during teardown and releases the connection slot after the handler returns. A trace of the failing test showed a second connection refused for capacity before it reached the gate. Socket closure and slot release can therefore occur in separate scheduling intervals.

## Goals / Non-Goals

Exercise both RAM and ext4 rejection paths, preserve the single-slot constraint and prove recovery on the same listener. Leave the production lifecycle and its deadlines unchanged.

## Decisions

- Run each change to the memory ceiling or mount layout in a separate subtest. Give each prepared case its own service log and gate state. A fixed delay between two negative checks would still depend on scheduling.
- Require the expected diagnostic and a clean rejection before restoring capacity. A socket timeout or a previous worker's state cannot establish rejection.
- Use the existing replacement dial for the expected successful connection. It has a deadline, preserves the SSH banner and rejects partial banners. Authenticate the connection and check the backend launch count.

## Risks / Trade-offs

- Independent cases add one guest boot per storage mode when mount checks are enabled. Reuse the image and instrumented build across subtests.
- Retrying a failed login could obscure an unrelated failure. Keep authentication outside the replacement dial and preserve the original rejection assertions.
