# TechMind Pilot Contract Slice — Interfaces, Lifecycles, Acceptance

**Status:** Proposed, source-reconciled contract supplement; specification review and required product/security decisions remain open.
**Scope:** Closure work for F-002, F-004, F-005 only. This document supplements CAM-01/02/03/08/09/12/15/16/22/24/26/29 and does not claim implementation.
**Authority:** `interfaces.json` remains authoritative for interface IDs, route/protocol, and current implementation status. Its `pilot_schema_artifact` entry references the machine-readable request/response/message schemas in `pilot-interface-schemas.json`. This file owns pilot selection, transition semantics, test procedures, and decisions.

## 1. Pilot slice and implementation status

`IMPLEMENTED_AND_VERIFIED`, `IMPLEMENTED_NOT_VERIFIED`, `PARTIALLY_IMPLEMENTED`, `PROPOSED_NOT_IMPLEMENTED`, `DEFERRED`, and `UNKNOWN` describe repository evidence only. This supplement proposes the selected pilot schema and lifecycle behavior; it is **not yet approved as SPECIFICATION_READY**. The decisions listed in §6 block implementation handoff for affected security-critical operations. Runtime status remains separate; acceptance tests are NOT RUN unless an existing dated report is explicitly cited as historical evidence.

**Later milestone evidence:** CAM-OWN-05A at commit
`8c2d52a2abe402ab2e1df8872b12fb5087db241c` implements and verifies the scoped
tenant-bound ownership claim/release paths. This does not mark the broader pilot
contract slice `IMPLEMENTATION_VERIFIED`; outstanding gates remain listed below
and in [current engineering status](../ENGINEERING-STATUS.md).

| Business capability | Contract / requirement | Interface | Purpose and owner → consumer | Priority and dependency | Current implementation status | Needed by |
|---|---|---|---|---|---|---|
| Manufacturing identity boundary | CAM-01-FR-001 | No HTTP interface; hardware/ODM contract | Bind unique device identity, model/firmware, tenant provision reference and credential version before shipment; ODM/provision authority → device registry | P0; CAM-07, OD-04/23 | UNKNOWN for any physical ODM; repository evidence is fixture/static provisioning only | physical onboarding, pilot |
| Device identity/enrollment | CAM-01-FR-002, CAM-02-FR-001 | IF-015A | Issue one-use connection ticket after provisioned device credential validation; connectivity service → camera agent | P0; provisioned camera identity, CAM-01/07 | IMPLEMENTED_NOT_VERIFIED; static provision table and handler exist in `internal/cameraconnectivity/server.go`; tests in `server_test.go` | ODM integration, pilot |
| Device credential revocation | CAM-01-FR-003, CAM-03-FR-001 | IF-032 | Internal `DeviceCredentialAuthority.RevokeDeviceCredential`; security service → connectivity/media revocation owners | P0; durable device registry, audit decision OD-21 | PROPOSED_NOT_IMPLEMENTED; current `Provision.Revoked` is static configuration, no revoke method/route | security acceptance, pilot |
| Device control connectivity | CAM-03-FR-001/003 | IF-015B | Consume one-use ticket; authenticate device WebSocket; exchange heartbeat/command messages; device ↔ connectivity service | P0; IF-015A, device trust | IMPLEMENTED_NOT_VERIFIED; protocol and handler exist; tests in connectivity package | availability, ODM integration, pilot |
| Subscriber/tenant identity | CAM-15-FR-001/002 | IF-019/020 | Create and complete a configured OIDC authorization-code/PKCE flow; auth adapter → browser | P0; configured issuer/tenant mapping | PARTIALLY_IMPLEMENTED; Authentik-compatible OIDC/BFF login, verified server-side principal/tenant context, session validation/logout and protected camera API routing have tests. Native app/account recovery and production identity operations remain outside scope. | ownership and protected API foundation; physical pilot still blocked |
| Ownership/assignment | CAM-02-FR-001, CAM-16-FR-001 | IF-010 | Claim one camera using single-use device claim proof; claim service → subscriber | P0; verified BFF tenant, trusted tenant allocation and durable ownership | PARTIALLY_IMPLEMENTED; CAM-OWN-05A adds `POST /api/v1/cameras/{cameraId}/claim`, tenant-bound proof issuance, PostgreSQL atomic claim/audit and BFF-derived identity. Full Go, race and isolated PostgreSQL tests passed at `8c2d52a`. | ownership and authorization foundation; physical pilot still blocked |
| Assignment revoke | CAM-02-FR-003, CAM-16-FR-002 | IF-027 | Release the current owner's assignment and deny new grants/commands; ownership service → active media sessions | P0; persistent ownership and media enforcement | PARTIALLY_IMPLEMENTED; CAM-OWN-05A adds `DELETE /api/v1/cameras/{cameraId}/ownership`; isolated real MediaMTX WHEP test verified termination and selective isolation at `8c2d52a`. Transfer/support override is absent. | owner release and revocation foundation; physical pilot still blocked |
| Camera availability | CAM-03-FR-003, CAM-22-FR-002 | IF-026 | Read freshness-aware device connectivity and publisher state separately; registry/connectivity → authorized subscriber/support client | P0; IF-015B, camera-scoped policy | PROPOSED_NOT_IMPLEMENTED. IF-008 is demo-only runtime API and is not subscriber identity | user-visible availability, pilot |
| Video access grant | CAM-09-FR-001, CAM-16-FR-002 | IF-006 | Authorize a principal and issue a camera/profile-scoped, short-lived grant; media session owner → browser | P0; IF-019/020, IF-010, IF-026, CAM-24 | PARTIALLY_IMPLEMENTED; current demo grant is caller-supplied ID, in-memory, and does not enforce MediaMTX access | AUD-02C, pilot |
| WebRTC viewer | CAM-09-FR-002 | IF-017 | Establish a WHEP playback resource using the grant; MediaMTX/media adapter → browser | P0; valid IF-006 grant, publisher readiness | PARTIALLY_IMPLEMENTED; lab MediaMTX WHEP exists; existing direct path access does not establish grant enforcement | AUD-02C, pilot |
| Viewer status/termination | CAM-09-FR-003 | IF-007, IF-012 | Read owner-scoped state and revoke one viewer session; API/media owner → browser | P0; IF-006, IF-017 and enforceable media-session ownership | IF-007 IMPLEMENTED_NOT_VERIFIED as unauthenticated lab record lookup; IF-012 PROPOSED_NOT_IMPLEMENTED (no DELETE handler) | AUD-02C, pilot |
| Talkback authorization/session | CAM-12-FR-002/003 | IF-028..033 plus IF-016 WHIP | Reserve one camera-scoped talker lease, start/release audio gate, terminate session, and expose server revocation to the browser; coordinator/media adapter → browser and camera audio receiver | P0 if two-way audio is retained as mandatory by ADR; IF-019/020, IF-010, CAM-24, device audio capability | PROPOSED_NOT_IMPLEMENTED for authorization; AUD-02A/02B are synthetic local transport proofs only | AUD-03, physical ODM/pilot |

