# CAM-28 — Reliability and Lifecycle Management

## Contract metadata

- **Contract ID:** CAM-28
- **Version:** 1.0.0 (proposed contract; approval pending)
- **Status:** IMPLEMENTED_PARTIALLY_VERIFIED for current implementation; target contract is proposed
- **Product scope:** ISP-branded NexSutra Wi-Fi camera platform; initially TechMind Nepal pilot
- **Component owner:** Platform reliability
- **Dependencies:** CAM-22, CAM-24, CAM-25, CAM-27
- **Related contracts:** See dependency map; this list is informational, not a hard prerequisite.
- **Existing repository implementation:** IMPLEMENTED_PARTIALLY_VERIFIED
- **Evidence references:** `VirtualCamera manager start/readiness/recovery tests and SIM-01 lifecycle exist; persistent HA lifecycle absent`

## Functional purpose

Recover devices, publishers and viewers without stale state or cross-session disruption.

## Scope boundaries

**In scope:** normative requirements below for the named function, including tenant context, observable outcomes and failure handling.
**Out of scope:** unlisted behavior, silent fallback to vendor cloud, and production guarantees inferred from lab tests.
**Assumptions:** platform identities and tenant context are trusted server-side values; numeric performance targets remain proposed until validated.
**Preconditions:** dependent contracts and external hardware/provider capabilities are explicitly qualified before integration.
**External dependencies:** network, storage, identity, media, notification or operations provider as listed by each requirement.
**ODM dependencies:** firmware/API, rights, capability declarations and test hardware where device-side behavior is required.
**ISP dependencies:** optional identity, account, billing, branding or operations adapters; core camera behavior must remain available without ACS/OSS/BSS.

## Functional requirements

### CAM-28-FR-001 — Lifecycle state

**Normative requirement:** Each device/publisher/viewer lifecycle SHALL use explicit states and legal transitions with current-process/path/media readiness distinguished.

- **Rationale:** Recover devices, publishers and viewers without stale state or cross-session disruption.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** lifecycle state request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** Each device/publisher/viewer lifecycle SHALL use explicit states and legal transitions with current-process/path/media readiness distinguished.
- **Failure behavior:** Killed process cannot remain READY; stop in one viewer does not stop publisher/other readers.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-28-TC-001` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Killed process cannot remain READY; stop in one viewer does not stop publisher/other readers.

### CAM-28-FR-002 — Cleanup/recovery

**Normative requirement:** The platform SHALL bound cleanup/recovery work, surface cleanup errors and reject duplicate active ownership.

- **Rationale:** Recover devices, publishers and viewers without stale state or cross-session disruption.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** cleanup/recovery request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The platform SHALL bound cleanup/recovery work, surface cleanup errors and reject duplicate active ownership.
- **Failure behavior:** Repeated fault cycles return processes/readers/session maps to baseline.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-28-TC-002` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Repeated fault cycles return processes/readers/session maps to baseline.

### CAM-28-FR-003 — Failover

**Normative requirement:** The service SHALL document which state is recreated, reconciled or failed closed after each process/node restart.

