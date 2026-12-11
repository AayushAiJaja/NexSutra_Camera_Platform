# CAM Contract Reconciliation and Pilot Handoff

**Status:** Reconciled against repository source and recorded lab evidence; proposed target behavior still requires approval.
**Evidence date:** 2026-10-13
**Scope:** Response to review `REV-2026-10-12-camera-contracts-rereview-766f3a9` and pilot-critical identity, onboarding, media, audio, lifecycle, and operations boundaries.

This document records source-backed corrections and unresolved contract decisions. It does not assert production readiness. Repository source establishes what exists; the camera ADR and roadmap establish intended direction. A mismatch is recorded as a gap.

## Finding closure matrix

| Finding | Severity | Affected contract | Evidence | Required correction / disposition | Priority | Status |
|---|---|---|---|---|---|---|
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-001 | P2 | CAM-03, CAM-08, CAM-29; `interfaces.json` | The review compared two different owners: `cameralink.Server.Handler` really registers `GET /v1/camera/session`; `cameraconnectivity.Server.Handler` separately registers enrollment and control WebSocket routes. The review's alleged wrong-path evidence therefore does not disprove that camera-link route; the inventory still lacked its protocol/message semantics and confused lifecycle boundaries. | Preserve enrollment/connect as IF-015A/B; add IF-015C for camera-link signaling and state that these are separate prototypes. | P0 | RESOLVED |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-002 | P2 | Selected pilot interfaces for CAM-01/02/03/09/12/15/16/22/24/29 | Source handlers confirm IF-015A/B and demo media APIs; IF-010/019/020/026-031 remain proposed. Detailed schema fragments and error/security semantics are in `pilot-interface-schemas.json`, referenced by `interfaces.json`. | Selected P0 schemas have request/response or protocol contracts, errors, identity source, ownership, versioning, and examples. Non-selected interfaces remain explicitly out of scope; no route is relabeled implemented. | Selected P0 slice | RESOLVED |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-003 | P2 | Contract index and dependency graph | `component-dependencies.json`, `contract-inventory.json`, and `04-dependency-map.md`; structural check found 36 nodes, 88 hard edges, exact incoming-edge equality and a complete 36-node topological ordering with no self-edge/cycle. | Hard prerequisites are distinct from informational related contracts; optional recording, billing and event capabilities do not block the core live-view path. | P0 | RESOLVED |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-004 | P2 | Selected pilot lifecycle in CAM-01/02/03/09/12/15/16/22/24 | Source confirms ticket state, connectivity heartbeat, demo assignment, media grant, WHEP and local AUD-02B lifecycle; production authority and persistence are not present. | `22-pilot-contract-completion.md` defines explicit guards, state owners, effects, timeout/retry, cleanup, recovery, invalid transitions and cross-lifecycle invariants for P0. Generic P1 OTA/reliability machines remain outside this closure. | Selected P0 slice | RESOLVED |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-005 | P2 | Selected pilot tests in CAM-01/02/03/09/12/15/16/22/24 | Existing test IDs and lab evidence were inspected. None of the revised P0 cases were executed here. | Existing test IDs now have deterministic stimuli, exact negative/security outcomes, resource-scoped cleanup evidence, and explicit `THRESHOLD_PENDING_APPROVAL` deployment gates where timing is not approved. Tests remain NOT RUN. Non-pilot generic tests remain unchanged. | Selected P0 slice | RESOLVED |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-006 | P2 | CAM-15 | Proposed IF-019–022 separate flow start and proof completion; no production IdP or account-recovery implementation is in source. | Contract preconditions now permit sessionless login/recovery initiation, constrain issuer/tenant hints to allowlisted configuration, and require proof before trusted session issuance. IdP and recovery policy remain implementation decisions, not a contradictory precondition. | P0 | RESOLVED |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-007 | P2 | CAM-16 | CAM-16 distinguishes owner, active same-tenant invitee, unshared, expired/revoked, and cross-tenant requests; no production share route is implemented. | Acceptance criteria permit only active explicit share actions and deny absent/revoked/cross-tenant relations. The production share routes remain proposed. | P0 | RESOLVED |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-008 | P2 | CAM-16, CAM-12 | CAM-16 contains a role/action matrix; AUD-02B explicitly says no production identity or exclusive talker authorization. | The previously missing matrix now separates view, device control and microphone transmit with deny defaults. Remaining role policy questions are separately recorded as open decisions; no matrix entry is claimed implemented. Global arbitration is AUD-03. | P0 | RESOLVED |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-009 | P2 | End-to-end journeys J-06, J-14, J-17 | Source-backed journey ownership was corrected: the subscriber submits the claim; J-14 returns the command result to the subscriber and routes the audit event to audit; J-17 models device-originated download and local verification/install/reboot. | Correct J-06/J-14 actors and destinations; retain proposed lifecycle semantics. Independent semantic walkthrough passed. | P0/P1 | RESOLVED |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-010 | P2 | Requirement/test inventory and readiness | `requirements.json`, `test-traceability.json`, and 36 contracts contain 108 FR and 36 NFR identifiers with explicit test links. | The canonical inventory includes 144 FR/NFR rows; the earlier 108 count described only FR rows. Generic test quality remains tracked separately under F-005. | P0/P1 | RESOLVED |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-011 | P3 | CAM-03 inventory/index | `contract-inventory.json` and contract CAM-03 both identify `PROTOTYPE_ONLY`; no divergent `current_status` field remains in current inventory. | Preserve a single evidence status and keep readiness separate. | P0 | RESOLVED |