**Ownership boundaries:** CAM-01 manufacturing authority owns device identity/credential state; connectivity service owns live control connection state; CAM-22 registry/assignment repository owns tenant and subscriber-to-camera relations; CAM-15 auth adapter owns login-flow validation and server session issuance; CAM-09 media-session owner owns viewer grants/session state; media adapter owns actual reader admission and termination evidence; CAM-12 talkback coordinator owns the exclusive per-camera lease and talk state. Browser-local state is never authoritative for identity, assignment, grant, revocation, or talker ownership.

### Excluded from this phase

| Excluded interface/capability | Reason |
|---|---|
| IF-013/014/023 household share invitation/acceptance | Not required for the single subscriber-owner pilot. Assignment is in scope; household sharing is a separate policy. |
| IF-011 camera control commands, PTZ, reboot | Not required to demonstrate identity, assignment, video and talkback. Existing demo commands are not subscriber authorization. |
| IF-021/022 account recovery, IF-024 refresh, IF-025 logout | Required before broad subscriber rollout but not on the minimum first-login/live-session path; session expiry/revocation remains specified through IF-019/020 and active grants. Add before production subscriber launch. |
| IF-018 ICE/TURN deployment | Network traversal vendor/deployment decision is separate; no hybrid P2P or new TURN architecture in this phase. Existing lab path can validate local contract behavior only. |
| Recording/events/billing/legacy RTSP gateway | Not prerequisites for live-view pilot; explicitly deferred by roadmap. |

## 2. Interface contract rules

The selected schema fragments and examples are in [`pilot-interface-schemas.json`](pilot-interface-schemas.json), keyed by existing or newly assigned interface ID. Every schema entry has its owner, consumer, transport, implementation status, versioning rule, request/message and response/ack schema, and valid, validation-error, authorization-error, and conflict examples where applicable. IF-015A/B retain their observed plain-text pre-upgrade HTTP errors and WebSocket close behavior; the common JSON error envelope applies to proposed platform APIs, not as a false description of current handlers.

Common rules for proposed HTTP APIs:

- `tenant_id`, `subscriber_id`, roles, assignment, and scopes are derived from a verified server-side principal. Request body, URL, query, and browser storage values cannot override them.
- `X-Request-ID` is an opaque correlation value (server replaces invalid/missing values); it is not authority. Mutating calls require `Idempotency-Key`, except where an operation is naturally idempotent by resource and state.
- RFC 3339 timestamps are UTC. Server state transitions use server time. Client timestamps are diagnostic only.
- `401` means no valid authenticated session; `403` means authenticated but policy denied; `404` is used for unknown and non-visible resources to avoid existence disclosure; `409` is a state/version/idempotency conflict; `410` is a known expired one-use ticket/grant when revealing that fact to the authenticated owner is safe; `422` is a syntactically valid but semantically invalid request; `429` capacity/rate limit; `503` dependency unavailable. No successful response means downstream media/device effect unless the operation's response says that effect was observed.
- Mutating HTTP JSON uses one object, rejects unknown fields, and has bounded request size. Errors are `{error:{code,message,correlation_id,retryable}}`; messages must not include credentials, signed URLs, or cross-tenant existence.
- Idempotency-key scope is `(tenant_id, principal_id, operation, key)`. Repeating the same key and byte-equivalent normalized request returns the original result; reusing it with different input returns `409 IDEMPOTENCY_CONFLICT`. Retention is at least the maximum request deadline and otherwise requires approval in CAM-24; it is not a duplicate long-lived business identifier.
- HTTP access and application-level media authorization are separate. A successful IF-006 grant response does not prove IF-017 admission or revocation enforcement.

### Protocol-specific rules

- IF-015A/B remain the existing device prototype protocols. Device IDs select a registered provision; the credential/ticket proves device authentication. The selector alone is not proof. TLS is mandatory outside an explicitly isolated development fixture. The one-use ticket is sent in the Authorization header, never query string/logs. A WebSocket close is not an HTTP status after upgrade. The target provision record binds device ID, camera ID, tenant, model/firmware and credential version. The current `Provision` lacks trusted tenant binding; OD-23 blocks physical onboarding.
- IF-015B messages use protocol version 1 and the existing `Envelope` fields. Request IDs correlate command/ack/result; a successful `command_ack` means accepted, not completed. A final `result` is required for command completion. Heartbeat freshness drives connectivity only, not publisher readiness.
- IF-017 WHEP uses `application/sdp`, SDP offer in POST, `201 Created` with `Location`, `ETag`, and SDP answer. The returned resource is deleted by the viewer on close; IF-012 independently revokes its platform grant. Bearer grants are carried in Authorization headers, never URLs. Exact MediaMTX enforcement and termination adapter remain a release dependency.
- IF-016 WHIP is the existing audio publishing transport in AUD-02A/02B. The talkback lease authorizes the media publish credential; WHIP response/resource existence is not proof of decoded or audible sound at the camera. AUD-03 must connect the authorization lease to the actual media path and camera receiver.

### Schema examples

Full Draft 2020-12 fragments are in the referenced JSON. These representative examples show the identity and grant boundaries; strings are synthetic and non-secret.

Valid claim request:

```json
{"device_claim_proof":"fixtureClaimProof0123456789"}
```

Valid authenticated claim response:

```json
{"assignment_id":"asmt_fixture_01","camera_id":"cam_fixture_01","tenant_id":"tenant_fixture","subscriber_id":"subscriber_fixture","state":"ASSIGNED","version":1,"created_at":"2026-10-13T10:00:00Z"}
```

Validation failure (empty `device_claim_proof`) returns HTTP 400 `INVALID`; it creates no assignment:

```json
{"error":{"code":"INVALID","message":"device_claim_proof is required","correlation_id":"req_fixture_01","retryable":false}}
```

Authorization failure (valid subscriber, wrong tenant) returns HTTP 404 `NOT_FOUND`; no assignment or media grant is created:

```json
{"error":{"code":"NOT_FOUND","message":"resource was not found","correlation_id":"req_fixture_02","retryable":false}}
```

Lifecycle conflict (camera already assigned) returns HTTP 409 `ASSIGNMENT_CONFLICT`; existing owner remains unchanged:

```json
{"error":{"code":"ASSIGNMENT_CONFLICT","message":"camera assignment cannot be changed in its current state","correlation_id":"req_fixture_03","retryable":false}}
```

## 3. Lifecycle state specifications

These pilot-specific matrices refine existing CAM-01/CAM-02/CAM-03/CAM-09/CAM-12 states. CAM-12 includes `RELEASING` between active talk and ready after receiver silence is confirmed. CAM-01 owns manufacturing credential states; IF-015A has a separate short-lived ticket sub-lifecycle. Connection state, publisher state, viewer state, and talkback state MUST remain distinct.

### L-01 — Device identity and enrollment ticket

Canonical identity states remain `UNPROVISIONED → IDENTITY_RESERVED → CREDENTIAL_ISSUED → HARDWARE_BOUND → ACTIVE`, with `ROTATING`, `REVOKED`, and `QUARANTINED` as defined by CAM-01. A valid IF-015A request creates only a short-lived connection ticket; it does not create a new identity, prove physical secure-element binding, or mark media publishing ready.