- **Rationale:** Recover devices, publishers and viewers without stale state or cross-session disruption.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** failover request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The service SHALL document which state is recreated, reconciled or failed closed after each process/node restart.
- **Failure behavior:** Component restart test produces bounded recovery and no orphaned authorization.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-28-TC-003` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Component restart test produces bounded recovery and no orphaned authorization.

## Non-functional requirements

- **Normative measurable NFR (CAM-28-NFR-001):** This contract SHALL measure Revocation, cleanup, offline detection, reconnect and persisted state against NPR-07, NPR-08, NPR-09, NPR-10, NPR-12 in [14-verification-strategy.md](../14-verification-strategy.md). Every numeric threshold is PROPOSED — REQUIRES VALIDATION; product and operations approval is required before gate use. Compare using the defined boundary, percentile/window and evidence; record a failed or blocked measurement explicitly.
- **Throughput/availability/scalability:** capacity is bounded by configured tenant, device, stream and relay quotas. Numeric targets are **PROPOSED — REQUIRES VALIDATION** against workload and deployment.
- **Security/privacy:** TLS for network traffic, least-privilege authorization, scoped secrets, auditable privileged actions, redaction, and retention limits are mandatory.
- **Resource consumption:** set per-device CPU/memory/uplink and per-viewer bandwidth budgets from measurement; reject work before resource exhaustion.
- **Recovery:** establish measured detection, reconnect, cleanup and state-reconciliation bounds before pilot sign-off.
- **Compatibility/maintainability/observability:** version schemas, preserve additive compatibility within a supported window, expose structured non-secret outcome and provenance.

## Interface contract

**Interface readiness:** Defined operation references: IF-007. Requirements blocked pending domain interface definition: CAM-28-FR-002, CAM-28-FR-003, CAM-28-NFR-001. These are implementation blockers; do not infer endpoint behavior from this contract prose.

- **Logical operations:** `Failover` operations are exposed only via the owner component; map them to versioned API/protocol messages before implementation.
- **Request context:** `request_id`, authenticated `actor_id`, trusted `tenant_id`, `target_id`, `issued_at`, `expires_at`, `schema_version`; caller-supplied identity fields are data only, never authority.
- **Success response:** `{ "operation_id": "opaque", "status": "accepted|completed", "observed_at": "RFC3339", "result": {} }` (exact schema is owned by CAM-29).
- **Error response:** `{ "error": { "code": "UNAUTHENTICATED|FORBIDDEN|NOT_FOUND|CONFLICT|INVALID|UNAVAILABLE|TIMEOUT|QUOTA_EXCEEDED|UNKNOWN", "message": "safe summary", "correlation_id": "opaque", "retryable": false } }`.
- **Authentication/authorization:** authenticated principal and tenant come from trusted middleware; device requests use CAM-01 credentials; permissions are action and target scoped.
- **Timeout/retry/idempotency:** bounded deadlines are returned as `TIMEOUT` or `UNKNOWN`; retry only idempotent operations or same idempotency key; never retry destructive device actions blindly.
- **Backward compatibility:** schema is versioned; additive optional fields only within major version; semantic changes require explicit migration/deprecation.

## State machine

```mermaid
stateDiagram-v2
  [*] --> HEALTHY
  HEALTHY --> DEGRADED: dependency/process/path health fails
  DEGRADED --> DETECTING: failure boundary identified
  DETECTING --> RECOVERING: bounded recovery action starts
  RECOVERING --> RECONCILING: dependency responds; ownership/state checked
  RECONCILING --> HEALTHY: publisher/path/reader state is authoritative and consistent
  RECOVERING --> FAILED_CLOSED: cleanup or recovery deadline expires
  RECONCILING --> FAILED_CLOSED: ownership remains ambiguous
  FAILED_CLOSED --> RECOVERING: explicit authorized retry after inspection
  FAILED_CLOSED --> [*]
```

### State transition table

| From | To | Event / guard | State effect | Deadline and persistence | Recovery |
|---|---|---|---|---|---|
| `HEALTHY` | `DEGRADED` | dependency/process/path health fails | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-07, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `DEGRADED` | `DETECTING` | failure boundary identified | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-07, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `DETECTING` | `RECOVERING` | bounded recovery action starts | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-07, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `RECOVERING` | `RECONCILING` | dependency responds; ownership/state checked | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-07, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `RECONCILING` | `HEALTHY` | publisher/path/reader state is authoritative and consistent | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-07, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `RECOVERING` | `FAILED_CLOSED` | cleanup or recovery deadline expires | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-07, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `RECONCILING` | `FAILED_CLOSED` | ownership remains ambiguous | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-07, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `FAILED_CLOSED` | `RECOVERING` | explicit authorized retry after inspection | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-07, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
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

### CAM-28-TC-001

- **Requirement IDs:** CAM-28-FR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Lifecycle state and satisfy the stated preconditions. Invoke lifecycle state request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Killed process cannot remain READY; stop in one viewer does not stop publisher/other readers.. Then inject this contract failure case: Killed process cannot remain READY; stop in one viewer does not stop publisher/other readers.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Killed process cannot remain READY; stop in one viewer does not stop publisher/other readers.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-28-TC-002

- **Requirement IDs:** CAM-28-FR-002
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Cleanup/recovery and satisfy the stated preconditions. Invoke cleanup/recovery request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Repeated fault cycles return processes/readers/session maps to baseline.. Then inject this contract failure case: Repeated fault cycles return processes/readers/session maps to baseline.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Repeated fault cycles return processes/readers/session maps to baseline.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-28-TC-003

- **Requirement IDs:** CAM-28-FR-003, CAM-28-NFR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Failover and satisfy the stated preconditions. Invoke failover request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Component restart test produces bounded recovery and no orphaned authorization.. Then inject this contract failure case: Component restart test produces bounded recovery and no orphaned authorization.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Component restart test produces bounded recovery and no orphaned authorization.
- **NFR measurement:** measure Revocation, cleanup, offline detection, reconnect and persisted state using NPR-07, NPR-08, NPR-09, NPR-10, NPR-12; record start/end timestamps, sample/window and target approval disposition. A proposed threshold is not an approved release SLO.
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
