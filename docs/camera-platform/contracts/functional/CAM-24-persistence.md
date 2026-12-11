# CAM-24 — Platform Persistence and State Management

## Contract metadata

- **Contract ID:** CAM-24
- **Version:** 1.0.0 (proposed contract; approval pending)
- **Status:** IMPLEMENTED_PARTIALLY_VERIFIED for current implementation; target contract is proposed
- **Product scope:** ISP-branded NexSutra Wi-Fi camera platform; initially TechMind Nepal pilot
- **Component owner:** Persistence layer
- **Dependencies:** None (foundational or external qualification contract)
- **Related contracts:** See dependency map; this list is informational, not a hard prerequisite.
- **Existing repository implementation:** IMPLEMENTED_PARTIALLY_VERIFIED
- **Evidence references:** PostgreSQL now persists device credential state and CAM-OWN-05A camera ownership, intended tenant, claim-secret digest, and ownership audit events. Ownership claim and event writes share one transaction. Media grants/live sessions remain process-local. See `migrations/002_camera_device_credentials.sql`, `migrations/003_camera_ownership.sql`, and `internal/camera/ownership/postgresstore` at commit `8c2d52a2abe402ab2e1df8872b12fb5087db241c`.

### Current implementation evidence (CAM-OWN-05A)

The owner association, tenant assignment and claim proof lifecycle survive a
fresh PostgreSQL pool and are protected by transactional claim/release updates.
This does not establish durable media grants, a general camera registry, backup
and restore targets, or multi-replica coordination. The PostgreSQL integration
suite, including tenant mismatch, concurrent claim, revocation, and fresh-pool
checks, passed; see the [engineering status](../../ENGINEERING-STATUS.md).

## Functional purpose

Define durable ownership, device, command, event and session data with recovery semantics.

## Scope boundaries

**In scope:** normative requirements below for the named function, including tenant context, observable outcomes and failure handling.
**Out of scope:** unlisted behavior, silent fallback to vendor cloud, and production guarantees inferred from lab tests.
**Assumptions:** platform identities and tenant context are trusted server-side values; numeric performance targets remain proposed until validated.
**Preconditions:** dependent contracts and external hardware/provider capabilities are explicitly qualified before integration.
**External dependencies:** network, storage, identity, media, notification or operations provider as listed by each requirement.
**ODM dependencies:** firmware/API, rights, capability declarations and test hardware where device-side behavior is required.
**ISP dependencies:** optional identity, account, billing, branding or operations adapters; core camera behavior must remain available without ACS/OSS/BSS.

## Functional requirements

### CAM-24-FR-001 — Persistence ownership

**Normative requirement:** Each domain SHALL declare its system of record, transaction boundary, retention and migration owner before persistence is added.

- **Rationale:** Define durable ownership, device, command, event and session data with recovery semantics.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** persistence ownership request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** Each domain SHALL declare its system of record, transaction boundary, retention and migration owner before persistence is added.
- **Failure behavior:** Schema inventory assigns one owner and no competing writes for each entity.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-24-TC-001` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Schema inventory assigns one owner and no competing writes for each entity.

### CAM-24-FR-002 — Transactions/migrations

**Normative requirement:** Persistent lifecycle changes SHALL use versioned migrations and atomic updates for ownership, credential state and audit linkage.

- **Rationale:** Define durable ownership, device, command, event and session data with recovery semantics.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** transactions/migrations request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** Persistent lifecycle changes SHALL use versioned migrations and atomic updates for ownership, credential state and audit linkage.
- **Failure behavior:** Migration rollback/forward tests preserve referential integrity and tenant scope.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-24-TC-002` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Migration rollback/forward tests preserve referential integrity and tenant scope.

### CAM-24-FR-003 — Recovery

**Normative requirement:** The platform SHALL define backup, restore, RPO/RTO targets and reconcile ephemeral media/device sessions after restart.