| Current state | Trigger | Guard | Next state | Side effect / owner | Failure behavior | Observable evidence |
|---|---|---|---|---|---|---|
| `CREDENTIAL_ISSUED` or `HARDWARE_BOUND` | POST IF-015A | Device ID maps to active, non-revoked provision; credential constant-time verifies | Identity remains `CREDENTIAL_ISSUED`/`HARDWARE_BOUND`; ticket `ISSUED` | Connectivity service stores only ticket hash and expiry; response returns opaque one-use ticket | Invalid/expired/revoked credential → no ticket, 401; capacity → 429; entropy/storage failure → 500/503, no ticket | Audit outcome/device ref, ticket hash ref, expiry; never raw credential/ticket |
| Ticket `ISSUED` | IF-015B consumes token | Device ID match, TLS policy, token valid, unexpired, unused | Ticket `CONSUMED`; connectivity `CONNECTING` then `CONNECTED` only after valid heartbeat | Ticket is atomically consumed once; connection service owns socket | Reuse/expiry/mismatch → pre-upgrade 401; duplicate live connection → close 1008; capacity → close 1013 | HTTP handshake result or WebSocket close code; heartbeat ack and connection generation |
| Ticket `ISSUED` | Ticket TTL elapsed | Server clock reaches `expires_at` | Ticket `EXPIRED` | Remove stored ticket hash | Retry requires new enrollment request; no implicit ticket reuse | Expiry timestamp and rejected replay test |
| Any provisioned identity state except `REVOKED` | IF-032 credential revoke/decommission | Trusted platform security actor, tenant/device scope verified, current credential version matches | Identity `REVOKED`; tickets and control session invalidated | CAM-01 commits credential version/revoked state first, then durable intent triggers connectivity socket close and CAM-09/CAM-12 grant revoke | If state commit fails, no side effects and return failure; if downstream close is pending, credential stays revoked while media states remain `REVOKING`; never report all-domain cleanup complete | Audit intent/ref, revocation timestamp/version, socket closure, denial of fresh ticket and media |
| `REVOKED` | Any enroll/connect request | Always denied | `REVOKED` | No state mutation | 401/close 1008; re-enrollment requires an approved new identity lifecycle, not retry | Denial event |

Invalid transitions: client cannot set identity state or tenant; a heartbeat cannot revive a revoked identity; ticket reuse cannot create a second socket; a successful enrollment response cannot set `CONNECTED` or `PUBLISHING`.

### L-02 — Device control-plane connectivity and camera availability

CAM-03 connectivity is authoritative at connectivity service and CAM-22 stores the last observation with source/time. The state of a stream publisher is owned by CAM-08/media ingest and is never inferred from socket/heartbeat state.

| Current state | Trigger | Guard | Next state | Side effect / owner | Failure behavior | Observable evidence |
|---|---|---|---|---|---|---|
| `DISCONNECTED` | Valid IF-015B handshake | Provision active; ticket consumed; device/camera mapping matches | `CONNECTING` | Connectivity service allocates connection generation | Invalid auth/replay → denied; no `ONLINE` state | Handshake result and generation |
| `CONNECTING` | Valid versioned heartbeat | Envelope identity equals provision; timestamp valid; payload bounded | `CONNECTED` (API label `ONLINE`) | Store last-seen and sanitized heartbeat observation; reply `heartbeat_ack` | Invalid message closes 1008; write/dependency failure closes and goes `DISCONNECTED` | Heartbeat `received_at`, freshness, last-seen |
| `CONNECTED` | Heartbeat age exceeds configured heartbeat timeout | No newer heartbeat in current generation | `DEGRADED` (`STALE` at existing IF-008 serialization) | Mark freshness stale; do not mark publisher stopped without publisher evidence | Reconnect may start new generation; older generation heartbeat ignored | `observed_at`, `last_seen_at`, freshness, generation |
| `CONNECTED`/`DEGRADED` | Socket close or service restart | Current generation only | `DISCONNECTED` | Close socket; fail pending commands; preserve last-seen as stale | No stale socket may satisfy online check; explicit reconnect required | Disconnect reason, generation, pending command failures |
| `DISCONNECTED` | Device reconnects | New valid one-use ticket, no active duplicate generation | `CONNECTING` | New generation supersedes prior only after prior socket removed | Duplicate active connection rejected; no two current generations | Connection count exactly one/device |
| Any non-revoked state | Identity revocation | CAM-01 confirms revocation | `DISCONNECTED`/`REVOKED` identity | Close socket, cancel pending requests | Cleanup timeout is visible and blocks revocation completion | socket closure and credential denial |

IF-026 runtime response reports `device_connection_state`, `heartbeat_freshness`, `last_seen_at`, `publisher_state`, and `observed_at` as separate fields. `publisher_state` is `UNKNOWN` when the owner cannot provide an observation. A connected camera may have no stream; an active publisher may be unreachable from a stale control socket until media-plane evidence says otherwise.

### L-03 — Subscriber ownership and assignment

CAM-22 assignment store is the sole writer. IF-010 atomic claim binds the verified CAM-15 tenant/subscriber to the device claim resolved server-side. Caller-supplied `camera_id`, `tenant_id`, or `subscriber_id` is never sufficient proof. IF-027 is available only to the authenticated current assignment owner. Tenant-admin and platform-operator assignment revocation are excluded until a role/action decision is approved; support metadata access does not grant mutation authority.

| Current state | Trigger | Guard | Next state | Side effect / owner | Failure behavior | Observable evidence |
|---|---|---|---|---|---|---|
| `UNASSIGNED` | IF-010 claim | Authenticated principal; proof is valid, unexpired, single-use; device is eligible and tenant mapping trusted | `ASSIGNMENT_PENDING`, then `ASSIGNED` after atomic commit | CAM-22 writes one tenant/subscriber/camera relation and consumes proof in one transaction; audit decision | Invalid proof → 404/422 without confirming camera existence; duplicate/concurrent claim → 409; storage failure → 503 and no partial relation | Assignment ID/version, claim proof consumed, transaction result, audit ref |
| `ASSIGNMENT_PENDING` | Commit fails/timeout | Outcome not known | `ASSIGNMENT_PENDING` until read-after-write reconciliation; never claim success | CAM-22 resolves by idempotency key/proof hash before retry | Same key returns committed result if commit succeeded; conflicting owner stays 409; no duplicate relation | Authoritative assignment read and transaction ID |
| `ASSIGNED` | IF-027 assignment revoke | Authenticated current assignment owner, exact `If-Match` version, principal still active | `REVOKING` immediately blocks new IF-006/IF-028 grants; `UNASSIGNED` only after all active camera sessions are effectively revoked | CAM-22 marks revocation pending; CAM-09 and CAM-12 terminate viewer/talker grants; audit outbox/persistence rule required | On timeout/failure remain `REVOKING`; response not success; retry same idempotency key is safe | Assignment state/version; per-session revoke confirmations; no new grant success |
| `REVOKING` | Duplicate revoke | Same assignment/version or later version owned by same principal | Remains `REVOKING` or becomes `UNASSIGNED` after confirmed cleanup | Idempotent; does not stop shared publisher except policy independently requires it | Wrong version → 409; caller no longer authorized → 404/403 | Same revocation operation and cleanup state |
| `ASSIGNED` | Competing claim/assignment | Another owner or tenant attempts mutation | `ASSIGNED` unchanged | No side effect | 409 or non-disclosing 404; all old grants remain under existing policy unless revocation was committed | Owner/version unchanged |
| `UNASSIGNED` | revoke/transfer | No current assignment | `UNASSIGNED` | No side effect | Idempotent revoke may return 204 only to authorized prior owner/admin; otherwise 404 | No orphan session; audit result |

