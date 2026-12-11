# CAM-35 — Commercial Unit Economics and Capacity Planning

## Contract metadata

- **Contract ID:** CAM-35
- **Version:** 1.0.0 (proposed contract; approval pending)
- **Status:** CONTRACT_ONLY for current implementation; target contract is proposed
- **Product scope:** ISP-branded NexSutra Wi-Fi camera platform; initially TechMind Nepal pilot
- **Component owner:** Product + finance + platform engineering
- **Dependencies:** CAM-25, CAM-30
- **Related contracts:** See dependency map; this list is informational, not a hard prerequisite.
- **Existing repository implementation:** CONTRACT_ONLY
- **Evidence references:** `ADR lists initial targets and requires measurement; no evidenced cost model or vendor quote found`

## Functional purpose

Model technical cost drivers and capacity before product pricing or commitments.

## Scope boundaries

**In scope:** normative requirements below for the named function, including tenant context, observable outcomes and failure handling.
**Out of scope:** unlisted behavior, silent fallback to vendor cloud, and production guarantees inferred from lab tests.
**Assumptions:** platform identities and tenant context are trusted server-side values; numeric performance targets remain proposed until validated.
**Preconditions:** dependent contracts and external hardware/provider capabilities are explicitly qualified before integration.
**External dependencies:** network, storage, identity, media, notification or operations provider as listed by each requirement.
**ODM dependencies:** firmware/API, rights, capability declarations and test hardware where device-side behavior is required.
**ISP dependencies:** optional identity, account, billing, branding or operations adapters; core camera behavior must remain available without ACS/OSS/BSS.

## Functional requirements

### CAM-35-FR-001 — Cost model

**Normative requirement:** The product owner SHALL maintain scenario-based cost models for idle camera, viewer-hours, TURN relay, recording, signaling and operations.

- **Rationale:** Model technical cost drivers and capacity before product pricing or commitments.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** cost model request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The product owner SHALL maintain scenario-based cost models for idle camera, viewer-hours, TURN relay, recording, signaling and operations.
- **Failure behavior:** Each scenario states assumptions, source, sensitivity and confidence; no unsupported price claim.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-35-TC-001` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Each scenario states assumptions, source, sensitivity and confidence; no unsupported price claim.

### CAM-35-FR-002 — Capacity model

**Normative requirement:** The platform team SHALL validate capacity against measured bitrate, fan-out, connection, storage and recovery data for selected hardware/deployment.

- **Rationale:** Model technical cost drivers and capacity before product pricing or commitments.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** capacity model request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The platform team SHALL validate capacity against measured bitrate, fan-out, connection, storage and recovery data for selected hardware/deployment.
- **Failure behavior:** Capacity worksheet ties each limit to reproducible test evidence and safety headroom.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-35-TC-002` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Capacity worksheet ties each limit to reproducible test evidence and safety headroom.

### CAM-35-FR-003 — Commercial dependencies

**Normative requirement:** Product pricing SHALL identify recurring license, cloud, bandwidth, support, ODM, certification and tax/legal costs separately.

