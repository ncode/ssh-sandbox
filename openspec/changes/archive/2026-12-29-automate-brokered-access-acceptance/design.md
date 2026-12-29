## Context

`make test-access` builds the service and `scripts/test-vm.py --access` checks named Go test passes. The harness still needs a ready Workload API socket, HTTPS policy origin, issuer and administrative token file. `newFixtureStore` uses that file to create the store and also places it in the broker configuration. `launchService` inherits the test environment. The current report combines both transports' expected lengths in one string. The existing per-service counters, client output timestamps and direct policy reads provide stronger evidence than this summary exposes.

## Goals / Non-Goals

**Goals**

- Turn a clean candidate, pinned inputs and a capable native host into one repeatable, locally verified result.
- Exercise the actual packaged clients with effective check-only access, collect independent evidence and pair results offline.
- Reuse the current guest matrix, release build, real providers and failure controls.

**Non-Goals**

- Provision production infrastructure, add provider administration to the product, change the shipped model or install a persistent test service.
- Treat provider simulations, ordinary hosted Mac build jobs or past results as current hardware evidence.
- Establish production provider role configuration or attest a host against a malicious operator.

## Decisions

### Expose one additional native run and one offline check

| Entry point | Inputs and outcome |
| --- | --- |
| `make test-access` | Existing isolated fixtures. Keep existing input names. Apply the same broker credential separation and matrix assertions. Useful for development. |
| `make verify-access` | The existing `VM_KERNEL`, `VM_KERNEL_SHA256` and `VM_IMAGE` inputs plus `ACCESS_BUNDLE`, `ACCESS_CANDIDATE`, `ACCESS_ATTEMPT` and a fresh `ACCESS_REPORT` path. Prepare providers, run the same suite, clean up, then write one backend report. |
| `make check-access-reports` | `ACCESS_CANDIDATE`, `ACCESS_ATTEMPT`, `ACCESS_LINUX_REPORT` and `ACCESS_MAC_REPORT`. Validate locally and return success only for a complete pair. |

Use the current Python runner and standard library for orchestration and report checking. Keep Go observations in the hardware tests. Require a clean source revision and build the native binary once into private staging via the existing Make target. Verify the signed package on macOS. Reuse the `release-check` kernel copy and SHA-256 verification and digest-pinned image rules. Record the input image digest separately from the generated test image. Reject cross-builds, missing virtualization, incompatible architecture, missing fixture interface, unverified inputs, an existing output file or provider overrides in managed mode. Keep ordinary release checks independent.

Require the full candidate commit to match the clean checkout. Bind each report to that revision, a fresh shared acceptance attempt, fixture manifest digest and model and tuple fixture digests. Generate the attempt once per pair as a non-secret random value and supply it to both jobs and the verifier. Require expected values explicitly, so two matching old files cannot satisfy a new run. Keep candidate and attempt details in the private verification inputs and results. The operator summary needs only the supported platform classes and outcomes.

### Own provider state for one run

Use a checked-in manifest with upstream versions, supported architectures, artifact SHA-256 values and the fixture recipe. Start with the versions in the existing acceptance record, SPIRE 1.17.0 and OpenFGA 1.23.1. Verify the staged bytes before use. Document how to prepare the bundle separately. Default tests and local verification never silently fetch providers.

On Linux, start the verified Linux tools in a dedicated temporary directory. On Apple silicon, automate a disposable local Linux helper VM from a pinned image for the providers. Forward only the private workload socket and loopback policy TLS connection needed by the test controller. Keep the candidate, service tests and guest execution native on the Mac. Use no shared host directories or existing agent state. The helper is an isolated fixture and its workload registration describes the fixture bridge. Production workload attestation requires separate deployment validation.

Start an ephemeral SPIRE server and agent, register the two identities already used by the matrix and request two-minute leaves. Limit the socket to the test account. Wait for valid material for both roles and require the existing fresh-leaf observation within 80 seconds. Keep synthetic trust and disconnect tests separate from real credentials. Start a dedicated in-memory OpenFGA with a private test issuer, authenticated HTTPS, local listeners and no playground. Confirm readiness with a real pinned decision against a uniquely created store. Use bounded polling and explicit deadlines for startup, suite and cleanup. Keep raw diagnostics in private temporary storage.

### Give packaged clients a restricted Check endpoint

Keep `ACCESS_TOKEN` exclusively on the fixture administration path. Split the controller's store configuration from the configuration returned to `launchService`. Create a test-only loopback HTTPS handler per store using the existing Go TLS test facilities. Generate a distinct disposable bearer in a private file and configure the packaged clients with only the handler origin, issuer, check token, store and pinned model. Two different unrestricted tokens alone would give the broker the same permissions as the controller.

The handler accepts only the expected authenticated Check method and exact store path with the pinned model and higher consistency. Bound request size and duration. Forward the validated request to the fixed provider Check endpoint using the controller's private transport. Preserve the actual policy decision, status and failure semantics. Never accept administrative operations, arbitrary destinations or client-selected forwarding headers. Keep the controller's independent direct Check for change visibility and deletion. Reuse the existing outage switch on the broker path. Simulate handler routing with an in-memory recorder in ordinary tests. Verify the packaged client made only expected requests in the live test.