The previous remediation record overstated closure for F-002, F-004 and F-005. CAM-CONTRACT-REWORK-02 closes these three findings for the selected P0 contract slice, with schemas, lifecycle tables and deterministic acceptance oracles linked in `22-pilot-contract-completion.md`; the wider P1/P2 corpus is not rewritten or upgraded. The latest targeted review is recorded at `docs/reviews/2026-10-13-camera-contract-rework-02-766f3a9/`. F-001 is resolved by separating IF-015A/B enrollment/control from IF-015C camera-link signaling. F-009 is resolved at the contract-document level; none of these document closures establish that proposed functionality is implemented.

## API implementation mapping

Status definitions: `IMPLEMENTED_AND_VERIFIED` means source and relevant executed tests establish the documented behavior; `IMPLEMENTED_NOT_VERIFIED` means the handler is present but no relevant test evidence was checked/executed for this reconciliation; `PARTIALLY_IMPLEMENTED` means only a subset or lab behavior exists; `PROPOSED_NOT_IMPLEMENTED` means no matching production route is present; `DEFERRED` is explicitly outside the current milestone; `UNKNOWN` means evidence is insufficient.

| Contract/interface | Actual route or protocol | Owner/source | Status and test evidence | Gap |
|---|---|---|---|---|
| IF-001..004, CAM-04/22 | `GET /api/v1/cameras`, `GET /api/v1/cameras/{cameraId}`, `/profiles`, `/capabilities` | Camera-only composition: `cmd/camera-platform/main.go` wires `internal/cameraapi/http.go`; combined ISP composition: `cmd/server/main.go` wires `internal/api/http.go`. | IMPLEMENTED_NOT_VERIFIED in this task; focused package tests exist under both API packages but were not run in this task. | Similar route paths exist in two composition contexts. Deployment binding must identify which service owns the route. Inventory/profile/capability APIs do not provide authenticated subscriber authorization. Validate exact response structs before publishing schemas. |
| IF-005, CAM-16/17 | `GET /api/v1/demo-subscribers/{subscriberId}/cameras` | `internal/cameraapi/http.go` and `internal/api/http.go`; `media.Service.ListForDemoSubscriber` | PARTIALLY_IMPLEMENTED; demo identity is caller-supplied and static assignment checks are not subscriber authentication. | Replace with principal-derived tenant/subscriber lookup before pilot. |
| IF-006, CAM-09 | `POST /api/v1/cameras/{cameraId}/media-sessions` | `internal/cameraapi/http.go` and `internal/api/http.go`; `internal/media/service.go`; corresponding package tests | IMPLEMENTED_NOT_VERIFIED here; API returns created in-memory session/grant metadata and a MediaMTX playback URL. | Caller supplies `demo_subscriber_id`; grant expiry does not itself revoke direct MediaMTX access. |
| IF-007, CAM-09/28 | `GET /api/v1/media-sessions/{sessionId}` | `internal/cameraapi/http.go` and `internal/api/http.go`; `media.Service.Get` | IMPLEMENTED_NOT_VERIFIED here; current route is an unauthenticated lab lookup. | Proposed owner/operator authorization is not enforced. Read of the Go record is not proof that the media grant is active or revoked. There is no server-side media-session DELETE route. |
| IF-008/009, CAM-03/05 | `GET /api/v1/demo-subscribers/{subscriberId}/cameras/{cameraId}/runtime`; `POST .../commands` | `internal/api/http.go` | PARTIALLY_IMPLEMENTED; `internal/api/http_test.go` covers demo checks. | `stop_stream` is camera-wide; it is not per-viewer cleanup. Demo caller ID is not a trusted principal. |
| IF-015A/B, CAM-01/03 | `POST /device/v1/enroll`; `GET /device/v1/connect?device_id=...` WebSocket | `internal/cameraconnectivity/server.go`, `agent.go`, `protocol.go`; `server_test.go` | IMPLEMENTED_NOT_VERIFIED in this task; relevant package tests are present but were not executed. Provision/ticket/session state is in memory. | Static provisioning, no ODM secure-element proof, persistent credential rotation, or WAN evidence. |
| IF-015C, CAM-08 | `GET /v1/camera/session?camera_id=...` WebSocket; Bearer camera token in `Authorization`; browser `Origin` rejected; SDP offer then SDP answer | `internal/cameralink/server.go`, `agent.go`, `session_test.go` | IMPLEMENTED_NOT_VERIFIED in this task; local prototype tests are present but were not executed. | This is signaling, separate from device enrollment/control. Current protocol is a lab token, server-side session is in memory, and media authorization is not subscriber authorization. |
| IF-016/017, CAM-08/09 | WHIP ingest / WHEP egress standards; local MediaMTX/Pion/iframe flows | `internal/cameralink`, `internal/cameratalkback`, `mediamtx*.yml`, AUD reports | PARTIALLY_IMPLEMENTED as lab flows; AUD-01/02A/02B have recorded synthetic test evidence. | Do not claim physical ODM compatibility, subscriber authorization, global talker permission, WAN/TURN or production cleanup. |
| IF-010, IF-011, IF-012, IF-013, IF-014, IF-019..025 | Device claim, production command, media delete, sharing/revocation, authentication/session lifecycle | No matching production camera API routes found in `internal/cameraapi/http.go` or `internal/api/http.go`. | PROPOSED_NOT_IMPLEMENTED. | Wire schema/IdP/policy/deadline implementation must be approved before implementation handoff. IF-012 and IF-025 are proposals only; no media DELETE or logout API is implied to exist. |

