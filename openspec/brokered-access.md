# Brokered access for disposable SSH guests

Brokered access is experimental and opt-in. The existing relay remains the default. No step grants a guest a workload key, an agent socket, a general network route or the ability to choose its principal. The host authenticates the user, checks access and owns every upstream connection. A workload certificate identifies the broker to its peer. Host events associate that connection with a human or automation principal.

## Delivery sequence

Each row links to an independently tracked change in dependency order. Steps 4 and 5 share the service broker from step 3. See the [acceptance record](access-acceptance.md) for measured results and the [operator runbook](../README.md#broker-acceptance-and-rollback) for deployment checks.

| Step | Change | Depends on | Exit condition | Review findings |
| --- | --- | --- | --- | --- |
| 1 | [Host SSH admission](changes/archive/2026-12-23-add-brokered-ssh-admission/proposal.md) | None | Verified login precedes boot, with independent transport keys and channel parity | 1, 8, 9, 10 |
| 2 | [Access leases](changes/archive/2026-12-23-add-connection-access-leases/proposal.md) | 1 | Local grants expire under failure and leave attributable events | 3, 4, 5, 8, 11 |
| 3 | [Service egress](changes/archive/2026-12-23-add-scoped-service-egress/proposal.md) | 2 | One fixed TLS upstream works while hostile opens cause zero unauthorized dials | 3, 6, 7, 11 |
| 4 | [Host SPIFFE](changes/archive/2026-12-23-add-host-spiffe-egress/proposal.md) | 3 | A real agent rotates credentials without exporting them to guests | 2, 4, 12 |
| 5 | [OpenFGA](changes/archive/2026-12-23-add-openfga-authorization/proposal.md) | 3 | A relationship removal closes active access within the lease bound after visibility | 4, 5, 11 |
| 6 | [Acceptance and rollout](changes/archive/2026-12-28-verify-brokered-access/proposal.md) | 4, 5 | All platform, provider and rollback checks have sanitized evidence | 1–12 |

## Trust boundary

Assume a malicious client, image, installer, repository, concurrent tenant and guest kernel. Trust the host service, its configuration, virtualization boundary, identity and authorization providers, and the selected upstream to enforce its own application permissions. Host compromise is outside this guarantee.

1. Reserve capacity and verify the external SSH signature on the host. A login decision binds one principal to one connection. No successful check means no VM.
2. Start a private worker, verify the pinned guest SSH key and authenticate the inner client. Only the guest login follows readiness. The host can inspect plaintext in this mode.
3. The host rejects activation until it forwards a valid shell or exec request. An honest bootstrap then waits for setup to finish before activating listeners. A compromised guest can report readiness immediately after that request. Every process in that VM can exercise the same authority, including compromised startup scripts. Opening another SSH channel cannot change roles.
4. For each inner service channel, check the exact route against host policy. The host opens TLS or SPIFFE mTLS, relays bytes and renews the login and stream leases separately.
5. On grant loss stop forwarding. On connection loss retire the entire owner. Never authorize a replacement worker using a stale grant. A disconnected terminal alone does not close a multiplexed connection.

## Configuration contract

Merge the access mapping into the existing microvm settings in place of ssh_public_key. All names, reserved documentation addresses and paths are examples. Use dedicated upstreams that can safely accept arbitrary requests from the authorized workload.

```yaml
microvm:
  access:
    sandbox: build
    principals:
      - id: reader
        public_key: /example/reader.pub
    policy:
      static:
        login: [reader]
        connect:
          artifacts: [reader]
    services:
      - id: artifacts
        guest_port: 8443
        address: "192.0.2.10:443"
        tls:
          server_name: artifacts.example.org
          ca_file: /example/roots.pem
```

The account name and UID still come from the existing guest settings. Use case-sensitive aliases matching `^[a-z][a-z0-9-]{0,62}$`. Require a nonempty principal list, unique aliases within each namespace, one raw key per entry and unique canonical public keys. Parse the verified YAML once with duplicate detection. Reject unknown access fields, nulls, invalid types, references to absent entries and ambiguous choices before external work. Require exactly one policy and one transport per service. Omitted services and connect maps mean empty sets. A login-only deployment uses just sandbox, principals and static login. Offline mode and access are mutually exclusive. Startup never silently downgrades access.

To use SPIFFE, add this source under access and replace the selected service's tls block with the peer block below. Omit the source when no route requires it. The operator provisions one local workload registration per broker trust scope.

```yaml
spiffe:
  socket: /example/workload.sock
  client_id: spiffe://example.org/broker
```

```yaml
spiffe:
  peer_id: spiffe://example.org/artifacts
```

To use remote policy, replace the entire policy mapping. Substitute actual store and model IDs during deployment. Service catalog and key enrollment always stay local.

```yaml
policy:
  openfga:
    endpoint: https://authorization.example.org
    store_id: "<store-id>"
    model_id: "<model-id>"
    token_file: /example/authorization.token
```

## Acceptance and residual risk

A lease lasts at most 30 seconds from check dispatch. A negative decision or detected failure cuts access sooner. Provider replication delay precedes that bound. The deadline covers forwarding by the running broker. Bytes already delivered to the network and completed operations cannot be recalled. Emergency containment requires stopping the broker and restricting upstream access. Keep audit records private.

No protocol-level read-only guarantee follows from a connection grant. Exclude generic proxies, privileged management endpoints and services that return reusable credentials. If applications need native guest SVIDs, per-process roles or individually authenticated upstream users, revisit the threat model before adding those features.

For each change run its focused negative tests and existing regressions, review the exact diff, then validate the OpenSpec delta before archiving. Record skipped hardware checks as incomplete. Final acceptance requires the full matrix in step 6.