- **Rationale:** Model technical cost drivers and capacity before product pricing or commitments.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** commercial dependencies request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** Product pricing SHALL identify recurring license, cloud, bandwidth, support, ODM, certification and tax/legal costs separately.
- **Failure behavior:** Approval checklist has owners and evidence for every material cost category.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-35-TC-003` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Approval checklist has owners and evidence for every material cost category.

## Non-functional requirements

- **Normative measurable NFR (CAM-35-NFR-001):** This contract SHALL measure Low/base/high scenario cost evidence completeness against NPR-20 in [14-verification-strategy.md](../14-verification-strategy.md). Every numeric threshold is PROPOSED — REQUIRES VALIDATION; product and operations approval is required before gate use. Compare using the defined boundary, percentile/window and evidence; record a failed or blocked measurement explicitly.
- **Throughput/availability/scalability:** capacity is bounded by configured tenant, device, stream and relay quotas. Numeric targets are **PROPOSED — REQUIRES VALIDATION** against workload and deployment.
- **Security/privacy:** TLS for network traffic, least-privilege authorization, scoped secrets, auditable privileged actions, redaction, and retention limits are mandatory.
- **Resource consumption:** set per-device CPU/memory/uplink and per-viewer bandwidth budgets from measurement; reject work before resource exhaustion.
- **Recovery:** establish measured detection, reconnect, cleanup and state-reconciliation bounds before pilot sign-off.
- **Compatibility/maintainability/observability:** version schemas, preserve additive compatibility within a supported window, expose structured non-secret outcome and provenance.

## Interface contract

**Interface readiness:** No operation is defined in `interfaces.json`. Requirements blocked pending domain interface definition: CAM-35-FR-001, CAM-35-FR-002, CAM-35-FR-003, CAM-35-NFR-001. These are implementation blockers; do not infer endpoint behavior from this contract prose.

- **Logical operations:** `Commercial dependencies` operations are exposed only via the owner component; map them to versioned API/protocol messages before implementation.
- **Request context:** `request_id`, authenticated `actor_id`, trusted `tenant_id`, `target_id`, `issued_at`, `expires_at`, `schema_version`; caller-supplied identity fields are data only, never authority.
- **Success response:** `{ "operation_id": "opaque", "status": "accepted|completed", "observed_at": "RFC3339", "result": {} }` (exact schema is owned by CAM-29).
- **Error response:** `{ "error": { "code": "UNAUTHENTICATED|FORBIDDEN|NOT_FOUND|CONFLICT|INVALID|UNAVAILABLE|TIMEOUT|QUOTA_EXCEEDED|UNKNOWN", "message": "safe summary", "correlation_id": "opaque", "retryable": false } }`.
- **Authentication/authorization:** authenticated principal and tenant come from trusted middleware; device requests use CAM-01 credentials; permissions are action and target scoped.
- **Timeout/retry/idempotency:** bounded deadlines are returned as `TIMEOUT` or `UNKNOWN`; retry only idempotent operations or same idempotency key; never retry destructive device actions blindly.
- **Backward compatibility:** schema is versioned; additive optional fields only within major version; semantic changes require explicit migration/deprecation.

## State machine

```mermaid
stateDiagram-v2
  [*] --> UNMODELED
  UNMODELED --> INPUTS_COLLECTED: sourced inputs collected
  INPUTS_COLLECTED --> SCENARIOS_CALCULATED: low/base/high model calculated
  SCENARIOS_CALCULATED --> REVIEWED: commercial review passes
  REVIEWED --> APPROVED: approver signs
  UNMODELED --> BLOCKED: dependency/policy failure
  INPUTS_COLLECTED --> BLOCKED: dependency/policy failure
  SCENARIOS_CALCULATED --> BLOCKED: dependency/policy failure
  REVIEWED --> BLOCKED: dependency/policy failure
  APPROVED --> BLOCKED: dependency/policy failure
  BLOCKED --> [*]
```

### State transition table

| From | To | Event / guard | State effect | Deadline and persistence | Recovery |
|---|---|---|---|---|---|
| `UNMODELED` | `INPUTS_COLLECTED` | sourced inputs collected | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-20 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `INPUTS_COLLECTED` | `SCENARIOS_CALCULATED` | low/base/high model calculated | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-20 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `SCENARIOS_CALCULATED` | `REVIEWED` | commercial review passes | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-20 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `REVIEWED` | `APPROVED` | approver signs | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-20 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `UNMODELED` | `BLOCKED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-20 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `INPUTS_COLLECTED` | `BLOCKED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-20 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `SCENARIOS_CALCULATED` | `BLOCKED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-20 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `REVIEWED` | `BLOCKED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-20 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `APPROVED` | `BLOCKED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-20 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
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

### CAM-35-TC-001

- **Requirement IDs:** CAM-35-FR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Cost model and satisfy the stated preconditions. Invoke cost model request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Each scenario states assumptions, source, sensitivity and confidence; no unsupported price claim.. Then inject this contract failure case: Each scenario states assumptions, source, sensitivity and confidence; no unsupported price claim.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Each scenario states assumptions, source, sensitivity and confidence; no unsupported price claim.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-35-TC-002

- **Requirement IDs:** CAM-35-FR-002
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Capacity model and satisfy the stated preconditions. Invoke capacity model request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Capacity worksheet ties each limit to reproducible test evidence and safety headroom.. Then inject this contract failure case: Capacity worksheet ties each limit to reproducible test evidence and safety headroom.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Capacity worksheet ties each limit to reproducible test evidence and safety headroom.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-35-TC-003

- **Requirement IDs:** CAM-35-FR-003, CAM-35-NFR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Commercial dependencies and satisfy the stated preconditions. Invoke commercial dependencies request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Approval checklist has owners and evidence for every material cost category.. Then inject this contract failure case: Approval checklist has owners and evidence for every material cost category.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Approval checklist has owners and evidence for every material cost category.
- **NFR measurement:** measure Low/base/high scenario cost evidence completeness using NPR-20; record start/end timestamps, sample/window and target approval disposition. A proposed threshold is not an approved release SLO.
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
