## Context

`newBroker` in `internal/microvm/broker.go` selects a random revision for both policy modes. Every caller of `broker.record` already inherits it. `NewOpenFGA` validates the model ID at enrollment and the Check encoder uses that stored value throughout the broker lifetime. A test that constructs a broker with a hand-written revision misses the difference.

## Goals / Non-Goals

**Goals**

- Make a private event attributable to the policy selected for that broker, including before a provider can respond.
- Preserve the existing connection correlation, bounded delivery and behavior of old JSON readers.

**Non-Goals**

- Reconstruct past tuples, version trust material, identify a server process, or add durable audit storage.
- Expand guest, client, public report or metrics output with provider identifiers.

## Decisions

### Select the revision once when constructing the broker

Use the remote client's validated model string when present. Generate the existing random value for a static broker. Leave connection IDs independent. This matches the single immutable policy loaded for the broker and covers events from admission through teardown without changing call sites. Computing the value from each provider response would leave failed or unattempted checks unattributed. Fetching the latest model could disagree with the actual pin.

### Keep the current field and destination

Reuse `Revision` in the existing event encoder. A second field would give consumers two potentially different answers. The broker supplies the sandbox and the deployed configuration identifies the provider and store. Keep that mapping outside the log. Only a verified handshake supplies a principal and connection ID. An authentication failure with a revision says which policy was configured and makes no claim that a Check ran.

### Test through production construction

Use an in-memory sink and the existing recording HTTPS test fixture. Compare decoded revisions to the model observed in the actual request body, including a failed response. Exercise multiple owners, a fresh static broker, a remote restart with the same pin and a new pin. Synchronize on the writer finishing before reading output. Use deterministic failure cases for the bounded sink. The real-provider matrix in the third change will compare locally and report a boolean only.

## Risks / Trade-offs

- A model ID can identify a deployment → keep audit output private and exclude the value from exported results.
- Relationship edits leave the ID unchanged → retain provider change history separately when exact past decisions matter.
- Mixed versions have different remote semantics → use deployment version and rollout time when interpreting old events. Avoid guessing the policy mode from the format of a revision.

## Migration Plan

Update the audit glossary and any consumer using revisions as process IDs. Restart a canary with its existing configuration, compare a remote event with the configured model and confirm a static restart changes generation. Roll back by restoring the prior binary and restarting. Mark the interval where remote revisions again identify startup generations. No policy or stored data migration is needed.
