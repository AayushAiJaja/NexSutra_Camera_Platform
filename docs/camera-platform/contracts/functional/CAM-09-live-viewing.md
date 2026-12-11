# CAM-09 — Remote Live Viewing

## Contract metadata

- **Contract ID:** CAM-09
- **Version:** 1.0.0 (proposed contract; approval pending)
- **Status:** IMPLEMENTED_PARTIALLY_VERIFIED for current implementation; target contract is proposed
- **Product scope:** ISP-branded NexSutra Wi-Fi camera platform; initially TechMind Nepal pilot
- **Component owner:** Subscriber playback + signaling
- **Dependencies:** CAM-08, CAM-10, CAM-15, CAM-16, CAM-23, CAM-29
- **Related contracts:** See dependency map; this list is informational, not a hard prerequisite.
- **Existing repository implementation:** IMPLEMENTED_PARTIALLY_VERIFIED
- **Evidence references:** Camera-only `cmd/camera-platform/main.go` wires `internal/cameraapi/http.go`; combined ISP `cmd/server/main.go` wires `internal/api/http.go`, and both expose similarly named camera routes. `internal/media/service.go` owns in-memory media session records. MediaMTX iframe playback and direct media access are lab behavior; production subscriber auth and media-path authorization are unresolved.

## Functional purpose

Deliver an authorized low-latency camera stream to supported browser/mobile clients.

## Scope boundaries

**In scope:** normative requirements below for the named function, including tenant context, observable outcomes and failure handling.
**Out of scope:** unlisted behavior, silent fallback to vendor cloud, and production guarantees inferred from lab tests.
**Assumptions:** platform identities and tenant context are trusted server-side values; numeric performance targets remain proposed until validated.
**Preconditions:** dependent contracts and external hardware/provider capabilities are explicitly qualified before integration.
**External dependencies:** network, storage, identity, media, notification or operations provider as listed by each requirement.
**ODM dependencies:** firmware/API, rights, capability declarations and test hardware where device-side behavior is required.
**ISP dependencies:** optional identity, account, billing, branding or operations adapters; core camera behavior must remain available without ACS/OSS/BSS.

## Functional requirements

### CAM-09-FR-001 — Viewer grant

**Normative requirement:** The session service SHALL authenticate the viewer and authorize camera, profile, tenant, capabilities and policy before issuing signaling/media access.

- **Rationale:** Deliver an authorized low-latency camera stream to supported browser/mobile clients.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** viewer grant request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The session service SHALL authenticate the viewer and authorize camera, profile, tenant, capabilities and policy before issuing signaling/media access.
- **Failure behavior:** Unassigned or cross-tenant request is rejected before SDP/media access.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-09-TC-001` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Unassigned or cross-tenant request is rejected before SDP/media access.

### CAM-09-FR-002 — Playback setup

**Normative requirement:** The client SHALL establish an independently identified WebRTC session and report rendered/decoded media separately from HTTP signaling success.

- **Rationale:** Deliver an authorized low-latency camera stream to supported browser/mobile clients.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** playback setup request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The client SHALL establish an independently identified WebRTC session and report rendered/decoded media separately from HTTP signaling success.
- **Failure behavior:** Acceptance requires advancing decoded frames for video fixtures and distinct audio track state.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-09-TC-002` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Acceptance requires advancing decoded frames for video fixtures and distinct audio track state.

### CAM-09-FR-003 — Viewer teardown

**Normative requirement:** The client SHALL close only its owned peer/player resources and the platform SHALL terminate or expire its corresponding server reader/session without stopping the shared publisher.