Assignment revocation denies fresh grants as soon as `REVOKING` commits. Active media revocation is a second required completion condition; control-plane assignment state alone cannot be reported as effective media revocation.

### L-04 — Viewer grant and WebRTC session

CAM-09 owns viewer session state. Media adapter owns actual WHEP resource/readers. Neither owns or stops the camera publisher on viewer close.

| Current state | Trigger | Guard | Next state | Side effect / owner | Failure behavior | Observable evidence |
|---|---|---|---|---|---|---|
| None | IF-006 grant request | Verified session; same-tenant active assignment; profile/camera compatible; camera/publisher eligible; request idempotency valid | `AUTHORIZED`, then grant `ISSUED` | CAM-09 creates unique viewer session and media-scoped grant; audit is durably recorded per approved OD-21 | 401/404/409/422/429/503 as applicable; no SDP/credential on denial | Principal/tenant/camera/profile IDs (nonsecret), grant ref/hash, state, expiry |
| `ISSUED` | IF-017 WHEP POST | Grant audience/camera/profile/session matches; not expired/revoked; SDP valid | `ESTABLISHING` | Media adapter admits one WHEP resource and binds resource ID to session | 401 invalid/expired grant; 403 policy denied; 400 SDP; 503 media unavailable; cleanup partial resource | WHEP response, resource ID, peer/ICE/DTLS state |
| `ESTABLISHING` | Media plane confirms connected and track received | Same session/resource generation; authorization still active | `ACTIVE` only after media-plane confirmation | Update session state; issue no broader grant | If timeout, `FAILED`; remove partial WHEP resource; don't mark active from HTTP 201 alone | WHEP resource, peer connection state, actual received/decoded frames |
| `ISSUED`/`ESTABLISHING`/`ACTIVE` | Client WHEP DELETE / IF-012 revoke | Session owner or authorized administrator; same session generation | `CLOSING`/`REVOKING` then `CLOSED`/`REVOKED` only after reader termination confirmed | Close only this viewer WHEP resource; revoke grant; preserve camera publisher and other sessions | Timeout/media adapter error -> remains `REVOKING`, return 202/pending or 503 per schema; no success claim | Per-session WHEP resource closed; media-plane no further authorized delivery; other session frame counters advance |
| Any nonterminal state | Expiry, assignment revoke, subscriber logout/revoke, camera credential revoke | Owning authority commits trigger | `REVOKING` then `REVOKED`/`EXPIRED` only after enforcement | Deny new setup; media adapter terminates current resource | If still receiving after approved bound, acceptance FAIL and state remains degraded/pending | Session state plus actual media-plane access probe |
| Any active viewer | Camera/publisher unavailable | Camera/media observation reports unavailable | `FAILED` or `DEGRADED`; grant not revived | Close affected reader only; other cameras/readers remain | Reconnect requires new/revalidated grant; never relabel stale session active | Per-camera publisher health and viewer-specific error |
| `CLOSED`/`REVOKED`/`EXPIRED` | Duplicate stop | Owner identity matches stored session owner | Same terminal state | Idempotent no-op | Unknown/non-owner resource returns non-disclosing 404 | Closed state; no publisher stop command |

### L-05 — Media authorization and active revocation

CAM-16 policy decides whether the principal may view/talk; CAM-09 issues a grant; the media adapter is the enforcement point. A grant record or API 204 is not sufficient evidence by itself.

| Current state | Trigger | Guard | Next state | Side effect / owner | Failure behavior | Observable evidence |
|---|---|---|---|---|---|---|
| `NONE` | Authorization request | Trusted principal, tenant, assignment, camera/profile and role resolved from server state | `REQUESTED` | Policy decision created by CAM-16 | Any unknown, wrong tenant, missing/revoked assignment -> denied; no grant | Decision code and policy version |
| `REQUESTED` | Policy allow + grant commit | Current assignment/version unchanged; media adapter accepts grant binding | `ISSUED` | CAM-09 signs/issues opaque scoped credential and persists hash/ref and expiry | If media adapter cannot validate, fail closed; no bare playback URL success | Grant audience/subject/tenant/session/camera/profile/expiry |
| `ISSUED` | WHEP authorized | Token signature/introspection valid, audience/resource/camera/session exact; not expired/revoked | `ACTIVE` | Media adapter binds live reader to session | Direct unauthenticated path, wrong camera, replayed credential fail before SDP/packets | Authorization decision, reader-to-session mapping |
| `ISSUED` or `ACTIVE` | expiry/revoke/assignment change | Authority records expiry/revocation for this grant or its owning assignment/session | `REVOKING` | Reject new WHEP; close the bound active reader if present | If adapter unavailable, no new readers; active reader revocation remains pending and deployment gate FAIL until confirmed | Grant revoked event, session/resource IDs, active-reader list, and negative media probe |
| `REVOKING` | Media adapter confirms removal | Exact grant/session ID and generation | `REVOKED` or `EXPIRED` | Delete credential hash/mark terminal; audit | Cleanup failure stays pending; retry idempotently | Reader absent plus negative follow-up media probe |
| `ISSUED` | Expiry before use | Clock at/after expiry | `EXPIRED` | Reject credential | Return 401/410 at boundary, never recreate | Time source, expired token rejection |
| `ACTIVE` | Adapter/media service failure | Failure observed | `REVOKING`/`DEGRADED` | Fail closed for new access; attempt reader close/reconcile | No false `REVOKED`; alert/audit and bounded retry policy is implementation-owned after OD-06 | Adapter health and media probes |

**Revocation oracle:** effective revocation means (a) new WHEP setup with prior credential is rejected and (b) the existing bound resource receives no further authorized media after `media_revocation_max` from authoritative revoke commit. The value is `THRESHOLD_PENDING_APPROVAL`; Security + Product own approval. This value blocks deployment acceptance, not interface schema implementation. Tests compare an actual media probe/frame or packet observation, not only API state. An unresolved enforcement mechanism (OD-06) blocks implementation handoff for public media.

### L-06 — Push-to-talk and talkback session

AUD-02B's browser machine remains `IDLE`, `INITIALIZING`, `READY`, `TALKING`, `STOPPING`, `ERROR`; it proves local track gating and local cleanup. Server-side AUD-03 adds a distinct `TalkbackLease` with one active owner per camera. Do not merge the browser state with global lease state. The server session transitions `TALKING → RELEASING → READY` only after receiver silence is confirmed; the browser-local gate turns off immediately and can remain locally ready while the server confirms silence. If the silence bound expires, the server transitions to `STOPPING` and cleans up the publisher while retaining the lease until reconciliation. Release does not terminate video or necessarily close WHIP. Explicit stop/revocation closes WHIP and releases the lease.