## Identity and authorization authority

| Identity or relationship | Authority required by target | Current repository evidence |
|---|---|---|
| ISP tenant | Tenant registry / verified deployment context; not a request body ID | No camera tenant entity or production tenant middleware was found. |
| Subscriber | Trusted subscriber identity provider; a session principal is issued only after authentication | Camera lab accepts caller-provided demo IDs. No production camera subscriber IdP/session implementation found. |
| Authenticated session | Identity boundary validates issuer, audience, expiry and tenant binding; middleware supplies principal | Proposed IF-019/020 only. |
| Camera device | Device registry plus provisioned credential/certificate mapped to stable camera ID | Connectivity prototype uses statically loaded credentials; camera-link prototype uses configured bearer token. |
| Ownership/assignment | Persistent tenant-scoped relation, updated atomically by claim/transfer flow | Static `AllowedDemoSubscribers` assignment and fixture mapping only. |
| View permission | Assignment/active share policy evaluated before grant and at media boundary | API demo allowlist exists; MediaMTX direct access can bypass API checks. |
| Device control | Explicit role/action plus reported device capability | Demo command allowlist is not production role authorization. PTZ is not implemented by these commands. |
| Microphone transmit | Separate permission from view; scoped to camera and session | AUD-02B local synthetic browser gating only; no authenticated subscriber or camera-scoped production grant. |
| Active revocation | Authorization owner invalidates API, control and media access and confirms/observes termination | No production media DELETE/revocation route; media record expiry is not equivalent to MediaMTX access revocation. |

