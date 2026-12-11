# CAM-11 — Multi-Camera and Multi-Viewer Sessions

## Contract metadata

- **Contract ID:** CAM-11
- **Version:** 1.0.0 (proposed contract; approval pending)
- **Status:** IMPLEMENTED_PARTIALLY_VERIFIED for current implementation; target contract is proposed
- **Product scope:** ISP-branded NexSutra Wi-Fi camera platform; initially TechMind Nepal pilot
- **Component owner:** Media session coordinator
- **Dependencies:** CAM-09, CAM-16
- **Related contracts:** See dependency map; this list is informational, not a hard prerequisite.
- **Existing repository implementation:** IMPLEMENTED_PARTIALLY_VERIFIED
- **Evidence references:** `SIM-01 four-client lab and MediaMTX path fan-out exist; no production per-camera quotas or scale evidence`

## Functional purpose

Serve independent viewers fairly while enforcing camera, tenant and platform capacity.

## Scope boundaries

**In scope:** normative requirements below for the named function, including tenant context, observable outcomes and failure handling.
**Out of scope:** unlisted behavior, silent fallback to vendor cloud, and production guarantees inferred from lab tests.
**Assumptions:** platform identities and tenant context are trusted server-side values; numeric performance targets remain proposed until validated.
**Preconditions:** dependent contracts and external hardware/provider capabilities are explicitly qualified before integration.
**External dependencies:** network, storage, identity, media, notification or operations provider as listed by each requirement.
**ODM dependencies:** firmware/API, rights, capability declarations and test hardware where device-side behavior is required.
**ISP dependencies:** optional identity, account, billing, branding or operations adapters; core camera behavior must remain available without ACS/OSS/BSS.

## Functional requirements

### CAM-11-FR-001 — Viewer independence

**Normative requirement:** Each viewer SHALL receive an independent authorized session lifecycle whose teardown cannot stop another reader or camera publisher.

- **Rationale:** Serve independent viewers fairly while enforcing camera, tenant and platform capacity.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** viewer independence request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** Each viewer SHALL receive an independent authorized session lifecycle whose teardown cannot stop another reader or camera publisher.
- **Failure behavior:** A-viewer stop leaves all other viewers receiving progressing frames.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-11-TC-001` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** A-viewer stop leaves all other viewers receiving progressing frames.

### CAM-11-FR-002 — Capacity policy

**Normative requirement:** The coordinator SHALL enforce configured per-camera, per-subscriber, per-tenant and platform session limits with deterministic rejection/backpressure.

- **Rationale:** Serve independent viewers fairly while enforcing camera, tenant and platform capacity.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** capacity policy request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The coordinator SHALL enforce configured per-camera, per-subscriber, per-tenant and platform session limits with deterministic rejection/backpressure.
- **Failure behavior:** At each configured limit, next request returns quota error and existing sessions remain stable.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-11-TC-002` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** At each configured limit, next request returns quota error and existing sessions remain stable.

### CAM-11-FR-003 — Fairness

**Normative requirement:** The service SHALL avoid one tenant or camera consuming unbounded signaling, relay or media resources and SHALL expose resource rejection metrics.

- **Rationale:** Serve independent viewers fairly while enforcing camera, tenant and platform capacity.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** fairness request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The service SHALL avoid one tenant or camera consuming unbounded signaling, relay or media resources and SHALL expose resource rejection metrics.
- **Failure behavior:** Load test with a noisy tenant preserves configured service for another tenant.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-11-TC-003` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Load test with a noisy tenant preserves configured service for another tenant.

## Non-functional requirements

- **Normative measurable NFR (CAM-11-NFR-001):** This contract SHALL measure Viewer cleanup and quota admission against NPR-08, NPR-11 in [14-verification-strategy.md](../14-verification-strategy.md). Every numeric threshold is PROPOSED — REQUIRES VALIDATION; product and operations approval is required before gate use. Compare using the defined boundary, percentile/window and evidence; record a failed or blocked measurement explicitly.
- **Throughput/availability/scalability:** capacity is bounded by configured tenant, device, stream and relay quotas. Numeric targets are **PROPOSED — REQUIRES VALIDATION** against workload and deployment.
- **Security/privacy:** TLS for network traffic, least-privilege authorization, scoped secrets, auditable privileged actions, redaction, and retention limits are mandatory.
- **Resource consumption:** set per-device CPU/memory/uplink and per-viewer bandwidth budgets from measurement; reject work before resource exhaustion.
- **Recovery:** establish measured detection, reconnect, cleanup and state-reconciliation bounds before pilot sign-off.
- **Compatibility/maintainability/observability:** version schemas, preserve additive compatibility within a supported window, expose structured non-secret outcome and provenance.

## Interface contract

**Interface readiness:** Defined operation references: IF-012. Requirements blocked pending domain interface definition: CAM-11-FR-002, CAM-11-FR-003, CAM-11-NFR-001. These are implementation blockers; do not infer endpoint behavior from this contract prose.

- **Logical operations:** `Fairness` operations are exposed only via the owner component; map them to versioned API/protocol messages before implementation.
- **Request context:** `request_id`, authenticated `actor_id`, trusted `tenant_id`, `target_id`, `issued_at`, `expires_at`, `schema_version`; caller-supplied identity fields are data only, never authority.
- **Success response:** `{ "operation_id": "opaque", "status": "accepted|completed", "observed_at": "RFC3339", "result": {} }` (exact schema is owned by CAM-29).
- **Error response:** `{ "error": { "code": "UNAUTHENTICATED|FORBIDDEN|NOT_FOUND|CONFLICT|INVALID|UNAVAILABLE|TIMEOUT|QUOTA_EXCEEDED|UNKNOWN", "message": "safe summary", "correlation_id": "opaque", "retryable": false } }`.
- **Authentication/authorization:** authenticated principal and tenant come from trusted middleware; device requests use CAM-01 credentials; permissions are action and target scoped.
- **Timeout/retry/idempotency:** bounded deadlines are returned as `TIMEOUT` or `UNKNOWN`; retry only idempotent operations or same idempotency key; never retry destructive device actions blindly.
- **Backward compatibility:** schema is versioned; additive optional fields only within major version; semantic changes require explicit migration/deprecation.

## State machine

```mermaid
stateDiagram-v2
  [*] --> REQUESTED
  REQUESTED --> ADMITTED: per-camera subscriber tenant and platform quotas pass
  REQUESTED --> QUOTA_REJECTED: any configured quota fails
  ADMITTED --> ACTIVE: independent authorized reader receives media
  ACTIVE --> STOPPING: this viewer stops or is revoked
  STOPPING --> CLOSED: only its reader and peer are released
  QUOTA_REJECTED --> [*]
  CLOSED --> [*]
