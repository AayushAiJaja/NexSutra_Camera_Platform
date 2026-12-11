# CAM-12 — Two-Way Audio

## Contract metadata

- **Contract ID:** CAM-12
- **Version:** 1.0.0 (proposed contract; approval pending)
- **Status:** PROTOTYPE_ONLY for current implementation; target contract is proposed
- **Product scope:** ISP-branded NexSutra Wi-Fi camera platform; initially TechMind Nepal pilot
- **Component owner:** Audio transport + device speaker
- **Dependencies:** CAM-04, CAM-09, CAM-16
- **Related contracts:** See dependency map; this list is informational, not a hard prerequisite.
- **Existing repository implementation:** PROTOTYPE_ONLY
- **Evidence references:** `AUD-01/02A/02B standalone synthetic audio pipelines and lifecycle evidence; no real mic/speaker or ODM authorization`

## Functional purpose

Support camera microphone playback and explicitly authorized viewer push-to-talk.

**Evidence boundary:** AUD-01/02A/02B are standalone local-lab proofs. AUD-02B verifies local browser gating and cleanup with synthetic input; it has no authenticated subscriber identity or server-side/global talker arbitration. Those results do not satisfy CAM-12 production authorization. Cross-client talker ownership and active revocation are AUD-03 scope. Physical microphone/speaker and ODM audio support remain unverified.

**Lifecycle interpretation:** CAM-12-FR-003 is a target requirement. Current local lifecycle evidence covers one browser-owned session's press/release/stop and transport cleanup only. It does not establish a globally exclusive camera talker, authenticated grant, or active revocation. If two-way audio is enabled for the TechMind pilot, AUD-03 authorization is a prerequisite; no global concurrency policy is claimed from the current lab coordinator.

## Scope boundaries

**In scope:** normative requirements below for the named function, including tenant context, observable outcomes and failure handling.
**Out of scope:** unlisted behavior, silent fallback to vendor cloud, and production guarantees inferred from lab tests.
**Assumptions:** platform identities and tenant context are trusted server-side values; numeric performance targets remain proposed until validated.
**Preconditions:** dependent contracts and external hardware/provider capabilities are explicitly qualified before integration.
**External dependencies:** network, storage, identity, media, notification or operations provider as listed by each requirement.
**ODM dependencies:** firmware/API, rights, capability declarations and test hardware where device-side behavior is required.
**ISP dependencies:** optional identity, account, billing, branding or operations adapters; core camera behavior must remain available without ACS/OSS/BSS.

## Functional requirements

### CAM-12-FR-001 — Downstream audio

**Normative requirement:** The playback session SHALL preserve synchronized camera audio where the camera profile advertises an audio track and allow per-viewer mute.

- **Rationale:** Support camera microphone playback and explicitly authorized viewer push-to-talk.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** downstream audio request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** The playback session SHALL preserve synchronized camera audio where the camera profile advertises an audio track and allow per-viewer mute.
- **Failure behavior:** One viewer mute does not mutate another viewer or camera audio source.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-12-TC-001` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** One viewer mute does not mutate another viewer or camera audio source.

### CAM-12-FR-002 — Talkback

**Normative requirement:** An authorized viewer SHALL explicitly initiate push-to-talk; the service SHALL route audio only to the selected camera and bind it to an authorized time-limited session.

- **Rationale:** Support camera microphone playback and explicitly authorized viewer push-to-talk.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** talkback request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** An authorized viewer SHALL explicitly initiate push-to-talk; the service SHALL route audio only to the selected camera and bind it to an authorized time-limited session.
- **Failure behavior:** Unauthorized, wrong-camera and expired-session talkback attempts deliver no audio.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-12-TC-002` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Unauthorized, wrong-camera and expired-session talkback attempts deliver no audio.

### CAM-12-FR-003 — Exclusive lifecycle

**Normative requirement:** The browser SHALL stop sending microphone samples on ordinary release while retaining the authorized talkback session; explicit stop, disconnect, revocation or expiry SHALL terminate owned capture and transport resources. A server-side camera-scoped exclusive talker lease is AUD-03 scope and SHALL NOT be inferred from AUD-02B local gating.