Fail closed for unknown camera, missing/invalid identity, tenant mismatch, unassigned subject, expired/revoked relation, expired session, and invalid device credential. Do not infer authentication from an ID, a portal filter, loopback binding, or a lab credential.

The target role/action policy in CAM-16 is a contract proposal only. The following policy boundaries must remain explicit: owner can manage assignment/share and camera settings subject to capability; viewer can view and mute local playback but cannot control device or transmit audio by default; controller actions require named granted actions; tenant support access to live media, factory reset/privacy override, and reshare require explicit security/product approval. Device capability never grants permission. Global exclusive talker arbitration and active talker revocation belong to AUD-03, not AUD-02B.

## Pilot classification and dependency matrix

| Area | Priority | Required contract set | Current evidence and handoff condition |
|---|---|---|---|
| Secure ODM onboarding | P0 | CAM-01, CAM-02, CAM-07, CAM-22, CAM-24, CAM-26, CAM-29 | Prototype enrollment exists; factory identity, claim flow, secure provisioning rights, persistent registry, and real ODM proof are missing. P0 pilot is blocked pending vendor selection and identity design. |
| Camera-to-cloud connectivity | P0 | CAM-01, CAM-03, CAM-22, CAM-23, CAM-27, CAM-28 | Ticketed TLS/WebSocket prototype exists; WAN/CGNAT and current media publisher integration unverified. |
| Live publish/view | P0 | CAM-08, CAM-09, CAM-10, CAM-11, CAM-15, CAM-16, CAM-23, CAM-26, CAM-29 | Local lab video/MediaMTX works; subscriber auth and direct media path authorization are missing. |
| Subscriber/camera authorization | P0 | CAM-15, CAM-16, CAM-19, CAM-22, CAM-24, CAM-26, CAM-29 | Current demo assignment is not identity. Production fail-closed API and media enforcement must precede real subscribers. |
| Multi-camera/viewers | P0 | CAM-08, CAM-09, CAM-11, CAM-16, CAM-25, CAM-28, CAM-31, CAM-32 | Four-client SIM-01 evidence is lab scoped. No production quotas/capacity claims. |
| Two-way audio | P0 for requested pilot capability; otherwise P1 product option | CAM-04, CAM-09, CAM-12, CAM-16, CAM-26, CAM-29, CAM-32 | AUD-01/02A/02B synthetic transport/lifecycle only. Physical mic/speaker/ODM and AUD-03 authorization required before pilot talkback. |
| Lifecycle/recovery | P0 | CAM-03, CAM-08, CAM-09, CAM-22, CAM-24, CAM-25, CAM-27, CAM-28, CAM-32 | Lab manager and browser cleanup evidence exists; persistence/restart, active revocation, publisher/viewer ownership reconciliation remain pilot gates. |
| ISP tenant administration | P0 minimal tenant boundary; P1 full admin console | CAM-19, CAM-21, CAM-26, CAM-29 | Tenant model and admin console absent. A minimal trusted tenant context is a security prerequisite; full fleet UX can follow. |
| Monitoring and diagnostics | P0 minimum operational state/audit; P1 full alerting | CAM-22, CAM-25, CAM-28, CAM-32, CAM-33 | Logs/health/media status exist in lab; no complete alerting/support operating model. |
| Secure deployment / pilot acceptance | P0 | CAM-23, CAM-24, CAM-25, CAM-26, CAM-27, CAM-28, CAM-32, CAM-33, CAM-36 | Local Compose modes are not production deployment evidence. Public-facing demo media access is explicitly prohibited. |
| OTA, recording, events, billing, commercial metering, white-label packaging | P1 or P2 as independently described by CAM-06, CAM-13, CAM-14, CAM-20, CAM-30, CAM-34, CAM-35 | Not required for a live-view proof unless product/security owners make an explicit dependency decision; firmware control/OTA becomes P1 for production-managed devices. | No silent expansion into pilot core. |
| Legacy ONVIF/RTSP edge gateway, analytics, additional device classes | P2 | CAM-04, CAM-31 and future scoped contracts | Optional future path; not a prerequisite for branded direct-to-cloud devices. |

P0 means required before the TechMind pilot handles real subscribers/cameras; it does not mean implemented. The pilot should remain camera-only and independent of ACS/OSS/BSS. The optional legacy gateway is not a mandatory home gateway.

