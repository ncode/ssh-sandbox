## 1. Deployment contract

- [x] 1.1 Add the model fixture and positive and negative tuple cases for direct, inherited, alternate and cross-sandbox access. Verify against an isolated real store.
- [x] 1.2 Validate one selected policy provider, origin, model and store identifiers, and protected token file. Prove configuration failures never start a listener.
- [x] 1.3 Map immutable aliases into the documented objects. Assert exact HTTP method, request fields, model pin and consistency with a recording test server.

## 2. Failure containment

- [x] 2.1 Implement authenticated bounded HTTPS checks with queue limits, deadlines, cancellation and no redirects. Test wrong certificates, redirects, 429, 5xx, oversized and duplicate decisions.
- [x] 2.2 Stress concurrent service checks and verify reserved login capacity, prompt cancellation, no retries and sanitized outcomes under race testing.
- [x] 2.3 Remove team membership during active traffic and measure fresh denial, lease closure and unrelated principal survival. Verify independent login revocation and outage behavior.
- [x] 2.4 Document model deployment, tuple examples, token replacement, visibility delay and rollback to a compatible pinned model.
