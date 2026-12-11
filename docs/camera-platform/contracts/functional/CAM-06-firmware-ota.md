# CAM-06 — Firmware and OTA Management

## Contract metadata

- **Contract ID:** CAM-06
- **Version:** 1.0.0 (proposed contract; approval pending)
- **Status:** NOT_IMPLEMENTED for current implementation; target contract is proposed
- **Product scope:** ISP-branded NexSutra Wi-Fi camera platform; initially TechMind Nepal pilot
- **Component owner:** Firmware service + device updater
- **Dependencies:** CAM-01, CAM-07, CAM-22
- **Related contracts:** See dependency map; this list is informational, not a hard prerequisite.
- **Existing repository implementation:** NOT_IMPLEMENTED
- **Evidence references:** `No signed firmware manifest, updater, rollout service or OTA test found`

## Functional purpose

Deliver authenticated updates while containing fleet-wide update failures.

## Scope boundaries

**In scope:** normative requirements below for the named function, including tenant context, observable outcomes and failure handling.
**Out of scope:** unlisted behavior, silent fallback to vendor cloud, and production guarantees inferred from lab tests.
**Assumptions:** platform identities and tenant context are trusted server-side values; numeric performance targets remain proposed until validated.
**Preconditions:** dependent contracts and external hardware/provider capabilities are explicitly qualified before integration.
**External dependencies:** network, storage, identity, media, notification or operations provider as listed by each requirement.
**ODM dependencies:** firmware/API, rights, capability declarations and test hardware where device-side behavior is required.
**ISP dependencies:** optional identity, account, billing, branding or operations adapters; core camera behavior must remain available without ACS/OSS/BSS.

## Functional requirements

### CAM-06-FR-001 — Signed artifact

**Normative requirement:** The updater SHALL verify a vendor-authorized signature, hardware compatibility, version policy and artifact integrity before installation.

- **Rationale:** Deliver authenticated updates while containing fleet-wide update failures.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** signed artifact request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The updater SHALL verify a vendor-authorized signature, hardware compatibility, version policy and artifact integrity before installation.
- **Failure behavior:** Any verification mismatch prevents installation and emits a reason code.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-06-TC-001` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Any verification mismatch prevents installation and emits a reason code.

### CAM-06-FR-002 — Staged rollout

**Normative requirement:** The release service SHALL advance updates through configured cohorts and pause automatically at explicit failure thresholds.

- **Rationale:** Deliver authenticated updates while containing fleet-wide update failures.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** staged rollout request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The release service SHALL advance updates through configured cohorts and pause automatically at explicit failure thresholds.
- **Failure behavior:** Canary failure halts promotion without affecting unselected devices.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-06-TC-002` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Canary failure halts promotion without affecting unselected devices.

### CAM-06-FR-003 — Recovery

**Normative requirement:** The device/update protocol SHALL expose success, failure and recovery state and SHALL return to a bootable supported version where hardware supports rollback.