## Dependencies and ordering

`component-dependencies.json` defines hard prerequisites as `A -> B` meaning B requires A. `Related contracts` and runtime calls are not automatically implementation edges. The minimum pilot ordering is:

```mermaid
flowchart LR
  CAM07[CAM-07 ODM prerequisites] --> CAM01[CAM-01 device identity]
  CAM01 --> CAM03[CAM-03 connectivity]
  CAM01 --> CAM02[CAM-02 onboarding]
  CAM19[CAM-19 tenant boundary] --> CAM15[CAM-15 subscriber identity]
  CAM15 --> CAM16[CAM-16 ownership and authorization]
  CAM22[CAM-22 registry] --> CAM16
  CAM16 --> CAM09[CAM-09 viewer grant and revocation]
  CAM08[CAM-08 ingest] --> CAM09
  CAM10[CAM-10 traversal] --> CAM09
  CAM09 --> CAM11[CAM-11 concurrent viewers]
  CAM16 --> CAM12[CAM-12 talkback authorization]
  AUD03[AUD-03 production authorization] -. prerequisite when talkback is in pilot .-> CAM12
  CAM25[CAM-25 observability] --> CAM33[CAM-33 pilot operations]
  CAM28[CAM-28 recovery] --> CAM33
  CAM32[CAM-32 acceptance] --> CAM33
```

The dotted AUD-03 relationship is a milestone gate, not a CAM contract dependency edge. CAM-13 recording, CAM-20 billing and CAM-30 commercial metering are not prerequisites to live viewing. The existing dependency graph must pass a hard-edge-only cycle check before a scheduler consumes it.

| Milestone | Required before handoff | External/test prerequisites |
|---|---|---|
| AUD-02C integration | CAM-12 local browser/audio lifecycle clarified; CAM-09 playback ownership; no claim of global authorization | AUD-02B behavior, supported browser/physical audio plan; security boundary remains lab-only. |
| AUD-03 authorization implementation | CAM-15 identity, CAM-16 action matrix, CAM-19 tenant authority, CAM-22 ownership source, CAM-24 persistence, CAM-26 threat controls, CAM-29 concrete interfaces | Product/security decisions for roles, talker exclusivity, expiry/revocation target, IdP/federation. |
| Physical ODM integration | CAM-01/02/03/04/07/08/22/28 | Signed ODM firmware/API rights, credential injection, endpoint configuration, codec and OTA rights, hardware sample and vendor acceptance. |
| TechMind pilot deployment | All P0 items above; CAM-27 isolated topology and CAM-33 operations; CAM-32 acceptance | Real camera, WAN/CGNAT/TURN plan, tenant/subscriber identity, security review, incident/rollback process, approved numeric acceptance values. |
| Commercial production rollout | P0 plus P1 controls including persistent revocation, OTA, HA/backup, alerting, metering, data governance, capacity and support | Supplier/commercial/licensing/legal sign-offs; measured capacity and operating cost. |

No hard dependency cycles were accepted by this reconciliation. The graph must be regenerated/checked by a topological validator before downstream scheduling; this document's picture is explanatory only.

## Onboarding lifecycle contract summary

| Stage | Responsible authority | Input → output | State/failure rule | Evidence / external dependency |
|---|---|---|---|---|
| Factory identity | ODM manufacturing authority + NexSutra provisioning authority | protected bootstrap identity → registered device credential reference | unique identity is registered; duplicate or invalid proof quarantines unit | CAM-01/07; secure storage, signing/provisioning rights unverified |
| Initial provisioning | Camera bootstrap + onboarding service | one-time proof and local Wi-Fi setup → claimed bootstrap session | invalid/expired/replayed proof fails closed; Wi-Fi secret is not logged | CAM-02; ODM local bootstrap method unverified |
| Tenant association | Tenant registry/claim service | trusted tenant context + device claim → tenant-bound device record | never accept tenant identity solely from device/user body | CAM-02/16/19; tenant model absent |
| Subscriber assignment | Ownership service | authenticated subscriber + valid claim → atomic owner relation | one owner at a time; conflict/replay denies without partial write | CAM-16/22/24; persistence and production identity absent |
| Device authentication | Connectivity edge | device proof/certificate → current control session | invalid/revoked credentials rejected; no stale online state | CAM-01/03; prototype uses static credentials |
| Capability discovery | Device adapter/registry | authenticated device report → versioned capability snapshot | unsupported/unknown stays unknown, not assumed supported | CAM-04/22; lab reports/static adapter only |
| Media establishment | Media authorization + media plane | camera publisher grant → camera-scoped ready path | publisher readiness differs from control online; grant must be path-scoped | CAM-08/09/16; production grants absent |
| Operational readiness | Registry/reconciler | current heartbeat + media health → online/stream-ready separately | stale observations become stale/offline; no one status substitutes for another | CAM-22/25/28; no durable digital twin |
| Credential renewal | Credential authority + device | current credential proof → rotated credential/generation | overlap and rollback policy needs owner decision; revocation bounded and observed | CAM-01/03/24; production rotation absent |
| Reassignment/reset/decommission | Ownership + registry + device authority | owner action/device proof → unassigned, reset or revoked terminal state | revoke claims/grants and active control/media before reassignment; failure remains pending/blocked, not success | CAM-02/16/22/24/26; procedures not implemented |