| Current state | Trigger | Guard | Next state | Side effect / owner | Failure behavior | Observable evidence |
|---|---|---|---|---|---|---|
| None | IF-028 create talk session | Authenticated principal; active assignment; talkback role; camera audio capability; no active lease; idempotency valid | `INITIALIZING`, then `READY` after lease and publisher grant recorded | CAM-12 reserves atomic per-camera lease in CAM-24; returns scoped one-use publisher grant and IF-016 WHIP endpoint | 401/404/409 active talker/422 unsupported capability/503 unavailable; no publisher token on failure | Lease owner, camera, session ID, expires_at; token itself never logged |
| `READY` | IF-029 press/start | Session owner; lease current, unexpired and not revoked; no competing lease; grant audience exact | `TALKING` only after media adapter accepts audio publisher | Enable audio gate and route only to assigned camera path | Conflict/replay/expired session denied; no non-silent PCM reaches target | Session state, codec, WHIP resource; receiver PCM/target ack for actual delivery |
| `TALKING` | IF-030 release | Same owner/session generation | Server enters `RELEASING`; browser gate turns off immediately | Keep video and WHIP session alive; keep exclusive talker lease reserved | Gate failure enters `ERROR` and begins owned cleanup | Browser track gate and server `RELEASING` state |
| `RELEASING` | Receiver silence confirmed | Within approved `talk_release_max`; same valid session generation | `READY` | Preserve WHIP and lease; no video effect | If session expired/revoked, proceed to `STOPPING` | Receiver rolling PCM/RMS silent window plus session status; exact bound pending approval |
| `RELEASING` | Silence deadline exceeded | Receiver silence not confirmed within approved bound | `STOPPING`, then terminal only after publisher/lease cleanup | Close talkback publisher and retain lease until cleanup reconciliation | Cleanup failure stays `STOPPING`/`ERROR`; never report release success | Receiver measurement, publisher resource ID, lease state; exact bound pending approval |
| `READY`/`TALKING`/`RELEASING`/`ERROR` | IF-031 owner DELETE; or trusted logout/assignment/device/credential revocation, lease expiry, browser disconnect | Browser route requires session owner; system triggers require trusted CAM-01/09/15/16 owner service and audit context; tenant-admin authority is not implied | `STOPPING` then terminal `CLOSED`/`REVOKED` only after publisher removal and lease release | Notify browser through IF-033 when reachable; browser stops each owned microphone `MediaStreamTrack`, closes peer, and DELETEs WHIP resource; server revokes grant and releases atomic lease; preserve video publisher | Cleanup failure retains `STOPPING`/`ERROR`, denies new talker lease until reconciled; unreachable browser is not claimed to have stopped local capture; uplink grant/resource termination remains server-owned | IF-033 state response, browser track `readyState=ended`, peer closed, WHIP resource gone, lease absent; camera video remains active |
| Any state | Duplicate press/release/stop | Request has same idempotency key or state already reached | State unchanged | Idempotent response | Key reused with changed action -> 409; unauthorized owner -> 404/403; no second publisher | One lease/publisher per camera/session |
| `TALKING` | Concurrent second talker | Per-camera lease already held | Existing talker remains; new request rejected | No cross-camera audio route | 409 `TALKER_BUSY`; rejected caller produces no non-silent samples on target | Lease owner unchanged; target sink silent for denied session |
| Any active state | Camera offline/media failure | Current camera/media health unavailable | `ERROR`/`STOPPING`, then `CLOSED` if cleanup confirms | Gate off immediately; close publisher; IF-033 exposes terminal state to a reachable browser | No automatic re-open without fresh authorization; video lifecycle independently reports its own result; remote local capture stop cannot be claimed while client is unreachable | audio gate false, publisher removed, video state measured independently |

**Open device dependency:** current AUD-02B proves a simulated sink, not an ODM's camera speaker. `TALKING` at the platform publisher does not mean audible output. Physical pilot acceptance requires the selected ODM audio endpoint/protocol to return an authenticated receipt or a testable speaker-sink signal (OD-22); do not claim audio delivery from WHIP 201/MediaMTX path readiness alone.

### Invalid transitions and cross-lifecycle rules

| Invalid event/condition | Required outcome |
|---|---|
| Caller writes `tenant_id`, `subscriber_id`, role, assignment state, or device connectivity in a request | Ignore/reject as unknown field; derive authority server-side; no state change. |
| Heartbeat arrives for old connection generation or revoked device | Drop/close; it cannot advance freshness or restore online state. |
| Assignment is absent, cross-tenant, expired, or `REVOKING` | Deny new view and talkback grants before SDP/WHIP negotiation. |
| Viewer stop/revoke occurs while other viewers exist | Close only that session and grant; no `stop_stream` camera command; remaining viewer frame counters advance. |
| TALK release | Disable audio only; do not close healthy video or release exclusive talker lease unless stop/expiry policy requires it. |
| Camera goes offline while viewer/talker active | Mark each affected media lifecycle separately, deny new sessions, clean owned resources; no false camera/publisher ready. |
| Two assignment claims or two talk leases race | Atomic compare-and-set/transaction; one winner; loser 409; exactly one committed owner/lease. |
| Session/grant expires or permission revoked | Deny new admission immediately, close active resource within approved bound; pending cleanup is visible and not terminal success. |
| Cleanup timeout | Retain `REVOKING`/`STOPPING`; idempotent reconciliation; no resource ownership is forgotten and no duplicate publisher/talker admitted. |

## 4. Deterministic acceptance tests

The table refines existing test IDs; IDs are retained. Every row's **execution status is NOT RUN for this contract revision**. Historical AUD/SIM results are evidence of their stated lab scope only, not these proposed authorization tests. Threshold parameters are injected from the deployment/test configuration; do not substitute a guessed numeric value.