- **Rationale:** Define durable ownership, device, command, event and session data with recovery semantics.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** recovery request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The platform SHALL define backup, restore, RPO/RTO targets and reconcile ephemeral media/device sessions after restart.
- **Failure behavior:** Restore exercise meets approved target and no stale session is reported active.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-24-TC-003` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Restore exercise meets approved target and no stale session is reported active.

## Non-functional requirements

- **Normative measurable NFR (CAM-24-NFR-001):** This contract SHALL measure Persistence transaction commit against NPR-12 in [14-verification-strategy.md](../14-verification-strategy.md). Every numeric threshold is PROPOSED — REQUIRES VALIDATION; product and operations approval is required before gate use. Compare using the defined boundary, percentile/window and evidence; record a failed or blocked measurement explicitly.
- **Throughput/availability/scalability:** capacity is bounded by configured tenant, device, stream and relay quotas. Numeric targets are **PROPOSED — REQUIRES VALIDATION** against workload and deployment.
- **Security/privacy:** TLS for network traffic, least-privilege authorization, scoped secrets, auditable privileged actions, redaction, and retention limits are mandatory.
- **Resource consumption:** set per-device CPU/memory/uplink and per-viewer bandwidth budgets from measurement; reject work before resource exhaustion.
- **Recovery:** establish measured detection, reconnect, cleanup and state-reconciliation bounds before pilot sign-off.
- **Compatibility/maintainability/observability:** version schemas, preserve additive compatibility within a supported window, expose structured non-secret outcome and provenance.

## Interface contract

**Interface readiness:** No operation is defined in `interfaces.json`. Requirements blocked pending domain interface definition: CAM-24-FR-001, CAM-24-FR-002, CAM-24-FR-003, CAM-24-NFR-001. These are implementation blockers; do not infer endpoint behavior from this contract prose.

- **Logical operations:** `Recovery` operations are exposed only via the owner component; map them to versioned API/protocol messages before implementation.
- **Request context:** `request_id`, authenticated `actor_id`, trusted `tenant_id`, `target_id`, `issued_at`, `expires_at`, `schema_version`; caller-supplied identity fields are data only, never authority.
- **Success response:** `{ "operation_id": "opaque", "status": "accepted|completed", "observed_at": "RFC3339", "result": {} }` (exact schema is owned by CAM-29).
- **Error response:** `{ "error": { "code": "UNAUTHENTICATED|FORBIDDEN|NOT_FOUND|CONFLICT|INVALID|UNAVAILABLE|TIMEOUT|QUOTA_EXCEEDED|UNKNOWN", "message": "safe summary", "correlation_id": "opaque", "retryable": false } }`.
- **Authentication/authorization:** authenticated principal and tenant come from trusted middleware; device requests use CAM-01 credentials; permissions are action and target scoped.
- **Timeout/retry/idempotency:** bounded deadlines are returned as `TIMEOUT` or `UNKNOWN`; retry only idempotent operations or same idempotency key; never retry destructive device actions blindly.
- **Backward compatibility:** schema is versioned; additive optional fields only within major version; semantic changes require explicit migration/deprecation.

**Pilot interface refinement:** Atomic assignment/proof consumption, grant/session ownership, exclusive talk lease, idempotency retention, and restart reconciliation are specified in [the pilot contract supplement](../22-pilot-contract-completion.md). Database technology and audit durability remain decisions OD-12/OD-21.

## State machine

```mermaid
stateDiagram-v2
  [*] --> UNINITIALIZED
  UNINITIALIZED --> MIGRATING: versioned migration begins
  MIGRATING --> READY: migration and integrity checks pass
  MIGRATING --> FAILED: migration fails; service remains unavailable for writes
  READY --> COMMITTING: transaction accepted
  COMMITTING --> COMMITTED: durable commit acknowledged
  COMMITTING --> FAILED: transaction aborts or outcome uncertain
  COMMITTED --> READY: operation returned
  READY --> RESTORING: approved restore starts
  RESTORING --> RECONCILING: persisted state restored; ephemeral sessions fenced
  RECONCILING --> READY: device/media state reconciled or failed closed
  FAILED --> RESTORING: operator starts recovery
```

### State transition table

| From | To | Event / guard | State effect | Deadline and persistence | Recovery |
|---|---|---|---|---|---|
| `UNINITIALIZED` | `MIGRATING` | versioned migration begins | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `MIGRATING` | `READY` | migration and integrity checks pass | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `MIGRATING` | `FAILED` | migration fails; service remains unavailable for writes | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `READY` | `COMMITTING` | transaction accepted | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `COMMITTING` | `COMMITTED` | durable commit acknowledged | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `COMMITTING` | `FAILED` | transaction aborts or outcome uncertain | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `COMMITTED` | `READY` | operation returned | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `READY` | `RESTORING` | approved restore starts | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `RESTORING` | `RECONCILING` | persisted state restored; ephemeral sessions fenced | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `RECONCILING` | `READY` | device/media state reconciled or failed closed | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `FAILED` | `RESTORING` | operator starts recovery | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-12 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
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

### CAM-24-TC-001

- **Requirement IDs:** CAM-24-FR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Persistence ownership and satisfy the stated preconditions. Invoke persistence ownership request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Schema inventory assigns one owner and no competing writes for each entity.. Then inject this contract failure case: Schema inventory assigns one owner and no competing writes for each entity.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Schema inventory assigns one owner and no competing writes for each entity.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-24-TC-002

- **Requirement IDs:** CAM-24-FR-002
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Transactions/migrations and satisfy the stated preconditions. Invoke transactions/migrations request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Migration rollback/forward tests preserve referential integrity and tenant scope.. Then inject this contract failure case: Migration rollback/forward tests preserve referential integrity and tenant scope.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Migration rollback/forward tests preserve referential integrity and tenant scope.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-24-TC-003

- **Requirement IDs:** CAM-24-FR-003, CAM-24-NFR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Seed a fixture for Recovery and satisfy the stated preconditions. Invoke recovery request or lifecycle event. through the owning interface using an accepted input. Capture response, authoritative state and side-effect count; assert: Restore exercise meets approved target and no stale session is reported active.. Then inject this contract failure case: Restore exercise meets approved target and no stale session is reported active.; verify it is reported and no prohibited side effect occurs.
- **Test input:** use accepted/rejected values defined by the referenced interface and fixture profile.
- **Expected result:** Restore exercise meets approved target and no stale session is reported active.
- **NFR measurement:** measure Persistence transaction commit using NPR-12; record start/end timestamps, sample/window and target approval disposition. A proposed threshold is not an approved release SLO.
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
