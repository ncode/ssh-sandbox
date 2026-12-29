## Context

The static authorizer already owns decision deadlines. A relationship store can supply the same decisions without granting the guest access to policy infrastructure.

Prerequisites — [add-scoped-service-egress](../2026-12-23-add-scoped-service-egress/proposal.md).

## Goals / Non-Goals

Support team inheritance and direct grants. Exclude store writes, policy administration, guest context, dynamic model discovery and local fallback.

## Decisions

### Model contract

Use the following model as the integration fixture. Prefix each resource with its type. Restrict aliases to the shared grammar so the slash separates two unambiguous components.

```text
model
  schema 1.1
type user
type team
  relations
    define member: [user]
type sandbox
  relations
    define can_login: [user, team#member]
type service
  relations
    define can_connect: [user, team#member]
```

Check user:<principal> against sandbox:<sandbox> for login and service:<sandbox>/<service> for connection. For example, grant user:reader membership in team:build and grant team:build#member both relations on the corresponding objects. Removing membership removes inherited access unless another path remains. Keep login renewal independent from stream renewal.

### Check transport

Use the host HTTP client with an explicit HTTPS origin, system trust by default or an explicit dedicated CA bundle, no redirects or environment proxy and an operator-owned bearer token file. Reject credentials in URLs, insecure token permissions and malformed IDs. POST to /stores/{store}/check with authorization_model_id, tuple_key and HIGHER_CONSISTENCY on every check. See [check semantics](https://openfga.dev/docs/getting-started/perform-check) and [consistency](https://openfga.dev/docs/interacting/consistency). Never submit contextual tuples. Require HTTP 200 and a single JSON object with exactly one boolean allowed field, allowing only an optional empty legacy resolution string and rejecting duplicate decisions, oversized responses and trailing data.

Limit response bodies to 16 KiB, header size to 16 KiB, concurrent calls to 32 globally and four service checks per owner. Reserve four global slots for login checks. Queue only within the already bounded admission and stream slots and the two-second budget. Prioritize renewals over new service requests. Disable retries. Cancel on owner loss and close idle connections at shutdown.

## Risks / Trade-offs

Provider failures can terminate healthy shells at renewal. Higher consistency avoids cached allows but cannot promise immediate visibility across a distributed datastore. Measure revocation from visibility and include replication delay in operator guidance.

## Migration Plan

Install the model and tuples out of band and verify sample permits and denials before selecting remote mode. Pin upgrades explicitly and retain the prior model and compatible tuples for rollback. Restart for credential or model changes.