Build the environment for the packaged command and service from required runtime settings. Remove fixture control inputs from all descendants that do not need them, including the test guest build. Exclude administrative descriptors, configuration and paths. Compare the credential values privately and fail before launch on missing separation. Inspect both command outputs and private broker logs for fixture material without printing it. The controller and broker run on a trusted test host. The fixture proves effective Check permissions and launch isolation. It provides no same-user filesystem isolation guarantee.

### Collect measured observations in the existing suite

- Preserve the required package and named passes in `scripts/test-vm.py`. Reject skips, missing or duplicate terminal events, failed package exit, filtered controls and incomplete measurements. Keep ordinary VM skip handling separate.
- Factor configuration preparation out of `launchService` just enough to run the packaged `check-access` with that exact file and serving identity before starting the listener. Verify an allowed login and service, an allowed login with a denied service, a mismatch and an unavailable provider during an expected denial. Check that the preflight caused no service accept or broker key creation.
- In both root modes and both policies keep simultaneous principals, terminals, commands and the two independent upstreams. Record observed response lengths per transport and changes in TCP accepts between paired positive controls. Require valid TLS and the selected workload identity on the mutual TLS route. Reuse the direct and inherited fixture grants. Verify an alternate grant survives membership removal and the same alias in another sandbox grants nothing locally. Isolate these cases from the final-grant removal measurement.
- During continuous traffic timestamp the relationship write, the first independent higher-consistency denial, the last SSH output write and command completion using one monotonic clock. Bound the wait for visibility. Require prior traffic and subsequent denial. Report visibility delay separately. If no data follows visibility, record zero elapsed time for the last data and a separate indication that no further data arrived. Measure closure after both upstream disconnect and client completion. Check both elapsed values against 30 seconds before formatting. Keep the unrelated route and principal live.
- Parse complete private JSON records by their event fields or metrics discriminator. Compare each remote revision with the actual pin and verify static stability, correlation and teardown. Enable metrics on a long-lived row per policy, wait for a periodic sample after renewal and compare counts, active leases, workload lifetime and drop totals with observed activity. Retain the disabled-default control. Only bounded outcomes enter the report.
- Keep the existing identity rotation, source faults, policy outage, login loss, worker and parent loss, capacity recovery, guest compatibility and original relay fingerprint rollback checks. Verify the test-only guest stays out of the release binary.

### Accept evidence only after cleanup

Use typed, versioned data from the expected test package and case. Validate fields before printing or writing. Replace free-form access attribute forwarding with fixed diagnostics. Do not copy raw output, identifiers, origins, paths, credentials, markers, aliases, hostnames or audit records into the report.

| Report section | Required evidence |
| --- | --- |
| Candidate | Schema version, expected revision, attempt, common fixture definitions and provider versions |
| Native inputs | Backend and architecture, tested binary, verified kernel, image and platform artifact digests |
| Four unique rows | RAM and ext4 crossed with static and remote policy, separate TLS and mutual TLS byte counts and denied accepts, preflight, audit and teardown outcomes |
| Remote row timing | Visibility delay, data observation, last data and closure in integer nanoseconds. Static rows omit these fields. |
| Controls | Named suite passes, permission separation, rotation, metrics, faults, rollback and cleanup |

Use an exact field allowlist, finite enums, bounded integer counts, digest formats and distinct row keys. Reject duplicate JSON keys, unknown versions, excessive input size, missing controls, zero positive bytes, nonzero denied accepts, inconsistent times or failed cleanup. Require one Apple silicon result and one supported Linux KVM result. Compare common inputs across both reports and check platform-specific pins against the manifest. Native binaries, kernels and image variants can legitimately differ. A single native pass cannot establish paired acceptance.

Register cleanup as resources are acquired. On error or cancellation, stop new work, close sessions and reap workers, shut down the handler, delete only stores created by the run, then stop managed providers and remove owned temporary state. Manual mode leaves caller-owned providers intact. Bound each step, preserve the original error and flag any additional cleanup failure. A supervisor owns child handles and private state for interruption recovery. Document how to discard an interrupted disposable environment after host loss. Atomically publish the validated result to a fresh path only after successful process exit and cleanup. Read only the two named reports when checking a pair.

### Keep hardware runs opt-in

Add a separate manual Linux workflow on a trusted revision with read-only repository permissions, pinned actions and artifacts, a finite job timeout and cleanup on failure. Reuse the existing KVM fixture preparation. Run the same managed target and expose only validated evidence to the release operator. Keep native Mac execution explicit and document how to use the same candidate and attempt. No automatic release, credential upload or execution of untrusted pull request code on private hardware.

## Risks / Trade-offs

- The fixture handler can mask provider behavior → compare actual Check results with an independent controller read and include outage cases. Document that provider-native role assignment still needs operator verification.
- Slow readiness or rotation can make timing noisy → use observed readiness and monotonic deadlines. Record missing observations as failures.
- A clean report cannot establish host integrity → restrict inputs to trusted jobs, verify the expected source locally and keep raw evidence private.
- A hard interruption can prevent ordinary teardown → require a fresh disposable environment, discard incomplete output and verify recovery before retrying.

## Migration Plan

First run the revised manual target on isolated fixtures to verify credential separation. Then compare a managed run on each backend and validate the pair. Document the fixture pins, failure recovery and private report handling alongside the existing acceptance record. Retain the historical record with its original scope. If automation fails, use the manual target for diagnosis, withhold paired acceptance and rerun after fixing the failure. Keep the restricted broker credential on both paths.