```

### State transition table

| From | To | Event / guard | State effect | Deadline and persistence | Recovery |
|---|---|---|---|---|---|
| `REQUESTED` | `ADMITTED` | per-camera subscriber tenant and platform quotas pass | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-08, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `REQUESTED` | `QUOTA_REJECTED` | any configured quota fails | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-08, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `ADMITTED` | `ACTIVE` | independent authorized reader receives media | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-08, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `ACTIVE` | `STOPPING` | this viewer stops or is revoked | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-08, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `STOPPING` | `CLOSED` | only its reader and peer are released | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-08, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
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

### CAM-11-TC-001 — Viewer-owned reader teardown

- **Requirement IDs:** CAM-11-FR-001
- **Setup:** isolated MediaMTX + one active VirtualCamera publisher; four authorized browser contexts viewing one camera; capture API session IDs, MediaMTX reader IDs, publisher identity/readiness and each video element frame counter.
- **Preconditions:** all four viewers have advancing decoded frames for a 10-second baseline; publisher process and path are ready. Use the lab only; four-viewer evidence is not a capacity claim.
- **Steps:** stop only Viewer B using its player/session teardown; do not invoke `stop_stream`; poll B's reader/session cleanup for up to the configured test timeout; observe A/C/D for 15 seconds; reconnect B and repeat frame checks.
- **Expected result:** B's peer and reader close; publisher identity/path remain unchanged; each of A/C/D frame counters increase during the observation window; B reconnects with a new independent reader/session.
- **Failure conditions:** any camera-wide stop command; other reader removal; zero frame delta for a remaining viewer; B reader persists beyond the test timeout without surfaced cleanup failure; reconnect reuses stale authorization.
- **Required evidence:** timestamped per-viewer frames/dimensions and peer state; before/after publisher PID/path; MediaMTX reader IDs; API/session teardown response; command audit proving no `stop_stream` call.
- **Automation level:** lab E2E with Playwright contexts and MediaMTX API instrumentation.
- **Test environment:** SIM-01 isolated Compose, actual decoded fixture frames; label the run simulated.

### CAM-11-TC-002 — Exact quota boundary

- **Requirement IDs:** CAM-11-FR-002
- **Setup:** isolated quota store with per-camera/per-subscriber/per-tenant caps set explicitly to test value `C=2` (test input, not product target); seed one active authorized publisher and instrument active sessions/readers.
- **Preconditions:** zero readers for the selected scope; second tenant/resource is available as a control.
- **Steps:** submit C concurrent distinct authorized session requests; verify all are admitted and readers become active; submit C+1 concurrently; stop one admitted viewer and submit one replacement request.
- **Expected result:** exactly C requests are admitted; C+1 returns stable `QUOTA_EXCEEDED` without allocating a peer/reader; existing sessions continue; after one teardown, one replacement is admitted.
- **Failure conditions:** C+1 allocation, wrong tenant/camera counter, duplicate over-admission in a race, unrelated viewer disruption, or a rejected request billed/metered as active.
- **Required evidence:** request IDs, decisions, quota values, session/reader counts before/after, existing viewers' frame deltas and meter events.
- **Automation level:** API/component race test plus media integration.
- **Test environment:** deterministic test store and isolated MediaMTX; cap C is fixture configuration only.

### CAM-11-TC-003 — Tenant fairness under contention

- **Requirement IDs:** CAM-11-FR-003
- **Setup:** two isolated tenants, distinct authorized cameras, configured per-tenant cap and rate budgets; one media router and metrics snapshot; declare offered load and observation window in test config.
- **Preconditions:** both tenant test clients can establish a baseline stream; no other load generators share the environment.
- **Steps:** drive Tenant A to its configured admission/rate limit with concurrent requests; while saturated, start/maintain Tenant B's authorized stream; collect decisions, reader counts, frame deltas, rejection counters and resource usage for the declared window; stop load and verify cleanup.
- **Expected result:** Tenant A is rejected/throttled at its configured bound; Tenant B remains authorized and receives progressing frames within the separately approved test SLO; resource and rejection metrics identify the constrained tenant without high-cardinality secret labels.
- **Failure conditions:** Tenant A bypasses its limit, Tenant B loses authorization or frames due only to Tenant A exceeding policy, unbounded queue growth, missing rejection signal, or leaked resources after load.
- **Required evidence:** offered/admitted/rejected request counts, per-tenant reader/session totals, frame progression, CPU/memory/network measurements, cleanup snapshot and configured test SLO reference.
- **Automation level:** reliability/load integration; numeric load and latency thresholds require product approval and are not set by this contract.
- **Test environment:** isolated multi-tenant staging or deterministic test harness; do not extrapolate small lab results to commercial capacity.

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