- **Rationale:** Support camera microphone playback and explicitly authorized viewer push-to-talk.
- **Inputs:** trusted principal/device context, canonical target, versioned request and relevant current capability/policy.
- **Outputs:** typed result with stable status/error code, correlation ID and authoritative observed state where applicable.
- **Trigger:** exclusive lifecycle request or lifecycle event.
- **Preconditions:** caller/device is authenticated; target belongs to the trusted tenant/deployment; dependency is healthy or its outage is represented.
- **Success behavior:** Ordinary press/release gates audio at the browser and returns its local talk state to ready; explicit termination stops the locally owned microphone track and closes its WHIP resource. Where server authorization is enabled, revocation invalidates the publisher grant and reports the talk session as stopping until remote transport cleanup is confirmed.
- **Failure behavior:** Released input produces no further non-silent receiver samples within the approved release bound. Failed termination remains observable and is not reported as complete; unreachable browser capture is not claimed stopped by server-side transport closure alone.
- **Persistence effects:** persist durable identity, authorization, lifecycle and audit state; keep ephemeral transport state separate and reconcile it after restart.
- **Security implications:** deny by default, scope to principal/tenant/target, redact secrets and record privileged decisions.
- **Verification method:** `CAM-12-TC-003` plus negative cases for invalid identity, denied authorization, timeout and dependency failure.
- **Acceptance criteria:** Release stops audio samples without requiring transport teardown; explicit stop/revocation terminates resources owned by each reachable endpoint. Numeric bounds remain pending approval.

## Non-functional requirements

- **Normative measurable NFR (CAM-12-NFR-001):** This contract SHALL measure Audio track/session readiness and teardown; physical talkback remains a separate hardware test against NPR-06, NPR-08 in [14-verification-strategy.md](../14-verification-strategy.md). Every numeric threshold is PROPOSED — REQUIRES VALIDATION; product and operations approval is required before gate use. Compare using the defined boundary, percentile/window and evidence; record a failed or blocked measurement explicitly.
- **Throughput/availability/scalability:** capacity is bounded by configured tenant, device, stream and relay quotas. Numeric targets are **PROPOSED — REQUIRES VALIDATION** against workload and deployment.
- **Security/privacy:** TLS for network traffic, least-privilege authorization, scoped secrets, auditable privileged actions, redaction, and retention limits are mandatory.
- **Resource consumption:** set per-device CPU/memory/uplink and per-viewer bandwidth budgets from measurement; reject work before resource exhaustion.
- **Recovery:** establish measured detection, reconnect, cleanup and state-reconciliation bounds before pilot sign-off.
- **Compatibility/maintainability/observability:** version schemas, preserve additive compatibility within a supported window, expose structured non-secret outcome and provenance.

## Interface contract

**Interface readiness:** IF-016 WHIP is a transport protocol, not talker authorization. Proposed IF-028..033 specify grant/session start, release, termination, and owner-scoped status observation; AUD-02B remains local browser gating only. See [pilot interface/lifecycle/test supplement](../22-pilot-contract-completion.md). Physical sink and exclusive authorization remain unimplemented.

- **Logical operations:** `Exclusive lifecycle` operations are exposed only via the owner component; map them to versioned API/protocol messages before implementation.
- **Request context:** `request_id`, authenticated `actor_id`, trusted `tenant_id`, `target_id`, `issued_at`, `expires_at`, `schema_version`; caller-supplied identity fields are data only, never authority.
- **Success response:** `{ "operation_id": "opaque", "status": "accepted|completed", "observed_at": "RFC3339", "result": {} }` (exact schema is owned by CAM-29).
- **Error response:** `{ "error": { "code": "UNAUTHENTICATED|FORBIDDEN|NOT_FOUND|CONFLICT|INVALID|UNAVAILABLE|TIMEOUT|QUOTA_EXCEEDED|UNKNOWN", "message": "safe summary", "correlation_id": "opaque", "retryable": false } }`.
- **Authentication/authorization:** authenticated principal and tenant come from trusted middleware; device requests use CAM-01 credentials; permissions are action and target scoped.
- **Timeout/retry/idempotency:** bounded deadlines are returned as `TIMEOUT` or `UNKNOWN`; retry only idempotent operations or same idempotency key; never retry destructive device actions blindly.
- **Backward compatibility:** schema is versioned; additive optional fields only within major version; semantic changes require explicit migration/deprecation.