| Existing test ID / requirements | Interface | Fixture and exact stimulus | Observable oracle and pass/fail | Cleanup / environment / status |
|---|---|---|---|---|
| CAM-01-TC-001 / CAM-01-FR-001 | ODM provisioning boundary | Seed two unique fixture device identities; submit duplicate serial/identity and mismatched model/firmware binding | One identity maps to one approved device record; duplicate/mismatch is quarantined and cannot authenticate. No real ODM proof inferred. | Delete isolated fixture records; simulator/ODM certification harness; NOT RUN |
| CAM-01-TC-002 / CAM-01-FR-002; CAM-02-TC-001 / CAM-02-FR-001 | IF-015A, IF-010 | Use provisioned fake device credential, then wrong/expired/revoked credential; for claim use valid proof as signed-in subscriber, replay proof, and submit from wrong tenant | Valid device gets exactly one ticket; invalid credentials get no ticket. Valid claim creates one assignment; replay/wrong tenant creates none. Compare authoritative CAM-22 row and audit record. | Revoke fixture credential; remove isolated assignment; unit/API fake then hardware gate; NOT RUN |
| CAM-03-TC-001 / CAM-03-FR-001; CAM-03-TC-003 / CAM-03-FR-003 | IF-015B | Connect with ticket, send one valid heartbeat with current version/device/camera IDs; send wrong identity, malformed envelope, oversized message, stale generation and replayed result | Valid ack includes server receive timestamp; only current valid heartbeat advances `last_seen`; invalid envelope closes with protocol policy close; no HTTP status is asserted post-upgrade. | Close device socket and verify no pending command/session; Go unit/integration; NOT RUN |
| CAM-03-TC-002 / CAM-03-FR-002 | IF-015A/B | Run two separate faults: (1) keep the socket open and stop heartbeats until the configured threshold; (2) close the socket while `CONNECTED`. Then reconnect with a fresh ticket and attempt the old ticket. | Case 1 transitions `CONNECTED→DEGRADED` at heartbeat staleness, then `DISCONNECTED` only when the socket closes or service policy closes it. Case 2 transitions directly `CONNECTED→DISCONNECTED`. Both reconnects require a fresh ticket and reach `CONNECTED` only after a valid heartbeat; the old ticket is rejected. Freshness uses server timestamps. `device_heartbeat_timeout` requires operations approval for deployment. | Confirm exactly one current socket; lab integration; NOT RUN |
| CAM-15-TC-001 / CAM-15-FR-001; CAM-15-TC-002 / CAM-15-FR-002 | IF-019/020 | Use configured test OIDC issuer; complete valid PKCE flow; vary state, nonce, verifier, issuer/tenant mapping; replay code; expire server session | Valid flow creates HttpOnly secure session whose trusted principal has verified issuer+tenant+subject. Bad/replayed proof creates no session; body tenant hint cannot change claims. | Clear test cookies/issuer code; identity integration; NOT RUN |
| CAM-02-TC-003 / CAM-02-FR-003; CAM-16-TC-001 / CAM-16-FR-001 | IF-027, IF-010, IF-011 | With two principals/tenants race assignment revoke and competing claim; test stale `If-Match`; repeat same idempotency key. Attempt one camera-control command after revoke commits, and separately hold a command accepted before the commit without delivering its result. | One assignment version wins. Unauthorized/stale/cross-tenant attempt creates no mutation. Revocation denies fresh grants and control commands before dispatch; it reaches `UNASSIGNED` only after active session revoke confirmations. The pre-commit command remains accurately `ACCEPTED`/`COMPLETED`/`UNKNOWN` until device evidence resolves it and is never labeled cancelled without device confirmation. | Recreate fixture assignment; database/API integration with fake control adapter; NOT RUN |
| CAM-22-TC-002 / CAM-22-FR-002; CAM-03-TC-003 | IF-026 | Connect device then stop heartbeat while preserving configured publisher, and separately keep heartbeat while stop publisher | Response reports connection and publisher independently; stale control state does not fake stream state; freshness source/time matches the authoritative owner. | Restart only isolated fixture process; integration; NOT RUN |
| CAM-09-TC-001 / CAM-09-FR-001; CAM-16-TC-002 / CAM-16-FR-002 | IF-006, IF-017 | Request grant as assigned owner, then unauthenticated, unassigned, wrong tenant, stale assignment, wrong profile, expired/revoked grant; direct WHEP path without token | Only owner+active assignment+supported profile receives grant. All denials happen before SDP/authorized media; direct unauthenticated media cannot read. Exact invariant, no latency threshold. | Delete test grant/session; API+MediaMTX-backed isolated test; NOT RUN |
| CAM-09-TC-002 / CAM-09-FR-002 | IF-017 | Valid grant; POST SDP offer; record `Location`/ETag and browser peer state; measure decoded frame count at t0 and t0+10s | WHEP 201 alone is not pass. Pass only if peer reaches connected and decoded video frame count increases over interval. Failure fixture produces explicit failed state. Audio-track presence recorded separately. | DELETE WHEP resource then IF-012; browser+MediaMTX lab; NOT RUN |
| CAM-09-TC-003 / CAM-09-FR-003; CAM-11-TC-001 | IF-007/012/017 | Start two readers same publisher; stop one using its WHEP resource and API session revoke; try other session for 10 more seconds | Stopped session peer/reader closes; remaining reader's decoded-frame count increases; publisher remains ready; duplicate stop idempotent; no camera-wide stop command. | Close both viewer resources; collect per-resource IDs and publisher state; integration/browser; NOT RUN |
| CAM-02-TC-003 / CAM-02-FR-003; CAM-09-TC-003 / CAM-09-FR-003 | IF-027/012/007/017 | Revoke assignment during active video; immediately retry new grant and continue observing prior WHEP reader until revoke bound | New grant denied after assignment revoke commits. Existing session becomes `REVOKING`; pass effective revoke only when old credential denied and active reader stops before approved `media_revocation_max`. A control API status alone fails the test. | Revoke all test sessions; media-backed security test; bound pending approval; NOT RUN |
| CAM-12-TC-002 / CAM-12-FR-002 | IF-028/029/016 | Authorized fixture principal creates lease, attempts publish to exact camera path; then wrong camera, no grant, expired grant, wrong tenant, replay grant | Authorized case must yield decoded non-silent PCM at the assigned test sink; all denied variants yield zero non-silent PCM there and no cross-camera samples. WHIP response alone fails. | DELETE WHIP resource and IF-031 lease; AUD-02 harness first, physical ODM separately; NOT RUN |
| CAM-12-TC-003 / CAM-12-FR-003 | IF-028..033 | Create lease without a client duration; reject an unknown `duration_seconds` field; use a deterministic finite test lease policy and advance the fake clock to expiry. Press/release and observe receiver PCM/RMS; force assignment revoke while the browser remains open; poll IF-033; then explicitly stop. Repeat five release and five stop cycles. Also trigger peer failure/pagehide and camera offline. | Lease expiry follows server policy; missing finite policy returns 422 and creates no lease. Release returns browser gate to off while server state is `RELEASING`; `READY` resumes only after the silent-window oracle within approved `talk_release_max`. After forced revoke, upon first IF-033 observation of `STOPPING` or terminal state the reachable browser immediately stops its local `MediaStreamTrack` (`readyState=ended`) and closes its WHIP peer; the interval from authoritative revoke commit to the first `STOPPING` or terminal observation is measured against `talkback_status_poll_max`; after that observation, local track and peer teardown is immediate and recorded separately. Server-side grant/lease cleanup is measured against the approved cleanup bound and confirmed by session/resource ID. Unreachable browser capture is not claimed stopped. Video frame progression continues on healthy camera. Each bound is `THRESHOLD_PENDING_APPROVAL` until approved. | Verify no talkback publisher/lease remains by session/resource ID; AUD-02 browser lab + simulated sink; physical ODM gate separate; NOT RUN |
| CAM-12-TC-003 / CAM-12-FR-003 | IF-028/029/031 | Two different authorized principals request/start at once for the same camera, then second attempts another camera | Per-camera atomic lease allows at most one owner per camera; second same-camera request gets 409 and sends no non-silent PCM; another camera is independent. | Release both fixture sessions; distributed concurrency integration; NOT RUN |
| CAM-01-TC-003 / CAM-01-FR-003 | IF-015A/B/032/027/012/031 | Revoke device credential through IF-032 while control, viewer and talkback sessions are active | No new device ticket; socket closes; new viewer/talker grants denied; active resources go through owner-specific revocation and remain pending until confirmed. IF-032 returns `REVOKED` only after the credential-state commit; downstream session cleanup is tracked independently. | Verify no active resource by session-specific IDs; security integration; NOT RUN |
| CAM-24-TC-001 / CAM-24-FR-001; CAM-24-TC-003 / CAM-24-FR-003 | IF-010/027/006/012/028/031 | Inject transaction failure before/after assignment commit and service restart during session revoke | Read-after-write reconciliation distinguishes committed from uncommitted; duplicate retry creates no second assignment/grant/lease. On restart, grants fail closed or reconcile; no stale resource reported closed. | Drop test namespace and verify no test-owned resources; persistence integration; NOT RUN |

