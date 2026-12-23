## Context

One connection can outlive individual terminals and multiplex many processes. The host needs a single authority record covering boot, setup, idle periods and service traffic.

Prerequisites — [add-brokered-ssh-admission](../archive/2026-12-23-add-brokered-ssh-admission/proposal.md).

## Goals / Non-Goals

Separate human access from workload credentials. Keep static policy immutable for a process lifetime. Exclude hot reload and per-process grants.

## Decisions

### Decision inputs and state

Create a random 128-bit connection identifier after verification. Bind it to the principal alias, configured sandbox, exact worker handle and cancellation context. Do not use a CID, guest hostname or reusable slot number as a lookup key. Pass a typed login or connect decision with these trusted fields to the selected authorizer. A connect decision also references a validated service definition. Reject policy entries outside the catalog at startup. Do not create an egress-capable route until the transport change lands.

State progresses from verified to login allowed, booting, active and closed. Start login renewal before boot. Closing is terminal and invalidates outstanding callbacks. Authorize a fresh stream before dialing and recheck ownership and deadlines after every blocking operation. A channel ending alone does not retire the connection.

### Expiry and failure

Use a monotonic 30-second deadline from check dispatch with renewal at 20 seconds and a two-second check timeout including queue time. Serialize renewals per grant. Install replacement deadlines only on a matching live generation before prior expiry. Reject stale allows even when a slot is reused. Keep expiry independent of the provider and data pumps. On wake from host suspension, check elapsed wall time as well before resuming I/O. Backward clock anomalies invalidate outstanding grants.

Cancel pending dials and close owned network sockets before waiting on SSH cleanup. Expired streams cannot enqueue further data. If a channel close blocks, detach it from upstream authority and charge it to the existing limit until reaped. Bound teardown via transport shutdown. No provider retry on failure. Losing login ends the worker. Losing a service affects just that stream.

### Audit

Emit structured events from host state using an allowlist and finite reason codes. Use a process-local policy generation for static records and model identifier for remote checks. Bound the queue at 256 records, count drops and emit the aggregate when draining resumes. Never serialize remote errors or guest strings. Retain the mapping between aliases and actual users outside logs.

## Risks / Trade-offs

Revocation bounds new forwarding. Already buffered bytes, performed operations and credentials returned by an application cannot be recalled. Static policy edits require process replacement. Audit delivery is best effort during sink failure.

## Migration Plan

Start with login-only policy. To urgently remove a static grant stop the serving process and verify all workers have exited before restarting with revised rules.
