# CAM-08 — Media Ingestion and Publishing

## Contract metadata

- **Contract ID:** CAM-08
- **Version:** 1.0.0 (proposed contract; approval pending)
- **Status:** IMPLEMENTED_PARTIALLY_VERIFIED for current implementation; target contract is proposed
- **Product scope:** ISP-branded NexSutra Wi-Fi camera platform; initially TechMind Nepal pilot
- **Component owner:** Media ingress + publisher
- **Dependencies:** CAM-01, CAM-04, CAM-23
- **Related contracts:** See dependency map; this list is informational, not a hard prerequisite.
- **Existing repository implementation:** IMPLEMENTED_PARTIALLY_VERIFIED
- **Evidence references:** `Pion camera link and MediaMTX WHIP/RTSP lab paths exist; Compose MediaMTX permissions are lab-specific and not production authenticated`

## Functional purpose

Accept camera media with authenticated publisher identity and observable stream health.

## Scope boundaries

**In scope:** normative requirements below for the named function, including tenant context, observable outcomes and failure handling.
**Out of scope:** unlisted behavior, silent fallback to vendor cloud, and production guarantees inferred from lab tests.
**Assumptions:** platform identities and tenant context are trusted server-side values; numeric performance targets remain proposed until validated.
**Preconditions:** dependent contracts and external hardware/provider capabilities are explicitly qualified before integration.
**External dependencies:** network, storage, identity, media, notification or operations provider as listed by each requirement.
**ODM dependencies:** firmware/API, rights, capability declarations and test hardware where device-side behavior is required.
**ISP dependencies:** optional identity, account, billing, branding or operations adapters; core camera behavior must remain available without ACS/OSS/BSS.

## Functional requirements

### CAM-08-FR-001 — Publisher authorization

**Normative requirement:** The ingest plane SHALL authorize each publishing session for one device, camera, path, protocol and expiry before accepting media.

- **Rationale:** Accept camera media with authenticated publisher identity and observable stream health.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** publisher authorization request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The ingest plane SHALL authorize each publishing session for one device, camera, path, protocol and expiry before accepting media.
- **Failure behavior:** Unauthorized or mismatched publisher is rejected and creates no readable stream.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-08-TC-001` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Unauthorized or mismatched publisher is rejected and creates no readable stream.

### CAM-08-FR-002 — Media negotiation

**Normative requirement:** The publisher SHALL negotiate only configured codecs/profiles and report actual video/audio tracks and negotiated parameters.

- **Rationale:** Accept camera media with authenticated publisher identity and observable stream health.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** media negotiation request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The publisher SHALL negotiate only configured codecs/profiles and report actual video/audio tracks and negotiated parameters.
- **Failure behavior:** Unsupported codec fails with actionable capability error; no silent transcode assumption.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-08-TC-002` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Unsupported codec fails with actionable capability error; no silent transcode assumption.

### CAM-08-FR-003 — Health and lifecycle

**Normative requirement:** The platform SHALL distinguish process connected, publisher authenticated, path ready, and advancing media; it SHALL clean up failed publisher ownership.