### Acceptance thresholds

| Measure | Oracle | Threshold source/status | Owner and gate effect |
|---|---|---|---|
| Authentication, tenant/assignment check, wrong-camera, replay, grant expiry | Zero authorized session or state mutation on denial | Exact invariant; no numeric target | Security; blocks implementation if policy/identity source unclear |
| Video decode | Frame counter increases across fixed 10 s observation | Deterministic functional oracle; interval is test sampling, not latency SLO | Media QA; required functional pilot evidence |
| Viewer/session revoke | New grant rejected and active media stops by configured `media_revocation_max` | `THRESHOLD_PENDING_APPROVAL`; OD-07 has provisional ADR proposal, not approved | Product + Security; blocks deployment acceptance, mechanism OD-06 blocks handoff |
| Talk release | Receiver reaches silent 20 ms rolling window after release | Measurement method grounded in AUD-02B; `talk_release_max` threshold pending approval | Product + Security + ODM; blocks audio deployment acceptance |
| Server talk lease/revocation | Lease expiry/revoke commit is followed by IF-033 `STOPPING`/terminal observation within the polling bound; browser then immediately ends local microphone tracks; server cleanup has a separate oracle | `talkback_lease_max`, `talkback_status_poll_max` (revoke commit to first status observation), and cleanup bound are `THRESHOLD_PENDING_APPROVAL`; test injects deterministic clock/policy | Product + Security + Operations; blocks talkback handoff and deployment acceptance |
| Device heartbeat freshness | Compare server monotonic/UTC observation age to configured `device_heartbeat_timeout` | Existing implementation default is 45 s for this prototype, not an approved pilot SLO | Device + Operations; timeout configuration must be accepted at deployment |
| Device enrollment/session ticket | Expiry and one-use are exact; request deadlines are bounded | Ticket TTL is configured (prototype default 60 s), not an approved manufacturing credential lifetime | Device Security; implementation can be tested using injected TTL; ODM lifetime policy blocks physical provisioning |
| Cleanup timeout and audit durability | Per-resource cleanup state remains pending; action not claimed complete | Timeout values and durable audit choice pending | Operations/Security; audit decision OD-21 blocks handoff for sensitive operations |

## 5. End-to-end traceability

The interface schemas are referenced in `interfaces.json`; selected rows in `requirements.json` receive `pilot_contract_trace`, and selected rows in `test-traceability.json` receive `pilot_test_ref`, without changing IDs or execution status. Full mapping is compactly enumerated below; test procedures are in §4.

| Capability | Requirement | Interface | Lifecycle | Existing test | Evidence/status |
|---|---|---|---|---|---|
| Device identity/ticket/revocation | CAM-01-FR-001/002/003, CAM-02-FR-001 | IF-015A/B/032 | L-01 | CAM-01-TC-001/002/003, CAM-02-TC-001 | Ticket/connect prototype source and tests exist; credential revoke proposed; tests NOT RUN for this revision |
| Device registration/connectivity | CAM-03-FR-001/002/003 | IF-015B | L-01/L-02 | CAM-03-TC-001/002/003 | `cameraconnectivity.Server` source; NOT RUN for this revision |
| Subscriber and tenant | CAM-15-FR-001/002 | IF-019/020 | auth sub-lifecycle in §6 | CAM-15-TC-001/002 | Proposed; no implementation |
| Claim/assignment | CAM-02-FR-001/003, CAM-16-FR-001/003 | IF-010/027 | L-03 | CAM-02-TC-001/003, CAM-16-TC-001/003 | Proposed; no route |
| Availability | CAM-03-FR-003, CAM-22-FR-002 | IF-026 | L-02 | CAM-03-TC-003, CAM-22-TC-002 | Existing IF-008 demo handler only; target proposed |
| Video authorization | CAM-09-FR-001, CAM-16-FR-002 | IF-006/017 | L-04/L-05 | CAM-09-TC-001, CAM-16-TC-002 | Demo in-memory grant + lab WHEP; auth incomplete |
| Video active status/termination | CAM-09-FR-002/003 | IF-007/012/017 | L-04/L-05 | CAM-09-TC-002/003 | Lab playback partial; no API DELETE/auth enforcement |
| Talk authorization/start/release/stop/revocation observation | CAM-12-FR-002/003 | IF-028..033/IF-016 | L-06 | CAM-12-TC-002/003 | AUD-02B local synthetic evidence only; AUD-03 proposed |
| Durable owner/state/reconciliation | CAM-22-FR-001/002, CAM-24-FR-001/003 | IF-010/027/006/012/028/031 | L-01–L-06 as applicable | CAM-22-TC-001/002, CAM-24-TC-001/003 | Existing ISP database is not proof camera state persistence; technology open |

All listed test cases have execution result **NOT RUN** for the proposed contract behavior. Evidence classification and implementation state are not execution status.

## 6. Identity, authorization, audit and open decisions

### Subscriber authentication sub-lifecycle (IF-019/020)

The IdP is external and still unselected. The proposed web contract uses a configured OIDC authorization-code flow with PKCE; the configured provider and tenant-to-issuer mapping are not inferred from a caller hint. The authorization request uses `response_type=code`, `scope=openid`, `code_challenge_method=S256`, and flow-bound one-use state/nonce; client ID, issuer and callback URI come only from allowlisted configuration. IF-020 validates code exchange, issuer, audience, nonce, signature, `exp`, `iat`, and PKCE verifier before mapping `iss+sub` to a tenant principal. If product/security selects a different federation protocol, approve a versioned schema change before implementation.

| Current state | Trigger | Guard | Next state | Side effect / owner | Failure behavior | Observable evidence |
|---|---|---|---|---|---|---|
| `ANONYMOUS` | IF-019 begin login | Rate limit; tenant/issuer hint resolves to one allowlisted config; exact return URI allowlisted | `FLOW_PENDING` | Auth adapter stores one-use state, nonce, PKCE challenge, provider and short flow expiry; sets secure flow-binding cookie | Unknown hint/URI rejected generically; no account enumeration | Flow ID, configured issuer ref, expiry, audit/rate counters; no code/token |
| `FLOW_PENDING` | IF-020 complete | Flow cookie/state match; code, nonce, PKCE verifier valid; provider signature/issuer/audience/time validated | `AUTHENTICATED` | Atomically consume flow; map verified `iss+sub` to internal principal/tenant; set secure HttpOnly session cookie | Invalid, expired, replayed, wrong-tenant proof -> no session, 401/404; flow becomes `REJECTED` | Validated issuer/subject reference, tenant, auth time, session ID, consumed state |
| `FLOW_PENDING` | Flow timeout or cancellation | Server time reaches expiry or user abandons flow | `EXPIRED` | Delete PKCE/verifier/state material | A new flow is required; old state/code cannot be reused | Expiry/cleanup record |
| `AUTHENTICATED` | Session expiry/revoke | Session authority expires or revokes server-side session | `EXPIRED`/`REVOKED` | Reject future API calls and trigger CAM-09/12 active-session termination | Until media termination confirmed, the relevant media session remains explicitly `REVOKING`; do not report global logout as effective media revoke | Session status and per-media-session revoke confirmations |

