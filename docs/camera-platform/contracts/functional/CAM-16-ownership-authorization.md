# CAM-16 — Camera Ownership and Authorization

## Contract metadata

- **Contract ID:** CAM-16
- **Version:** 1.0.0 (proposed contract; approval pending)
- **Status:** IMPLEMENTED_PARTIALLY_VERIFIED for current implementation; target contract is proposed
- **Product scope:** ISP-branded NexSutra Wi-Fi camera platform; initially TechMind Nepal pilot
- **Component owner:** Ownership/authorization service
- **Dependencies:** CAM-15, CAM-19, CAM-22, CAM-26, CAM-29
- **Related contracts:** CAM-05, CAM-09, CAM-11, CAM-12, CAM-17, CAM-21.
- **Existing repository implementation:** IMPLEMENTED_PARTIALLY_VERIFIED
- **Evidence references:** Secure-mode camera authorization uses the verified BFF principal and PostgreSQL ownership policy. CAM-OWN-05A adds tenant-bound, one-time claims and owner release; development fixtures are separate. See `internal/camera/api/http.go`, `internal/camera/ownership`, `internal/camera/ownership/postgresstore`, and `migrations/003_camera_ownership.sql` at commit `8c2d52a2abe402ab2e1df8872b12fb5087db241c`.

## Functional purpose

Define who owns, shares, controls and can view each camera, including active revocation.

### Current implementation evidence (CAM-OWN-05A)

The implemented subset persists one owner tenant/subscriber pair per camera. An
authorized device administrator assigns the intended tenant while issuing a
one-time claim secret; the secret hash and tenant assignment are stored in
PostgreSQL. Claims derive tenant and subscriber exclusively from the verified
BFF session. A wrong-tenant claim is denied without consuming the proof, and
ownership release invalidates media access and command authorization. The full
contract remains partial: sharing, transfer/support override, fulfillment-system
verification, and multi-operator/multi-replica administration are not implemented.
Full Go, targeted race, isolated PostgreSQL, and real MediaMTX ownership-release
tests passed for the CAM-OWN-05A commit; details are in the [engineering status](../../ENGINEERING-STATUS.md).

## Scope boundaries

**In scope:** normative requirements below for the named function, including tenant context, observable outcomes and failure handling.
**Out of scope:** unlisted behavior, silent fallback to vendor cloud, and production guarantees inferred from lab tests.
**Assumptions:** platform identities and tenant context are trusted server-side values; numeric performance targets remain proposed until validated.
**Preconditions:** dependent contracts and external hardware/provider capabilities are explicitly qualified before integration.
**External dependencies:** network, storage, identity, media, notification or operations provider as listed by each requirement.
**ODM dependencies:** firmware/API, rights, capability declarations and test hardware where device-side behavior is required.
**ISP dependencies:** optional identity, account, billing, branding or operations adapters; core camera behavior must remain available without ACS/OSS/BSS.

## Functional requirements

### CAM-16-FR-001 — Ownership model

**Normative requirement:** The authorization service SHALL resolve camera ownership and viewer role from trusted identity and persistent tenant-scoped relationships, never caller-supplied subscriber IDs.

- **Rationale:** Define who owns, shares, controls and can view each camera, including active revocation.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** ownership model request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The authorization service SHALL resolve camera ownership and viewer role from trusted identity and persistent tenant-scoped relationships, never caller-supplied subscriber IDs.
- **Failure behavior:** Requests without an active owner or share relationship and all cross-tenant requests are denied; an active share grants only its explicit role actions.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-16-TC-001` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Owner and active same-tenant invitee receive only permitted actions; unshared, expired, revoked and cross-tenant subjects receive no camera data or media.

### CAM-16-FR-002 — Media enforcement

**Normative requirement:** Every media publish/read/signaling path SHALL enforce a short-lived authorization grant bound to actor, camera, tenant, role and session.

- **Rationale:** Define who owns, shares, controls and can view each camera, including active revocation.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** media enforcement request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** Every media publish/read/signaling path SHALL enforce a short-lived authorization grant bound to actor, camera, tenant, role and session.
- **Failure behavior:** Direct path access without grant is denied at the media boundary.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-16-TC-002` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Direct path access without grant is denied at the media boundary.

### CAM-16-FR-003 — Share/revoke

**Normative requirement:** The service SHALL support role-scoped sharing and SHALL terminate active subscriber media sessions after revocation within an approved target. It SHALL deny camera-control operations initiated after revocation; a previously accepted device command SHALL NOT be reported cancelled unless the device confirms cancellation.

