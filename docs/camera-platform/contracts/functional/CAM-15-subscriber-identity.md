# CAM-15 — Subscriber Identity and Authentication

## Contract metadata

- **Contract ID:** CAM-15
- **Version:** 1.0.0 (proposed contract; approval pending)
- **Status:** IMPLEMENTED_PARTIALLY_VERIFIED for current implementation; target contract is proposed
- **Product scope:** ISP-branded NexSutra Wi-Fi camera platform; initially TechMind Nepal pilot
- **Component owner:** Identity gateway
- **Dependencies:** CAM-19, CAM-26, CAM-29
- **Related contracts:** CAM-16, CAM-17, CAM-18, CAM-20.
- **Existing repository implementation:** IMPLEMENTED_PARTIALLY_VERIFIED
- **Evidence references:** Secure deployment has an Authentik-compatible OIDC/BFF session flow, verified principal/tenant context, logout invalidation, and protected camera API routing. Relevant implementation is under `internal/camera/identity`; BFF and ownership API tests passed at CAM-OWN-05A commit `8c2d52a2abe402ab2e1df8872b12fb5087db241c`.

## Functional purpose

Authenticate subscribers and establish authoritative roles and tenant context.

**Implementation boundary:** The secure camera API uses the configured OIDC provider through the server-side BFF; subscriber identity and tenant come from verified session context, never caller-supplied IDs. Login, session lookup, logout, and API session authentication exist and have tests. Native app integration, ISP account/tenant lifecycle, multi-provider federation operations, and complete account recovery remain outside the implemented subset.

## Scope boundaries

**In scope:** normative requirements below for the named function, including tenant context, observable outcomes and failure handling.
**Out of scope:** unlisted behavior, silent fallback to vendor cloud, and production guarantees inferred from lab tests.
**Assumptions:** platform identities and tenant context are trusted server-side values; numeric performance targets remain proposed until validated.
**Preconditions:** dependent contracts and external hardware/provider capabilities are explicitly qualified before integration.
**External dependencies:** network, storage, identity, media, notification or operations provider as listed by each requirement.
**ODM dependencies:** firmware/API, rights, capability declarations and test hardware where device-side behavior is required.
**ISP dependencies:** optional identity, account, billing, branding or operations adapters; core camera behavior must remain available without ACS/OSS/BSS.

## Functional requirements

### CAM-15-FR-001 — Login

**Normative requirement:** The identity boundary SHALL authenticate subscriber credentials or a configured trusted ISP federation and issue a tenant-bound session.

- **Rationale:** Authenticate subscribers and establish authoritative roles and tenant context.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** login request or lifecycle event.
- **Preconditions:** no existing session is required; tenant domain and issuer are resolved against allowlisted configuration; authentication dependency is available or returns a safe retryable error.
- **Success behavior:** The identity boundary SHALL authenticate subscriber credentials or a configured trusted ISP federation and issue a tenant-bound session.
- **Failure behavior:** Unauthenticated and invalid-federation responses reveal no account existence or camera data.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-15-TC-001` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Unauthenticated and invalid-federation responses reveal no account existence or camera data.

### CAM-15-FR-002 — Token lifecycle

**Normative requirement:** The service SHALL scope access/refresh tokens, rotate them, expire sessions, and revoke them on logout, compromise, or account lifecycle event.

- **Rationale:** Authenticate subscribers and establish authoritative roles and tenant context.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** token lifecycle request or lifecycle event.
- **Preconditions:** a completed authentication flow exists; subject and tenant are derived from validated proof; refresh/revocation state is available.
- **Success behavior:** The service SHALL scope access/refresh tokens, rotate them, expire sessions, and revoke them on logout, compromise, or account lifecycle event.
- **Failure behavior:** Revoked token cannot perform later API or media authorization.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-15-TC-002` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Revoked token cannot perform later API or media authorization.

### CAM-15-FR-003 — Recovery

**Normative requirement:** Account recovery SHALL verify an approved subscriber-owned factor and invalidate compromised sessions without exposing camera ownership to an unverified claimant.