- **Rationale:** Deliver authenticated updates while containing fleet-wide update failures.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** recovery request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The device/update protocol SHALL expose success, failure and recovery state and SHALL return to a bootable supported version where hardware supports rollback.
- **Failure behavior:** Power loss and failed boot leave the device in documented recoverable state.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-06-TC-003` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Power loss and failed boot leave the device in documented recoverable state.

## Non-functional requirements

- **Normative measurable NFR (CAM-06-NFR-001):** This contract SHALL measure Signed-image/model/version rejection before installation against NPR-15 in [14-verification-strategy.md](../14-verification-strategy.md). Every numeric threshold is PROPOSED — REQUIRES VALIDATION; product and operations approval is required before gate use. Compare using the defined boundary, percentile/window and evidence; record a failed or blocked measurement explicitly.
- **Throughput/availability/scalability:** capacity is bounded by configured tenant, device, stream and relay quotas. Numeric targets are **PROPOSED — REQUIRES VALIDATION** against workload and deployment.
- **Security/privacy:** TLS for network traffic, least-privilege authorization, scoped secrets, auditable privileged actions, redaction, and retention limits are mandatory.
- **Resource consumption:** set per-device CPU/memory/uplink and per-viewer bandwidth budgets from measurement; reject work before resource exhaustion.
- **Recovery:** establish measured detection, reconnect, cleanup and state-reconciliation bounds before pilot sign-off.
- **Compatibility/maintainability/observability:** version schemas, preserve additive compatibility within a supported window, expose structured non-secret outcome and provenance.

## Interface contract

**Interface readiness:** No operation is defined in `interfaces.json`. Requirements blocked pending domain interface definition: CAM-06-FR-001, CAM-06-FR-002, CAM-06-FR-003, CAM-06-NFR-001. These are implementation blockers; do not infer endpoint behavior from this contract prose.

- **Logical operations:** `Recovery` operations are exposed only via the owner component; map them to versioned API/protocol messages before implementation.
- **Request context:** `request_id`, authenticated `actor_id`, trusted `tenant_id`, `target_id`, `issued_at`, `expires_at`, `schema_version`; caller-supplied identity fields are data only, never authority.
- **Success response:** `{ "operation_id": "opaque", "status": "accepted|completed", "observed_at": "RFC3339", "result": {} }` (exact schema is owned by CAM-29).
- **Error response:** `{ "error": { "code": "UNAUTHENTICATED|FORBIDDEN|NOT_FOUND|CONFLICT|INVALID|UNAVAILABLE|TIMEOUT|QUOTA_EXCEEDED|UNKNOWN", "message": "safe summary", "correlation_id": "opaque", "retryable": false } }`.
- **Authentication/authorization:** authenticated principal and tenant come from trusted middleware; device requests use CAM-01 credentials; permissions are action and target scoped.
- **Timeout/retry/idempotency:** bounded deadlines are returned as `TIMEOUT` or `UNKNOWN`; retry only idempotent operations or same idempotency key; never retry destructive device actions blindly.
- **Backward compatibility:** schema is versioned; additive optional fields only within major version; semantic changes require explicit migration/deprecation.

## State machine

```mermaid
stateDiagram-v2
  [*] --> CURRENT
  CURRENT --> STAGED: approved cohort stages artifact
  STAGED --> VERIFYING: device verifies signature model and version
  VERIFYING --> DOWNLOADING: integrity checks pass
  VERIFYING --> REJECTED: invalid signer model or version
  DOWNLOADING --> INSTALLING: complete artifact verified
  INSTALLING --> REBOOTING: boot slot/install committed
  REBOOTING --> HEALTH_CHECK: device reconnects
  HEALTH_CHECK --> CURRENT: target version and health confirmed
  HEALTH_CHECK --> ROLLBACK: health check fails and rollback is supported
  HEALTH_CHECK --> RECOVERY_REQUIRED: boot fails without rollback support
  DOWNLOADING --> CURRENT: interrupted download leaves current image active
  INSTALLING --> ROLLBACK: interruption recovers prior bootable image
  ROLLBACK --> CURRENT: previous image verified
  REJECTED --> CURRENT: current image remains active
  RECOVERY_REQUIRED --> [*]
```

### State transition table

| From | To | Event / guard | State effect | Deadline and persistence | Recovery |
|---|---|---|---|---|---|
| `CURRENT` | `STAGED` | approved cohort stages artifact | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `STAGED` | `VERIFYING` | device verifies signature model and version | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `VERIFYING` | `DOWNLOADING` | integrity checks pass | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `VERIFYING` | `REJECTED` | invalid signer model or version | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `DOWNLOADING` | `INSTALLING` | complete artifact verified | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `INSTALLING` | `REBOOTING` | boot slot/install committed | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `REBOOTING` | `HEALTH_CHECK` | device reconnects | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `HEALTH_CHECK` | `CURRENT` | target version and health confirmed | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `HEALTH_CHECK` | `ROLLBACK` | health check fails and rollback is supported | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `HEALTH_CHECK` | `RECOVERY_REQUIRED` | boot fails without rollback support | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `DOWNLOADING` | `CURRENT` | interrupted download leaves current image active | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `INSTALLING` | `ROLLBACK` | interruption recovers prior bootable image | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `ROLLBACK` | `CURRENT` | previous image verified | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `REJECTED` | `CURRENT` | current image remains active | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-15 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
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

### CAM-06-TC-001

- **Requirement IDs:** CAM-06-FR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** on a qualified device or power-failure fixture, stage a correctly signed compatible image and verify its digest before install. Separately submit a corrupted signature, wrong-model image, revoked signer and forbidden downgrade. Capture bootloader decision, installed version and audit record for each attempt.
- **Expected result:** Any verification mismatch prevents installation and emits a reason code.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-06-TC-002

- **Requirement IDs:** CAM-06-FR-002
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** define cohort size and failure threshold before launch. Update the canary cohort, inject a failed health result at the threshold, and observe rollout pause. Confirm non-canary devices stay on the original version and duplicate rollout requests do not enroll devices twice.
- **Expected result:** Canary failure halts promotion without affecting unselected devices.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-06-TC-003

- **Requirement IDs:** CAM-06-FR-003, CAM-06-NFR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** interrupt power during download, after image verification, during install, and before boot health confirmation on a hardware fixture with an approved recovery mechanism. Reboot after each interruption; record boot slot/image digest/version, recovery state, registry-reported version and whether rollout promotion remains paused. Test a device without rollback support and require its documented recovery path.
- **Expected result:** No unverified image is marked current; every interruption ends in the old supported image, a confirmed new image, or an explicit RECOVERY_REQUIRED state with a documented vendor recovery action.
- **NFR measurement:** measure Signed-image/model/version rejection before installation using NPR-15; record start/end timestamps, sample/window and target approval disposition. A proposed threshold is not an approved release SLO.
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
