# Findings

List actionable findings in severity order. `F-001` is a test gap, not evidence of a runtime defect. `F-002` and `F-003` are explicitly deferred production requirements, not confirmed defects in the documented lab deployment.

## P0 — Critical

None.

## P1 — High

None.

## P2 — Medium

### Finding ID: REV-2026-10-12-targeted-media-service-766f3a9-F-001

- **Severity:** P2
- **Category:** missing test
- **Specialist:** Agent 04 / `camera_go_concurrency`
- **Component:** `internal/media` in-memory session state
- **Location:** `isp_management_abstraction/internal/media/service_test.go:143`
- **Evidence:** Existing service tests exercise sequential creation and expiry (`service_test.go:58-94,109-128,143-167`). Session prune/cap/insert are protected by `Service.mu` in `service.go:228-239`; lookup/expiry deletion use the same mutex in `service.go:245-256`. No test in the scoped service test file covers concurrent create/get, capacity enforcement under contention, or race detection. This is an absence of regression evidence, not evidence of a current race or cap defect.
- **Trigger:** Future changes to the session map or its locking are exercised by concurrent create/get/expiry requests, especially near `maxActiveSessions`.
- **Impact:** A concurrency regression or cap-boundary regression could escape the current focused tests.
- **Recommendation:** Add deterministic concurrent create/get/expiry and cap-boundary tests as a separate implementation task; run the focused package with the race detector during that task.
- **Regression test:** Synchronize concurrent creators/readers, verify successful sessions can be read before expiry, assert the active session cap is never exceeded, and verify expired entries are removed; run under `go test -race`.
- **Confidence:** high
- **Verification:** NOT RUN (tests and services were explicitly excluded from this pilot).
- **Status:** OPEN

### Finding ID: REV-2026-10-12-targeted-media-service-766f3a9-F-002

- **Severity:** P2
- **Category:** deferred production requirement
- **Specialist:** Agent 05 / `camera_security_privacy`
- **Component:** `internal/media` demo identity and media-session authorization boundary
- **Location:** `isp_management_abstraction/internal/media/service.go:161`
- **Evidence:** `AllowsDemoSubscriber` explicitly says the assignment is not production identity or authorization (`service.go:161-164`). `Create` only requires a non-empty subscriber ID and compares it with static configured assignment data (`service.go:167-177,210-213`). The direct camera API caller accepts `demo_subscriber_id` from the request body and forwards it (`internal/cameraapi/http.go:197-218`); `isp_management_abstraction/README.md:25` states application authentication is not implemented and this is not production authorization. ADR D1 requires authenticated viewer identity and server-side per-camera/session authorization, and prohibits demo IDs as production authentication (`isp_management_abstraction/docs/decisions/ADR-camera-hybrid-media-topology.md:59-72`).
- **Trigger:** This endpoint is exposed in a production deployment and an unauthenticated caller supplies an allowlisted demo subscriber ID, camera ID, and valid profile.
- **Impact:** A caller-controlled demo claim cannot establish the human viewer's identity or authoritative camera ownership; production authorization could be bypassed if the lab boundary were exposed as production.
- **Recommendation:** Before production exposure, derive viewer identity from trusted authentication middleware and resolve authoritative ownership server-side; do not treat the request's demo ID as authentication.
- **Regression test:** At the API boundary, prove a spoofed body subscriber ID cannot authorize a session and prove authorization follows the authenticated principal's camera assignment.
- **Confidence:** high for the request/service behavior; production exposure is not evidenced.
- **Verification:** PASS (static source and contract inspection only; no tests or services run). No production endpoint exposure was established.
- **Status:** DEFERRED (the current lab limitation is explicitly documented; production identity/authorization remains required by ADR D1).

### Finding ID: REV-2026-10-12-targeted-media-service-766f3a9-F-003

- **Severity:** P2
- **Category:** deferred production requirement
- **Specialist:** Agent 01 / `camera_webrtc_media`; Agent 05 / `camera_security_privacy`
- **Component:** `internal/media` grant expiry and MediaMTX reader boundary
- **Location:** `isp_management_abstraction/internal/media/service.go:220`
- **Evidence:** `Create` returns a URL made from the configured MediaMTX base URL and mapped path, without a session credential in that URL (`service.go:219-227`). `Get` only reads/expires the in-memory middleware entry, and its comment explicitly says this does not revoke MediaMTX path access (`service.go:243-255`). `README.md:25` documents permissive lab read access and the same expiry limitation. ADR D5 requires terminating affected readers, preventing reconnect with revoked authorization, and auditing revocation (`ADR-camera-hybrid-media-topology.md:139-160`); ADR D6 prohibits public anonymous media read access (`:169-177`).
- **Trigger:** In a production deployment where the MediaMTX playback endpoint is reachable, a viewer continues using or reconnects to the returned path after the middleware session expires or is revoked.
- **Impact:** Middleware grant expiry alone cannot terminate an established reader or prevent a reconnect at the media plane.
- **Recommendation:** Before production exposure, enforce per-session authorization at MediaMTX/signaling, bind reader teardown and reconnect checks to the authenticated grant, and define an auditable revocation flow.
- **Regression test:** At the media-auth boundary, verify expiry/revocation terminates an active reader and rejects reconnection through the previously issued URL.
- **Confidence:** high that middleware expiry is disconnected from media-plane access; actual reader reachability/authentication was not verified in this review.
- **Verification:** PASS (static source and contract inspection only; no tests or services run). MediaMTX runtime behavior was not verified.
- **Status:** DEFERRED (documented lab behavior; production revocation and protected media access remain requirements).

## P3 — Low

None.

## Risks and deferred requirements (not confirmed defects)

The two deferred production requirements above are intentionally not classified as current lab defects. The README scopes caller-supplied demo identity and permissive MediaMTX path access to a trusted local development environment. This review provides no evidence that the deployment is reachable beyond that lab boundary. Physical ODM behavior, public WAN/NAT/TURN operation, and production identity-provider integration were not evaluated.
