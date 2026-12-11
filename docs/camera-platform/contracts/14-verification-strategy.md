# Verification Strategy

## Evidence labels

Every execution report SHALL use `PASS`, `FAIL`, `BLOCKED`, `NOT RUN`, or `NOT APPLICABLE`. A blocked/skipped test is never a pass. Each report records contract/requirement/test IDs, commit SHA, exact binary and container image digests, configuration fingerprint without secrets, browser/device/firmware, environment, time window, observer, raw measurement references, and sanitized logs.

## Proposed pilot performance and recovery profile

Every threshold below is **PROPOSED — REQUIRES VALIDATION AND PRODUCT/OPERATIONS APPROVAL**. It is a reproducible starting oracle, not an approved SLA. Baseline it on the selected ODM, pilot region and representative WAN before Gate 2; record the approver, percentile, sample count and build/configuration. A contract may replace a profile only with an explicit approved decision.

| Profile ID | Metric and timing boundary | Proposed threshold | Measurement window / evidence |
|---|---|---|---|
| NPR-01 | Camera API response, request received to response, excluding external IdP/provider time | p95 <= 500 ms | 1,000 requests per operation class; HTTP timing and status histogram |
| NPR-02 | Device command acknowledgement, accepted command dispatch to device acknowledgement (not physical completion) | p95 <= 2 s | 100 commands per supported command; server/device timestamps |
| NPR-03 | Claim/login/recovery API step, request received to challenge response, excluding user interaction and external identity provider | p95 <= 500 ms | 1,000 requests per outcome class; no secret payload retained |
| NPR-04 | Capability refresh, device response available to versioned registry snapshot | p95 <= 10 s | 100 refreshes per qualified model/firmware |
| NPR-05 | Publisher readiness, authenticated publish start to ready media path | p95 <= 5 s | 100 starts per qualified model/profile; process, path and first-packet timestamps |
| NPR-06 | Viewer startup, authorized play request to first actually decoded video frame | p95 <= 5 s | 100 sessions per approved network class; browser decoded-frame evidence |
| NPR-07 | Active-access revocation, accepted revoke to existing media/control access unusable | <= 5 s maximum | 100 active-session revocations; server close and denied reconnect evidence; provisional ADR target |
| NPR-08 | Viewer cleanup, user stop to browser peer closed and corresponding media reader count zero | p95 <= 2 s | 100 stop operations; peer and media reader observations |
| NPR-09 | Offline detection, last valid heartbeat to registry OFFLINE state | <= 90 s maximum | 100 induced disconnects with configured 45 s heartbeat; state timestamp evidence |
| NPR-10 | Device recovery, network restored to reauthenticated ONLINE state | p95 <= 60 s | 100 reconnects on each supported WAN/NAT class; does not imply media has resumed |
| NPR-11 | Quota admission latency, request received to atomic admit/reject result | p95 <= 250 ms | 1,000 concurrent boundary requests; prove no configured limit is oversubscribed |
| NPR-12 | Persisted state commit, transaction accepted to durable commit confirmation | p95 <= 100 ms | 1,000 writes under pilot-sized load; database commit and consistency evidence |
| NPR-13 | Plane health detection, injected dependency failure to correct plane-specific degraded health | <= 20 s maximum | 100 faults per dependency class; independent-plane availability evidence |
| NPR-14 | Event ingestion, authenticated event received to durable normalized event | p95 <= 1 s | 1,000 events per supported device profile; provenance and deduplication evidence |
| NPR-15 | OTA integrity gate | 100% of invalid signature, incompatible model and forbidden version cases rejected before installation | Every qualified model/firmware combination; bootloader decision and image digest |
| NPR-16 | Data deletion request to access revocation | <= 5 s maximum; content deletion target set per approved retention policy | API/media denial immediately plus per-store deletion/backup-expiry evidence |
| NPR-17 | Lab fixture startup, isolated fixture start to all declared publishers/path readiness | p95 <= 15 s | 100 cold starts on pinned developer CI/lab hardware; per-publisher timestamps |
| NPR-18 | Traceability completeness for an approved release scope | 100% of normative requirements have a test/evidence method or approved N/A rationale | Generated inventory audit tied to release revision |
| NPR-19 | Second-tenant portability | 0 required TechMind-only code/config/identity dependencies in clean-room deployment | Repeatable deployment from declared artifacts and config; dependency scan and acceptance output |
| NPR-20 | Scenario cost evidence | 100% of cost worksheet inputs marked measured, quoted, or explicitly unresolved in low/base/high cases | Dated source, unit, region, confidence and owner for every input |

Timing is measured with monotonic clocks at the named boundaries. The required sample counts and windows are proposed validation plans; report failures and confidence intervals, and do not claim a percentile from insufficient samples. Hardware and public-WAN thresholds remain blocked until those environments exist.

## Test classes