- **Rationale:** Define who owns, shares, controls and can view each camera, including active revocation.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** share/revoke request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The service SHALL support role-scoped sharing, deny new grants/control commands after revocation commits, and terminate active subscriber media sessions within the approved target.
- **Failure behavior:** A revoked viewer cannot continue or re-establish the stream after the measured revocation bound. A command accepted before revocation remains completed, failed or outcome-unknown until device evidence resolves it; it is not relabeled cancelled.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-16-TC-003` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Revoked viewers cannot continue or re-establish media after the approved bound; post-revocation control is denied before dispatch; pre-revocation accepted commands preserve their true device outcome.

## Non-functional requirements

- **Normative measurable NFR (CAM-16-NFR-001):** This contract SHALL measure Authorization API and active-access revocation against NPR-01, NPR-07 in [14-verification-strategy.md](../14-verification-strategy.md). Every numeric threshold is PROPOSED — REQUIRES VALIDATION; product and operations approval is required before gate use. Compare using the defined boundary, percentile/window and evidence; record a failed or blocked measurement explicitly.
- **Throughput/availability/scalability:** capacity is bounded by configured tenant, device, stream and relay quotas. Numeric targets are **PROPOSED — REQUIRES VALIDATION** against workload and deployment.
- **Security/privacy:** TLS for network traffic, least-privilege authorization, scoped secrets, auditable privileged actions, redaction, and retention limits are mandatory.
- **Resource consumption:** set per-device CPU/memory/uplink and per-viewer bandwidth budgets from measurement; reject work before resource exhaustion.
- **Recovery:** establish measured detection, reconnect, cleanup and state-reconciliation bounds before pilot sign-off.
- **Compatibility/maintainability/observability:** version schemas, preserve additive compatibility within a supported window, expose structured non-secret outcome and provenance.

## Interface contract

**Interface readiness:** IF-010 claim, IF-006/017 media admission, IF-012 viewer revoke, and IF-027 assignment revoke are specified for the pilot in [the supplement](../22-pilot-contract-completion.md). Household IF-013/014/023 sharing remains out of this slice; current demo checks are not subscriber authorization.

- **Logical operations:** `Share/revoke` operations are exposed only via the owner component; map them to versioned API/protocol messages before implementation.
- **Request context:** `request_id`, authenticated `actor_id`, trusted `tenant_id`, `target_id`, `issued_at`, `expires_at`, `schema_version`; caller-supplied identity fields are data only, never authority.
- **Success response:** `{ "operation_id": "opaque", "status": "accepted|completed", "observed_at": "RFC3339", "result": {} }` (exact schema is owned by CAM-29).
- **Error response:** `{ "error": { "code": "UNAUTHENTICATED|FORBIDDEN|NOT_FOUND|CONFLICT|INVALID|UNAVAILABLE|TIMEOUT|QUOTA_EXCEEDED|UNKNOWN", "message": "safe summary", "correlation_id": "opaque", "retryable": false } }`.
- **Authentication/authorization:** authenticated principal and tenant come from trusted middleware; device requests use CAM-01 credentials; permissions are action and target scoped.
- **Timeout/retry/idempotency:** bounded deadlines are returned as `TIMEOUT` or `UNKNOWN`; retry only idempotent operations or same idempotency key; never retry destructive device actions blindly.
- **Backward compatibility:** schema is versioned; additive optional fields only within major version; semantic changes require explicit migration/deprecation.

## State machine

```mermaid
stateDiagram-v2
  [*] --> UNASSIGNED
  UNASSIGNED --> OWNED: atomic claim commits
  OWNED --> SHARE_PENDING: owner creates scoped invitation
  SHARE_PENDING --> SHARED: invitee accepts before expiry
  SHARE_PENDING --> OWNED: invitation rejected or expires
  SHARED --> REVOKING: owner revokes or share expires
  REVOKING --> REVOKED: grants and active readers are closed
  REVOKED --> OWNED: camera owner remains assigned
  OWNED --> TRANSFER_PENDING: authorized transfer starts
  TRANSFER_PENDING --> OWNED: verification fails; old owner retained
  TRANSFER_PENDING --> TRANSFERRED: new owner committed and old grants revoked
  TRANSFERRED --> [*]