- **Rationale:** Deliver an authorized low-latency camera stream to supported browser/mobile clients.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** viewer teardown request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The client SHALL close only its owned peer/player resources and the platform SHALL terminate or expire its corresponding server reader/session without stopping the shared publisher.
- **Failure behavior:** Stopping one viewer leaves other authorized viewers’ frames advancing.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-09-TC-003` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Stopping one viewer leaves other authorized viewers’ frames advancing.

## Non-functional requirements

- **Normative measurable NFR (CAM-09-NFR-001):** This contract SHALL measure Decoded viewer start, revocation and reader cleanup against NPR-06, NPR-07, NPR-08 in [14-verification-strategy.md](../14-verification-strategy.md). Every numeric threshold is PROPOSED — REQUIRES VALIDATION; product and operations approval is required before gate use. Compare using the defined boundary, percentile/window and evidence; record a failed or blocked measurement explicitly.
- **Throughput/availability/scalability:** capacity is bounded by configured tenant, device, stream and relay quotas. Numeric targets are **PROPOSED — REQUIRES VALIDATION** against workload and deployment.
- **Security/privacy:** TLS for network traffic, least-privilege authorization, scoped secrets, auditable privileged actions, redaction, and retention limits are mandatory.
- **Resource consumption:** set per-device CPU/memory/uplink and per-viewer bandwidth budgets from measurement; reject work before resource exhaustion.
- **Recovery:** establish measured detection, reconnect, cleanup and state-reconciliation bounds before pilot sign-off.
- **Compatibility/maintainability/observability:** version schemas, preserve additive compatibility within a supported window, expose structured non-secret outcome and provenance.

## Interface contract

**Interface readiness:** IF-006 and IF-007 are existing demo/lab operations. IF-012 is proposed and no media-session DELETE route is registered. IF-014 is proposed share revocation; IF-017 is a media protocol reference, not an implemented subscriber authorization interface. Existing `GET /api/v1/media-sessions/{sessionId}` reads the server-side record; it does not revoke MediaMTX access. Requirements for authenticated grant creation, per-viewer server-side cleanup, and active revocation remain blocked on proposed interfaces. Do not call browser teardown server-side session cleanup unless the media reader and grant are independently observed to close/expire.

- **Logical operations:** `Viewer teardown` operations are exposed only via the owner component; map them to versioned API/protocol messages before implementation.
- **Request context:** `request_id`, authenticated `actor_id`, trusted `tenant_id`, `target_id`, `issued_at`, `expires_at`, `schema_version`; caller-supplied identity fields are data only, never authority.
- **Success response:** `{ "operation_id": "opaque", "status": "accepted|completed", "observed_at": "RFC3339", "result": {} }` (exact schema is owned by CAM-29).
- **Error response:** `{ "error": { "code": "UNAUTHENTICATED|FORBIDDEN|NOT_FOUND|CONFLICT|INVALID|UNAVAILABLE|TIMEOUT|QUOTA_EXCEEDED|UNKNOWN", "message": "safe summary", "correlation_id": "opaque", "retryable": false } }`.
- **Authentication/authorization:** authenticated principal and tenant come from trusted middleware; device requests use CAM-01 credentials; permissions are action and target scoped.
- **Timeout/retry/idempotency:** bounded deadlines are returned as `TIMEOUT` or `UNKNOWN`; retry only idempotent operations or same idempotency key; never retry destructive device actions blindly.
- **Backward compatibility:** schema is versioned; additive optional fields only within major version; semantic changes require explicit migration/deprecation.

**Pilot interface refinement:** IF-006/007/012/017 schemas, lifecycle, media authorization boundary, effective revoke oracle, and tests are specified in [the pilot contract supplement](../22-pilot-contract-completion.md). IF-012 is proposed; existing IF-007 lookup is unauthenticated lab behavior. Direct MediaMTX access remains an unresolved enforcement blocker.

## State machine

```mermaid
stateDiagram-v2
  [*] --> IDLE
  IDLE --> AUTHORIZING: viewer requests camera profile
  AUTHORIZING --> GRANT_ISSUED: trusted identity and assignment allow
  AUTHORIZING --> FAILED: deny or quota rejection
  GRANT_ISSUED --> NEGOTIATING: signaling uses scoped grant
  NEGOTIATING --> CONNECTED: ICE/DTLS established
  NEGOTIATING --> FAILED: negotiation deadline or media denial
  CONNECTED --> DECODING: decoded video frame observed
  CONNECTED --> FAILED: connected without media before deadline
  DECODING --> STOPPING: viewer stops or grant revoked
  STOPPING --> CLOSED: peer closed and reader cleanup confirmed
  CLOSED --> [*]
  FAILED --> CLOSED: owned resources cleaned
