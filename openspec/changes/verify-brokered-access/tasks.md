## 1. Fixtures and isolation

- [ ] 1.1 Add an explicit hardware target with bounded cleanup and fail-fast prerequisite checks. Confirm default build, offline and hardware targets remain independent.
- [ ] 1.2 Provision throwaway SSH identities, real test providers and instrumented TLS and mTLS services. Verify counter accuracy with allowed and denied controls.
- [ ] 1.3 Build a separate hostile guest fixture and check it is absent from release artifacts. Assert zero dials before the first forwarded shell or exec request. Simulate false readiness after that request during setup and verify that only a separately granted service can succeed. Exercise malformed requests, identity substitution and worker reuse.

## 2. Acceptance and rollout

- [ ] 2.1 Run concurrent real clients and packaged binaries through both storage modes on both backends. Cover terminal and command behavior, static and remote policy and each TLS mode.
- [ ] 2.2 Measure active revocation, provider loss, credential rotation and trust removal under backpressure. Check closures against host deadlines and confirm no forbidden dials.
- [ ] 2.3 Inject worker and parent loss, connection floods and interrupted cleanup. Check resource bounds, independent session progress and recovery of capacity.
- [ ] 2.4 Rehearse emergency stop and offline relay rollback with the original pinned key. Verify no remaining broker access or test-owned state.
- [ ] 2.5 Publish local sanitized matrix results and operator runbook. Mark missing cells incomplete and require complete evidence before release.