These are target responsibilities. Current static configuration and simulator behaviors do not establish physical ODM support for secure boot, secure element storage, OTA, direct-cloud operation, or vendor-cloud independence.

## Media and talkback lifecycle ownership

| Resource | Owner and teardown | Current evidence / limitation |
|---|---|---|
| Camera publisher | Camera/device agent owns WebRTC/WHIP publisher; server/media service reports path readiness. Viewer disconnect must not invoke `stop_stream`. | `cameralink` has camera-scoped publisher lifecycle; API demo `stop_stream` is camera-wide. |
| Camera control connection | Connectivity service owns ticketed WebSocket and heartbeat state; device session ends on close, heartbeat timeout or service shutdown. | Prototype in-memory, static provisioning, tests in `internal/cameraconnectivity`. |
| Subscriber viewer | Browser owns its PeerConnection/player/track resources; platform owns associated reader/grant expiry and revocation. | SIM-01 has four clients and real lab playback evidence, but GET media grant record only; no API DELETE session. Server cleanup/expiry is not proven from browser close alone. |
| WebRTC viewer session | Each viewer owns a distinct peer/session; media server closes reader on transport close or grant expiry/revocation. | Direct MediaMTX access can bypass API; expiry of Go record does not revoke path access. IF-012 remains PROPOSED. |
| Browser microphone publisher | Browser page owns microphone tracks, WHIP resource and peer; stop/release/pagehide closes local track and requests WHIP resource deletion. | AUD-02A/02B synthetic mic only; tested local resource deletion, no authenticated subscriber identity. |
| Talkback receiver/speaker | Camera endpoint owns receive/decode/speaker sink; close on release/session expiry/connection failure. | AUD-01/02 uses a simulated speaker sink, not ODM camera speaker. |
| Talker ownership | Production authorization service must own camera-scoped talk grants and revocation; local browser gating does not arbitrate across clients/processes. | AUD-02B explicitly has no server-side talker arbitration; globally exclusive authorization is AUD-03. |

An aggregate MediaMTX reader count is only supporting evidence. Cleanup acceptance must identify the viewer session/resource, local peer closed state, media server reader/path state, timestamps, bounded observation window, and whether publisher remains active. Do not invent a session DELETE API: IF-012 is proposed until separately approved and implemented. HTTP 404 is successful only where the existing specific cleanup contract says an already-removed resource is idempotent; unrelated errors remain errors.

## External, security, and commercial blockers