## State machine

```mermaid
stateDiagram-v2
  [*] --> IDLE
  IDLE --> PERMISSION_PENDING: microphone permission requested
  PERMISSION_PENDING --> AUTHORIZED: role/session authorized
  AUTHORIZED --> READY: authorized transport established
  READY --> TALKING: press-to-talk
  TALKING --> RELEASING: ordinary release gates audio
  RELEASING --> READY: receiver silence confirmed
  RELEASING --> STOPPING: silence deadline or gate failure
  READY --> STOPPING: explicit stop/disconnect/revoke/expiry
  TALKING --> STOPPING: explicit stop/disconnect/revoke/expiry
  RELEASING --> STOPPING: explicit stop/disconnect/revoke/expiry
  STOPPING --> CLOSED: transport closed
  CLOSED --> REVOKED: permission revoked
  IDLE --> FAILED: dependency/policy failure
  PERMISSION_PENDING --> FAILED: dependency/policy failure
  AUTHORIZED --> FAILED: dependency/policy failure
  READY --> FAILED: dependency/policy failure
  TALKING --> FAILED: dependency/policy failure
  RELEASING --> FAILED: dependency/policy failure
  STOPPING --> FAILED: dependency/policy failure
  CLOSED --> FAILED: dependency/policy failure
  REVOKED --> FAILED: dependency/policy failure
  FAILED --> [*]
```

### State transition table

| From | To | Event / guard | State effect | Deadline and persistence | Recovery |
|---|---|---|---|---|---|
| `IDLE` | `PERMISSION_PENDING` | microphone permission requested | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `PERMISSION_PENDING` | `AUTHORIZED` | role/session authorized | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `AUTHORIZED` | `READY` | authorized transport established | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `READY` | `TALKING` | press-to-talk; permission and lease valid where AUD-03 applies | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `TALKING` | `RELEASING` | ordinary release; owning browser gate is turned off immediately | Record release independently from transport teardown; browser-local gate is off while server session remains `RELEASING`. | Start the approved receiver-silence observation bound; keep WHIP, video, and exclusive lease alive. | Gate-off failure -> `FAILED` and cleanup; no release success. |
| `RELEASING` | `READY` | receiver silence confirmed within approved bound; session/grant remains valid | Server talk session returns ready; browser-local gate remains off. | Record receiver silence; preserve WHIP and lease. | If session expired/revoked during observation, transition to `STOPPING`, not `READY`. |
| `RELEASING` | `STOPPING` | silence deadline elapsed, explicit stop, disconnect, revoke, or expiry | Disable publisher and begin owned-resource cleanup; video lifecycle remains independent. | Apply NPR-06; keep lease reserved until publisher removal is reconciled. | Cleanup timeout retains `STOPPING`/`ERROR`; deny a new talker lease until reconciled. |
| `READY`/`TALKING` | `STOPPING` | explicit stop, disconnect, permission/assignment revocation or expiry | Stop owned local capture; terminate session transport and revoke server grant; preserve unrelated video lifecycle. | Apply NPR-06, where relevant; keep state pending until owned-resource cleanup is observed. | Reconcile cleanup idempotently; remote capture stop is not claimed while browser is unreachable. |
| `STOPPING` | `CLOSED` | transport closed | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `CLOSED` | `REVOKED` | permission revoked | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `IDLE` | `FAILED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `PERMISSION_PENDING` | `FAILED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `AUTHORIZED` | `FAILED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `READY` | `FAILED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `TALKING` | `FAILED` | dependency/policy failure | Record failure and disable local audio gate. | Apply NPR-06; cleanup owned publisher resources. | Reconcile cleanup before retry. |
| `RELEASING` | `FAILED` | receiver silence observation or dependency fails | Record failure; local gate remains off; server must not claim `READY`. | Apply NPR-06; cleanup owned publisher resources and retain lease until reconciled. | Reconcile cleanup before retry; video remains independent. |
| `STOPPING` | `FAILED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `CLOSED` | `FAILED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
| `REVOKED` | `FAILED` | dependency/policy failure | Record the transition under the owning domain and update authoritative state only after the stated event/guard. | Apply NPR-06, where relevant; persist state and provenance before reporting durable success. | Follow the diagram's explicit recovery/terminal path; reconcile unknown outcomes before retrying side effects. |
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