| Class | Purpose | Example infrastructure | What it cannot prove |
|---|---|---|---|
| Unit/component | Deterministic state, mapping, parsing, policy, codec, fake dependency | Go `*_test.go`, Python unit tests | Real network, browser decode, vendor firmware |
| API/contract integration | HTTP schemas, auth, idempotency, persistence, error paths | `httptest`, test DB, fake adapters | Media reaches browser or device executes command |
| Browser functional | UI behavior with stub API/player boundary | Playwright | Real media if frames are stubbed; subscriber auth if fake identity |
| Lab media E2E | MediaMTX + VirtualCamera + browser with actual decoded frames | SIM-01, browser WebRTC scripts | Real ODM, residential WAN, production auth/capacity |
| Reliability/soak | Repeated lifecycle/failure/resource behavior | isolated Compose, measured interval | Production SLA absent representative environment |
| Security/adversarial | API + media bypass, cross-tenant, replay, revoke, abuse | isolated security fixtures and negative clients | External penetration certification unless independently scoped |
| WAN/NAT/TURN | Separate residential/CGNAT/restrictive networks | public test endpoint and approved TURN | Other regions/ISPs not tested |
| Hardware/ODM/manual | Physical firmware, radio, sensor/audio/PTZ/OTA | candidate hardware and vendor docs | Other models/firmware revisions |
| Pilot/operational | Support, incident, backup, deployment, customer outcomes | bounded TechMind cohort | Commercial readiness outside declared cohort/market |

## Required cross-cutting verification cases

| Case | Setup and steps | Acceptance evidence |
|---|---|---|
| Authenticated media and direct-origin bypass | Create a valid viewer; try anonymous direct WHEP, guessed camera path, expired grant, wrong tenant and revoked active session at the media endpoint. | Only valid session reads; revocation closes existing reader and denies reconnect within approved target; audit decision recorded. |
| Publisher/viewer lifecycle separation | Start one publisher and N viewers; stop one viewer; then stop publisher as an operator action. | One viewer stop removes only its reader; other frame counters advance and publisher remains ready. Publisher stop affects all readers by explicit policy. |
| Real decoded playback | Start each independent browser; verify `videoWidth/videoHeight`, decoded frame counter delta across a recorded interval and selected connection state. | Positive decoded-frame delta for every required viewer; iframe/page load alone is insufficient. |
| Identity/tenant isolation | Use two tenants and principals; alter path, body, query and token target; include admin with narrower role. | No cross-tenant data, media, control or audit disclosure; response matches documented safe error. |
| Duplicate/unknown command | Send same idempotency key concurrently; interrupt response after device accepted; reconcile. | One effect; timeout is UNKNOWN until state confirms; retry does not create second effect. |
| Dependency-specific failure | Separately fail API DB, control edge, publisher, MediaMTX API, media listener, browser, DNS, TURN and notification provider. | Each health/status state identifies the failed boundary; unrelated available clients/resources continue. |
| Revocation race | Revoke share while stream active and reconnect attempts race the update. | Authorization generation prevents stale token reuse; active reader closes and no new read succeeds within target. |
| Cleanup/resource accounting | Repeat session start/stop, browser crash, process crash and platform restart; compare peers/readers/publishers/session DB before/after. | No unowned resources; TTL/cleanup policy and any unavoidable delay are reported. |

## Existing repository infrastructure

Observed: Go tests cover camera domain, ONVIF, API, media, connectivity, camerLink, VirtualCamera lifecycle and talkback; `go test`, race, vet, Compose validation are in `.github/workflows/ci.yml`; Python Playwright tests exist under `simulators/mobile-client/` and `virtual-devices/tests/`. The CI workflow includes a reverse-audio WHIP→MediaMTX→WHEP test, but no browser E2E, production media-authorization suite, public-WAN test, real ODM, OTA, load/soak, backup/restore or compliance evidence. This is coverage inventory, not current CI status.

## Simulator and instrumentation rules

Keep synthetic media visibly classified as simulation. Test harness may instrument the browser video element and WebRTC stats when the harness owns the peer connection. A cross-origin MediaMTX iframe cannot be inspected by parent JavaScript; do not fabricate frames, bitrate or packet-loss metrics in the dashboard. Distinguish camera publisher count, MediaMTX reader count, signaling sessions and browser peer connections. Define cleanup at each layer. Do not use camera-wide stop to simulate viewer teardown.

## CI and review gate

Add only after approval and implementation scope. Preserve existing CI behavior. New required CI jobs need explicit product/repository approval. Production readiness additionally requires security review, real hardware/WAN evidence, SLO approval, deployment/recovery drills, support runbooks and legal/commercial sign-off; a unit test suite alone is insufficient.


## Decision and readiness records

`20-performance-target-decisions.md` records all NPR targets, pilot recommendations, cost implications and required approvers. None is approved. `19-implementation-readiness.md` and `implementation-readiness.json` record requirement-boundary disposition and unresolved pilot decisions.