```

### State transition table

| From | To | Event / guard | State effect | Deadline and persistence | Recovery |
|---|---|---|---|---|---|
| `IDLE` | `AUTHORIZING` | viewer requests camera profile | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `AUTHORIZING` | `GRANT_ISSUED` | trusted identity and assignment allow | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `AUTHORIZING` | `FAILED` | deny or quota rejection | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `GRANT_ISSUED` | `NEGOTIATING` | signaling uses scoped grant | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `NEGOTIATING` | `CONNECTED` | ICE/DTLS established | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `NEGOTIATING` | `FAILED` | negotiation deadline or media denial | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `CONNECTED` | `DECODING` | decoded video frame observed | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `CONNECTED` | `FAILED` | connected without media before deadline | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `DECODING` | `STOPPING` | viewer stops or grant revoked | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `STOPPING` | `CLOSED` | peer closed and reader cleanup confirmed | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `FAILED` | `CLOSED` | owned resources cleaned | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
**Invariants:** Success requires authoritative domain evidence; failure, denial, timeout, stale state and cleanup errors remain visible and cannot be reported as success. State changes are scoped to the owning camera, tenant, identity, publisher or viewer.
## Failure scenarios

| Scenario | Required behavior |
|---|---|
| Network/dependency failure | Bound request; retain accurate last-known state with freshness; return retryability and correlation ID. |
| Partial failure | Report completed and failed targets separately; never claim all-success. |
| Timeout | Return timeout/unknown when outcome is not authoritative; reconcile before retrying side effects. |
| Race/duplicate request | Serialize by resource or use version/idempotency checks; prevent duplicate ownership/session. |
| Stale state | Mark stale and preserve last-observed timestamp/source; do not substitute stale state for ready/authorized. |
| Authentication/authorization failure | Fail closed, avoid existence disclosure, audit decision without secret. |
| Resource exhaustion | Enforce quota/admission control and bounded queues; preserve unrelated tenant/resource operation. |

## Security contract

- **Trust boundaries:** device firmware ↔ public platform edge; subscriber/admin client ↔ API; control plane ↔ media plane; tenant ↔ tenant; platform ↔ ODM/ISP/provider.
- **Threats:** spoofed device/tenant, replay, token theft, IDOR, direct media bypass, stale grants, command abuse, secret/media leakage, DoS and supply-chain compromise.
- **Required controls:** mutual/device authentication where supported; authenticated subscriber/admin identity; target- and tenant-bound authorization; encryption; managed rotation/revocation; least privilege; rate/resource limits; auditable policy decisions.
- **Logging restrictions:** never record passwords, private keys, bearer tokens, full signed media URLs, raw audio/video, full SDP/ICE credentials, or Wi-Fi credentials.
- **Revocation:** invalidate future requests and terminate active control/media access according to an approved, tested target.
- **Tenant isolation:** every identifier lookup and persistence query derives tenant from verified principal, not an arbitrary caller header/body field.

## Verification contract

### CAM-09-TC-001

- **Requirement IDs:** CAM-09-FR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** request a grant as an authorized subject for an assigned camera/profile, then as an unassigned same-tenant and cross-tenant subject. Attempt direct WHEP/media-origin access with no grant, wrong subject/camera, expired grant and altered profile. Record policy decision before SDP/media is exchanged.
- **Expected result:** Unassigned or cross-tenant request is rejected before SDP/media access.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-09-TC-002

- **Requirement IDs:** CAM-09-FR-002
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** create four independently owned browser peer connections against an authorized live fixture. Capture signaling and ICE state, then record videoWidth/videoHeight and decoded-frame count at t0 and after a fixed 10-second interval. Record audio-track availability separately. Repeat with an unavailable publisher and ensure HTTP signaling success alone does not set PLAYING.
- **Expected result:** Acceptance requires advancing decoded frames for video fixtures and distinct audio track state.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-09-TC-003

- **Requirement IDs:** CAM-09-FR-003, CAM-09-NFR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** start two readers on one publisher and capture reader IDs/counts and decoded frame counters. Close viewer A using only its session teardown, verify A's peer/reader closes and publisher remains ready, then confirm viewer B's frames advance for a further 10-second interval. Retry A teardown and verify idempotent result.
- **Expected result:** Stopping one viewer leaves other authorized viewers’ frames advancing.
- **NFR measurement:** measure Decoded viewer start, revocation and reader cleanup using NPR-06, NPR-07, NPR-08; record start/end timestamps, sample/window and target approval disposition. A proposed threshold is not an approved release SLO.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

## Definition of Done

1. **Code implementation:** typed interfaces, bounded effects, state and tenant scopes implemented.
2. **Unit tests:** normal, boundary, invalid, duplicate, timeout and race cases pass.
3. **Integration tests:** contract-compatible dependencies and persistence exercised.
4. **Security verification:** negative authentication, authorization, replay, secret logging and tenant-isolation tests pass.
5. **Failure recovery:** timeout, process restart, stale state and cleanup are measured and reconciled.
6. **Documentation:** operational configuration, errors, versioning and limitations are documented.
7. **CI:** focused checks run on supported build matrix; no skipped test is reported as passing.
8. **Code review:** domain owner and security reviewer approve boundaries and residual risk.
9. **Deployment verification:** staging/pilot topology and secret/network settings are validated.
10. **Production-readiness review:** independent review, measured SLO/capacity, support, privacy/legal and supplier sign-offs are complete; unit tests alone do not qualify.