- **Rationale:** Accept camera media with authenticated publisher identity and observable stream health.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** health and lifecycle request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The platform SHALL distinguish process connected, publisher authenticated, path ready, and advancing media; it SHALL clean up failed publisher ownership.
- **Failure behavior:** A process launch without media never reports healthy; stop leaves no publisher owned by that lifecycle.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-08-TC-003` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** A process launch without media never reports healthy; stop leaves no publisher owned by that lifecycle.

## Non-functional requirements

- **Normative measurable NFR (CAM-08-NFR-001):** This contract SHALL measure Authenticated publisher readiness against NPR-05 in [14-verification-strategy.md](../14-verification-strategy.md). Every numeric threshold is PROPOSED — REQUIRES VALIDATION; product and operations approval is required before gate use. Compare using the defined boundary, percentile/window and evidence; record a failed or blocked measurement explicitly.
- **Throughput/availability/scalability:** capacity is bounded by configured tenant, device, stream and relay quotas. Numeric targets are **PROPOSED — REQUIRES VALIDATION** against workload and deployment.
- **Security/privacy:** TLS for network traffic, least-privilege authorization, scoped secrets, auditable privileged actions, redaction, and retention limits are mandatory.
- **Resource consumption:** set per-device CPU/memory/uplink and per-viewer bandwidth budgets from measurement; reject work before resource exhaustion.
- **Recovery:** establish measured detection, reconnect, cleanup and state-reconciliation bounds before pilot sign-off.
- **Compatibility/maintainability/observability:** version schemas, preserve additive compatibility within a supported window, expose structured non-secret outcome and provenance.

## Interface contract

**Interface readiness:** Defined operation references: IF-003, IF-016. Requirements blocked pending domain interface definition: CAM-08-FR-003, CAM-08-NFR-001. These are implementation blockers; do not infer endpoint behavior from this contract prose.

- **Logical operations:** `Health and lifecycle` operations are exposed only via the owner component; map them to versioned API/protocol messages before implementation.
- **Request context:** `request_id`, authenticated `actor_id`, trusted `tenant_id`, `target_id`, `issued_at`, `expires_at`, `schema_version`; caller-supplied identity fields are data only, never authority.
- **Success response:** `{ "operation_id": "opaque", "status": "accepted|completed", "observed_at": "RFC3339", "result": {} }` (exact schema is owned by CAM-29).
- **Error response:** `{ "error": { "code": "UNAUTHENTICATED|FORBIDDEN|NOT_FOUND|CONFLICT|INVALID|UNAVAILABLE|TIMEOUT|QUOTA_EXCEEDED|UNKNOWN", "message": "safe summary", "correlation_id": "opaque", "retryable": false } }`.
- **Authentication/authorization:** authenticated principal and tenant come from trusted middleware; device requests use CAM-01 credentials; permissions are action and target scoped.
- **Timeout/retry/idempotency:** bounded deadlines are returned as `TIMEOUT` or `UNKNOWN`; retry only idempotent operations or same idempotency key; never retry destructive device actions blindly.
- **Backward compatibility:** schema is versioned; additive optional fields only within major version; semantic changes require explicit migration/deprecation.

## State machine

```mermaid
stateDiagram-v2
  [*] --> UNREGISTERED
  UNREGISTERED --> AUTHORIZING: device presents scoped publish grant
  AUTHORIZING --> PUBLISHING: device/path/protocol grant accepted
  AUTHORIZING --> REJECTED: grant invalid or expired
  PUBLISHING --> PATH_READY: authenticated publisher owns expected path
  PATH_READY --> MEDIA_ADVANCING: packets and expected tracks advance
  MEDIA_ADVANCING --> DEGRADED: packets stop or publisher disconnects
  DEGRADED --> PUBLISHING: publisher reconnects and reauthenticates
  DEGRADED --> STOPPING: bounded recovery exhausted
  MEDIA_ADVANCING --> STOPPING: authorized publisher shutdown
  STOPPING --> STOPPED: process and path ownership released
  REJECTED --> [*]
  STOPPED --> [*]
```

### State transition table

| From | To | Event / guard | State effect | Deadline and persistence | Recovery |
|---|---|---|---|---|---|
| `UNREGISTERED` | `AUTHORIZING` | device presents scoped publish grant | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-05 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `AUTHORIZING` | `PUBLISHING` | device/path/protocol grant accepted | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-05 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `AUTHORIZING` | `REJECTED` | grant invalid or expired | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-05 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `PUBLISHING` | `PATH_READY` | authenticated publisher owns expected path | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-05 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `PATH_READY` | `MEDIA_ADVANCING` | packets and expected tracks advance | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-05 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `MEDIA_ADVANCING` | `DEGRADED` | packets stop or publisher disconnects | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-05 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `DEGRADED` | `PUBLISHING` | publisher reconnects and reauthenticates | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-05 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `DEGRADED` | `STOPPING` | bounded recovery exhausted | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-05 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `MEDIA_ADVANCING` | `STOPPING` | authorized publisher shutdown | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-05 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `STOPPING` | `STOPPED` | process and path ownership released | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-05 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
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

### CAM-08-TC-001

- **Requirement IDs:** CAM-08-FR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Publisher authorization and satisfy the stated preconditions. Invoke publisher authorization request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Unauthorized or mismatched publisher is rejected and creates no readable stream.. Then inject this contract failure case: Unauthorized or mismatched publisher is rejected and creates no readable stream.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Unauthorized or mismatched publisher is rejected and creates no readable stream.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-08-TC-002

- **Requirement IDs:** CAM-08-FR-002
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Media negotiation and satisfy the stated preconditions. Invoke media negotiation request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Unsupported codec fails with actionable capability error; no silent transcode assumption.. Then inject this contract failure case: Unsupported codec fails with actionable capability error; no silent transcode assumption.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Unsupported codec fails with actionable capability error; no silent transcode assumption.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-08-TC-003

- **Requirement IDs:** CAM-08-FR-003, CAM-08-NFR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Health and lifecycle and satisfy the stated preconditions. Invoke health and lifecycle request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: A process launch without media never reports healthy; stop leaves no publisher owned by that lifecycle.. Then inject this contract failure case: A process launch without media never reports healthy; stop leaves no publisher owned by that lifecycle.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** A process launch without media never reports healthy; stop leaves no publisher owned by that lifecycle.
- **NFR measurement:** measure Authenticated publisher readiness using NPR-05; record start/end timestamps, sample/window and target approval disposition. A proposed threshold is not an approved release SLO.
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
