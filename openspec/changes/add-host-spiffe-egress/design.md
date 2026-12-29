## Context

A shared host agent sees the broker as its caller. It cannot infer an SSH user from a proxied socket. The [Workload API](https://spiffe.io/docs/latest/spiffe-specs/spiffe_workload_api/) delivers private key material to its X.509 client.

Prerequisites — [add-scoped-service-egress](../archive/2026-12-23-add-scoped-service-egress/proposal.md).

## Goals / Non-Goals

Authenticate the broker workload directly to dedicated upstreams. Exclude guest SVID delivery, delegated signing, dynamic registration, federation and per-user SPIFFE identities.

## Decisions

### Operator contract

Use one configured local Unix endpoint and one exact client SPIFFE ID per daemon. Provision the agent registration for the broker process using trusted workload selectors and the narrowest upstream role. Isolate deployments needing different upstream privileges. Only explicit SPIFFE routes use this source. Require an exact peer ID in the same trust domain and reject mixed DNS and SPIFFE verification settings.

### Source and handshake

Use a maintained Go SPIFFE client in the host build only. Watch full X.509 contexts, validate key pairs, validity intervals, URI identities and matching bundles. Publish immutable generations. Reject missing or duplicate matching SVIDs, malformed updates and empty trust. Require initial readiness within ten seconds before listening. A reported watch failure after startup invalidates SPIFFE access immediately. Reconnect with bounded backoff under service cancellation and require a fresh snapshot.

Build per-dial mutual TLS with the selected client chain and exact SPIFFE peer authorizer. Validate both chains for the intended usage using only current domain roots. Disable session resumption. Register the connection against the captured generation, revalidate after handshake and before releasing data, and track the earliest chain expiry alongside authorization deadlines.

### Live changes

Use full replacement semantics. Keep old streams only while identity remains assigned, both original chains remain trusted and unexpired and leases hold. On trust updates revalidate existing chains or close affected streams conservatively. Close on explicit source failure, identity removal, lost trust or expiry. Cleanup stops watches and timers and drops key references. No key persistence, signing RPC, debug dump or worker inheritance.

## Risks / Trade-offs

A valid credential authenticates the broker to its peer. It conveys no human identity. A silent source partition may be indistinguishable from an idle watch until transport failure or expiry. Configure bounded transport liveness checks and short SVID lifetimes.

## Migration Plan

Provision matching registrations, trust roots and upstream authorization first. Exercise overlapping rotation. For rollback stop affected routes and remove registration after draining. Never downgrade to ordinary TLS automatically.