| Item | Classification | Pilot effect / owner |
|---|---|---|
| ODM firmware customization and direct endpoint control | Unverified supplier dependency | P0 block for physical device; product/procurement must obtain written capability and rights evidence. |
| SDK/source redistribution and vendor-cloud independence | Unverified supplier/commercial dependency | P0 selection blocker; procurement/legal must verify contract and recurring per-device fees. |
| Factory identity, secure storage, signed boot and key rotation | Unverified hardware/ODM dependency; P1 production hardening | Security and ODM owners must specify evidence; current static credentials are lab-only. |
| Subscriber identity, tenant isolation, camera assignment and media grants | Confirmed implementation gap, P0 | Security/product must approve identity provider and ownership authority; implementation must fail closed at API and media boundary. |
| Active viewer/talker revocation | Confirmed implementation gap, P0 for real subscriber access; global talker policy is AUD-03 | Security owner approves revocation deadline and test oracle. |
| TURN, egress, codec licensing, ODM SDK licensing | Open commercial decision/unverified dependency | Finance/procurement/legal must validate measured topology and applicable obligations; no zero-cost assumption. |
| Physical microphone/speaker, OTA recovery, WAN/CGNAT, cloud HA, backup, monitoring | P1 production requirement or unverified pilot prerequisite according to feature selection | Do not infer from local synthetic tests; named owners and evidence are needed at the deployment gate. |
| Cloud recording, legacy camera gateway, advanced analytics, OSS/BSS billing | Deferred/P2 unless product scope changes | Not a live-view pilot prerequisite. |

## Open decisions

| Decision | Required owner | Needed by | Current disposition |
|---|---|---|---|
| Which ODM/SKU and what firmware modification, signing, SDK and redistribution rights? | Product + procurement/legal + device engineering | Physical ODM selection | OPEN; no supplier evidence in this repository. |
| Which subscriber IdP/federation and tenant-issuer resolution model? | Product security + TechMind identity owner | Before CAM-15/AUD-03 implementation | OPEN; no provider assumed. |
| Which persistent system owns tenant, camera identity, subscriber assignment and share state? | Platform architecture + security | Before real-subscriber pilot | OPEN; current camera runtime/provisions are partly in memory/static config. |
| What role/action matrix applies to view, PTZ/configuration, reboot/reset, reshare, support live-view, and microphone transmit? | Product/security | Before CAM-16/AUD-03 | OPEN; default deny; global talker ownership in AUD-03. |
| What is the approved grant lifetime, active revoke bound, and cleanup evidence oracle? | Security + media operations | Before public media access | OPEN; no SLO invented here. |
| Is two-way audio mandatory in first TechMind pilot? | Product owner | Pilot scope freeze | OPEN; if mandatory, physical camera/audio and AUD-03 are P0. |
| What deployment location, TURN provider, bandwidth budget, data residency, and support hours are required? | Product + operations + legal + finance | Before pilot deployment | OPEN; cost/legal validation needed. |
| Must security-sensitive camera command acknowledgments wait for durable audit persistence, or may they follow a durable outbox/async audit guarantee? | Product security + operations | Before CAM-05/CAM-25 implementation handoff | OPEN; J-14 identifies the audit destination but does not choose persistence ordering or failure behavior. Define failure handling and a test oracle; do not acknowledge success if the selected audit guarantee was not met. |

## Verification record

| Check | Status | Evidence |
|---|---|---|
| 36 contract files and IDs present | PASS | `functional/CAM-01...CAM-36` inventory; exact file paths listed in `functional/README.md`. |
| API route/source mapping | PASS (source inspection only) | `internal/api/http.go`, `internal/cameraconnectivity/server.go`, `internal/cameralink/server.go`; no runtime test executed. |
| Actual implementation behavior tests | NOT RUN | User asked documentation reconciliation; no product/runtime tests executed. Package tests are cited as source evidence only, not rerun. |
| Hard dependency graph validation | PASS | Read-only Python check: 36 unique nodes, 88 edges; inventory dependency pairs exactly equal graph edges; no invalid endpoint/self-edge/cycle; topological ordering included all 36 nodes. Mermaid remains a separate render check. |
| Mermaid rendering | NOT RUN | No renderer result is claimed. Independent semantic walkthrough for J-06/J-14 passed; the API reviewer independently confirmed the final corrected fields. |
| Markdown/JSON validation and `git diff --check` | PASS | JSON parser, contract/requirement/test/interface ID counts, forward/reverse requirement-test references, dependency DAG, changed Markdown targets, changed-doc whitespace and `git diff --check` passed; review report validator passed. |

**Readiness conclusion:** `BLOCKED — MISSING IMPLEMENTATION EVIDENCE`. The contracts can guide bounded implementation tasks, but they do not yet support real-subscriber TechMind pilot handoff. P0 blockers are trusted subscriber/tenant identity, persistent ownership/assignment, media-boundary authorization and active revocation, physical ODM and WAN evidence, and approved acceptance/security decisions.