### CAM-12-TC-001

- **Requirement IDs:** CAM-12-FR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Start two independent viewers on an audio-enabled MediaMTX-backed fixture and verify a received audio track in each. Mute only viewer A; verify A is muted while B remains unmuted and audio reception continues. Repeat with a verified video-only fixture and inspect that no audio track is reported.
- **Test input:** two separately owned playback sessions; one source with audio and one without.
- **Expected result:** Viewer A mute changes only A's output; both audio-enabled viewers receive a real audio track; the video-only viewer reports no track without failing video playback.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-12-TC-002

- **Requirement IDs:** CAM-12-FR-002
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** For current AUD-02B evidence, start the browser publisher with synthetic microphone input, verify decoded non-silent samples while pressed, release and verify a silent receiver window, then stop and verify WHIP resource cleanup. Separately, once AUD-03 is implemented, attempt valid, unauthenticated, wrong-camera, expired and revoked grants.
- **Test input:** disposable lab credentials and synthetic microphone for the current transport test; signed-in test principals and camera-scoped grants for the future authorization test.
- **Expected result:** Current evidence demonstrates only local press/release gating and cleanup. The future negative cases deliver no audio; they remain BLOCKED until the AUD-03 authority is implemented.
- **Failure conditions:** unauthorized side effect, false success, cross-tenant result, unbounded wait, missing audit/provenance or leaked secret.
- **Required evidence:** request/response, relevant state transition, dependency-call count, audit record and sanitized logs tied to test run.
- **Automation level:** unit plus API/integration as applicable.
- **Test environment:** CI fake adapters first; hardware, public WAN, ODM or ISP tests are separate acceptance gates.

### CAM-12-TC-003

- **Requirement IDs:** CAM-12-FR-003, CAM-12-NFR-001
- **Setup:** isolated contract test environment with a controlled fake dependency, seeded tenant and deterministic clock where supported.
- **Preconditions:** valid and invalid principals/targets exist; test instrumentation captures state, audit and dependency calls.
- **Steps:** Test two distinct paths. (1) For press/release, observe that receiver samples advance while pressed and become silent after release for the harness's recorded observation window; do not require the WHIP resource or peer to close on ordinary release. (2) For explicit Stop, microphone track end, peer failure, page hide and media-path failure, observe the applicable local track/peer teardown, WHIP deletion attempt/result, and cessation of receiver samples; report cleanup failure rather than treating it as success. Repeat five press/release cycles and five stop/teardown cycles. Global multi-client ownership is a separate AUD-03 test.
- **Test input:** AUD-02B browser harness and its synthetic microphone; do not treat local process exclusivity as authorization.
- **Expected result:** Ordinary release gates audio and yields a silent receiver window while the transport may remain connected. Teardown events close the resources owned by that event and either remove the WHIP resource or expose cleanup failure; samples cease after transport teardown. Production talker exclusivity/revocation remains BLOCKED pending AUD-03.
- **NFR measurement:** measure Audio track/session readiness and teardown; physical talkback remains a separate hardware test using NPR-06, NPR-08; record start/end timestamps, sample/window and target approval disposition. A proposed threshold is not an approved release SLO.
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
