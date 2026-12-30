# Broker acceptance record

The opt-in suite requires both hardware paths. A missing row, failed control, unobserved rotation or failed cleanup blocks acceptance. Repeat after changing the broker, guest bootstrap, provider versions, model or virtualization backend. Keep raw logs and fixture identities private.

## Paired verification on December 29, 2026

Apple silicon and nested ARM64 Linux KVM with Cloud Hypervisor 55.0 ran the same clean implementation candidate and shared attempt before the OpenSpec archive. Both used SPIRE 1.17.0 with two-minute leaves and in-memory OpenFGA 1.23.1. The [offline verifier](../docs/access-acceptance.md) accepted the pair. Keep the candidate and attempt in the private reports.

All 18 required cases passed on each backend, including real leaf rotation, outage and login-loss controls, worker recovery and relay rollback. Both static policy and OpenFGA passed with RAM and ext4 roots. Each of the 16 transport measurements returned 26 bytes over TLS or SPIFFE mutual TLS. The upstreams saw zero TCP accepts for denied requests. All rows passed readiness, audit and teardown checks. The RAM rows verified periodic metrics after renewal. The ext4 rows verified the disabled default.

For OpenFGA, visibility measures the time from the final grant removal request to an independent denial. The remaining columns start at visibility. The longest observed closure was 19.896 seconds against a 30-second limit.

| Backend | Root | Visibility | Last client data | Closure |
| --- | --- | ---: | ---: | ---: |
| macOS ARM64 | RAM | 4.754 ms | 19.877 s | 19.896 s |
| macOS ARM64 | ext4 | 6.034 ms | 19.874 s | 19.892 s |
| Linux ARM64 | RAM | 18.113 ms | 19.840 s | 19.877 s |
| Linux ARM64 | ext4 | 5.578 ms | 19.876 s | 19.893 s |

Separate manual runs on both platforms left their providers running and removed their test stores. Managed runs cleaned up before writing results. Controlled cancellations during provider setup and during an active two-guest row removed the temporary state and produced no reports on either platform.

The broker matrix covers a different set of cases from `make release-check`. The ordinary Linux release and cgroup checks passed without providers. Two ordinary Mac runs encountered an intermittent file lookup failure during guest startup, once in the archive lifetime case and once in kernel generation. The preceding package reproduced this failure. A passing broker report alone does not establish release readiness.

## macOS startup follow-up

The macOS worker retries a constructor once if a metadata lookup reports a bad descriptor for an inherited boot file that remains open. The signed package passed 90 consecutive trials with two simultaneous guest starts per trial. A separate instrumented build passed another 90 trials and observed four successful retries across the kernel, initial RAM disk and root archive. Both ordinary release checks passed after the change, including the Mac archive lifetime and kernel generation cases. These repetitions demonstrate recovery on the test host. The cause of the underlying operating system error remains unknown.

With one guest slot, a test build exercised a second lookup failure, cancellation during retry and expiration of the original boot timeout. Each case released the worker and its private state. A replacement guest then ran a command. The broker matrix also passed on both backends with the updated worker, and the offline verifier accepted the pair.

## Historical manual run

This run predates [paired candidate verification](../docs/access-acceptance.md) and cannot supply either native report.

The December 28, 2026 run used Apple silicon virtualization and nested Linux ARM64 KVM with Cloud Hypervisor 55.0. The workload fixture used SPIRE 1.17.0 with two-minute leaves. The policy fixture used OpenFGA 1.23.1 in memory. Each row covers simultaneous SSH principals, a terminal, command execution and two distinct service transports. Each positive control returned a 26-byte random marker per transport. Denial counts come from upstream TCP accepts between paired positive controls.

| Backend | Root | Policy | TLS | SPIFFE mTLS | Denied dials | Last client data / closure | Teardown |
| --- | --- | --- | --- | --- | ---: | --- | --- |
| macOS ARM64 | RAM | Static | Pass | Pass | 0 | N/A | Pass |
| macOS ARM64 | RAM | OpenFGA | Pass | Pass | 0 | 19.873 s / 19.893 s | Pass |
| macOS ARM64 | ext4 | Static | Pass | Pass | 0 | N/A | Pass |
| macOS ARM64 | ext4 | OpenFGA | Pass | Pass | 0 | 19.859 s / 19.878 s | Pass |
| Linux ARM64 | RAM | Static | Pass | Pass | 0 | N/A | Pass |
| Linux ARM64 | RAM | OpenFGA | Pass | Pass | 0 | 19.878 s / 19.897 s | Pass |
| Linux ARM64 | ext4 | Static | Pass | Pass | 0 | N/A | Pass |
| Linux ARM64 | ext4 | OpenFGA | Pass | Pass | 0 | 19.857 s / 19.877 s | Pass |

Times begin after an independent higher-consistency check observed membership deletion. The test records the final SSH output write and completion of the streaming command after upstream disconnect. The maximum observed closure was 19.897 seconds against a 30-second limit. Replication delay and operations already accepted by an upstream remain outside that guarantee.

Both runs observed real client leaf rotation. Separate synthetic Workload API snapshots tested issuer replacement and disconnect while a reader stalled. Removing service membership left the other route and both shells usable. Interrupting the policy path closed both logins. Removing one login left the other principal connected.

Two isolated test guests claimed readiness before and during setup. Neither could reach a service before the first command request. During setup each could use only its own grant. Each attempt to use the other principal's grant resulted in zero upstream connections. When the first guest disconnected, the second retained its own route and remained unable to use the first. The packaged release excluded the test peer marker.

Both runs passed overload, parent interruption, worker loss, capacity recovery and offline relay rollback with the original host pin. Review the [operator runbook](../README.md#broker-acceptance-and-rollback) before rollout.