- **Rationale:** Authenticate subscribers and establish authoritative roles and tenant context.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** recovery request or lifecycle event.
- **Preconditions:** no existing session is required; recovery flow is rate-limited and bound to an allowlisted tenant; a subscriber-owned recovery factor is available.
- **Success behavior:** Account recovery SHALL verify an approved subscriber-owned factor and invalidate compromised sessions without exposing camera ownership to an unverified claimant.
- **Failure behavior:** Recovery audit shows actor, method, scope, time and outcome, excluding secrets.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-15-TC-003` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Recovery audit shows actor, method, scope, time and outcome, excluding secrets.

## Non-functional requirements

- **Normative measurable NFR (CAM-15-NFR-001):** This contract SHALL measure Login/recovery challenge API; external IdP time reported separately against NPR-03 in [14-verification-strategy.md](../14-verification-strategy.md). Every numeric threshold is PROPOSED — REQUIRES VALIDATION; product and operations approval is required before gate use. Compare using the defined boundary, percentile/window and evidence; record a failed or blocked measurement explicitly.
- **Throughput/availability/scalability:** capacity is bounded by configured tenant, device, stream and relay quotas. Numeric targets are **PROPOSED — REQUIRES VALIDATION** against workload and deployment.
- **Security/privacy:** TLS for network traffic, least-privilege authorization, scoped secrets, auditable privileged actions, redaction, and retention limits are mandatory.
- **Resource consumption:** set per-device CPU/memory/uplink and per-viewer bandwidth budgets from measurement; reject work before resource exhaustion.
- **Recovery:** establish measured detection, reconnect, cleanup and state-reconciliation bounds before pilot sign-off.
- **Compatibility/maintainability/observability:** version schemas, preserve additive compatibility within a supported window, expose structured non-secret outcome and provenance.

## Interface contract

**Interface readiness:** IF-019/020 define the proposed provider-neutral configured OIDC login profile for the browser pilot; no identity routes/provider are implemented. Recovery/refresh remain excluded. See [pilot interface/lifecycle/test supplement](../22-pilot-contract-completion.md); issuer and tenant mapping are still OD-02. The provider/session-token format, client transport, refresh-token storage, revocation propagation deadline, federation protocol and replay-family policy remain explicit approval dependencies. Requirements blocked pending domain interface definition: CAM-15-NFR-001. Do not infer endpoint behavior from this contract prose.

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
  [*] --> ANONYMOUS
  ANONYMOUS --> FLOW_STARTED: allowlisted tenant/issuer hint accepted
  FLOW_STARTED --> CHALLENGE_PENDING: challenge or trusted IdP redirect created
  CHALLENGE_PENDING --> PROOF_VALIDATED: single-use proof validated
  PROOF_VALIDATED --> AUTHENTICATED: tenant-bound session issued
  FLOW_STARTED --> REJECTED: unknown or rate-limited request
  CHALLENGE_PENDING --> REJECTED: invalid expired or replayed proof
  ANONYMOUS --> RECOVERY_PENDING: sessionless recovery initiated
  RECOVERY_PENDING --> PROOF_VALIDATED: subscriber-owned recovery factor verified
  RECOVERY_PENDING --> REJECTED: factor invalid expired or rate limited
  AUTHENTICATED --> REVOKED: logout compromise or account event
  REVOKED --> [*]
  REJECTED --> [*]
```

### State transition table

| From | To | Event / guard | State effect | Deadline and persistence | Recovery |
|---|---|---|---|---|---|
| `ANONYMOUS` | `FLOW_STARTED` | allowlisted tenant/issuer hint accepted | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-03 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `FLOW_STARTED` | `CHALLENGE_PENDING` | challenge or trusted IdP redirect created | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-03 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `CHALLENGE_PENDING` | `PROOF_VALIDATED` | single-use proof validated | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-03 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `PROOF_VALIDATED` | `AUTHENTICATED` | tenant-bound session issued | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-03 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `FLOW_STARTED` | `REJECTED` | unknown or rate-limited request | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-03 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `CHALLENGE_PENDING` | `REJECTED` | invalid expired or replayed proof | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-03 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `ANONYMOUS` | `RECOVERY_PENDING` | sessionless recovery initiated | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-03 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `RECOVERY_PENDING` | `PROOF_VALIDATED` | subscriber-owned recovery factor verified | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-03 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `RECOVERY_PENDING` | `REJECTED` | factor invalid expired or rate limited | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-03 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `AUTHENTICATED` | `REVOKED` | logout compromise or account event | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-03 where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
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

### CAM-15-TC-001

- **Requirement IDs:** CAM-15-FR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** start in a fresh browser with no cookies/token. Begin IF-019 using a configured tenant domain, complete IF-020 with valid credentials or a valid federation response, and verify the resulting subject/tenant came from validated proof. Repeat with wrong issuer, tenant substitution, replayed state, expired challenge and invalid proof. Test errors against existing and unknown account hints.
- **Expected result:** Valid proof creates a tenant-bound session; invalid attempts create no session and reveal neither account existence nor camera data.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-15-TC-002

- **Requirement IDs:** CAM-15-FR-002
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** issue access/refresh credentials, use them once, rotate them, then logout/revoke and retry both old tokens against API and media authorization. Advance a deterministic clock across expiry and race one refresh with revocation.
- **Expected result:** Revoked token cannot perform later API or media authorization.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-15-TC-003

- **Requirement IDs:** CAM-15-FR-003, CAM-15-NFR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** begin IF-021 without an active session, complete IF-022 with a valid subscriber-owned factor, verify credential rotation and old-session revocation, then replay the proof and try expired, wrong-tenant, wrong-account and invalid factors. Verify errors do not disclose camera ownership.
- **Expected result:** Recovery audit shows actor, method, scope, time and outcome, excluding secrets.
- **NFR measurement:** measure Login/recovery challenge API; external IdP time reported separately using NPR-03; record start/end timestamps, sample/window and target approval disposition. A proposed threshold is not an approved release SLO.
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