Invalid transitions: client-supplied tenant/subscriber/role claims cannot advance a flow; completing a flow twice cannot issue two sessions; a failed issuer lookup cannot fall back to another tenant; a browser `return_uri` cannot be an arbitrary redirect.

### Authority and fail-closed policy

| Identity/relation | Authority | Not authoritative |
|---|---|---|
| Device identity/credential and revocation | CAM-01 credential authority/registry provision | IP, camera ID query, browser, demo config |
| Tenant | Authenticated identity mapping and device registry binding | `tenant_id` supplied in JSON/header or domain hint |
| Subscriber | Verified IdP `iss` + `sub` mapped to NexSutra principal | Demo subscriber ID, email, URL parameter |
| Assignment/ownership | CAM-22 persistence transaction | Portal filtering or static mapping |
| Viewer permission | CAM-16 policy evaluated by CAM-09 before grant | Media URL possession by itself |
| Active video delivery/revoke | Media adapter bound WHEP resource + CAM-09 session owner | API grant response or session-row expiry alone |
| Talker permission/ownership | CAM-16 policy + atomic CAM-12 per-camera lease | Browser `READY/TALKING` or local press gate |
| Audit record | CAM-25 audit sink / approved durable mechanism | log line best-effort with unknown loss behavior |

Unknown camera, missing/untrusted subscriber, wrong tenant, absent/revoked assignment, expired session/grant, invalid/revoked camera credential, unsupported talkback capability, or cross-camera route MUST fail closed. Except `401` for unauthenticated requests, resources not visible to caller return non-disclosing `404`. Denials create no media credential, assignment mutation, talk lease, or non-silent target audio.

### Open decision register

| Decision ID | Decision/options | Affected contracts/interfaces | Authority | Handoff effect |
|---|---|---|---|---|
| OD-02 | Select the subscriber identity source and map trusted issuer/subject to tenant/account; provider remains unselected. OIDC adapter contract is provider-neutral. | CAM-15, IF-019/020, all subscriber endpoints | Product + Security + TechMind identity owner | Blocks real identity integration; schemas are implementable against a conformance fixture. |
| OD-03 | Claim proof source, purchase/account match, factory-reset and transfer policy. | CAM-02/16, IF-010/027 | Product + ISP + Security | CAM-OWN-05A implements a one-time proof, trusted operator tenant allocation, owner release and fresh-proof re-claim. Purchase/account verification, physical factory-reset semantics and support override/transfer remain open and block physical onboarding. |
| OD-06 | Media authorization enforcement mechanism (MediaMTX auth callback/reader termination or an already-approved equivalent); direct unauthenticated media access must be blocked. | CAM-09/16/26, IF-006/007/012/017/026 | Security + Media architecture | **Blocks public media implementation handoff** until enforcement and bypass test are selected. Contract specifies required behavior but not a new component. |
| OD-07 | Approve effective video-revocation bound; existing 5 s ADR value remains provisional, not accepted. | CAM-09/16, IF-012/017 | Product + Security | Blocks deployment acceptance; test method and config parameter are implementable. |
| OD-10 | Confirm pilot audio requirement and one-talker-per-camera policy; ADR currently treats two-way audio as required unless sponsor changes it. | CAM-12, IF-028..031 | Product + Security + ODM | If audio stays P0, exclusive lease is specified; selected device support and sink test block physical pilot. |
| OD-12 | Select persistence technology/transaction semantics for assignment, grant ownership, talk lease and audit outbox; no DB vendor assumed. | CAM-22/24/25, IF-010/012/027/028/031 | Platform architecture + Security | CAM-OWN-05A selects the existing PostgreSQL store for tenant-bound ownership, atomic proof consumption and linked ownership audit events. Persistence for talk leases, durable media grants, and any audit outbox remains open. |
| OD-21 | Security-sensitive command/session acknowledgment: durable audit before response, or transactional durable outbox with defined delivery/retry/visibility guarantees. | CAM-05/09/12/25 and IF-010/012/027/028/031 | Product Security + Operations | Blocks handoff of sensitive mutation endpoints; no choice made here. |
| OD-22 | Selected ODM audio receive endpoint, codec, speaker acknowledgment/test method, firmware rights and interoperability. | CAM-07/08/12, IF-016/028..031 | Procurement + Device Engineering + ODM | Blocks physical talkback acceptance; synthetic AUD-02B cannot substitute. |
| OD-23 | Who establishes the authoritative camera-to-tenant provision binding before shipment, and how is it changed on unclaim/transfer? | CAM-01/02/07/19/22, IF-015A/032 | Product + Security + ODM/fulfilment | For the single-instance implementation, an authorized operator allocates the tenant when issuing the claim secret; the subscriber cannot choose it. Integration with trusted ISP inventory/fulfillment and physical shipment binding remains open. |
| OD-24 | Approve a finite maximum talkback lease duration and the browser's status-poll/revocation bound. No client-supplied duration may extend a lease. | CAM-12/16, IF-028/031/033 | Product + Security + Operations | Blocks talkback implementation handoff until the finite policy and measurable browser termination bound are approved. |

The former J-14 audit-order question is OD-21. Do not close it by choosing one option in an implementation. Minimum guarantee to approve: an accepted sensitive operation has a durable audit intent that survives process restart, with actor/tenant/target/action/result/correlation and secret redaction; failed persistence behavior must be explicit.

## 7. Scope-specific definition of ready

- **SPECIFICATION_READY:** all schemas, states, guards, failure semantics, owners, tests, and static links in this supplement are approved; blocking OD-03/06/12/21 are resolved for their endpoint owners. If talkback remains in P0, OD-10/22/24 must also be resolved before its handoff. OD-02 provider selection may remain a deployment blocker only if provider-neutral conformance fixtures are approved.
- **IMPLEMENTATION_VERIFIED:** corresponding authenticated APIs, persistent assignments, enforced media admission/revocation, exclusive talkback lease, tests and actual evidence pass. CAM-OWN-05A has verified its scoped ownership/claim/release subset; the broader pilot slice and talkback requirements remain unverified.
- **PILOT CONTRACT SLICE status:** **BLOCKED — SECURITY/ARCHITECTURE DECISION** until OD-03, OD-06, OD-12 and OD-21 are approved. Because the current ADR retains talkback as P0, OD-10/22/24 also block talkback handoff or physical acceptance. A schema alone does not resolve these decisions.