```

### State transition table

| From | To | Event / guard | State effect | Deadline and persistence | Recovery |
|---|---|---|---|---|---|
| `UNASSIGNED` | `OWNED` | atomic claim commits | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-01, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `OWNED` | `SHARE_PENDING` | owner creates scoped invitation | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-01, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `SHARE_PENDING` | `SHARED` | invitee accepts before expiry | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-01, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `SHARE_PENDING` | `OWNED` | invitation rejected or expires | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-01, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `SHARED` | `REVOKING` | owner revokes or share expires | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-01, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `REVOKING` | `REVOKED` | grants and active readers are closed | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-01, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `REVOKED` | `OWNED` | camera owner remains assigned | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-01, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `OWNED` | `TRANSFER_PENDING` | authorized transfer starts | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-01, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `TRANSFER_PENDING` | `OWNED` | verification fails; old owner retained | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-01, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `TRANSFER_PENDING` | `TRANSFERRED` | new owner committed and old grants revoked | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-01, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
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

### Normative role/action matrix

| Role | Inventory/detail | Live view and receive audio | PTZ/snapshot | Configuration/write/reboot/reset | Talkback | Share/revoke | Support metadata | Break-glass live view |
|---|---|---|---|---|---|---|---|---|
| Owner | Assigned cameras | Yes | If capability exists | Yes, subject to device capability and confirmation | Separate explicit permission; off unless granted | Create/revoke household shares | No support-only scope | Not applicable |
| VIEWER share | Only actively shared camera | Yes | No | No | No | No | No | Not applicable |
| CONTROLLER share | Only actively shared camera | Yes | If capability exists | No; owner approval required | Separate explicit permission; off unless granted | No | No | Not applicable |
| Tenant support | Tenant-scoped operational metadata only | No | No | No | No | No | Yes, with case/purpose audit | Only separate owner consent, time limit, approval and audit |
| Platform operator | Minimum platform/tenant metadata needed for operations | No by default | No | No by default | No | No | Approved operational scope only | Separate audited break-glass approval; time limited |

Device capability is never authorization. ISP tenant administrators do not automatically receive subscriber media. Every share is subject/camera/tenant/action/expiry bound. TALKBACK is a separate permission from VIEWER and CONTROLLER and is denied unless the owner explicitly enables it and CAM-12 policy permits the active session. Break-glass media access is not in the initial pilot unless separately approved.

- **Trust boundaries:** device firmware ↔ public platform edge; subscriber/admin client ↔ API; control plane ↔ media plane; tenant ↔ tenant; platform ↔ ODM/ISP/provider.
- **Threats:** spoofed device/tenant, replay, token theft, IDOR, direct media bypass, stale grants, command abuse, secret/media leakage, DoS and supply-chain compromise.
- **Required controls:** mutual/device authentication where supported; authenticated subscriber/admin identity; target- and tenant-bound authorization; encryption; managed rotation/revocation; least privilege; rate/resource limits; auditable policy decisions.
- **Logging restrictions:** never record passwords, private keys, bearer tokens, full signed media URLs, raw audio/video, full SDP/ICE credentials, or Wi-Fi credentials.
- **Revocation:** invalidate future requests and terminate active control/media access according to an approved, tested target.
- **Tenant isolation:** every identifier lookup and persistence query derives tenant from verified principal, not an arbitrary caller header/body field.

## Verification contract

### CAM-16-TC-001

- **Requirement IDs:** CAM-16-FR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** create one owner, one invited VIEWER, one invited CONTROLLER, one unshared same-tenant subject and one other-tenant subject. Accept only the first two shares. Request inventory/detail/live/PTZ/talkback/configuration as each role and compare each outcome with the role/action matrix.
- **Expected result:** Owner and invitees are allowed only matrix actions; unshared and cross-tenant subjects are denied; VIEWER/CONTROLLER do not gain talkback or configuration permission implicitly.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-16-TC-002

- **Requirement IDs:** CAM-16-FR-002
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** issue a grant to an authorized viewer, then attempt anonymous, wrong-subject, wrong-camera, wrong-tenant, expired and revoked direct media reads against the media origin; retain the valid viewer session as a positive control.
- **Expected result:** Only the currently authorized grant can establish/read media; the positive control decodes frames and every negative case is denied at the media boundary.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-16-TC-003

- **Requirement IDs:** CAM-16-FR-003, CAM-16-NFR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** invite and accept a VIEWER, start a real media reader, revoke the share while frames are advancing, attempt an immediate reconnect with the old grant, and compare closure time with the approved CAM-16 revocation target. Repeat with a CONTROLLER and revoke race.
- **Expected result:** Revoked viewer cannot continue or re-establish the stream after the measured revocation bound.
- **NFR measurement:** measure Authorization API and active-access revocation using NPR-01, NPR-07; record start/end timestamps, sample/window and target approval disposition. A proposed threshold is not an approved release SLO.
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
