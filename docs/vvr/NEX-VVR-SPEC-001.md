# NEX-VVR-SPEC-001 — Verification, validation and reliability environment

| Field | Value |
|---|---|
| Specification | NEX-VVR-SPEC-001 |
| Version | 0.4 (draft; 0.3 plus the reconciliation of FIND-R01 to R10 of the NEX-VVR-SPEC-002 prompt, section 11) |
| Status | **DRAFT — not approved.** No implementation may start from it until the product owner approves a version and SHA |
| Owner | VVR engineering (accountable human: VVR lead) |
| Baseline SHA | `21b147ae0047d9bdd42f851a7a9a8c03721dc79b` (`origin/main`, 2026-12-05) |
| Inputs | NexSutra VVR Engineering Charter v0.1 (2026-12-06); audit `reports/vvr/tasks/NEX-VV-AUDIT-001.md`; CAM contracts in `docs/camera-platform/contracts/` (notably `06-readiness-gates.md`, `14-verification-strategy.md`, `20-performance-target-decisions.md`). Revision 0.2 adds: the product's ODM acceptance work on branches `codex/nex-odm-acceptance-harness-001` (PR #10, draft, at `7f04561`) and `codex/nex-odm-acceptance-harness-003a-c1` (PR #11, at `0388e12`), notably `NEX-ODM-ACCEPTANCE-SPEC-001` 1.1.0, `-SPEC-003` 1.0.1, `NEX-ODM-COMMAND-RACE-SPEC-001` (CR-001 to CR-010, which the adopted command cases defer to), `-FAULTS-003`, `-MUTATIONS-002/003`, `-GAP-MATRIX-003` and the HARNESS-003, 003A and 003A-C1 reports. These are unmerged and not on the baseline; they are inputs for case definitions only (VVR-REQ-031) |
| Location | Proposed: `docs/vvr/`. To be confirmed (open decision D1) |

## 1. Problem, scope and exclusions

**Problem.** For the production authorization path, the platform's security-critical checks are largely tested by tests that skip in CI or by harnesses that never run there (audit FIND-001, FIND-002). The product's traceability cannot be checked mechanically (FIND-006). No independent, repeatable environment produces evidence tied to an exact SHA for the CAM contracts.

**Scope of this version.** The VVR environment's architecture, requirements and staged plan; detailed scope for the first two implementation stages:
- Stage 1 (NEX-VV-FRAMEWORK-001): a minimal runner and evidence format.
- Stage 2 (NEX-SEC-CI-001 and NEX-VV-MUTATION-001): critical security assurance.

Later stages are outlined only. Each gets its own revision of this specification before it starts.

**Exclusions.** Everything outside the Level 1 scope (section 1.1): ISP management systems and the ISP access network. Also product code changes, product defect fixes, changes to CI or branch protection without separate approval, production access, real subscriber data or credentials, physical hardware, public WAN, load beyond the local machine, and any release decision.

**Dependencies.** Product owner approval of this specification; separate approval for any CI change (root `AGENTS.md`); NEX-SEC-AUDIT-001 for the threat model; a dedicated Linux host before soak, load or network-impairment stages.

### 1.1 Scope levels

The scope is set in levels, from the widest boundary down. Each level narrows the one above it. Level 1 is set by the VVR lead (2026-12-07); like the rest of this draft it takes effect only when the product owner approves a version.

#### Level 1 — the system under verification: the camera platform and the camera flow path only

| ID | Rule |
|---|---|
| VVR-SCOPE-001 | VVR verifies only the NexSutra **camera platform** and the **camera flow path**. Nothing else is a system under verification. |
| VVR-SCOPE-002 | ISP **management** systems and the ISP **access network** are outside the scope. They are not tested, not measured and not reported on, and no VVR result makes a claim about them. |
| VVR-SCOPE-003 | Where the camera platform meets an ISP system (an optional adapter), VVR verifies the camera platform's side of that interface, against a stand-in for the ISP system. |
| VVR-SCOPE-004 | The network between camera, platform and viewer is an **environment condition**, not a system under verification. Its conditions (loss, delay, bandwidth, NAT or CGNAT, address change) may be reproduced to verify how the camera flow path behaves (NEX-VV-NET-001); the network itself is never judged. |
| VVR-SCOPE-005 | VVR checks that the camera platform works with **no** ISP system present (product scope: the camera core "must not require ACS, OSS/BSS, OLT, BNG, RADIUS, or TechMind-specific identity", `00-product-scope.md`). This is an in-scope camera-platform property. |

**Definitions.**
- **Camera platform:** the services that implement the CAM contracts, as found at the baseline. Subscriber identity and sessions, camera API, ownership and authorization, media sessions and grants, device connectivity and device administration (`cmd/camera-platform`, `isp_management_abstraction/internal/camera/`). Also MediaMTX as configured by the platform (`mediamtx.camera-only.yml`), the platform's own persistence, and the subscriber and mobile clients as users of its interfaces.
- **Camera flow path:** every path data takes between a camera, the platform and a viewer. That is enrolment, the control connection and commands, media publishing, the media authorization callback, sign-in, media sessions, playback, talkback, revocation and recovery. It is verified at the camera end, at the platform boundary and at the viewer end.

**In and out, by part.**

| Part | Level 1 | Why |
|---|---|---|
| Camera platform services, MediaMTX as configured, platform persistence | In | The system under verification |
| Camera devices and their agents, and the subscriber web and mobile clients | In, as ends of the camera flow path | The path is verified end to end; real devices only from the hardware stage (HIL) |
| Test infrastructure (simulators, virtual cameras; CAM-31) | In, as tools | Verified as fit for use, not as product |
| ISP as a **tenant or customer** of the camera platform: tenant management, admin console, pilot operations, white-label packaging (CAM-19, CAM-21, CAM-33, CAM-34) | In, the camera platform's side only | These are camera-platform contracts; the ISP is their user, not their subject |
| Optional ISP adapters: billing and subscriber integration (CAM-20), ISP identity federation (CAM-15) | Camera side of the interface only (VVR-SCOPE-003) | The ISP's OSS/BSS and identity provider are replaced by stand-ins |
| ISP management: `cmd/isp-platform`, `internal/isp/`, `internal/api/` (AAA/DHCP, access, BNG), GenieACS, TR-069 and CPE management, OpenWrt CPE, virtual AAA and BNG | **Out** | ISP management, not the camera platform |
| ISP access network: ONT/ONU, PON and splitters, OLT, BNG, AAA/RADIUS, DHCP, the ISP core | **Out** (conditions only, VVR-SCOPE-004) | Network infrastructure the camera path crosses |
| Home network: the home router and Wi-Fi | **Out** (conditions only, VVR-SCOPE-004) | Environment of the camera, not part of the platform |
| Deployment modes (`00-product-scope.md`) | CAMERA_ONLY in; the camera part of COMBINED in; ISP_ONLY out | Follows from the rules above |

**Consequences.**
- A problem found in an out-of-scope system is passed to its owner as a note. It is not a VVR finding and does not affect a VVR result.
- Material on out-of-scope systems is context only. Examples: the GenieACS pull on the data-boundary view, and the ISP rows in the reference architecture.
- Lower levels (which contracts, which interfaces, which behaviours) will be added as Level 2 onward. Each stays inside Level 1.

#### Level 2 — the Go camera platform, divided into the tasks it performs

Level 2 narrows Level 1 to the platform's own program, and splits it by the jobs that program does. Set by the VVR lead (2026-12-07); draft until approved.

| ID | Rule |
|---|---|
| VVR-SCOPE-010 | The system under verification at Level 2 is the **Go camera platform**: the program built from `cmd/camera-platform` and the packages it uses (`internal/camera/{api,identity,connectivity,ownership,media,catalog}`, with their PostgreSQL stores). |
| VVR-SCOPE-011 | **MediaMTX is excluded** from Level 2. It is a peer at the platform's boundary. VVR verifies the platform's side of their two interfaces: the authorization callback MediaMTX calls (`POST /internal/media/authorize`), and the calls the platform makes to MediaMTX's API (kick, list). A test may drive the callback directly, or use a pinned real MediaMTX only as a driver. A Level 2 result never judges what MediaMTX itself does. |
| VVR-SCOPE-012 | Level 2 tests are organised by **platform task** (table below). Every test names exactly one task ID and the CAM test case it covers. |
| VVR-SCOPE-013 | Each task is verified at its own interface: the HTTP route, WebSocket message, callback or store it owns. For each test the input, every check in order, the output, and the state left behind are stated. |
| VVR-SCOPE-014 | Checks that depend on MediaMTX's own behaviour (decoded frames, refusing anonymous RTSP, its version and configuration) belong to Level 3 (MediaMTX connected with the Go platform), not Level 2. |
| VVR-SCOPE-015 | *Proposed (0.2, corrected in 0.3 after ARC-R-02), for the VVR lead's decision (D15).* Besides the packages of VVR-SCOPE-010, `cmd/camera-platform` (`main.go`) also uses, at the baseline (`verified` by the architecture review at `21b147a`): `internal/camera/signaling` as an **outbound control client** to the signaling server (the fallback command route, `CAMERA_CONTROL_SERVICE_URL`, enabled in the shipped `docker-compose.camera.yml`); `virtualcamera` and `adapters/{onvif,virtualcameralab}` as **catalog providers**, making outbound reads; and development-only **lab routes** (`/internal/lab/cameras/...`). These are in Level 2: route selection and the outbound bridge under L2-T04, the composite catalog under L2-T07, lab routes under L2-T01, their secrets under L2-T15, through the sink injectors INJ-17 and INJ-18. The signaling server itself (`cmd/camera-webrtc-server`) and talkback are not in Level 2; where they belong is D10. |

**The platform tasks.** Read from the code at the baseline. "Existing checks" are on `test/verification-infra` (built at `c5dc51c`). They are partial, and count only after a rerun at the approved baseline. The `Gaps` column refers to the audit (FIND-) and section 3.3 (VVR-SEC-).

| ID | Task (short name) | What the platform does | Code | CAM | Existing checks | Gaps |
|---|---|---|---|---|---|---|
| L2-T01 | Start up (start) | Refuses unsafe configurations (secure mode needs the database, admin token and network list, and a 32-byte session key). Applies migrations; reports health and readiness; gates requests until ready. | `cmd/camera-platform/main.go` | CAM-27, CAM-28 | D01, O01 | — |
| L2-T02 | Enrol a device (enrol) | Checks the device credential (hash, constant time, not revoked or expired) and issues a one-use, 60-second connection ticket. TLS only; no browser origin; body ≤ 2 KiB; ticket limit. | `connectivity/server.go` `enroll()` | CAM-01, CAM-03 | D03, D17 | Ticket expiry, replay and limit not checked |
| L2-T03 | Keep a device session (connect) | Accepts the WebSocket with the ticket (used once). One session per device; at most MaxDevices (128). Decodes envelopes ≤ 16 KiB; records heartbeats; the watchdog closes the session after 45 s without one, or when the credential expires or is revoked. Derives online state. | `connectivity/server.go` `connect()`, `protocol.go` | CAM-03, CAM-22 | D03 (heartbeat acknowledged), D17 | Duplicate session, capacity limit, oversize or unknown message, watchdog timing |
| L2-T04 | Send a command (command) | Routes a subscriber's command to the device's live session, and only for commands the device's record allows. Waits for its acknowledgement and result. | `cmd/camera-platform/control_routing.go`, `connectivity` | CAM-05 | D13 | Allowed-command list, timeouts, no session |
| L2-T05 | Administer devices (admin) | Issues, rotates and revokes device credentials and claim secrets. Requires the admin token and an allowed source network. | `connectivity/server.go` admin routes, `device_admin_auth.go` | CAM-01, CAM-02 | D02, D04–D11, D16, D17 (D17: a revoke closes a live device session) | How fast the session closes is not measured |
| L2-T06 | Sign in a subscriber (sign-in) | Runs the OIDC flow (state, nonce, PKCE), exchanges the code server-side, verifies the ID token, and creates the session with its CSRF token. Logs out. Guards every request by cookie and CSRF. | `identity/http.go`, `identity/oidc.go`, `identity/postgresstore` | CAM-15 | P01, P05, P07 | FIND-003, FIND-004; VVR-SEC-004, VVR-SEC-005 |
| L2-T07 | Answer camera queries (query) | Lists cameras, and returns detail, profiles and capabilities, only for the caller's own cameras. | `api/http.go` GET routes | CAM-16, CAM-04, CAM-29 | O11 (store), P03 (partly) | Route-level matrix: Stage 2 property suite (VVR-SEC-001) |
| L2-T08 | Claim and release ownership (claim) | Checks the claim proof, binds owner and tenant, releases, and records audit events. | `api/http.go` claim and ownership routes, `ownership/` | CAM-16, CAM-02 | O01–O05, O07–O09, O13, O14, P02, P05, P06, P10, D06–D10 | G2–G4 (sharing, transfer, roles: not built) |
| L2-T09 | Decide access (policy) | Answers "may this principal use this camera?" for every route and the callback. Must refuse when its dependency fails. | `ownership/` policy, `api/http.go` `allows()`, `requireCamera()` | CAM-16, CAM-26 | O06, O12, P08, P11, P12 | FIND-001, FIND-002, FIND-005; VVR-SEC-001, VVR-SEC-002 |
| L2-T10 | Issue a viewing pass (pass) | Creates, renews and ends a media session. The bearer is bound to subscriber, tenant, camera, profile and login session; only its hash is stored; policy is checked again after creation. | `api/http.go` media-session routes, `media/service.go` `CreateForSession()` | CAM-09, CAM-11 | M01–M04, M12, M13, P03 | G5 (grant has no role) |
| L2-T11 | Authorize publishing (publish) | Answers MediaMTX's publish question: callback secret, publisher credentials, known path. | `api/http.go` `authorizeMediaMTX()` | CAM-08 | V02 (through a real MediaMTX) | A direct callback check at Level 2 (VVR-SCOPE-011) |
| L2-T12 | Check a pass (read) | Answers MediaMTX's read question: only read over WebRTC; the grant must exist, be unrevoked and unexpired, and match the path. Policy is checked again, and the pass revoked if access is gone. | `api/http.go` `authorizeMediaMTX()`, `media/service.go` `AuthorizeMediaMTXRead()` | CAM-09, CAM-16 | M05–M07, V05, V06, P12 | VVR-SEC-002 at the callback |
| L2-T13 | Take access away (revoke) | Revokes passes on release, logout, expiry or a policy change. Kicks the viewer through MediaMTX's API, retries failed kicks every 15 s, and after a restart kicks every protected viewer. | `media/service.go` `RevokeCredential()`, `RunMaintenance()`, `ReconcileProtectedWebRTCSessions()` | CAM-16 (TC-003), CAM-28 | M08, M09, M11, M14–M18, V08–V10, V12–V14, P06, P07, P09 | VVR-SEC-003 timing (no approved target) |
| L2-T14 | Survive outages (recover) | Behaves safely while the database is down and after it returns, and across a platform restart (sessions persist, grants do not). | stores, `main.go` | CAM-24, CAM-28 | O10, O12, P08, P09, P11, D11 | — |
| L2-T15 | Keep audit and secrets (audit) | Records security events; keeps secrets out of responses, logs and plain columns. | `ownership/`, `connectivity/postgresstore`, logging | CAM-26, CAM-25, CAM-36 | O02, O13, P10, D14, D15 | G1, G6 (refusals not audited: VVR-SEC-007) |

**Existing checks that move to Level 3** (VVR-SCOPE-014): V01 (MediaMTX version and configuration), V03 and P04 (decoded frames), V04 (anonymous access refused by MediaMTX), and the decoding parts of V08–V10 and D12. They stay valid, and are counted there.

**Level 2 test structure: task modules, injectors and hand-offs.** Set by the VVR lead (2026-12-07). Applies from NEX-VV-FRAMEWORK-001; nothing is built before approval.

Level 2 is built from small parts that connect through declared data, so each platform task can be tested alone or chained with the others:

- **Task modules:** one per platform task (L2-T01 to L2-T15). A task module drives its task, observes it and judges it.
- **Injectors:** shared parts, one per kind of input at the platform boundary. They supply data, valid or deliberately wrong, to whichever task module needs it.
- **Hand-offs:** named pieces of data that one module produces and another consumes, such as a connection ticket, a login session or a viewing pass.
- The existing core (scoreboard, evidence, roll-up) and rigs (program, PostgreSQL) stay underneath.

| ID | Rule |
|---|---|
| VVR-MOD-001 | Each platform task has exactly one **task module**, with its own driver, monitor and checker. A task module judges only its own task. |
| VVR-MOD-002 | Every input to the platform comes from an **injector**. An injector owns one kind of input, offers named **variants** (valid ones and deliberately wrong ones), and is shared by every task module that needs that input. Task modules do not build platform inputs themselves. |
| VVR-MOD-003 | Injectors reach the platform only through its real interfaces: HTTP routes, the device WebSocket, the media callback, configuration and process control. Writing to the database directly is allowed only to set up state or inject a fault, and the run record marks it as such. |
| VVR-MOD-004 | Data passed between modules travels as a declared **hand-off**: a name, its fields, the producing module or injector, and its consumers. A module never reads another module's internals. |
| VVR-MOD-005 | Every task module runs in two modes. **Alone:** its incoming hand-offs come from a seeding injector. **Chained:** they come from the real producing module in the same run. A chained run records the chain. |
| VVR-MOD-006 | Hand-offs that carry secrets (credentials, tickets, cookies, CSRF tokens, passes, callback secrets) are registered with the run's secret vault before first use, and appear in evidence only redacted. |
| VVR-MOD-007 | Each injector variant states its expected platform response, taken from the CAM contracts and approved requirements, never from the implementation (VVR-REQ-010). The variant list is part of the test matrix. |
| VVR-MOD-008 | Each injector writes a transcript of everything it sent and received into the run's evidence, so any result can be replayed from the record. |
| VVR-MOD-009 | Injectors that hold the system in a state (a stopped database, a silent device, a failing MediaMTX API) undo it at the end of the run, and record that cleanup outcome (VVR-REQ-003). |

**Injectors.** One per kind of input, following the data boundary of the platform. "Starts from" names existing code to reuse (rule "Reuse before building").

| ID | Injector | What it supplies | Variants (examples) | Starts from |
|---|---|---|---|---|
| INJ-01 | Configuration | Environment and settings the program starts with: profile, secrets, ports, and shortened timers (ticket lifetime, heartbeat timeout, pass lifetime, device limit) | Complete secure profile; each required item missing; key of the wrong length; limits set low to reach them in tests | `rigs/program` Options, SetEnv |
| INJ-02 | Process | Start, stop, kill and restart of the platform program | Clean restart; kill during a request | `rigs/program` Start, Stop |
| INJ-03 | Database | The database's availability, and state seeded or changed behind the platform's back | Stop before or during a call; restart; revoke or expire a credential; change ownership directly | `rigs/postgres` Stop, StartAgain, RevokeCredential, ExpireCredential, NewCamera |
| INJ-04 | Device admin client | Operator requests to the admin API | Valid issue, rotate, revoke, claim secret; wrong token; source outside the allowed network; forwarded-address headers; malformed body | `device_admin` module requests, `rigs/program` AdminRequest |
| INJ-05 | Device enrolment client | Enrolment requests | Valid; wrong, revoked, expired or pre-rotation credential; no TLS; browser Origin; body over 2 KiB; extra JSON | `device_admin` D03, D17 |
| INJ-06 | Device session stand-in | A device on the control WebSocket: envelopes it sends, timing, answers to commands | Heartbeat at a set rate; stop heartbeats; malformed, oversize, unknown-type or wrong-ID envelope; second session for the same device; command ack and result, late or missing | `connectivity` agent as a model; new |
| INJ-07 | Identity provider stand-in | OIDC discovery, keys and ID tokens with chosen claims | Valid; wrong issuer, audience or `azp`; expired; nonce mismatch; `alg: none`; unknown `kid`; key confusion; short RSA key | `rigs/program/issuer.go` (valid tokens today; the wrong-token variants are new) |
| INJ-08 | Subscriber client | Browser-side requests: login flow, API calls, logout | Valid session; no cookie; wrong or missing CSRF; wrong Origin; other tenant's camera; malformed camera ID; oversize body | `rigs/program` Login, API, Session |
| INJ-09 | MediaMTX callback stand-in | The authorization requests MediaMTX sends to `/internal/media/authorize` | Publish or read, valid; wrong callback secret; wrong publisher credentials; unknown path; protocol other than WebRTC; forged, expired, revoked or other-path pass; oversize or malformed body | new (replaces driving a real MediaMTX at Level 2) |
| INJ-10 | MediaMTX API stand-in | Receives the platform's kick and list calls and answers as told | Accept; fail, then accept (retry); not found; slow; session list with stale viewers after restart | `media` module `terminator` stub (`stubs_test.go`) |
| INJ-17 *(0.3)* | Control-bridge stand-in | Receives the platform's outbound command calls to the signaling server (fallback route) and answers as told | Accept; refuse; slow; record the token it was sent | new (ARC-R-02) |
| INJ-18 *(0.3)* | Catalog-source stand-ins | Answers the platform's outbound ONVIF and virtual-camera-lab catalog reads | Cameras of several tenants; failing source; slow source | new (ARC-R-02) |

**Hand-offs.** The data that connects the task modules. Each consumer can also receive the item from a seeding injector, so it can run alone (VVR-MOD-005).

| ID | Hand-off | Produced by | Consumed by | Secret |
|---|---|---|---|---|
| H-01 | Device credential (device ID, camera ID, credential, version) | T05 admin (INJ-04) | T02 enrol | yes |
| H-02 | Claim secret (camera, tenant) | T05 admin | T08 claim | yes |
| H-03 | Connection ticket (device, expiry) | T02 enrol | T03 connect | yes |
| H-04 | Live device session (device, camera, connection) | T03 connect (INJ-06 holds it) | T04 command, T05 admin (revoke), T13 revoke | — |
| H-05 | Subscriber identity (subject, tenant, ID token) | INJ-07 | T06 sign-in | yes |
| H-06 | Login session (cookie, CSRF token, principal, tenant) | T06 sign-in | T07 query, T08 claim, T10 pass, T04 command, T13 revoke (logout) | yes |
| H-07 | Ownership (camera, owner, tenant, state) | T08 claim | T07 query, T09 policy, T10 pass, T13 revoke (release) | — |
| H-08 | Viewing pass (session ID, bearer, camera, profile, path, expiry) | T10 pass | T12 read (through INJ-09), T13 revoke | yes |
| H-09 | Media reader session (MediaMTX session ID, path) | INJ-09 | T12 read, T13 revoke (kick target) | — |
| H-10 | Publisher identity (callback secret, publisher user and password, path) | INJ-01 | T11 publish (through INJ-09) | yes |
| H-11 | Platform state after restart (what survived) | INJ-02 with T14 recover | T13 revoke (reconcile), T06 sign-in (session survives) | — |
| H-13 *(0.3, Level 4)* | Test PKI (CA, control and signaling server certificates, wrong-host and expired variants) | INJ-19 | INJ-14, INJ-16, L4-T03 | yes (private keys) |
| H-14 *(0.3, Level 4)* | Signaling or media credential per camera | INJ-01 / INJ-14 | L4-T02, L4-T04 | yes |
| H-15 *(0.3, Level 4)* | Agent process and connection generation | INJ-14 (monitor) | L4-T02, L4-T05, L4-T07 | — |
| H-16 *(0.3, Level 4)* | Assembled project identity (Compose project, networks, volumes) | runner | L4-T01, L4-T09 | — |
| H-17 *(0.3, Levels 3 and 4)* | Source stamp of a frame (camera, sequence, generation time on the host clock) | INJ-11 / VVR-supplied media | INJ-12, INJ-16, L3-T05, L3-T11, L4-T04, L4-T05 | — |

**Which injectors each task uses.**

| Task | Injectors | Needs hand-offs |
|---|---|---|
| T01 start | INJ-01, INJ-02, INJ-03 | — |
| T02 enrol | INJ-05, INJ-03 | H-01 |
| T03 connect | INJ-06, INJ-01 (timers, limit) | H-03 |
| T04 command | INJ-08, INJ-06 | H-04, H-06, H-07 |
| T05 admin | INJ-04, INJ-03 | H-04 (for revoke while connected) |
| T06 sign-in | INJ-07, INJ-08 | H-05 |
| T07 query | INJ-08, INJ-03 | H-06, H-07 |
| T08 claim | INJ-08, INJ-03 | H-02, H-06 |
| T09 policy | INJ-08, INJ-09, INJ-03 (dependency failure) | H-06, H-07, H-08 |
| T10 pass | INJ-08 | H-06, H-07 |
| T11 publish | INJ-09 | H-10 |
| T12 read | INJ-09, INJ-03 | H-08, H-09 |
| T13 revoke | INJ-08, INJ-10, INJ-02 | H-06, H-07, H-08, H-09, H-11 |
| T14 recover | INJ-02, INJ-03 | H-06, H-07, H-08 |
| T15 audit | all, as observers of output and stored rows | every secret hand-off (to search for leaks) |

**Security tests and injections at Level 2.** Set by the VVR lead (2026-12-07). Read from the CAM contracts at the baseline. Security is not a separate level: every task module carries security checks, and every injector carries security variants.

*What the contracts require of every task.* All 36 functional contracts share, word for word, the same "Failure scenarios" table and the same threats, logging restrictions and tenant-isolation rules in their "Security contract" section. Every CAM test case also lists the same failure conditions and required evidence. Together they form the security baseline for every Level 2 task:

| ID | Rule (source) |
|---|---|
| VVR-SEC-L2-01 | **Fail closed, without disclosure.** An authentication or authorization failure is refused, does not reveal whether the account or camera exists, and is audited without secrets ("Failure scenarios"). |
| VVR-SEC-L2-02 | **Tenant from the principal only.** Every lookup and query takes the tenant from the verified principal, never from a header or body field ("Security contract", tenant isolation; CAM-16-FR-001: "never caller-supplied subscriber IDs"). |
| VVR-SEC-L2-03 | **No secrets in output.** Responses, logs and stored rows never contain passwords, private keys, bearer tokens, full signed media URLs, full SDP or ICE credentials, or Wi-Fi credentials ("Security contract", logging restrictions; CAM-25-FR-002: "secret sentinel never appears"). |
| VVR-SEC-L2-04 | **A test fails on any of:** an unauthorized side effect, a false success, a cross-tenant result, an unbounded wait, a missing audit or provenance record, or a leaked secret (every CAM test case, "Failure conditions"). |
| VVR-SEC-L2-05 | **Each security test keeps:** request and response, the state transition, the count of dependency calls, the audit record, and sanitized logs tied to the run (every CAM test case, "Required evidence"). |
| VVR-SEC-L2-06 | **Dependency failure, stale state and duplicates:** a failing dependency gives a bounded, retryable refusal, never an allow. Stale state is marked stale, never shown as ready or authorized. Races and duplicates never create a second owner or session ("Failure scenarios"). |
| VVR-SEC-L2-07 | **Role and action matrix** (CAM-16 security contract): owner, VIEWER share, CONTROLLER share, tenant support and platform operator, each with its allowed actions. Rows the product does not implement yet (shares, support, break-glass) are tested as expected-to-fail gap checks. Platform operators and ISP tenant administrators get no subscriber media by default. |

*Threat families become injector variants.* The contracts' threat list (spoofed device or tenant, replay, token theft, IDOR, direct media bypass, stale grants, command abuse, secret or media leakage, denial of service) maps onto the Level 2 injectors. Supply-chain compromise is out of Level 2, and belongs with NEX-SEC-AUDIT-001.

| Threat (contracts) | Injector variants at Level 2 |
|---|---|
| Spoofed device or tenant | INJ-06: envelope with another device's or camera's ID; second session for the same device. INJ-08: tenant or subscriber supplied in a header or body. INJ-07: token for another tenant or audience. |
| Replay | INJ-05: ticket used twice. INJ-06: connect with a used ticket. INJ-08: claim secret reused; old cookie after logout; login code or state replayed. INJ-09: pass replayed after revoke or expiry. |
| Token theft | INJ-09: a valid pass presented for another camera's path, or after its owner's session ended. INJ-08: one subscriber's cookie with another's CSRF token. |
| IDOR | INJ-08: every camera route called with other subscribers' and other tenants' camera IDs. The answer must not differ between "not yours" and "does not exist". |
| Direct media bypass | INJ-09: read with no pass, with a publisher credential, with a pass for another protocol; publish with a subscriber pass. |
| Stale grant | INJ-03 and INJ-09: ownership removed behind the platform's back, then the old pass used (existing P12). |
| Command abuse | INJ-08 and INJ-06: unsupported command; command for a camera not owned; command after ownership release; duplicate request ID. |
| Secret leakage | INJ-13 (below) plants sentinels; T15 searches every output. |
| Denial of service (small scale) | INJ-05, INJ-06, INJ-08, INJ-09: oversize and malformed bodies and messages at every route (CAM-29-FR-002: "malformed, unauthorized and over-limit cases match the documented error model"). Load-level exhaustion stays with NEX-VV-LOAD-001. |

| ID | Injector | What it supplies | Starts from |
|---|---|---|---|
| INJ-13 | Secret sentinel | Registers a unique, recognisable sentinel value in every secret field the run uses (credentials, claim secrets, tickets, cookies, CSRF tokens, passes, callback and publisher secrets, client secret), then searches responses, program output and database rows for any of them, in plain, encoded and partial forms | `rigs/program` Vault (`Add`, `Found`, `FindShapes`); existing D14, D15 |

*Security checks per task, from the contracts' own requirements.* Each line becomes one or more checks in the task module. Expected outcomes are quoted from the contracts' "Failure behavior" or "Acceptance criteria".

| Task | Contract requirement | Security check |
|---|---|---|
| T02 enrol, T03 connect | CAM-01-FR-002 | "Expired, revoked, mismatched, or replayed credentials SHALL be rejected without creating a session." |
| T02, T03, T05 admin | CAM-01-FR-003 | "A revoked credential cannot establish a new channel and active-channel policy is observable." Rotation never reuses a device identity. |
| T03 connect | CAM-03-FR-001 | Control channel only over TLS; plain connections refused. |
| T03 connect | CAM-03-FR-002, CAM-03-FR-003 | "Duplicate/stale channels do not execute commands or report false online status." An expired heartbeat goes offline, with last-seen time and reason exposed. |
| T04 command | CAM-05-FR-001 | "Unsupported operations are rejected before reaching the device." |
| T04 command | CAM-05-FR-002 | "Duplicate delivery does not duplicate a non-idempotent action; timeout is UNKNOWN until reconciled." Expected gap: no idempotency key exists in the device control code at the baseline. |
| T04 command | CAM-16-FR-003 | "Post-revocation control is denied before dispatch; pre-revocation accepted commands preserve their true device outcome." |
| T05 admin | CAM-16 matrix | An operator's admin credential gets no subscriber API or media access. |
| T06 sign-in | CAM-15-FR-001 | Unauthenticated and invalid-federation responses "reveal no account existence or camera data". |
| T06 sign-in | CAM-15-FR-002 | "Revoked token cannot perform later API or media authorization" (logout, expiry). Plus VVR-SEC-004 and VVR-SEC-005 (ID token and CSRF suites). |
| T07 query, T08 claim | CAM-16-FR-001 | Owner only; "unshared, expired, revoked and cross-tenant subjects receive no camera data or media"; IDOR across the 4-camera, two-tenant set (VVR-MOD-029). |
| T08 claim | CAM-02-FR-001 | Claim proof is single-use and short-lived; "concurrent claims cannot bind the same device twice; expired claims fail". |
| T08 claim | CAM-02-FR-003 | "Old owners cannot view/control after transfer; reset device requires fresh claim." Transfer is not built (G3): expected gap. |
| T09 policy | CAM-26-FR-002, failure scenarios | Every route and the callback refuse when the policy's dependency fails (VVR-SEC-002). |
| T10 pass | CAM-16-FR-002, CAM-09-FR-001 | The pass is short-lived and bound to actor, camera, tenant, role and session. "Unassigned or cross-tenant request is rejected before SDP/media access." Role binding is missing (G5): expected gap. |
| T11 publish | CAM-08-FR-001 | Publishing is authorized "for one device, camera, path, protocol and expiry"; a "mismatched publisher is rejected". Checked against each of those five bindings. |
| T12 read | CAM-16-FR-002 | "Direct path access without grant is denied at the media boundary." Covers the bypass and token-theft variants above. |
| T13 revoke | CAM-16-FR-003 | "Revoked viewers cannot continue or re-establish media after the approved bound." No bound is approved, so the time is measured and reported, not judged. |
| T14 recover | CAM-28-FR-003, CAM-24-FR-003 | "No orphaned authorization" and "no stale session is reported active" after a restart. |
| T15 audit | CAM-25-FR-002, CAM-22-FR-003, failure scenarios | Secret sentinels never appear (INJ-13). Security decisions, including refusals, are audited with a non-secret correlation ID (refusals: G1, G6 expected gaps). History is tenant-scoped and ordered. |

| ID | Rule |
|---|---|
| VVR-SEC-L2-08 | Security checks belong to Phase A, at "required" timing. Security variants that depend on timing beyond one fixed check (replay at many offsets, races between revoke and use) belong to Phase B (VVR-MOD-016 to 018). |
| VVR-SEC-L2-09 | A contract requirement the product does not implement is a named, expected-to-fail gap check. Such checks are recorded, never skipped, and do not hold back other tasks (VVR-MOD-017). At the baseline: shares and roles (G2–G5), refusal audit (G1, G6), command idempotency (CAM-05-FR-002), privacy mode (CAM-05-FR-003: no such command among the five the platform sends), transfer and reset (CAM-02-FR-003). |
| VVR-SEC-L2-10 | A security check that fails is triaged as a candidate finding through NEX-SEC-AUDIT-001 and its restricted channel. Its details are not written into this specification or public reports. |

**Injection timing.** Set by the VVR lead (2026-12-07). When data arrives matters as much as what it is: tickets expire, heartbeats time out, passes are revoked while a viewer joins. So every injection and every hand-off has a **timing**, chosen from a recorded **seed**, as well as a variant.

- **Source:** an injector or module that sends data to the platform.
- **Sink:** a stand-in that receives data from the platform and answers. INJ-06 receives commands; INJ-10 receives kick and list calls.

Both sources and sinks can be timed.

| Timing | Source (data into the platform) | Sink (answer to the platform) |
|---|---|---|
| **Early** | Delivered before its precondition holds. Examples: connect before enrolment completes; a read callback before the pass exists or before ownership; a command before the device is connected; a request before the platform reports ready. | Answers before being asked, or out of order. Examples: an unsolicited command result; a result before its ack; an ack for an unknown request ID. |
| **Required** (on time) | Delivered inside the window the consumer expects. | Answers promptly. |
| **Delayed** | Delivered after the required point, with an offset. Inside the window means slow but valid; past the window means expired. Examples: a ticket used after 60 s; heartbeats stopped beyond 45 s; a pass used after expiry; a callback arriving after a revoke. | Answers late, or not at all. Examples: a command ack after the command timeout; a kick answered slowly or failing, so the retry is exercised. |

| ID | Rule |
|---|---|
| VVR-MOD-010 | Every injection point and every hand-off declares its **reference event** (the moment its consumer requires the data), its **window** (earliest valid moment to deadline), and how each timing (early, required, delayed) is expected to be handled, taken from the contracts (VVR-REQ-010). |
| VVR-MOD-011 | A run's timings come from a **timing plan** generated from one seed: for each injection point, the timing and its offset, drawn within declared bounds. The seed and the resulting plan are written to the run record (VVR-REQ-003). The same seed with the same code gives the same plan. |
| VVR-MOD-012 | A timing plan sets when inputs are sent, not how the platform schedules its own work. Where the outcome can depend on the platform's internal ordering (races), the scenario is repeated a declared number of rounds, and the actual send and receive times of every round are recorded. Precedents: O05 (twenty concurrent claimants), M17 and V10 (reads racing a revoke). |
| VVR-MOD-013 | Delays are measured on the monotonic clock and recorded with each observation, so a "delayed" result shows how late the data really was. |
| VVR-MOD-014 | To reach long windows in a reasonable time, the configuration injector (INJ-01) may shorten windows the product makes configurable, with the values recorded. Windows that are fixed in the code are not altered: a delayed test past them waits in real time, or is `NOT RUN` with that reason. No product code is changed to shorten a window. |
| VVR-MOD-015 | Expected handling by timing: **early** is refused, or has no effect, and never becomes valid later by itself. **Required** is accepted. **Delayed inside the window** is accepted, and its latency recorded. **Delayed past the window** is refused, and the stale state is cleaned up. A contract that says otherwise for a specific point takes precedence. |
| VVR-MOD-016 | **Order: features first, timing last.** The timing option exists from the start, but the full timing campaign runs only after every other feature has been tested. Level 2 runs in two phases. **Phase A (features):** every task module with all its variants, and every timing plan set to "required" for every point. The seed is still recorded, so the option is in use from the first run. **Phase B (timing):** seeded plans with early and delayed timings, offset sweeps, and new race rounds. |
| VVR-MOD-017 | **Phase B starts only when Phase A is complete for all fifteen tasks:** every Phase A check has run at the approved baseline and has a recorded result, with none `NOT RUN` or `BLOCKED`. A task whose Phase A result is `FAIL` stays out of Phase B until the failure is fixed and rerun. Known product gaps that are expected to fail (G1–G6) do not hold back the other tasks. |
| VVR-MOD-018 | **What Phase A may contain about time:** where a contract names an expiry or limit as a feature (a ticket is single-use, a pass expires, a silent device goes offline), Phase A has one fixed-offset check per such window, just past it, to show the feature exists. Everything beyond that belongs to Phase B: early timings, sweeps across the window, sink delays and races. Existing checks that already do so (M08, V08 expiry; O05, M17, V10 races) are carried over as they are, and are not extended until Phase B. |
| VVR-MOD-019 | *(0.3, proposed; VER-R-08)* The Phase A → Phase B gate of VVR-MOD-017 applies to every level's tasks: fifteen at Level 2, eleven at Level 3, nine at Level 4. Leaves tagged `ADOPT-R` are outside a level's completion set until D16; leaves tagged `ADOPT` are not, and never wait. |

**Fast simulation, scenarios and many devices.** Set by the VVR lead (2026-12-07). Level 2 is a fast simulation of the platform's world: the injections emulate devices, subscribers, the identity provider and MediaMTX. Scenarios are made by combining them, and every injector can be multiplied, so many devices and viewers are a matter of a parameter.

| ID | Rule |
|---|---|
| VVR-MOD-020 | **Fast by design.** Level 2 runs on loopback with in-process stand-ins only: no browser, no MediaMTX, no FFmpeg, no real media. Stand-ins are goroutines, not processes. Windows the product makes settable are shortened (VVR-MOD-014). Proposed budget: Phase A for all fifteen tasks finishes within the charter's smoke budget (1 to 5 minutes) on the current Mac, as decided under D11. |
| VVR-MOD-021 | **Two harness forms.** *In-process*: the platform's packages are built and wired inside the test, so options the program fixes can be set. It is fastest, and used for breadth. *Program*: the real `cmd/camera-platform` binary through `rigs/program`. It is slower, and is the reference. Every task has at least one chained scenario in program form. Each result records its form; an in-process result never stands in for a program result where they differ. *(0.3)* A third form, **assembled**, runs real processes and containers in one Compose project; it is used only at Level 4 (ARC-R-07). |
| VVR-MOD-022 | **Scenarios are composed, not coded.** A scenario is a versioned description: its actors and how many of each, the injector variant each uses, the hand-off chain, the timing plan (all "required" in Phase A), and the expected outcome per actor taken from the contracts. Scenarios have stable IDs and are listed in the test matrix (charter section 06: versioned scenarios and profiles). |
| VVR-MOD-023 | **Multi-device and multi-user.** Every injector can run as many instances. Each instance has its own identity (device, camera, tenant, subscriber, viewer), generated from the run seed. Its hand-offs are keyed by that identity, so a pass, ticket or session always belongs to exactly one instance. |
| VVR-MOD-024 | **No cross-talk.** Any scenario with more than one instance includes isolation checks: no instance receives, sees or can use another instance's data, commands, passes or sessions, across subscribers and tenants. |
| VVR-MOD-025 | **Scalable by design.** Adding an instance adds a goroutine and a connection, never a process. Injectors keep no global shared state; all state is per instance. The scale is a scenario parameter recorded in the run. Preflight checks that the ports, file descriptors and memory needed for that scale are available, and gives `BLOCKED` if not (VVR-REQ-006). Checks are judged per instance, and summarised per scenario. |
| VVR-MOD-026 | **Size and run matrix.** For now, Levels 2 and 3 allow at most **4 cameras and 4 phones** in one run; the maximum will be planned later (D11). Runs step the camera count N through 1, 2, 3, 4. Each N runs in two phone settings: **1 to 1:** N phones, phone i watching camera i. **1 to many:** all 4 phones spread round-robin over the N cameras: N = 1 gives 4 phones on one camera; N = 2 gives 2 + 2; N = 3 gives 2 + 1 + 1; at N = 4 it equals 1 to 1. That is 8 runs per Phase A pass. Every run records N, the setting and the assignment of phones to cameras. The non-owner phones added under VVR-MOD-029 only try and are refused; they do not count toward the 4. |
| VVR-MOD-027 | **Scale here is correctness, not performance.** Level 2 checks that the platform behaves correctly with many actors: isolation, limits, cleanup, no lost or misrouted messages. Timings are recorded as information only. Throughput, latency targets and resource use belong to NEX-VV-LOAD-001 and SOAK-001 on the Linux host. |
| VVR-MOD-028 | **Reproducible.** The same seed, scenario and code give the same identities, the same variants per instance and the same timing plan. A failing instance can be rerun alone from the record. |
| VVR-MOD-029 | **Who the phones are.** The product has no sharing (gap G2): only a camera's owner may watch it. So in **1 to 1** each camera has its own owner (subscriber i), and the owners are split over two tenants to exercise tenant isolation. In **1 to many**, the phones on one camera are its owner signed in on several phones, each with its own login session. Each run also adds at least one phone that is not the owner (same tenant and other tenant), which must be refused (VVR-MOD-024). When sharing exists, a 1 to many setting with different subscribers is added. |
| VVR-MOD-030 | **Limits beyond Level 2's size.** The platform's fixed limit of 128 device sessions (`connectivity/server.go`) cannot be reached at Level 2's size. Checking it belongs to NEX-VV-LOAD-001, not Level 2. |

**Timing windows at the baseline.** Read from the code at `21b147a`. "Settable" means the product reads the value from configuration.

| Point | Reference event | Window | Settable | Source |
|---|---|---|---|---|
| Connection ticket (H-03) | Enrolment reply | 60 s, used once | yes, `CAMERA_DEVICE_TICKET_TTL` | `connectivity/server.go` |
| Device heartbeat (INJ-06) | Previous heartbeat (the device agent sends every 10 s by default) | Session closed after 45 s without one; watchdog checks every timeout ÷ 3 | yes, `CAMERA_DEVICE_HEARTBEAT_TIMEOUT` | `connectivity/server.go`, `cmd/camera-device-agent` |
| Command ack and result (INJ-06 as sink) | Command sent | 10 s | yes, `CAMERA_DEVICE_COMMAND_TIMEOUT` | `connectivity/server.go` |
| Login flow (H-05 into T06) | Flow started | 5 min | no (constant) | `identity/http.go` |
| Login session (H-06) | Last request / creation | 30 min idle, 8 h absolute | no (constants) | `identity/http.go` |
| Viewing pass (H-08) | Pass created or renewed | 15 min by default, at most 1 h | yes, `MEDIA_SESSION_TTL` | `internal/config/config.go` |
| Kick answer (INJ-10 as sink) | Kick sent | HTTP call 3 s, inside a 5 s attempt; failed kicks retried every 15 s | no (retry interval fixed at 15 s in `main.go`) | `media/service.go`, `cmd/camera-platform/main.go` |
| Restart reconcile (H-11) | Platform start | Up to 4 kick rounds within 15 s, inside a 1 min recovery | no | `media/service.go`, `cmd/camera-platform/main.go` |
| Any HTTP request | Connection opened | Request headers within 5 s | no | `cmd/camera-platform/main.go` |

**The main chains.** Chained runs follow the camera flow path at the platform:
- **Device side:** T05 admin → H-01 → T02 enrol → H-03 → T03 connect → H-04 → T04 command.
- **Subscriber side:** INJ-07 → H-05 → T06 sign-in → H-06 → T08 claim (with H-02) → H-07 → T10 pass → H-08 → T12 read (through INJ-09) → T13 revoke (through INJ-10).

**Component model: UVM-style, with a factory.** Set by the VVR lead (2026-12-08). The Level 2 and Level 3 code follows the structure of a UVM testbench (IEEE 1800.2), written in Go. Components are built through a factory, so a variant, a stand-in or a fault is chosen by configuration, never by editing a test.

| UVM | Here | Already in the earlier code |
|---|---|---|
| test | One leaf: picks the environment, the configuration and one sequence | Test functions, one per module |
| env | One environment per task module (L2-T01 … T15, L3-T01 … T11, L4-T01 … T09): builds and connects its agents and the scoreboard | `bench` structs in each module |
| agent (driver, monitor, sequencer) | One per injector (INJ-01 … 19). The driver puts items in (source); the monitor watches what comes out (sink) and publishes it to hand-offs; the sequencer applies the timing plan | Rig clients (`rigs/program`, `rigs/postgres`, `rigs/mediamtx`) |
| sequence item | One item: a request, a message, a ticket, a pass, a media session | Ad hoc values |
| sequence | One injector variant (valid, expired, replayed, cross-tenant, …), at a timing from the seed | Ad hoc steps |
| TLM / analysis port | A hand-off (H-01 … H-17): a typed channel between components | Direct calls |
| scoreboard | `core.Scoreboard` (`Expect`, `Observe`, `Await`) | Yes |
| config_db | A typed configuration passed down from the test: leaf, matrix point (cameras, phones, setting), seed, timing plan. Recorded in `record.json` | Environment variables, options |
| factory, type and instance overrides | A registry of named constructors per component interface; overrides by type or by instance path (for example `l2.claim.camera[2].publisher`) | Hand-written `if fault == …` branches in stand-ins |
| phases | build → connect → run → check → report, run in order by one runner for every component | Inline in each test |
| objection | The run ends when every sequence has finished or the context deadline passes | Inline |
| coverage | Each check carries its leaf ID and CAM references; the roll-up counts coverage per leaf and per CAM case | `camRefs` on `Expect` |

| ID | Rule |
|---|---|
| VVR-MOD-040 | **Interfaces first.** Every component is used through a small Go interface (driver, monitor, stand-in, sequence). Tests and environments never construct a concrete component directly; they ask the factory. |
| VVR-MOD-041 | **Factory.** A component kind has a registry of named constructors (`factory.Register(kind, name, constructor)`). The configuration selects one by name, by type (all instances) or by instance path (one instance). The registry rejects duplicate names, and creation fails loudly on an unknown name. |
| VVR-MOD-042 | **Faults are overrides.** A fault control (`VERIFY_FAULT=<name>`) is a registered faulty component that replaces the normal one through the factory. No fault branch inside a normal component. A leaf names its control; the control must make the leaf `FAIL`. |
| VVR-MOD-043 | **Variants are sequences.** An injector variant is a registered sequence. Its timing (early, required, delayed) comes from the seeded timing plan (VVR-MOD-010 to 015), not from the sequence's code. |
| VVR-MOD-044 | **Phases.** Every component goes through build, connect, run, check and report, in that order, driven by one runner. Resources opened in build or connect are closed in report, even on failure. |
| VVR-MOD-045 | **Configuration is data.** The test passes one typed configuration down. Components read only their own part. Everything that changes a run (leaf, matrix point, seed, factory choices and overrides) is recorded in `record.json`, so a run can be repeated exactly. |
| VVR-MOD-046 | **Scale by instances.** Cameras and phones are instances of the same agents, created by the factory from the matrix point (VVR-MOD-026). Adding a device adds an instance, never new code. |
| VVR-MOD-047 | **Scoreboard only.** Components report through monitors and hand-offs to the scoreboard. Only the scoreboard decides a check; drivers and monitors never call `Expect` or `Observe` themselves. |
| VVR-MOD-048 | **Build only what the leaf needs** (VVR-GOAL-006). The base (runner and phases, factory, ports, configuration and run matrix, Phase A timing plan) is Level 0 and is built first, as its own leaves (revised 2026-12-08; earlier: "built with the first `LOCAL` leaf"). Agents, environments and sequences are built with the first leaf that needs them, then grow leaf by leaf. Phase B timing plans are built with the first Phase B leaf. |
| VVR-MOD-049 | **Imported checks keep working.** A check fetched as `IMPORT` stays as it is. One fetched as `SPLIT`, `MERGE` or `EXTEND`, or any new leaf, uses this model; earlier code is wrapped by an adapter that registers it in the factory, not rewritten. Moving existing fault branches into registered overrides is a behaviour-preserving change, proven with the `format-code` invariants and a rerun. |
| VVR-MOD-050 | *(0.3, proposed)* **Process-level components.** In the assembled form, a component is a factory-registered driver over a container or process handle. Instances are service definitions generated from the matrix point, never hand-written per instance (VVR-MOD-046). Faults are applied from outside the process: a signal, a network change, an input file or configuration, never a branch inside the system under verification (VVR-MOD-042). |
| VVR-MOD-051 | *(0.3, proposed)* **Assembled teardown.** The report phase tears down the Compose project, its networks and volumes, and records the remaining inventory; that record is the input of L4-T09 (VVR-MOD-044). |

**Relation to the existing modules.** The existing modules (`media`, `ownership`, `platform_flow`, `device_admin`, `ownership_gaps`, `media_live`) are organised by feature, not by task. Under Level 2:
- their checks are re-filed under the task table above;
- their drivers and stand-ins become injectors (the "Starts from" column);
- `platform_flow` becomes the chained run of the subscriber side;
- `media_live` moves to Level 3.

No check is rewritten if it can be moved.

**Not covered by Level 2 in this version.** These are other programs in the repository, not `cmd/camera-platform`: `cmd/camera-webrtc-server`, `cmd/camera-talkback-lab`, `cmd/virtual-camera-agent`, `cmd/virtual-camera-lab`, `cmd/camera-device-agent`. The device agent and the virtual cameras are test tools or camera stand-ins at Levels 2 and 3 (Level 1). *(0.3)* From Level 4 the unified device agent is in scope as an end of the camera flow path, judged at its process and network interfaces (VVR-SCOPE-044). *(0.4)* The agent on its own is verified at Level 2A, below. Whether the WebRTC server and talkback belong to the platform is open decision D10.

#### Level 2A — the camera device agent *(added in 0.4, proposed; FIND-R01)*

*Decided by the VVR lead (2026-12-10) to reconcile FIND-R01, after the 0.3 reviews: add an agent level. Draft until approved.* Level 2 verifies the platform with the camera replaced by stand-ins. Level 2A is its mirror image: it verifies the camera device agent with the platform replaced by stand-ins. It runs in parallel with Level 2, because neither needs the other. Level 4 then verifies both together.

| ID | Rule |
|---|---|
| VVR-SCOPE-050 | **System under verification:** the camera device agent program `cmd/camera-device-agent` and the agent side of the packages it uses: `internal/camera/connectivity` (`agent.go`, `protocol.go`), `internal/camera/signaling` (`agent.go`, `client.go`, `whip.go`, `media.go`, `video_source.go`, `mock_sdk.go`) and `internal/camera/deviceagent`. At the baseline only the control agent exists in this program; the unified mode, mock SDK, encoded video source and supervisor are on PR #10, so their leaves are `ADOPT-R` (VVR-REQ-031). |
| VVR-SCOPE-051 | **The mock SDK is part of the agent as shipped,** an emulator of a vendor SDK (resolves D19 as proposed). It is verified as the agent's SDK layer; its results say nothing about a real vendor SDK or hardware (VVR-SCOPE-047, VVR-REQ-004). |
| VVR-SCOPE-052 | **Faults through real inputs only.** Agent faults are driven through the agent's own interfaces: configuration, process signals, crafted encoded-video input files, input pipes that block, network behaviour of the stand-ins, and command sequences from the stand-in platform. No hook in product code is used (VVR-REQ-028). A fault that cannot be expressed this way (a runtime SDK initialisation error with a valid profile) is `NOT APPLICABLE` here, with the agent's developer test as supporting evidence; a configurable fault profile is requested from the product owner as a note. |
| VVR-SCOPE-053 | **Stand-ins for the platform side** are allowed and expected at Level 2A, including deliberately hostile ones: a control server that issues a ticket for another device, a signaling server that refuses terminally, a TLS endpoint with a bad certificate. This resolves D20: mutant M01 is killed here. |
| VVR-SCOPE-054 | **Harness form: program.** The real agent binary runs against in-process stand-ins over loopback, with the test PKI (INJ-19). No browser, MediaMTX or platform. Proposed budget: Level 2A Phase A within the smoke budget of D11. |
| VVR-SCOPE-055 | **Same structure** as Level 2: task modules, injectors, hand-offs, seeded timing, Phase A then Phase B (VVR-MOD-019), one goal per leaf, the gates of VVR-GOAL-003 and 005. Level 2A has no run matrix beyond 1 and 2 agent instances (for VVR-MOD-024 isolation). |

**Level 2A tasks.**

| ID | Task | What the agent does | Code | CAM |
|---|---|---|---|---|
| L2A-T01 | Start and configure | Refuses unsafe or inconsistent configuration; selects the SDK profile | `cmd/camera-device-agent/main.go` | CAM-03, CAM-01 |
| L2A-T02 | Enrol and connect | Enrols with its credential, checks the ticket it receives, connects over verified TLS | `connectivity/agent.go` | CAM-01, CAM-03 |
| L2A-T03 | Keep and reconnect | Heartbeats; reconnects with bounded exponential backoff and jitter; stops after a terminal refusal | `connectivity/agent.go` | CAM-03-FR-002 |
| L2A-T04 | Execute commands | Executes allowed commands once, answers with acknowledgement and result | `connectivity/agent.go`, command handler | CAM-05 |
| L2A-T05 | Signal and publish | Authenticates to signaling, publishes media by WHIP, republishes after a cut | `signaling/agent.go`, `whip.go` | CAM-08, CAM-03 |
| L2A-T06 | Drive the SDK | Initialises the SDK, starts, stops and restarts the encoder | `signaling/mock_sdk.go` | CAM-07 (ODM integration) |
| L2A-T07 | Handle encoded media | Parses encoded input, bounds frame size, keeps timestamps, releases every access unit | `signaling/video_source.go` | CAM-08, CAM-07 |
| L2A-T08 | Cancel and shut down | Stops promptly from blocked reads and races, reaps every process it started | `signaling/agent.go`, `video_source.go` | CAM-28 |
| L2A-T09 | Supervise | Stops sibling clients when one fails terminally | `deviceagent/supervisor.go` | CAM-01-FR-003 (inferred) |
| L2A-T10 | Keep secrets | Keeps credentials out of logs, errors and process arguments | all | CAM-25-FR-002 |

**Level 2A injectors and hand-offs** (in addition to INJ-01, INJ-13, INJ-19):

| ID | Injector | What it supplies | Variants (examples) | Starts from |
|---|---|---|---|---|
| INJ-20 | Platform control stand-in | Plays the platform's device endpoints: enrolment, ticket, WebSocket session, commands | Valid; ticket for another device or camera; terminal 401; transient 503; silent; oversize, malformed or unknown envelope; duplicate request ID; command for another camera; start and stop racing | `connectivity` server protocol as the model; new |
| INJ-21 | Signaling and WHIP stand-in | Plays the signaling server and the WHIP endpoint; records what the agent publishes, with source stamps (H-17) | Accept; refuse terminally; cut the connection; bad certificate | `signaling` server protocol as the model; new |
| INJ-22 | Encoded media input | Encoded-video input files and pipes given through configuration | Valid VP8 IVF; truncated; frame over the maximum size; timestamp jump; a pipe that never delivers | `video_source.go` IVF format; new |

Hand-off H-18 (agent run state: process ID, connection generation, child processes) is produced by the agent monitor and consumed by L2A-T03, T08 and T09.

#### Level 3 — MediaMTX connected with the Go platform

Set by the VVR lead (2026-12-07); draft until approved. Level 3 adds the one part Level 2 left out: MediaMTX. It verifies how MediaMTX and the Go platform behave together. Everything else around them is injected.

| ID | Rule |
|---|---|
| VVR-SCOPE-020 | **Starts after Level 2.** Level 3 work starts only when Level 2 is complete: Phase A and Phase B finished for all fifteen tasks, under VVR-MOD-017, with the roll-up recorded. Existing MediaMTX checks (`media_live`) may be rerun earlier only as Stage 1 carry-over evidence. They do not count toward Level 3 until Level 3 starts. |
| VVR-SCOPE-021 | **System under verification:** MediaMTX and the Go camera platform, connected as shipped: the pinned MediaMTX version (1.21.1), the platform's configuration (`mediamtx.camera-only.yml`), and the authorization callback and MediaMTX API between them. Any change to the shipped configuration needed to run the test (for example, ports) is recorded in the run. |
| VVR-SCOPE-022 | **Everything else is injected:** cameras (media publishers), phones (media viewers), the identity provider, subscriber requests, devices on the control connection, and faults. The Level 2 injectors are reused, except INJ-09 and INJ-10: their place is taken by the real MediaMTX. |
| VVR-SCOPE-023 | **Only behaviour at the platform's interfaces.** MediaMTX features the shipped configuration switches off (`rtmp`, `hls`, `srt`, `moq` set to false) are not verified, nor features it does not configure. Expected behaviour comes from the CAM contracts. Where a contract is silent, MediaMTX's documented behaviour is the basis, and is marked `reported`. |
| VVR-SCOPE-024 | **Same structure as Level 2:** task modules, injectors with variants, hand-offs, a seeded timing plan, Phase A (features) before Phase B (timing), and the same run matrix, at most 4 cameras and 4 phones for now (VVR-MOD-026, VVR-MOD-029). Real media is heavier, so each run declares its viewer form. *Headless* viewers decode frames without a browser and are used for scale. *Browser* viewers are used for a subset of runs to match the subscriber's real client. |
| VVR-SCOPE-025 | **Media is judged by what arrives,** not by a signalling success: frames are decoded at the viewer (VVR-REQ-004 evidence class: simulated lab). Media quality, latency targets and network conditions remain with NEX-VV-MEDIA-001 and NEX-VV-NET-001. |

**Level 3 tasks.** Read from the shipped configuration and the platform code. The existing checks are on `test/verification-infra` (`media_live`, built at `c5dc51c`), and count only after a rerun at the approved baseline.

| ID | Task | What is verified | Existing checks |
|---|---|---|---|
| L3-T01 | Run as configured | MediaMTX version and shipped configuration; only RTSP over TCP and WebRTC enabled; the callback is in use | V01 |
| L3-T02 | Admit a publisher | A camera publishing to a known path is admitted only with valid publisher credentials, after the platform's answer | V02 |
| L3-T03 | Admit a viewer | A WHEP viewer is admitted only with a valid pass for that path. Forged, other-path or no pass is refused. | V03, V05, V06 |
| L3-T04 | Refuse other ways in | Anonymous WHEP, RTSP reads (with or without credentials) and API calls without service credentials are refused | V04 |
| L3-T05 | Deliver to every allowed viewer | Each camera's media reaches each of its admitted viewers, decoded; one pass per reader | V07, P04 (decoding) |
| L3-T06 | Cut a viewer on revoke or expiry | After release, logout, revoke or expiry, the reader is disconnected and reconnecting is refused; other viewers keep playing | V08, V09, V10, V12 |
| L3-T07 | Fail closed when the platform is unreachable | With the callback unreachable or failing, nothing new is admitted. Once it is restored, admissions resume. | V11 |
| L3-T08 | Recover after a platform restart | Readers admitted before a restart are cut during the platform's reconcile; new passes work | V13 |
| L3-T09 | Leave nothing behind | No reader sessions remain after revokes and at the end of a run | V14 |
| L3-T10 | Handle publisher loss | A publisher that stops or restarts: what viewers see, and that viewing passes stay scoped to the path | — (new) |
| L3-T12 | Talk back to a camera *(proposed in 0.4; placement D10)* | An authorized viewer's push-to-talk reaches only the selected camera within a time-limited session; release, stop, revoke and expiry end it (CAM-12) | — (new; AUD-02A lab path) |
| L3-T11 | Cut a publisher on device revoke *(proposed in 0.2)* | After a device credential is revoked, no newly generated frame from that camera reaches any viewer after the cut, the camera cannot publish again, and every other camera keeps publishing and being decoded (VVR-SEC-009). Judged by source-stamped frames (VVR-REQ-035), in both directions | — (new; case defined as ODM3-TC-REV-A/B) |

**Level 3 injectors** (in addition to the reused Level 2 injectors):

| ID | Injector | What it supplies | Variants (examples) | Starts from |
|---|---|---|---|---|
| INJ-11 | Media publisher | A camera's stream into MediaMTX: synthetic video and audio, as the lab does today (VP8 640×360 at 15 fps, PCMU 8 kHz, RTSP over TCP) | Valid; wrong publisher credentials; unknown path; stop mid-stream; restart; second publisher on the same path | `rigs/mediamtx` FFmpeg test-pattern publishers |
| INJ-12 | Media viewer | A phone's WHEP connection with a pass, decoding what arrives | Valid pass; forged, expired, revoked or other-path pass; no pass; reconnect after a cut; headless or browser form | `rigs/mediamtx` `viewer.py` (browser); a headless decoder is new |

**Hand-offs added at Level 3:** H-12, a published stream (camera, path, publisher state), produced by INJ-11 and consumed by L3-T05 and L3-T10. H-08, the viewing pass, is now consumed by INJ-12 against the real MediaMTX, instead of by INJ-09.

#### Level 0 — the testbench base

Set by the VVR lead (2026-12-08); draft until approved. Level 0 is the testbench itself: the component model every Level 2 and Level 3 leaf is built on (runner and phases, factory, hand-off ports, configuration and run matrix, timing plan). It has no system under verification. It is the "test infrastructure" row of Level 1, verified as fit for use, not as product.

| ID | Rule |
|---|---|
| VVR-SCOPE-030 | Level 0 verifies only the testbench base (`verification/uvm/`), with unit evidence. No Level 0 result says anything about the camera platform. |
| VVR-SCOPE-031 | Level 0 has its own leaves (section 10.2) and follows the goal tree like any level: one behaviour per leaf, reviewed by mutation, with a negative control, run at the baseline on a clean tree. A Level 0 control is a deliberately broken copy of the part under test (for example a factory that ignores instance overrides), built in the test files only; the part itself has no fault branch. A Level 0 leaf is one behaviour of the base with the set of inputs that behaviour names (for example the three phases a failure can happen in, or the inputs a refusal covers), judged by one check: Level 0 checks the testbench, not the product, so its inputs are not split into leaves as Level 2 `SPLIT` leaves are (decided by the VVR lead 2026-12-08, after review W50). |
| VVR-SCOPE-032 | Level 0 is complete before the first Level 2 leaf starts. It has one phase (no timing phase), no chained runs and no run matrix. |
| VVR-SCOPE-033 | Level 0 builds only the base. Agents (injectors), environments (task modules) and sequences (variants) are still built leaf by leaf with the Level 2 and 3 leaves that need them (VVR-GOAL-006). |
| VVR-SCOPE-034 | *Proposed in 0.2.* Level 0 also verifies the integrity rules of the core it builds on (record, scoreboard, roll-up: VVR-REQ-020 to 027 and 033), as task L0-T06, with unit evidence, together with the judging logic of the VVR monitors (frame, inventory, command and revocation judges; 0.3, VER-R-01). Reason: the product's acceptance work showed that most qualification defects were in the evaluator, not in the product (HARNESS-003 two failed smokes; C1 stale timestamps, forged requirements, missing host context). An evaluator that can be fooled makes every result above it worthless, so it is proven first. |

#### Level 4 — the end-to-end camera flow path *(proposed in 0.2, revised in 0.3; not for approval until D10, D12, D16 and D19 are decided; reduced in 0.4)*

*Proposed by the architect (2026-12-10) for the VVR lead's decision (D12).* Levels 2 and 3 replace the camera end and the viewer's browser with stand-ins. Some gaps found in the product's ODM acceptance work exist only when the real ends are present: a real device agent checking the platform's certificate, an agent that keeps retrying after it is refused, a browser viewer being interrupted, two complete cameras revoked while both are watched. Level 4 verifies those, and only those (VVR-SCOPE-048). It is the "camera flow path, verified at the camera end, at the platform boundary and at the viewer end" of Level 1.

| ID | Rule |
|---|---|
| VVR-SCOPE-040 | **Starts after Levels 2A and 3** are complete, under the same gate as VVR-SCOPE-020 (Level 2A added in 0.4), and only after D10 is decided (ARC-R-01). If D10 places the signaling server outside the platform, the leaves marked "D10" below are `OUT`. Earlier runs of the product's acceptance harness count only as carried-over `reported` evidence. |
| VVR-SCOPE-041 | **System under verification:** the camera flow path as assembled on an approved baseline: the unified device agent processes (with the mock SDK), the Go camera platform, the signaling and media-ingress server (`cmd/camera-webrtc-server`) subject to D10, MediaMTX as configured, and subscriber clients in a real browser, connected through their real interfaces in one isolated Compose project (the assembled form, VVR-MOD-021, 050, 051). |
| VVR-SCOPE-042 | **Injected only:** the identity provider (synthetic OIDC users), the test PKI and the test clock where the product makes it settable (INJ-19), network isolation (impairment stays with NEX-VV-NET-001), operator requests (INJ-04), and faults applied from outside a process (VVR-MOD-050). No stand-in replaces a device agent, the platform, the signaling server, MediaMTX or the browser. |
| VVR-SCOPE-043 | **Verified at three ends** for every case that involves media or a device: the camera end (agent process state and connection generation, what it published), the platform boundary, and the viewer end (decoded, source-stamped frames). L4-T01 and L4-T09 judge the assembled stack itself and are exempt. |
| VVR-SCOPE-044 | *(Reworded in 0.3, again in 0.4.)* **Agent internals belong to Level 2A.** Level 4 judges the agent only where the oracle needs the whole path (VVR-SCOPE-048). Everything the agent does on its own, including the faults F06 to F15, is verified at Level 2A against stand-ins (VVR-SCOPE-050 to 055). |
| VVR-SCOPE-045 | **Same structure as Levels 2 and 3:** task modules, injectors with variants, a seeded timing plan, Phase A before Phase B (VVR-MOD-019), one goal per leaf. *Matrix (0.3, VER-R-08, ARC-R-08):* on the current 8 GiB Mac, Stage 3b runs Phase A only, with N = 1 and N = 2 cameras, one owner browser per camera, and one non-owner browser counted inside the limit of N + 1 browsers. N = 3 and 4, the 1-to-many setting and Phase B run on the Linux host after Stage 4 (D8, D11). |
| VVR-SCOPE-046 | **Adopted case definitions.** The product's acceptance cases (ODM-ACC-TC-*, ODM3-TC-*, CR-*, F01 to F19, M01 to M19, H3-MUT-*) are adopted where they fit, keeping their IDs as aliases, as `test/verification-infra` checks are (VVR-GOAL-007). Expected outcomes are re-derived from the CAM contracts (VVR-REQ-010). Where the acceptance specification sets a stricter task-scoped limit than any approved contract (for example the 5 s media cutoff, ODM-ACC-SEC-003), the leaf measures and reports it and D13 decides whether it is judged. *(0.3, SEC-R-15)* Product code adopted as a tool (runner, provisioner, browser probe) is copied into the VVR test tree at the test SHA, reviewed as a VVR tool, and never decides a verdict; only the VVR scoreboard does. |
| VVR-SCOPE-047 | **Physical hardware stays out.** The mock SDK and emulator commands never establish physical camera, PTZ or firmware behaviour (VVR-REQ-004); that is Stage 6 (NEX-VV-HIL-001). |
| VVR-SCOPE-048 | *(0.3, ARC-R-05.)* **Admission.** A case becomes a Level 4 leaf only if its oracle needs a real end: an agent process, the signaling server or a browser. Otherwise the case is the lower-level leaf; a Level 4 run of it is a chained run with `MERGE` semantics and is counted once, at the lower level. Section 12.2 names the lower leaf for every case not admitted. |
| VVR-SCOPE-049 | *(0.3, SEC-R-01.)* **Isolation of the assembled stack.** Level 4 runs only when the stack is shown, by L4-T01, to meet all of these: no container mounts the Docker socket, runs privileged or has added capabilities; every published port binds to 127.0.0.1; agents hold no admin, subscriber, database or MediaMTX API credential, and monitors hold no device credential; no secret is passed on a command line; runtime directories are mode 0700 and secret files 0600; the test CA is generated per run, trusted only inside the browser context and agent containers, never in the host's trust store, and its private key is destroyed at cleanup; media is synthetic. Any shortfall makes the run `BLOCKED`. |

**Level 4 tasks.**

| ID | Task | What is verified | Product acceptance cases adopted |
|---|---|---|---|
| L4-T01 | Isolate the assembled stack | Network isolation and every condition of VVR-SCOPE-049. Preflight itself stays with the runner (VVR-REQ-006) | ODM-ACC-TC-001, TC-025 (runtime part), ODM3-TC-ENV-01 |
| L4-T02 | Enrol real agents | Correct binding of real agents to the real platform, rotation and expiry while live, and the signaling-credential cases of D10. The agent's own refusals moved to Level 2A in 0.4 | ODM3-TC-ID-01, 10, 12, 14, 19; ODM-ACC-TC-002, 005 |
| L4-T03 | Secure transport at the signaling server | The signaling server refuses plaintext (D10). Certificate checks by the agent moved to Level 2A in 0.4 | ODM3-TC-TR-04 at signaling |
| L4-T04 | Media end to end | Each agent's own feed reaches only its owner's browser, advancing and distinct; unauthorized WHIP publishing creates no publisher (D10) | ODM3-TC-MED-01, 02, 05, TR-09 |
| L4-T05 | Revoke end to end | Device revoke in both directions (the agent cannot reconnect; the cut latency measured), logout cutting an active browser viewer | ODM3-TC-REV-A, REV-B, REV-03; ODM-ACC-TC-010, 011 |
| L4-T06 | Commands end to end | A subscriber's command reaches exactly its own agent; concurrent commands do not cross | ODM3-TC-CMD-01, 12 |
| L4-T07 | Survive external faults | Faults that need the whole path (F01 to F05, F17), each with an activation receipt, its affected and unaffected ends observed to its deadline, and cleanup. F06 to F15 are at Level 2A since 0.4 | F01 to F05, F17 |
| L4-T08 | Subscriber lifecycle in a browser | Two subscribers in two tenants; renewals and stop-and-restart rounds keep playback; fresh login plays again | ODM-ACC-TC-006, 008, 012 |
| L4-T09 | Leave nothing behind | No task-owned process, container, network, volume, publisher or reader remains, by direct inventory; a second cleanup is safe | H3-CLEANUP-INVENTORY-001; ODM-ACC-TC-022 |

The 0.2 task L4-T10 (repeat and regress) is removed: repeatability is a promotion condition (VVR-REQ-029), and the single and four-subscriber regressions of ODM-ACC-TC-024 are carried-over `reported` evidence from the product's runner, rerun on the Linux host (VER-R-09).

**Level 4 injectors** (in addition to the reused Level 2 injectors INJ-01 to 04, 07, 08, 13):

| ID | Injector | What it supplies | Variants (examples) | Starts from |
|---|---|---|---|---|
| INJ-14 | Device agent control | Starts, stops, kills and restarts real agent processes, with chosen credentials, endpoints and certificates (H-13, H-14) | Own credential; other agent's credential; expired; rotated-out; plaintext endpoint in a non-development profile | Product acceptance runner and provisioner, after rebaseline (VVR-REQ-031), copied as a VVR tool (VVR-SCOPE-046) |
| INJ-15 | External agent fault | Faults applied from outside the agent: process kill, connection cut, network loss, media-source process kill, a truncated input file through configuration | F01 to F06, F11 | Runner process and network control |
| INJ-16 | Browser viewer | A subscriber in a real browser: login, protected playback, renewals, stop and restart, interruption. Traces and HAR files are not kept (VVR-REQ-025) | Valid; tab killed; network cut | Product acceptance browser probe; `rigs/mediamtx viewer.py` |
| INJ-19 *(0.3)* | Test PKI and clock | Per-run CA and server certificates (valid, wrong host, expired, from an untrusted CA), and the test clock where settable | As listed | new |

**Level 4 monitors** *(revised in 0.3, SEC-R-04)*. One host-side monitor per end, outside every component under test (VVR-REQ-020): agent processes and connection generations (container and process inventory, host connection table); platform state from its database and from host-side connection inventory, plus behavioural probes for state held only in memory (VVR-REQ-021); MediaMTX paths, publishers and readers from host-side connection inventory, with its own API read only as a self-report to be joined; and decoded frames with their source stamps (H-17) at each viewer. The stamps are written into VVR-supplied media, and the mapping from sequence to time is kept on the host's clock (SEC-R-03).

## 2. Existing capability and reuse decisions

From audit section 4. The rule: reuse what exists; rerun it at the approved baseline before any result counts; do not duplicate developer tests.

**Finding: most of Levels 2 and 3 already exists** (2026-12-07; confidence `inferred` until the `contract-mapper` pass of VVR-GOAL-011). When Levels 2 and 3 are divided into one-goal leaves (section 10.2), 195 of the 265 leaves are already done by checks built on `test/verification-infra`. 45 match one check exactly, 104 sit inside a larger table-driven check, 30 are checked twice (store and API), and 16 are partly done. The remaining 69 need only parts that already exist. No leaf needs a new rig; the one new part is a headless viewer for Level 3. So the main cost of Levels 2 and 3 is fetching, rerunning at the baseline and settling the open review debts listed in 10.2, not building.

**Finding: one security baseline for all contracts** (2026-12-07; `verified` by comparing the files at `21b147a`). All 36 functional CAM contracts carry word-for-word the same failure scenarios, threat list, logging restrictions and tenant-isolation rule. So one set of security checks (VVR-SEC-L2-01 to 07) serves every task, rather than 36 separate ones.

| Existing | Decision |
|---|---|
| Product Go unit tests, race job, talkback job (CI) | Keep as developer tests; VVR does not duplicate them. VVR adds the missing negative and integration coverage around them |
| Product subscriber acceptance runner and SIM-01 suite | Reuse as the lab end-to-end environment; VVR asks that its results be retained (FIND-007) rather than building a second one |
| `docs/reviews/` finding schema and `validate_report.py` | Adopt for VVR findings (`NEX-VV-FIND-xxx`, `NEX-SEC-FIND-xxx`), adding the charter's fields (affected SHA, release-blocking, expected vs observed, remediation and verification owners) and mapping the charter's status flow OPEN → TRIAGED → FIXED → VERIFIED → CLOSED onto the schema's statuses (open decision D9) |
| VVR core: scoreboard, sealed `record.json`, redaction, roll-up, `run.sh` (branch `test/verification-infra`) | Reuse as the Stage 1 runner. Move to `vvr/nex-vv-framework-001` from the approved baseline; add what VVR-REQ-003 asks for |
| VVR rigs: temporary PostgreSQL, MediaMTX with Chromium viewer, real platform binary | Reuse unchanged where possible |
| VVR modules `media`, `media_live`, `ownership`, `ownership_gaps`, `platform_flow`, `device_admin` (76 checks and 6 gap checks) | Reuse as Stage 1 scenarios after a rerun at the baseline; by reading, they are expected to kill several mutants that CI misses (audit section 6; no mutant has been run) |
| Verification plan rules (result labels, evidence levels, skips, clean-tree roll-up) | Lift into this specification (section 4) |
| Product ODM acceptance work (PR #10 and PR #11, unmerged; *added in 0.2*): two-agent Compose runner, evidence evaluator, browser probe, identity-case helper, PostgreSQL fault tests, fault and mutation catalogues | Adopt the **case definitions** now (aliases kept; tag `ADOPT` when the code under test is on the baseline, `ADOPT-R` when it is only on PR #10). Adopt the **code** only once it is on an approved baseline (VVR-REQ-031, D16): the runner and provisioner become INJ-14 and the Level 4 rig, the browser probe becomes INJ-16, the mock SDK fault controls become INJ-15. The product's PostgreSQL fault tests (ID-15 to 18) stay developer tests and are supporting evidence for the matching Level 2 leaves, never counted for them (VVR-REQ-022). Its evaluator is not reused as the VVR scoreboard; its lessons are written into VVR-REQ-020 to 027 and L0-T06 |
| TEST-ARCH-001 documents on `test/arch-001-*` (inventory, strategy, traceability matrix, environment design, 48 SC scenarios, BL backlog; baseline `70065fc`) | Reused at their stage (audit section 4.3): strategy into the next revision of this specification, scenarios into the Stage 2 to 6 matrices with SC IDs cited, backlog waves into section 10; every gap re-checked at the approved baseline first |

## 3. Requirements

Stable IDs. "SHALL" requirements are proposed for approval; none is approved yet.

### 3.1 Environment and evidence

| ID | Requirement |
|---|---|
| VVR-REQ-001 | Every run SHALL be tied to the product source SHA and the test SHA, and record whether either tree was dirty. A run on a dirty tree SHALL NOT count toward any test case result. |
| VVR-REQ-002 | Results SHALL use only `PASS`, `FAIL`, `BLOCKED`, `NOT RUN`, `NOT APPLICABLE` (`14-verification-strategy.md`). A skipped or blocked check is never a pass; a missing dependency gives `BLOCKED` with the missing item named. *(0.3, VER-R-04)* `INVALID` is a label for a run's validity and a mutant's classification (VVR-REQ-013), never a leaf result: a leaf whose only runs are `INVALID` is `BLOCKED`, with the cause named. |
| VVR-REQ-003 | Each run record SHALL contain: scenario and requirement IDs (CAM and VVR), source and test SHA, environment, tool and image versions (digests where available), seed where randomness is used, start and end times, measurements, result, cleanup outcome, artifact SHA-256 checksums and limitations. |
| VVR-REQ-004 | Each run SHALL be labelled with its evidence class: unit, integration, simulated lab, or physical hardware. Simulated evidence SHALL NOT stand in for hardware, WAN or ODM evidence. |
| VVR-REQ-005 | Evidence SHALL be retained with the report or in approved restricted storage, with secrets, tokens and signed URLs redacted before writing. Failed and withdrawn runs SHALL be kept and labelled, never deleted or overwritten. |
| VVR-REQ-006 | A preflight step SHALL verify required tools, versions, free ports and resources before a run, and turn any shortfall into `BLOCKED` rather than a skip. |
| VVR-REQ-007 | Results across scenarios SHALL come only from a mechanical roll-up over runs of one named test SHA with clean trees, the latest run per scenario. |
| VVR-REQ-008 | Every test case result SHALL name the CAM test case ID it covers, so traceability can be generated and checked (supports CAM-32-FR-001 and NPR-18). |

### 3.2 Independence and AI-generated code assurance

| ID | Requirement |
|---|---|
| VVR-REQ-010 | Expected behaviour SHALL come from the CAM contracts and approved requirements, never from the implementation under test. |
| VVR-REQ-011 | Whoever writes a test SHALL NOT judge it. Every new scenario SHALL be reviewed by a separate reviewer that tries to break it in a disposable copy. |
| VVR-REQ-012 | Every scenario SHALL have at least one negative control: a deliberately broken stand-in or configuration that must make named checks `FAIL`. |
| VVR-REQ-013 | Mutation testing SHALL record killed, survived, equivalent, invalid and timed-out mutants separately; score = killed / (killed + survived) over valid, non-equivalent, conclusive mutants. Mutants SHALL run only in disposable copies, never be merged, never run against production. |
| VVR-REQ-014 | All agreed critical security mutants (section 5.2) SHALL be killed by a check that runs at a stated gate. |
| VVR-REQ-015 | Output of local or unreviewed models SHALL be treated as inferred until checked against code or command output. |

### 3.3 Security invariants under test

| ID | Invariant (from CAM-15, CAM-16, CAM-09, CAM-26) |
|---|---|
| VVR-SEC-001 | No principal can read, control, list or obtain a media grant for a camera not owned by its exact (tenant, subscriber) pair. |
| VVR-SEC-002 | Any authorization dependency error results in refusal (no 2xx) on every route and in the media callback. |
| VVR-SEC-003 | After any revoke (release, logout, credential revoke, grant expiry), no earlier credential authorizes a read, and an active reader is disconnected. |
| VVR-SEC-004 | An ID token is accepted only when signature, issuer, audience and authorized party, nonce and time claims are all valid. |
| VVR-SEC-005 | State-changing requests without a valid CSRF token and exact Origin are refused with no state change. |
| VVR-SEC-006 | No secret, token, claim secret or digest appears in responses, logs or non-digest database columns. |
| VVR-SEC-007 | Refused security decisions are audited (CAM-16 failure scenarios). Currently not met by the product (gap checks G1, G6); tracked as a finding, not a test-suite defect. |

*Added in 0.2, revised in 0.3 (SEC-R-02, 05, 07, 08, 10), proposed. Each invariant cites the contract text it comes from (VVR-REQ-010). Where the expected behaviour is stricter than the contract text, it is marked `inferred` until the `contract-mapper` pass confirms it.*

| ID | Invariant (source) |
|---|---|
| VVR-SEC-008 | **Device identity is bound.** A device session exists only for the exact (device, camera, credential version) that was provisioned. An unknown, wrong, swapped, malformed, replayed, expired, revoked or rotated-out credential creates no ticket, session, publisher, reader or command, and leaves every other device unchanged (CAM-01-FR-002: "Expired, revoked, mismatched, or replayed credentials SHALL be rejected without creating a session"; CAM-01-FR-003). |
| VVR-SEC-009 | **A revoked device loses control and media.** After a device credential revoke commits, the device cannot establish a new control channel or obtain publish authorization, its established control session ends, and its established media access becomes unusable; no other device is affected (CAM-01-FR-002, "before accepting control or media publishing"; CAM-01-FR-003, "without … trusting stale sessions"; `16-interface-inventory.md`, "Active revoke closes established reader/control/talkback state"; NPR-07, "accepted revoke to existing media/control access unusable", unapproved). The publisher cut is `inferred` from these texts until confirmed. The time to the cut is measured; whether it is judged against a bound is D13 (VVR-REQ-035). At the baseline the platform authorizes every publisher with one shared credential (`api/http.go:281`), so the media part is expected to fail (tagged `G`). |
| VVR-SEC-010 | **Traffic is encrypted and never downgraded.** Every API, control, media-signaling and media-authorization endpoint authenticates principals and encrypts traffic in transit; in secure mode plaintext is refused, and a device refuses a platform or signaling certificate that is untrusted, expired or for another host, with no fallback (CAM-26-FR-002: "All API, control and media boundaries SHALL authenticate principals … and encrypt traffic in transit"; CAM-03-FR-001). |
| VVR-SEC-011 | **Credential types do not substitute, in either direction.** A device credential is not accepted on subscriber, admin or media-signaling interfaces; a subscriber session, media pass, admin token or signaling credential is not accepted on device enrolment or control (`16-interface-inventory.md`: "Device APIs use device-bound authentication distinct from user/API bearer tokens"; CAM-16-FR-002; CAM-08-FR-001). |
| VVR-SEC-012 | **Operational errors are not verdicts, and stale trust is bounded.** A credential-store outage, a cancelled caller or a passed deadline refuses the request with a bounded, retryable error and never allows it. It does not by itself mark a valid credential invalid. An existing session may be kept only within a declared freshness bound; after it the session is stale and refuses new commands and media authorization; a revocation committed before the outage takes effect on recovery (failure scenarios, "dependency failure" and "retain accurate last-known state with freshness"; CAM-01-FR-003; VVR-SEC-L2-06). The bound is read from the contracts or configuration; if none is set, the leaves record the observed behaviour and the missing bound is a finding. |
| VVR-SEC-013 | **Commands execute at most once, on the right session.** A command executes at most once per idempotency key, only on the target device's current session generation, never after its expiry. A stale or duplicate channel executes nothing, and a stale generation's answer completes nothing. Every command has one terminal outcome; an unresolved one is `UNKNOWN` until reconciled, never success, and never "cancelled" without device evidence (CAM-05-FR-002: "Duplicate delivery does not duplicate a non-idempotent action; timeout is UNKNOWN until reconciled"; CAM-03-FR-002: "Duplicate/stale channels do not execute commands"; CAM-16-FR-003; CAM-05-FR-001). There is no idempotency key at the baseline (L2-T04-G01), so leaves that depend on one are tagged "may be a gap". |
| VVR-SEC-014 | *(0.4, FIND-R05)* **One-time secret issuance.** A secret may appear in exactly one place: the response that issues it (a device credential, a claim secret), marked not cacheable. It is never retrievable again, never logged, and stored only as a digest. The sentinel search (VVR-REQ-025) declares that one response as its only exemption, by leaf and field; a sentinel anywhere else fails. This reconciles VVR-SEC-006 with the issuing routes of L2-T05-F01 and F05. |
| VVR-SEC-015 | *(0.4, FIND-R05)* **Audit write failure.** A security decision whose audit record cannot be written is not reported as successful without it. Whether the decision is then refused (fail closed) or allowed with a durable fallback is not stated by the contracts; D22 decides. Until then leaves record the behaviour as observed. |
| VVR-SEC-016 | *(0.4, FIND-R05, R09)* **Device, update and supply-chain integrity.** Agent or firmware updates are accepted only with a valid signature, model and version (NPR-15; CAM-06), verified at Stage 6. Dependency and image integrity are Stage 2 (NEX-SEC-STANDARD-001). Talkback audio is routed only to the selected camera within an authorized, time-limited session (CAM-12-FR-002), verified by L3-T12. |

### 3.4 Evidence integrity and qualification *(added in 0.2, revised in 0.3, proposed)*

These requirements come from defects the product's own acceptance work found in its evaluator and process (section 12), corrected after the reviews of section 11. Where they apply is in VVR-REQ-037.

| ID | Requirement | Source of the lesson |
|---|---|---|
| VVR-REQ-020 | **Host-observed evidence.** A leaf's result SHALL be decided by the scoreboard from observations made by a VVR monitor outside the component under test. Observations come from stores the monitor reads directly (the database), host-side process and connection inventory, decoded media, and behavioural probes. What a stand-in, agent, browser, helper, or an interface of the system under verification (its admin API, MediaMTX's API) reports is a self-report: input to be checked, never enough for `PASS`. Each self-report SHALL be joined to a matching host observation of the same identity in the same run, or the leaf is not `PASS`. | C1-G03, C1-G04; SEC-R-04 |
| VVR-REQ-021 | **State-delta oracle.** Every leaf SHALL declare its expected post-state: the state changes it expects for each instance (for example "one ticket for device A", or "none"), including the unaffected peer's (VVR-REQ-024), judged by one comparison. The comparison covers every state class the leaf can affect: tickets, sessions and generations, credential versions, ownership, grants, publishers, readers, commands, audit rows. A class held only in memory is observed by a behavioural probe named in the leaf (for example: use the ticket and see it refused). A class with neither a direct observation nor a probe makes the leaf `BLOCKED`, naming the class, and a product inventory interface is requested from the product owner as a note. The declared post-state may name classes of background change (heartbeats, last-seen times, the peer's own renewals) that are ignored. Any other change makes the leaf `FAIL` (VVR-SEC-L2-04). | C1: no transition oracle; SEC-R-04, ARC-R-06, VER-R-11 |
| VVR-REQ-022 | **Evidence level per leaf.** Every leaf SHALL state the lowest evidence class and harness form that can satisfy it (VVR-REQ-004, VVR-MOD-021). Evidence of a lower class or another form is supporting evidence and never counted for the leaf. | ID-15 to 18 at handler level |
| VVR-REQ-023 | **Fault activation proof.** A leaf that injects a fault SHALL record an independent receipt that the fault took effect, observed by a monitor and separate from the injector's own report. Without it the leaf is `BLOCKED`. | F01 to F19; H3-MUT-005 |
| VVR-REQ-024 | **Unaffected peer.** Every negative, revocation or fault leaf in a run with more than one instance SHALL name its unaffected peer, and the peer's continuity to the leaf's deadline is part of the declared post-state (VVR-REQ-021). | REV-B, H3-MUT-007 |
| VVR-REQ-025 | **Secrets in every output class.** INJ-13 SHALL register every secret the run uses, including at Level 4 the test CA and TLS private keys, database, MediaMTX API and admin credentials, signaling credentials and identity-provider bootstrap secrets. The search covers responses, program output at every log level including debug, error and crash paths, database rows, command transcripts and the run's evidence files before sealing. Browser traces and HAR files are not kept, or are redacted before writing; screenshots never show the address bar or developer tools, and a screenshot class without text search is listed as unsearchable. A class not searched makes the leaf that needs it `BLOCKED`. A sentinel found quarantines the run's evidence (not sealed, not published), the leaf `FAIL`s, and sentinel values are never stored in plain in records. | EVID-25, H3-MUT-012; SEC-R-06 |
| VVR-REQ-026 | **Mutant containment.** A mutant SHALL run only in a container with the disposable copy as its only writable mount, its own process namespace, no network, and a time limit, and only after a self-test in that container in the same session shows that a write outside the copy and a process outliving the run both fail. If the self-test fails, every mutant of that session is `INVALID` and the mutation gate is `BLOCKED`. Where the Mac cannot provide this, mutation runs on the Linux host (D21). | C1-G09; VER-R-13 |
| VVR-REQ-027 | **Kill signature.** A mutant counts as killed only when (a) the mapped check passed on the unmutated copy in the same session, (b) the mapped check, and not an earlier step, fails, and (c) the failure matches the declared signature. Compile, infrastructure or timeout failures are `INVALID` or timed out, never kills. The source fingerprint is compared after restoring. A mutant of a judging component (VVR scoreboard or monitor) is killed only by an L0-T06 leaf or a leaf's negative control, never by a product run (VER-R-01). | MUTATIONS-003 policy |
| VVR-REQ-028 | **No test hooks in product code.** VVR observes the platform only through its real interfaces and stores (VVR-MOD-003) and does not depend on test-only fields, observers or build-tag seams in product code. Where one appears on a baseline, it is reported to the product owner as a note. Whether the mock SDK counts as product code or as a test fixture is D19. | `c25f815` `stateEventObserver` |
| VVR-REQ-029 | **Repeatability at qualification.** A task module, chained run, matrix point, phase or level is promoted (VVR-GOAL-004) only after two consecutive complete runs at the same source and test SHAs, on clean trees, give the same verdict for every leaf under it. A differing verdict is a flakiness finding; it freezes the roll-up for that node until the finding is closed, so a later passing run cannot mask it (VVR-REQ-007). | HARNESS-003; VER-R-09, VER-R-14 |
| VVR-REQ-030 | **Event timeline.** Every leaf with a deadline, a race or a revocation SHALL record a per-event timeline, each event stamped by the observing monitor's monotonic clock at the moment of observation, plus UTC. Events seen by different monitors are ordered only through one host clock. Timestamps outside the run, or out of order on one monitor, make the leaf not `PASS`. | ID-15 to 18; C1 stale timestamps; VER-R-11 |
| VVR-REQ-031 | **Baseline only, and rebaseline.** Results count only for the approved baseline product SHA (VVR-REQ-001). Evidence for another product SHA, including unmerged product branches, is `reported`. New product code comes into scope only through a new baseline approved in a revision of this specification (D16). On a new baseline, every leaf whose code under test changed returns to `NOT STARTED`, the level gates (VVR-SCOPE-020, 040, VVR-MOD-019) are re-evaluated, and earlier completed leaves stay complete only for their earlier SHA. | PR #10 not on `main`; ARC-R-03 |
| VVR-REQ-032 | **CI is not evidence.** A VVR result comes only from the VVR runner's sealed records (VVR-REQ-007). A hosted CI run is a separate signal, and a report names the exact SHA it ran on. Where a VVR suite runs in CI (D4), it SHALL run for the branch and SHA under test, not only for pull requests to `main`. | PR #11 had no CI run |
| VVR-REQ-033 | **Record provenance.** Each sealed record SHALL name the runner, test SHA and host that produced it. The roll-up SHALL refuse a record whose run, source SHA, source fingerprint, test SHA or specification revision differs from its own, or whose checksum does not match. Until D14 decides on signing, the roll-up's checksums are written into the committed report, outside the writable evidence store. | C1 issuer authenticity; H3-MUT-008; SEC-R-13 |
| VVR-REQ-034 | **Independent execution.** Before a stage is complete, a different human, or a different role in a separate session, SHALL rerun its qualification runs from the records (same seeds, same SHAs) and get the same verdicts. A rerun by an AI agent is supporting evidence, not independent approval. A source review does not satisfy this. | 003A, C1 source-only reviews; SEC-R-13 |
| VVR-REQ-035 | **Media judged by source stamps; the cut defined.** A media leaf SHALL judge frames by a stamp written into VVR-supplied media at the source (H-17) and read at the viewer, mapped to the host clock. Connection state or a static frame never counts as media delivered. For a revocation, t_revoke is the host-observed moment the revoke call returned success. The cut latency is the time from t_revoke to the last decoded frame of the revoked camera whose stamp is later than t_revoke; it is always recorded. If D13 sets a bound B, the leaf `FAIL`s when a frame stamped later than t_revoke + B is decoded; until then the latency is reported, not judged, and the leaf judges only what it states (refused republish, refused reconnect, peer continuity). | ODM-ACC-SEC-003; SEC-R-03, VER-R-10 |
| VVR-REQ-036 | **Tool failures are triaged, not hidden.** A crash or stall of a test tool makes the run `INVALID`, with the tool and stage named, only after triage shows the failure reproduces without the system's output. Otherwise it is a product finding. Tool failures are counted per tool; each stage sets the rate above which a tool is not fit for use (Level 1, test infrastructure) until fixed. | Chromium crash; SEC-R-14, VER-R-15 |
| VVR-REQ-037 | *(0.3, VER-R-11)* **Where these apply.** Level 0: VVR-REQ-022, 025 to 027, 029, 033. Level 2: all except 035, and 020 with the stand-ins' reports as self-reports. Level 3: all. Level 4: all. VVR-REQ-024 applies only to runs with more than one instance. | VER-R-11 |
| VVR-REQ-038 | *(0.3, VER-R-07)* **Negative controls above Level 2.** Where no stand-in may be broken (Level 4, VVR-SCOPE-042), a leaf's negative control is a configuration fault or a product mutant in a disposable copy under VVR-REQ-026. Each Level 3 and 4 task names its controls, and each control names the leaves it must make `FAIL` (VVR-REQ-012). | VER-R-07 |
| VVR-REQ-039 | *(0.4, FIND-R03)* **Qualification manifest.** Every run SHALL be bound to an immutable manifest that names, by full SHA or digest: the platform source, the device agent source, the subscriber client, the VVR test source, the specification revision, the NEAF revision used for roles and contracts (section 9), the Go module sums, every container image (PostgreSQL, MediaMTX, identity provider, browsers), the configuration files, the seed, and, from Stage 6, the SDK, firmware and hardware identities. An approved manifest replaces the single baseline SHA of VVR-REQ-001 for that stage; the audit baseline `21b147a` stays recorded as the origin. A change to any manifest entry is a new manifest, and VVR-REQ-031 applies to the leaves it touches. | FIND-R03 |
| VVR-REQ-040 | *(0.4, FIND-R04)* **Cohorts and failure history.** A qualification result for a node comes from a cohort: a declared number of complete runs of one manifest (at least 2, VVR-REQ-029; at least 5 for leaves with races, Phase B and Level 4). The record keeps every run's verdict per leaf; nothing is deleted or replaced by a later run. A leaf is stable only if every valid run in its cohort gives the same verdict. Mixed verdicts are a flakiness finding that blocks the node until closed. A retry is a new run, labelled as a retry, never silent. `INVALID` runs are counted and reported separately, and more than a declared share of them makes the cohort `BLOCKED`. | FIND-R04 |
| VVR-REQ-041 | *(0.4, FIND-R10)* **Three separate roll-ups.** (1) **Verification completeness:** whether each leaf is `COMPLETE` (VVR-GOAL-005), regardless of its verdict. (2) **Product outcome:** each leaf's verdict, rolled up per task, per CAM test case and per gate. (3) **Qualification decision:** GO / CONDITIONAL GO / NO-GO / BLOCKED, taken only by humans at Stage 7 from (1) and (2). A mandatory gate passes only when every mandatory leaf is complete and `PASS`, apart from exclusions listed by ID with their approver and reason. A complete leaf that `FAIL`s never counts towards readiness. No report states readiness from (1) alone. | FIND-R10 |
| VVR-REQ-042 | *(0.4, FIND-R06)* **Mutant adjudication.** A mutant is classed `equivalent` only with a written argument agreed by a second reviewer. A critical mutant that survives, times out or is `INVALID` blocks its gate. For non-critical mutants, a score threshold per risk class is proposed with each stage and approved with it; until then the score is reported and not judged. | FIND-R06 |
| VVR-REQ-043 | *(0.4, FIND-R02)* **Exploratory evidence.** A run made before its node may count (VVR-GOAL-013) is labelled `exploratory` in its record. It is kept, reviewed and may raise findings like any run, but never contributes to a roll-up of VVR-REQ-041 and never completes a leaf. | FIND-R02 |

## 4. Architecture, interfaces and trust boundaries

Flow (charter section 06): versioned scenarios and profiles → runner → isolated system under test → metrics and evidence → roll-up and report.

| Part | Stage 1 form | Later |
|---|---|---|
| Runner | `run.sh` plus Go test harness (build tag `verification`, so product CI is unaffected); preflight added | Scenario selection, profiles, seeds |
| System under test | Product packages and the real `cmd/camera-platform` binary on loopback; PostgreSQL 16 and MediaMTX 1.21.1 started per run and removed after | Product acceptance Compose stack; ODM emulator; physical devices |
| Clients and stand-ins | Chromium viewer (Playwright), loopback OIDC issuer, device stand-in, control stand-in | Load generators, network impairment, hardware adapters |
| Assembled stack *(0.3, Level 4)* | — | One Compose project per run: agents, platform, signaling server (D10), MediaMTX, identity provider, browsers; isolated under VVR-SCOPE-049, torn down under VVR-MOD-051 |
| Evidence | `record.json` (sealed, written last), command, exit code, redacted output, transcripts, roll-up with per-run checksums | Metrics and traces where justified |

Trust boundaries: the runner holds only synthetic identities and generated secrets, registered for redaction before use. Nothing listens beyond loopback. *(0.3)* At Level 4 this holds for published ports; containers talk on project-internal networks, and the per-run test CA is trusted only inside the project (VVR-SCOPE-049). The user's own containers are never stopped or reused. No evidence leaves the machine except reports approved for publishing.

**Environment tiers** *(0.4, FIND-R01)*. Each level and stage runs in one tier. Evidence from one tier never stands in for a higher one (VVR-REQ-004, 022).

| Tier | Environment | Used by | Host |
|---|---|---|---|
| E0 | Unit: the testbench itself | Level 0 | Mac |
| E1 | Isolated platform packages, in-process | Level 2 (in-process form) | Mac |
| E2 | Real platform binary and PostgreSQL | Level 2 (program form) | Mac |
| E3 | Real agent binary with the mock SDK against stand-ins | Level 2A | Mac |
| E4 | Platform and MediaMTX, synthetic and recorded encoded video | Level 3 | Mac |
| E5 | Assembled stack: agents, platform, signaling, MediaMTX, identity provider, browsers | Level 4 (N ≤ 2 on the Mac) | Mac, then Linux |
| E6 | Network impairment (loss, delay, NAT, address change) | Stage 4 | Linux |
| E7 | Load, soak, fault at scale | Stage 5 | Linux |
| E8 | Real SDK on the target processor | Stage 6 | hardware lab |
| E9 | Indoor PTZ and outdoor camera HIL | Stage 6 | hardware lab |
| E10 | Pilot scale and controlled field pilot | Stage 7 | separately authorized |

**Codec scope.** VP8 is the codec of the shipped agent emulator (`mockSDKProfiles` are "VP8 only", `verified` on PR #10). H.264 work is reported as experiments; it is not a VVR requirement until the product owner approves it (D25). Recording, events and mobile apps are outside the pilot scope (`00-product-scope.md`).


**Layout.** Proposed: keep the code at `isp_management_abstraction/verification/`, inside the Go module so it can import the packages under test. This takes the place of the charter's top-level `verification/`, which the charter allows when an equivalent layout exists. Specifications go in `docs/vvr/`, reports in `reports/vvr/tasks/`. Evidence stays outside git, in restricted local storage, with checksums in the report (open decision D3).

## 5. Test matrix (Stage 1 and 2 scope)

Requirement → scenario → oracle → evidence. "Existing" means a check already built on `test/verification-infra` (at product `c5dc51c`); "new" means to be written.

### 5.1 Stage 1 — scenarios carried over

| Requirement | Scenario (module: checks) | Oracle | Evidence class |
|---|---|---|---|
| CAM-16-TC-001, VVR-SEC-001 | `ownership`: O03–O07, O11; `platform_flow`: P02, P03, P05; `device_admin`: D04–D08 (existing) | Contract role matrix (owner only; sharing absent in code → case not `PASS`) | integration, simulated lab |
| CAM-16-TC-002, VVR-SEC-001/002 | `media`: M01–M13; `media_live`: V02–V11; `platform_flow`: P04, P08, P11, P12 (existing) | Only a currently authorized grant reads; decoded frames for the valid viewer | unit, simulated lab |
| CAM-16-TC-003, VVR-SEC-003 | `media`: M09–M18; `media_live`: V09, V10, V12–V14; `platform_flow`: P06, P07, P09; `device_admin`: D10, D13, D17 (existing) | Reader cut, reconnect refused, closure time measured (no approved target) | simulated lab |
| VVR-SEC-006 | `device_admin`: D14, D15 (existing) | No registered secret, or 16-character piece of one, in output or columns | simulated lab |
| VVR-SEC-007 | `ownership_gaps`: G1, G6 (existing, expected `FAIL`) | Refusal audited | integration |

### 5.2 Stage 2 — critical security assurance (new)

| Requirement | Scenario | Oracle | Closes |
|---|---|---|---|
| VVR-SEC-001, VVR-REQ-014 | Production policy with PostgreSQL through HTTP list, detail, profiles, capabilities, commands and media routes, with a catalog of several cameras and generated (tenant, subscriber) sets (property-based) | Allowed only for the exact owner pair | FIND-001, FIND-005 |
| VVR-SEC-002 | Policy error injected at each call site (`api/http.go:923,346,300,664`) | No 2xx anywhere | FIND-002 |
| VVR-SEC-004 | ID-token negative suite: `azp` with several audiences, `iat`/`nbf`/lifetime, `alg: none`, key confusion, unknown `kid`, JWK `use`/`alg`, short RSA key; plus fuzzing of `verifyIDToken` | Each refused, with the error class recorded | FIND-004 |
| VVR-SEC-005 | CSRF and Origin on every state-changing route | Refused with no state change | FIND-003 |
| VVR-REQ-013/014 | Counted mutation run over the critical mutants in audit section 6 ("likely survives" and "killed only outside CI" rows) | All critical mutants killed by a check at a stated gate; score reported | FIND-001, FIND-002, FIND-005 |
| VVR-REQ-008 | Traceability check: every Stage 1 and 2 check names its CAM case; generated table compared with `test-traceability.json` | Mismatches listed, not fixed by VVR | FIND-006 |
| — | Fuzz targets: MediaMTX callback body, device envelope and provisioning parser, signaling messages; *(0.4)* agent side: encoded-video (IVF) parser, command envelope handler, signaling client | *(0.4, FIND-R06)* Oracle per protocol, never "HTTP 200": callback → allow only for a well-formed request whose credential, path and action are authorized, refuse all else; device envelope → a rejected envelope leaves session state unchanged; provisioning parser → typed error, no partial row; signaling → protocol error, no peer or publisher; IVF parser → typed error, no frame published, no unbounded allocation. No panic anywhere; seeds and minimized inputs kept | FIND-008 |

The critical mutant list (proposed, for approval; widened in 0.4 by FIND-R06 to the agent: ticket identity check, plaintext endpoint refusal, terminal-refusal stop and backoff, frame-size bound, access-unit release, encoder shutdown synchronisation, supervisor sibling stop): tenant comparison in the ownership store query and policy; `requireCamera` allow on error; list filter `if allowed`; callback policy refusal; grant tenant, path, protocol and expiry checks; PostgreSQL session idle and absolute expiry; token audience and `azp`; CSRF comparison; credential revoked and expiry checks.

## 6. Acceptance thresholds, sampling and invalid runs

- **Product performance:** no NPR target is approved (`20-performance-target-decisions.md`). VVR measures and reports with sample counts; it calls no target met.
- **Proposed targets for discussion** *(0.4, FIND-R08)*. None is approved; every one is `PROPOSED/TBD` until the named owner approves it at the named gate (D24). VVR measures and reports against them; it judges none until approved. Where FIND-R08's figure differs from the contracts' NPR, both are shown.

| Measure | FIND-R08 proposal | Contract proposal (NPR, `20-performance-target-decisions.md`) | Measured at | Owner | Decision gate |
|---|---|---|---|---|---|
| Viewer startup to first decoded frame | p95 ≤ 3 s | NPR-06: p95 ≤ 5 s | L3-T05, L4-T04; Stage 4 | product owner | before Stage 4 exit |
| Glass-to-glass latency | ≤ 1 s | none | Stage 4 (MEDIA-001) | product owner | before Stage 4 exit |
| Active viewer revocation | ≤ 2 s nominal | NPR-07: ≤ 5 s maximum | L2-T13-B03, L3-T11-F01, F02, L4-T05-F01, F02 | product owner (D13) | before Stage 3b exit |
| Device reconnection | ≤ 30 s | NPR-10: p95 ≤ 60 s | L2A-T03, L4-T07-R03 to R05 | product owner | before Stage 5 exit |
| Command acknowledgement | p95 ≤ 2 s | NPR-02: p95 ≤ 2 s | L2-T04, L4-T06 | product owner | before Stage 3b exit |
| Viewer cleanup | no orphaned session after the cleanup deadline | NPR-08: p95 ≤ 2 s | L3-T09, L4-T09 | product owner | before Stage 3b exit |
| Continuous stream | 72 h | none | Stage 5 (SOAK-001) | product owner | before Stage 5 exit |
| Soak | 7 days, no unbounded resource growth | none | Stage 5 | product owner | before Stage 5 exit |
| Unauthorized access, cross-tenant leakage | zero | VVR-SEC-001 (invariant, not a rate) | every level | VVR lead | every gate |

- **Sampling (proposed):** percentiles use the nearest-rank method on monotonic-clock timings at the boundaries named in `14-verification-strategy.md`. A p95 is reported only from at least 100 samples (the NPR minimum); smaller sets report minimum, median and maximum with the count. A maximum-style target (for example NPR-07) is reported as the largest observed value with the count. Each measurement states workload, environment and evidence class.
- **Stage 1 done when:**
  - every carried-over scenario runs with no skips at the approved baseline on a clean tree;
  - each negative control fails its named checks;
  - the roll-up is produced;
  - the run record meets VVR-REQ-003;
  - a separate reviewer has tried to break the changes.
- **Stage 2 done when:**
  - all critical mutants are killed (VVR-REQ-014);
  - the mutation score and the counts of excluded or timed-out mutants are reported;
  - fuzz targets have run for an agreed time with seeds kept;
  - every new check is traced to a CAM case.
- **Invalid runs:** a dirty tree, an unfinished run, a run started while another holds its ports, a run on a different baseline, or missing preflight. These are kept and labelled, and never counted.
- **Gate placement** (charter section 09):
  - smoke: Stage 1 media and ownership modules, a few minutes;
  - PR candidate: Stage 2 property and negative suites (needs CI approval, D4);
  - nightly: mutation and fuzz;
  - on demand: live media and platform modules.

## 7. Environment, privileges, resources and cleanup

- **Stages 1 and 2:** a single 8 GiB developer workstation, for bounded workloads only.
  - Per run: one module, a time limit (default 30 minutes, set per scenario), and a stop when the machine reports memory pressure; the run is then `BLOCKED`, not retried silently.
  - One run at a time.
  - Free ports picked at start.
  - Temporary PostgreSQL and MediaMTX, removed after each run.
  - No global pruning; pre-existing containers on the host are never touched.
  - Go 1.25.0 to match CI; MediaMTX 1.21.1; PostgreSQL 16; Chromium through Playwright.
- **Stage 3b (Level 4, 0.3):** the same Mac, Phase A at N = 1 and 2 only (VVR-SCOPE-045). Per run: one Level 4 task, a time limit of 45 minutes, the memory-pressure stop above, and Docker's memory limit recorded. The product's two-agent smoke took about 15 minutes with about 4 GiB swap in use at preflight, so `BLOCKED` runs from memory pressure are expected and are recorded, not retried silently.
- **Later stages:** a dedicated isolated Linux host (charter suggests 8–16 vCPU, 32 GB RAM, 250–500 GB SSD, subject to measurement and budget approval). It is needed for netem, load, soak, and any runner with privileges.
- No privileged runner is exposed to untrusted pull requests.

## 8. Failure handling, privacy, retention and rollback

- Synthetic identities and video only; generated secrets are registered for redaction before use.
- A killed run must not leave processes behind. Known gap: the older rigs leave MediaMTX, FFmpeg and PostgreSQL processes when a test is killed. Closing it is a Stage 1 task.
- Retention: evidence kept locally for at least the life of the approved stage, with checksums in the report (period to be decided, D3).
- Rollback: VVR code lives only on `vvr/*` branches and under the `verification` build tag; removing the branch removes it. Nothing in this specification changes product behaviour.

## 9. Specialist roles (NEAF)

*Rewritten in 0.4 (FIND-R07).* The authority for roles, workflow and result contracts is the NexSutra Engineering Agentic Framework (NEAF), repository `rupesh007/NexSutra_Engineering_Agentic_Framework`, read at `main` `ac838cc5a4` on 2026-12-10. Facts read there: its `adapters/`, `agents/`, `schemas/` and `governance/` subsystems are reserved and "NOT IMPLEMENTED"; its result and evidence contracts (`VerificationResult`, `EvidenceManifest`, referenced by NEAF-AVH-REQ-023) are proposed, not approved. VVR therefore does not fork or redefine NEAF governance. It names roles by their provider-neutral NEAF role names, keeps the provider adapters as transitional, and pins the NEAF revision in every run's manifest (VVR-REQ-039).

| NEAF role (provider-neutral) | VVR duty | Writes | Transitional adapters (not NEAF contracts) |
|---|---|---|---|
| `engineering_orchestrator` (VVR scope) | Plan, delegate, integrate, report | plan, reports | Claude: top-level session. Codex: `.codex/agents/engineering_orchestrator.toml` |
| `camera_testing_verification` | Traceability mapping; independent test review and mutation | nothing | Claude: `contract-mapper`, `test-reviewer` (`verification_workspace/.claude/agents/`). Codex: its `.toml` |
| `verification_ci_engineer` | Writes VVR checks | named paths only | Claude: `test-writer`. Codex: its `.toml` |
| `security_reviewer`, `camera_security_privacy` | Security review | nothing | Codex `.toml`; Claude: reviewer session pointed at those files |
| `architecture_api_engineer`, `camera_architecture_odm` | Architecture and interface review | nothing | as above |
| `camera_connectivity_device`, `camera_go_concurrency` *(0.4)* | Review of Level 2A (agent) leaves | nothing | Codex `.toml`; Claude: reviewer session |

Rules:
- Every adapter carries "reuse before building": check existing verification work first and start each report with "Existing work checked:".
- Delegation stays within two concurrent agents (`.codex/config.toml`). Every delegation is logged; when an agent is not used, manual execution is recorded. Agent invocation evidence is never fabricated.
- AI output is a judgement, not a deterministic check: it records model, version, prompt and limits, and never satisfies a requirement for independent human approval (VVR-REQ-034; NEAF-AVH-REQ-020).
- **Result states.** VVR's leaf results (VVR-REQ-002) map onto NEAF's proposed states when those are approved: `PASS` → PASS; `FAIL` → FAIL; `BLOCKED` → BLOCKED; `NOT RUN` → NOT_RUN; `NOT APPLICABLE` → an approved exclusion; a run labelled `INVALID` → INVALIDATED; an infrastructure error → ERROR. The mapping is fixed when D23 pins the NEAF contract version.
- A thin root `CLAUDE.md` and further adapters remain D5. Implementing NEAF adapters is NEAF's work, not VVR's.

## 10. Staged implementation

### 10.1 Goal tree: implement from the leaves up

Set by the VVR lead (2026-12-07). This applies to every level and stage. All verification work is a tree of goals. Work is always done on leaf goals, and a goal higher up is built only once everything under it is complete.

| ID | Rule |
|---|---|
| VVR-GOAL-001 | **A leaf goal is exactly one goal:** one check, with one input (an injector variant at one timing), one expected outcome taken from the contracts, and one recorded result. A leaf that would judge two things is split into two leaves. |
| VVR-GOAL-002 | **The tree.** Leaf checks sit under a check group (a task's features, security or one variant family). Check groups sit under the task module (L2-T01 … T15, L3-T01 … T10). Task modules sit under the chained runs, then the run matrix (1 to 4 cameras, 1 to 1 and 1 to many; at Level 4 as VVR-SCOPE-045), then the phase (A, then B), then the level. The tree, with every goal's ID, parent and state, is kept in the plan and in `verification_state.json`. |
| VVR-GOAL-003 | **Only leaves are worked on.** A goal above the leaves is not implemented, not even partly, while any goal under it is incomplete. |
| VVR-GOAL-004 | **Promotion.** When every goal under a parent is complete, the parent becomes a leaf, and only then can it be implemented: for example, a task module's chain, its matrix run, or the next phase. |
| VVR-GOAL-005 | **Complete means:** the code exists in the verification tree; a separate reviewer has tried to break it (VVR-REQ-011); its negative control makes it fail (VVR-REQ-012); and it has run at the approved baseline on a clean tree, with a recorded result (VVR-REQ-001). The result may be `FAIL`, for example an expected gap. Completeness is about the check, not about the product passing it. A leaf that is `BLOCKED` or `NOT RUN` is not complete. |
| VVR-GOAL-006 | **Supporting parts are built only for a leaf.** An injector, injector variant, hand-off, rig or stand-in is built, or extended, only as far as the leaf being worked on needs it. Nothing is built ahead of a leaf. |
| VVR-GOAL-007 | **Existing work.** A check already built on `test/verification-infra` enters the tree as a leaf with its existing ID kept as an alias. It is complete only after a rerun at the approved baseline, with its earlier independent review on record or repeated. |
| VVR-GOAL-008 | **States** are `NOT STARTED`, `IN PROGRESS` and `COMPLETE` for leaves, plus `WAITING` for a parent with incomplete children. A parent changes from `WAITING` to `NOT STARTED` (now a leaf) automatically when its last child completes. Status reports and the plan view show the tree and these states. |
| VVR-GOAL-009 | **Order among leaves:** leaves whose parents are on the earliest chain go first. Within the same parent, the contract order in the plan applies (CAM-16 first). This rule never lets a higher goal start before its leaves are complete. |
| VVR-GOAL-010 | **Leaves in parallel when load allows.** Several leaves may be worked on at the same time when they are independent (neither needs the other's result; they share no files being written, ports, database or other live state) and the machine has room: at most two workers at once with write scopes that do not overlap, and any limits of the machine running them. Each leaf is still built, reviewed, run and recorded on its own. Parallel work never lets a parent start early. If in doubt, leaves run one after another. |
| VVR-GOAL-012 | **Order of work.** Goals are worked on in this order: Level 0; then Level 2 Phase A in **component waves** (table below): leaves whose earlier module needs the fewest parts first, so each part is fetched once and reused by the leaves after it. Inside a wave, the simplest change first: `IMPORT`, then `SPLIT`, `MERGE`, `EXTEND`. A leaf that draws on several earlier modules belongs to the latest of their waves. `LOCAL` leaves come last, written from the parts already fetched. *(0.3)* `ADOPT` leaves are written as `LOCAL`, in the wave of the parts they use; `ADOPT-R` leaves wait for D16 and are outside the order until then. Ties are broken by the task order table, then features, security, gaps, by number. Then the Level 2 chained runs and run matrix, Level 2 Phase B, and Level 3 the same way. The gates of VVR-GOAL-003 and VVR-MOD-017 still apply; the order only chooses among goals that may start. `tools/state.py goals order` lists the whole queue. (Revised 2026-12-08: first written as task by task along the chains.) |
| VVR-GOAL-011 | **Fetch before writing.** A leaf tagged `IMPORT`, `SPLIT`, `MERGE` or `EXTEND` in section 10.2 is started by fetching the named check and its parts from `test/verification-infra`, never by writing it again. A tag may be corrected by the `contract-mapper` pass, with the reason recorded. |
| VVR-GOAL-013 | *(0.4, FIND-R02, decided by the VVR lead 2026-12-10)* **Execution is not counting.** The execution plan is a dependency graph: a run may start as soon as the parts it needs exist, at any level, including integration and end-to-end runs early in a stage, for fast feedback. Such runs are `exploratory` (VVR-REQ-043) until their node may count. Counting keeps the leaf-first gates (VVR-GOAL-003, 004; VVR-MOD-017, 019; VVR-SCOPE-020, 040). |
| VVR-GOAL-014 | *(0.4)* **Parallel tracks.** Level 2 (platform) and Level 2A (agent) are independent tracks and may proceed in parallel, within VVR-GOAL-010's worker limit. Level 3 counts after Level 2; Level 4 counts after Levels 2A and 3. |

**Component waves** (VVR-GOAL-012). Set by the VVR lead (2026-12-08): the modules that use the same components, or need only simple changes, are targeted first. Each wave adds parts to those already fetched. "Prefix" is the earlier check ID letter the leaf's `From` column names.

| Wave | Earlier module | Prefix | Parts it needs | Level 2 leaves |
|---|---|---|---|---|
| 1 | `media` | M | core; terminator stand-in (in-process: no database, no program, no MediaMTX) | 49 (T10, T11, T12, T13) |
| 2 | `ownership` | O | wave 1 + PostgreSQL rig | 15 (T01, T08, T09, T14) |
| 3 | `platform_flow` | P | wave 2 + media stand | 24, plus 15 merged with `ownership` (T06 to T10, T13, T14) |
| 4 | `device_admin` | D | wave 3 + program rig | 49, plus 13 merged (T01 to T05, T08, T14, T15) |
| 5 | `ownership_gaps` | G | waves 2 and 4 (PostgreSQL, program) | 6 expected gaps (T08, T10, T15) |
| 6 | `LOCAL` | — | written new from the parts fetched in waves 1 to 5 | 65 |

**Task order** (tie-break inside a wave). Level 2 follows its two chains (section 1.1, "The main chains"), subscriber side first because it carries CAM-16, the active contract (VVR-GOAL-009). Inside a chain, a producer comes before its consumers, so a hand-off is defined by its producer before anything seeds it. Level 3 follows the media path, which is its task numbering.

| Order | Task | Name | Why here |
|---|---|---|---|
| 1 | L0-T01 | Factory | Every component is created through it (VVR-MOD-040, 041) |
| 2 | L0-T02 | Runner and phases | Drives every component (VVR-MOD-044) |
| 3 | L0-T03 | Hand-off ports | Carry every hand-off; secrets registered first (VVR-MOD-004, 006) |
| 4 | L0-T04 | Configuration and run matrix | One typed configuration, recorded; matrix points (VVR-MOD-026, 045) |
| 5 | L0-T05 | Timing plan | Every run records its seed and plan from the first run (VVR-MOD-011, 016) |
| 5a | L0-T06 *(0.2, 0.3)* | Evidence integrity | Proves the scoreboard, roll-up and monitor judges refuse bad evidence before any result above them is trusted (VVR-SCOPE-034) |
| 6a | L2A-T01 … L2A-T10 *(0.4)* | The agent, in task order | Parallel track (VVR-GOAL-014); start and configure first, supervision and secrets last |
| 6 | L2-T01 | Start up | Every program-form run starts the platform; brings in the program rig |
| 7 | L2-T06 | Sign in | Head of the subscriber chain; produces H-06 |
| 8 | L2-T08 | Claim and release | Produces H-07 (consumes H-02, seeded until T05) |
| 9 | L2-T07 | Answer queries | Consumes H-06, H-07 |
| 10 | L2-T09 | Decide access | Consumes H-06, H-07; the policy every later task relies on |
| 11 | L2-T10 | Issue a viewing pass | Produces H-08 |
| 12 | L2-T12 | Check a pass | Consumes H-08 through INJ-09 |
| 13 | L2-T13 | Take access away | End of the subscriber chain |
| 14 | L2-T05 | Administer devices | Head of the device chain; produces H-01, H-02 |
| 15 | L2-T02 | Enrol a device | Produces H-03 |
| 16 | L2-T03 | Keep a device session | Produces H-04 |
| 17 | L2-T04 | Send a command | End of the device chain |
| 18 | L2-T11 | Authorize publishing | On no chain; needs only INJ-09 |
| 19 | L2-T14 | Survive outages | Consumes H-06 to H-08 from both chains; produces H-11 |
| 20 | L2-T15 | Keep audit and secrets | Observes the output of every other task |
| 21 | L3-T01 | Run as configured | MediaMTX as shipped, before anything flows through it |
| 22 | L3-T02 | Admit a publisher | Media enters |
| 23 | L3-T03 | Admit a viewer | Media leaves, with a pass |
| 24 | L3-T04 | Refuse other ways in | The bypasses of T02 and T03 |
| 25 | L3-T05 | Deliver to every allowed viewer | Needs T02 and T03 |
| 26 | L3-T06 | Cut a viewer | Needs a viewer that plays |
| 27 | L3-T07 | Fail closed | Callback lost |
| 28 | L3-T08 | Recover after a restart | Platform lost |
| 29 | L3-T09 | Leave nothing behind | End of every run |
| 30 | L3-T10 | Handle publisher loss | Publisher lost |
| 31 | L3-T11 | Cut a publisher on device revoke *(0.2)* | Needs T05 delivery and T06 cutting; revokes the source instead of the viewer |
| 32–40 | L4-T01 … L4-T09 *(0.2, 0.3)* | Level 4 in task order | Isolation first, then identity, transport, media, revoke, commands, faults, lifecycle, cleanup |

The levels in order (for counting; execution may overlap, VVR-GOAL-013): **Level 0** (base) → **Level 2A** (agent), in parallel with → **Level 2** Phase A (waves 1 to 6) → L2 chained runs → L2 run matrix → L2 Phase B (same task order) → **Level 3** Phase A (tasks 21 to 31) → L3 chained runs → L3 run matrix → L3 Phase B → **Level 4** Phase A (tasks 32 to 40) → L4 chained runs → L4 run matrix → L4 Phase B (0.2, 0.3, proposed; matrix and Phase B on the Linux host, VVR-SCOPE-045). Level 1 is the scope, not a set of goals.

### 10.2 Goal tree for Levels 0, 2, 3 and 4, with import tags

Set by the VVR lead (2026-12-07): big goals are divided into leaves now, and each leaf is tagged with what earlier work already does for it, so that work can be brought in from the verification worktree later instead of being redone. Draft until approved. Leaves follow VVR-GOAL-001: one input, one expected outcome. Implementation still waits for approval of this specification.

**Summary.** 284 leaves (19 at Level 0, 234 at Level 2, 31 at Level 3), plus four rows that grow per route or per matrix run. Already done in earlier work, to be fetched: 195 (`IMPORT` 45, `SPLIT` 104, `MERGE` 30, `EXTEND` 16). To be written locally from fetched parts: 69 (`LOCAL`). `NEW`: the 19 Level 0 leaves (the testbench base did not exist). One part is new: the headless viewer for INJ-12. One leaf is `OUT` (to NEX-VV-LOAD-001).

*Revision 0.3 (proposed)* adds 127 leaves for the gaps of section 12, which brings the total to 411: 22 at Level 0 (L0-T06, `NEW`), 33 at Level 2, 10 at Level 3 and 62 at Level 4 (L4-T01-S01 counts as 6, one per network). By tag: `ADOPT` 7 and `ADOPT-R` 70 (8 at Level 2, 62 at Level 4); the rest `LOCAL`, `EXTEND` or `NEW`, of which 5 are expected-to-fail gaps (`G`). Revision 0.2 proposed 129; 0.3 merged Level 4 cases that lower levels already judge (VVR-SCOPE-048), removed L4-T10, made faults that need agent internals `NOT APPLICABLE` (VVR-SCOPE-044), and split leaves that judged two things (VER-R-05). Section 12 maps every gap to its leaves.

*Revision 0.4 (proposed)* adds Level 2A (45 leaves) and the audio and talkback leaves (11 at Level 3), and moves 14 Level 4 leaves whose oracle does not need the whole path to Level 2A (L4-T02-S01 to S06, L4-T03-S01 to S06, L4-T07-R06, R07). Total: 453. Level 4 now has 48.

**Leaf IDs.** `L2-T02-S03` means Level 2, task T02, leaf S03. Letters: `F` feature, `S` security, `G` expected-to-fail gap (VVR-SEC-L2-09), `B` timing, Phase B only (VVR-MOD-017), `R` fault and recovery (Level 4, added in 0.2). A row with a range (for example `S02–S04`) is that many leaves, one per input listed, in order. Column `n` gives the count.

**Tags.**

| Tag | Meaning | What happens later |
|---|---|---|
| `IMPORT` | An existing check on `test/verification-infra` does exactly this leaf | Fetch it from the verification worktree unchanged; keep its ID as an alias; rerun at the approved baseline |
| `SPLIT` | An existing check does this leaf together with others in one check (a table of inputs judged as one result) | Fetch it; record each input as its own leaf result. Test logic stays; only recording changes |
| `MERGE` | Two or more existing checks, in different modules, do the same leaf (often one at the store, one through the API) | Fetch once: the check at the platform's boundary becomes the leaf. The other is kept as supporting evidence, not counted twice |
| `EXTEND` | An existing check does part of this leaf | Fetch it and add the missing input |
| `LOCAL` | No check exists, but the parts it needs exist (rigs, stand-ins, drivers) | Write the check new, in the `vvr/*` worktree, using the fetched parts named |
| `NEW` | Neither the check nor its parts exist | Build the injector or rig part first, as far as this leaf needs (VVR-GOAL-006) |
| `OUT` | Not a Level 2 or 3 leaf | Moved to the stage named |
| `ADOPT` *(0.2, split in 0.3)* | The case is defined in the product's ODM acceptance work (PR #10, PR #11), and the code it tests is on the baseline | Written as `LOCAL` from the case text, alias kept, expected outcome re-derived from the contracts; never waits for D16 |
| `ADOPT-R` *(0.3)* | As `ADOPT`, but the code it tests is only on PR #10 | Recorded `NOT APPLICABLE` (not on baseline) and outside its level's completion set until D16 approves a baseline with that code (VVR-REQ-031, VVR-MOD-019) |

Tags were set by comparing each leaf with the check tables in `test_plan.md` and the last records on `test/verification-infra` (`95225d6`; results at product `c5dc51c`). Confidence: `inferred` from those tables and records. The check code was not re-read line by line for this mapping. A `contract-mapper` pass confirms each `IMPORT`, `SPLIT` and `MERGE` tag before its leaf starts.

**Parts to fetch from the verification worktree** (needed by many leaves; each is imported once, as far as the first leaf that needs it requires). Open review debts travel with the part and are settled when it is fetched:

| Part | Path on `test/verification-infra` | Used by | Review state carried over |
|---|---|---|---|
| Core (record, scoreboard, roll-up) | `verification/core`, `verification/cmd/rollup` | every leaf | S4: last three minor fixes not re-reviewed. Roll-up: fixes after W34 not re-reviewed. `record.go` clean-tree change uncommitted; W41 found its tests weak |
| Program rig (start, environment, login, API, admin, issuer, Vault) | `verification/rigs/program` | T01–T10, T15; INJ-05 to 08, INJ-13 | Reviewed with S8d; some fixes not re-reviewed (W40) |
| PostgreSQL rig (stop, restart, revoke, expire, new camera) | `verification/rigs/postgres` | T08, T09, T14; INJ-01 to 03 | Reviewed with S7 and S8d |
| Media stand (MediaMTX, publishers, viewer) | `verification/rigs/mediamtx` | Level 3; INJ-11, INJ-12 | Reviewed with S6 |
| Terminator stand-in | `verification/modules/media/stubs_test.go` | T10, T12, T13; INJ-10 | S5: last small fix not re-reviewed |
| Modules | `verification/modules/{media,ownership,platform_flow,device_admin,ownership_gaps,media_live}` | the leaves tagged below | `device_admin` checks are not in the last roll-up and must be rolled up when rerun |

**Level 0 leaves** (the testbench base, `verification/uvm/`; unit evidence; VVR-SCOPE-030 to 033). Each leaf is one check recorded under its leaf ID by the package's single recorded test `TestL0` (subtest `TestL0/T01_F01_…`); its control is the `VERIFY_FAULT` named beside it in `uvm/faults_test.go`.

| Leaf | One input → expected outcome | n | Tag | From |
|---|---|---|---|---|
| **T01 factory** | | | | |
| L0-T01-F01 | A registered constructor, no override → the normal component, at its instance path | 1 | NEW | skill `uvm-component` |
| L0-T01-F02 | Type override → every instance of that kind gets the override | 1 | NEW | skill `uvm-component` |
| L0-T01-F03 | Instance override → only that path changes; it wins over a type override | 1 | NEW | skill `uvm-component` |
| L0-T01-F04 | Every creation → kind, path, name and reason recorded, in order | 1 | NEW | skill `uvm-component` |
| L0-T01-F05 | `VERIFY_FAULT` naming a registered fault → it replaces the normal component of its kind, recorded as an override | 1 | NEW | earlier `VERIFY_FAULT` branches (VVR-MOD-042) |
| L0-T01-S01 | A name or fault name registered twice → refused, the first one kept | 1 | NEW | skill `uvm-component` |
| L0-T01-S02 | Unknown name, kind or fault (a misspelt control) → error, nothing created or recorded | 1 | NEW | skill `uvm-component` |
| **T02 runner and phases** | | | | |
| L0-T02-F01 | Components → build, connect, run, check, report, each phase for all before the next; report in reverse; only checkers call the scoreboard | 1 | NEW | skill `uvm-component` |
| L0-T02-F02 | A phase fails → later phases skipped, report runs for every component built | 1 | NEW | skill `uvm-component` |
| L0-T02-F03 | Every component's run returns → the run phase ends, before the deadline | 1 | NEW | skill `uvm-component` |
| L0-T02-S01 | Deadline passes with a component still running → run stopped, error names the deadline and any component that ignores cancellation, report runs, no unbounded wait | 1 | NEW | VVR-SEC-L2-04 |
| **T03 hand-off ports** | | | | |
| L0-T03-F01 | Items published → every subscriber receives each, in publish order | 1 | NEW | skill `uvm-component` |
| L0-T03-S01 | Item on a secret port → all its secrets registered before any subscriber sees it; registration of any of them fails, or the port has no vault → refused, not delivered | 1 | NEW | VVR-MOD-006; core `Run.Secret` |
| **T04 configuration and run matrix** | | | | |
| L0-T04-F01 | Configuration and factory decisions → written as JSON for `record.json`, read back equal and equal to the configuration given; a leaf that is not a goal ID → refused | 1 | NEW | VVR-MOD-045 |
| L0-T04-F02 | 1 to 1 with N = 1 to 4 → N phones, phone i on camera i | 1 | NEW | VVR-MOD-026 |
| L0-T04-F03 | 1 to many with N = 1 to 4 → 4 / 2+2 / 2+1+1 / 1+1+1+1 phones per camera; 8 matrix points in order | 1 | NEW | VVR-MOD-026 |
| L0-T04-S01 | Cameras outside 1 to 4, or an unknown setting → refused | 1 | NEW | VVR-MOD-026 |
| **T05 timing plan** | | | | |
| L0-T05-F01 | Same seed and points, in any order → the same plan; a repeated point → refused | 1 | NEW | VVR-MOD-011, 028 |
| L0-T05-F02 | Phase A → every point "required" at offset 0, seed recorded; unknown point → error; Phase B → refused until built | 1 | NEW | VVR-MOD-016, 017 |
| **T06 evidence integrity** *(0.2, revised in 0.3; VVR-SCOPE-034)*. Each leaf feeds the scoreboard, roll-up or a monitor's judge with one kind of bad input and checks the one verdict. | | | | |
| L0-T06-S01 | Record whose run, source SHA, source fingerprint, test SHA or specification revision differs from the roll-up's → refused, named | 1 | NEW | VVR-REQ-033; corresponds to H3-MUT-008, ODM3-TC-EVID-24 |
| L0-T06-S02 | Record whose checksum does not match, or changed after sealing → refused | 1 | NEW | VVR-REQ-033 |
| L0-T06-S03 | A required leaf missing from the run → its parent is not complete | 1 | NEW | VVR-GOAL-005; corresponds to M18 |
| L0-T06-S04 | A leaf recorded twice in one run → refused | 1 | NEW | VVR-GOAL-005 |
| L0-T06-S05 | Observation stamped outside the run, or out of order on one monitor → leaf not `PASS` | 1 | NEW | VVR-REQ-030 |
| L0-T06-S06 | Self-report with no matching host observation of the same identity → leaf not `PASS` | 1 | NEW | VVR-REQ-020 |
| L0-T06-S07 | State change outside the declared post-state → `FAIL` | 1 | NEW | VVR-REQ-021 |
| L0-T06-S08 | A state class the leaf can affect with neither observation nor probe → `BLOCKED`, class named | 1 | NEW | VVR-REQ-021 |
| L0-T06-S09 | Fault leaf with no independent activation receipt → `BLOCKED` | 1 | NEW | VVR-REQ-023; corresponds to H3-MUT-005 |
| L0-T06-S10 | Mutant whose failure has the wrong signature, or arises before the mapped check → not killed | 1 | NEW | VVR-REQ-027 |
| L0-T06-S11 | Containment self-test fails → the session's mutants `INVALID`, gate `BLOCKED` | 1 | NEW | VVR-REQ-026 |
| L0-T06-S12 | An output class a leaf needs is not searched for secrets → that leaf `BLOCKED` | 1 | NEW | VVR-REQ-025; corresponds to H3-MUT-012 |
| L0-T06-S13 | A sentinel found in evidence → evidence quarantined, not sealed | 1 | NEW | VVR-REQ-025 |
| L0-T06-S14 | Evidence of a lower class or form than the leaf declares → not counted | 1 | NEW | VVR-REQ-022 |
| L0-T06-S15 | Multi-instance leaf whose peer continuity is not in the observed post-state → not `PASS` | 1 | NEW | VVR-REQ-024; corresponds to H3-MUT-007 |
| L0-T06-S16 | Frame judge given a frozen feed (stamps not advancing) → not delivered | 1 | NEW | VVR-REQ-035; corresponds to M17 |
| L0-T06-S17 | Frame judge given two cameras with identical stamps or content → not distinct | 1 | NEW | VVR-REQ-035; corresponds to M19 |
| L0-T06-S18 | Revocation judge given a control disconnect but no media observation after t_revoke → not `PASS` | 1 | NEW | VVR-REQ-035; corresponds to H3-MUT-004 |
| L0-T06-S19 | Command judge given a delivery counted on a device other than the target → `FAIL` | 1 | NEW | VVR-SEC-013; corresponds to H3-MUT-006 |
| L0-T06-S20 | Publish judge given a publisher with no camera-scoped authorization observed → `FAIL` | 1 | NEW | VVR-SEC-011; corresponds to H3-MUT-010, 011 |
| L0-T06-S21 | Two consecutive runs with differing verdicts → node not promoted, roll-up frozen | 1 | NEW | VVR-REQ-029 |
| L0-T06-S22 | Children with `PASS`, `NOT RUN`, `BLOCKED` and `FAIL` → the parent shows the worst, in the order `FAIL`, `BLOCKED`, `NOT RUN`, `PASS` | 1 | NEW | VVR-GOAL-005; corresponds to VI-007 |

**Level 2 leaves.**

| Leaf | One input → expected outcome | n | Tag | From |
|---|---|---|---|---|
| **T01 start** | | | | |
| L2-T01-F01 | Secure profile with full configuration → ready | 1 | SPLIT | D01 |
| L2-T01-S01–S04 | Secure mode without the database / admin token / admin network list / with a session key not 32 bytes → refuses to start | 4 | LOCAL | rigs/program `SetEnv`, `Start` |
| L2-T01-F02–F09 | Each impossible row (claimed without owner, proof kept after claim, empty subscriber, unknown state, short proof, no device credential, duplicate proof, empty audit actor) → database refuses | 8 | SPLIT | O01 |
| L2-T01-F10 | Request before ready → gated; after ready → served | 1 | LOCAL | rigs/program |
| L2-T01-S05–S06 | Admin path on the subscriber listener / admin path without TLS on the device listener → nothing served, no secret, nothing written | 2 | SPLIT | D01 |
| **T02 enrol** | | | | |
| L2-T02-F01 | Valid device credential → one-use connection ticket | 1 | SPLIT | D03 |
| L2-T02-S01 | Wrong credential → 401, no ticket | 1 | SPLIT | D03 |
| L2-T02-S02–S04 | Revoked / expired / pre-rotation credential → 401, no session | 3 | SPLIT | D17 |
| L2-T02-S05–S09 | Plain HTTP / browser Origin / body over 2 KiB / malformed body / over the ticket limit → refused | 5 | LOCAL | rigs/program; INJ-05 |
| L2-T02-S10 | Ticket used just past 60 s (Phase A fixed check, VVR-MOD-018) → refused | 1 | LOCAL | rigs/program |
| L2-T02-B01 | Ticket at seeded offsets around 60 s | 1 | LOCAL | timing plan |
| **T03 connect** | | | | |
| L2-T03-F01 | Connect with a fresh ticket; heartbeat → acknowledged | 1 | SPLIT | D03 |
| L2-T03-F02 | Connected device → reported online; after close → offline, with last-seen time and reason | 1 | LOCAL | rigs/program; INJ-06 |
| L2-T03-S01–S03 | No ticket / used ticket / another device's ticket → refused | 3 | LOCAL | INJ-06 |
| L2-T03-S04 | Second session for the same device → only one session executes commands, online state not false | 1 | LOCAL | INJ-06 |
| L2-T03-S05–S08 | Envelope over 16 KiB / unknown type / malformed / naming another device or camera → rejected, session state unchanged | 4 | LOCAL | INJ-06 |
| L2-T03-S09 | Credential revoked while connected → session closed | 1 | SPLIT | D17 |
| L2-T03-S10 | Credential expires while connected → session closed | 1 | LOCAL | rigs/postgres `ExpireCredential` |
| L2-T03-S11 | No heartbeat just past 45 s (Phase A fixed check) → session closed | 1 | LOCAL | INJ-06 |
| L2-T03-B01–B02 | Heartbeat gap and credential expiry at seeded offsets | 2 | LOCAL | timing plan |
| L2-T03-O01 | 129th device session | 1 | OUT | NEX-VV-LOAD-001 (VVR-MOD-030) |
| **T04 command** | | | | |
| L2-T04-F01 | Owner's command → device stand-in receives exactly one, acknowledgement and result returned | 1 | SPLIT | D13 (before release) |
| L2-T04-S01 | Command after release → refused, none delivered | 1 | SPLIT | D13 (after release) |
| L2-T04-S02–S05 | Command not in the device's allowed list / for another subscriber's camera / another tenant's camera / to a device with no session → refused before dispatch | 4 | LOCAL | D13 control stand-in; INJ-06, INJ-08 |
| L2-T04-S06 | Device never acknowledges → outcome reported as unknown, not success or failure | 1 | LOCAL | D13 control stand-in |
| L2-T04-S07 | Command accepted, then ownership revoked → its true device outcome kept | 1 | LOCAL | D13 control stand-in |
| L2-T04-G01 | Same command delivered twice with one request ID → acted on once (no idempotency key at the baseline) | 1 | LOCAL | D13 control stand-in |
| L2-T04-G02 | Privacy-mode command → not offered (no such command at the baseline) | 1 | LOCAL | — |
| **T05 admin** | | | | |
| L2-T05-F01 | Issue a device credential → 201, not cacheable, only a digest stored, event exact | 1 | IMPORT | D02 |
| L2-T05-F02 | Rotate → new credential works, old refused | 1 | EXTEND | D17 (pre-rotation refusal; add the new-credential check) |
| L2-T05-F03–F04 | Revoke / expire through the admin API → issuance refused, outstanding proof unclaimable | 2 | SPLIT | D09 |
| L2-T05-F05 | Assign tenant, issue claim secret → 32-byte secret once, digest matches, in no column | 1 | IMPORT | D06 |
| L2-T05-F06 | Reissue before claim → old secret refused, new one claims once | 1 | IMPORT | D07 |
| L2-T05-F07 | Secret for a claimed camera → refused, owner unchanged | 1 | MERGE | D08, O14 |
| L2-T05-F08 | Release, reassign to another tenant → old secret and old owner refused, new owner claims | 1 | MERGE | D10, O08 |
| L2-T05-S01–S05 | Claim-secret route with no token / wrong token / subscriber session only / browser Origin / unknown device → refused, nothing written | 5 | SPLIT | D04 |
| L2-T05-S06–S09 | Claim-secret route with no or unknown reason code / bad correlation ID / no tenant / extra field → refused | 4 | SPLIT | D04 |
| L2-T05-S10–S24 | Credential issue, rotate and revoke routes × no token / wrong / truncated token / subscriber session only / browser Origin → 403, nothing written | 15 | SPLIT | D16 |
| L2-T05-S25–S26 | Correct token from outside the network list / with a forwarded-address header → 403 | 2 | SPLIT | D05 |
| L2-T05-S27–S28 | Admin token used on the subscriber API / for a media pass → refused (CAM-16 matrix) | 2 | LOCAL | rigs/program `AdminRequest`, `API` |
| L2-T05-B01 | Time from revoke to device session closed, measured | 1 | EXTEND | D17 |
| **T06 sign-in** | | | | |
| L2-T06-F01 | Login → session and CSRF token | 1 | SPLIT | P01 |
| L2-T06-S01–S03 | API without a session / unmapped user / unknown code → refused | 3 | SPLIT | P01 |
| L2-T06-S04–S06 | Wrong state / wrong nonce / wrong PKCE verifier → refused, no session | 3 | LOCAL | rigs/program `issuer.go` |
| L2-T06-S07–S11 | ID token with bad signature / wrong issuer / wrong audience / expired / not yet valid → refused (VVR-SEC-004) | 5 | LOCAL | rigs/program `issuer.go` |
| L2-T06-S12–S15 | Release with no CSRF / wrong CSRF / no Origin / wrong Origin → refused, nothing changes | 4 | SPLIT | P05 |
| L2-T06-S16 | The same four on every other state-changing route (VVR-SEC-005) | per route | EXTEND | P05 |
| L2-T06-S17 | One subscriber's cookie with another's CSRF token → refused | 1 | LOCAL | rigs/program `Login` |
| L2-T06-F02 | Logout of one of two sessions → only that session's viewer cut | 1 | SPLIT | P07 |
| L2-T06-S18 | Cookie after logout → refused | 1 | SPLIT | P07 |
| L2-T06-S19 | Session just past expiry (Phase A fixed check) → refused | 1 | LOCAL | rigs/program |
| L2-T06-S20 | Failure answers for unknown and known accounts → identical, no camera data | 1 | LOCAL | rigs/program |
| **T07 query** | | | | |
| L2-T07-F01 | Camera list → only own cameras | 1 | MERGE | P03 (API), O11 (store, supporting) |
| L2-T07-F02 | Detail, profiles, capabilities of an own camera → returned | 1 | LOCAL | rigs/program `API` |
| L2-T07-S01 | Every GET camera route × other subscriber's / other tenant's / unknown camera ID → refused, the same answer for all three (VVR-SEC-001) | per route × 3 | LOCAL | rigs/program `API`; INJ-08 |
| L2-T07-S02 | Tenant or subscriber in a header or query → ignored | 1 | LOCAL | INJ-08 |
| **T08 claim** | | | | |
| L2-T08-F01 | Claim by the intended tenant → owner recorded, proof cleared, event exact | 1 | MERGE | P02 (API), O03 (store) |
| L2-T08-S01–S08 | Wrong tenant / tenant in the body / wrong secret / short secret / malformed / another camera's secret / replay / extra fields → same 404, proof not consumed | 8 | MERGE + SPLIT | P02, O04 |
| L2-T08-S09 | 20 concurrent claimants → exactly one winner, one event | 1 | IMPORT | O05 |
| L2-T08-S10–S11 | Claim after the device credential is revoked / expired → refused | 2 | MERGE + SPLIT | O09, D09 |
| L2-T08-F02 | Release by the owner → 204, revoked, event exact | 1 | MERGE | P06 (API), O07 (store) |
| L2-T08-S12–S13 | Release by a non-owner / a same-named subscriber in another tenant → refused, nothing changes | 2 | MERGE + SPLIT | P05, O07 |
| L2-T08-S14 | Provision over a claimed camera, or reuse another camera's proof → refused, owner kept | 1 | MERGE | O14, D08 |
| L2-T08-G01–G03 | Sharing (G2) / transfer (G3) / role returned by authorization (G4) | 3 | EXTEND | G2–G4 record `BLOCKED` today; must record an expected `FAIL` to count as complete (VVR-GOAL-005) |
| **T09 policy** | | | | |
| L2-T09-F01 | Owner → allowed | 1 | SPLIT | O06 |
| L2-T09-S01–S04 | Other subscriber / other tenant / unknown camera / empty fields → denied | 4 | SPLIT | O06 |
| L2-T09-S05 | Database stopped → error, never allowed; works after restart | 1 | MERGE | P08 (API), O12 (store) |
| L2-T09-S06 | Ownership store failing while login works → 503, read refused | 1 | IMPORT | P11 |
| L2-T09-S07 | Ownership removed behind the platform → next read refused | 1 | IMPORT | P12 |
| L2-T09-S08 | Every route and the callback with the policy's dependency failing → refused (VVR-SEC-002) | per route | EXTEND | P11 |
| **T10 pass** | | | | |
| L2-T10-F01 | Authorized create → issued, set lifetime, credential not in the URL | 1 | IMPORT | M01 |
| L2-T10-S01–S03 | Empty principal / tenant / login session → refused | 3 | SPLIT | M02 |
| L2-T10-S04–S06 | Unknown camera / wrong profile / unsupported protocol → refused | 3 | SPLIT | M03 |
| L2-T10-S07–S08 | Catalog fails / request cancelled → refused | 2 | SPLIT | M04 |
| L2-T10-S09–S12 | Before the claim / other subscriber / other tenant / same-named subscriber in another tenant → refused | 4 | SPLIT | P03 |
| L2-T10-F02 | Renew → old credential refused, new one works | 1 | IMPORT | M12 |
| L2-T10-S13–S16 | Renew with no reader / wrong session / wrong tenant / after revoke → refused | 4 | SPLIT | M13 |
| L2-T10-S17 | Another login session stops a viewer → refused, grant stays | 1 | IMPORT | M11 |
| L2-T10-S18 | Stored grant → only the hash, never the bearer | 1 | LOCAL | rigs/postgres; INJ-13 |
| L2-T10-G01 | Grant bound to a role (G5) | 1 | IMPORT | G5 |
| **T11 publish** | | | | |
| L2-T11-F01 | Callback with the right secret, publisher credentials and known path → allowed | 1 | LOCAL | rigs/program; INJ-09 |
| L2-T11-S01–S04 | Wrong callback secret / wrong publisher user / wrong password / unknown path → refused | 4 | LOCAL | INJ-09 |
| L2-T11-S05 | Publish with a subscriber's viewing pass → refused | 1 | EXTEND | M06 (publish action, at the service; add the callback) |
| L2-T11-S06–S10 | Publisher bound to another device / camera / path / protocol / past expiry (CAM-08-FR-001) → refused | 5 | LOCAL | INJ-09 |
| **T12 read** | | | | |
| L2-T12-F01 | Valid pass → allowed, bound to principal, tenant, camera | 1 | IMPORT | M05 |
| L2-T12-S01–S06 | Wrong path / unknown credential / empty credential / publish action / other protocol / bad reader ID → denied | 6 | SPLIT | M06 |
| L2-T12-S07–S08 | Second reader on one grant → denied / same reader again → allowed | 2 | SPLIT | M07 |
| L2-T12-S09–S10 | Callback with no secret / wrong secret → refused | 2 | LOCAL | INJ-09 |
| L2-T12-S11 | The leaves S01–S08 through the HTTP callback, not only the service | 8 | EXTEND | M05–M07; INJ-09 |
| **T13 revoke** | | | | |
| L2-T13-F01 | Revoke by credential → read denied, reader cut | 1 | IMPORT | M09 |
| L2-T13-F02–F06 | Revoke by camera / subscriber and camera / login session / subscriber / single viewer → only matching grants revoked | 5 | IMPORT | M10-camera, -subscriber-camera, -login, -subscriber, -viewer |
| L2-T13-F07 | Lifetime just past (Phase A fixed check) → read denied, grant gone, reader cut | 1 | IMPORT | M08 |
| L2-T13-F08–F09 | Kick fails → error, read denied, reader pending / partial failure → retry clears | 2 | IMPORT | M14, M14-partial |
| L2-T13-F10 | Maintenance after a failed kick → reader cut | 1 | IMPORT | M15 |
| L2-T13-F11 | No terminator configured → revoke errors, read denied | 1 | IMPORT | M16 |
| L2-T13-F12 | After everything is revoked → nothing left, nothing pending | 1 | IMPORT | M18 |
| L2-T13-F13 | Release → viewer cut, old credential refused, other camera unaffected | 1 | MERGE | P06, O07 |
| L2-T13-F14 | Renewed grant revoked / expired → refused | 2 | IMPORT | M12-revoke, M12-expiry |
| L2-T13-B01–B02 | Reads racing a revoke; first read racing a revoke | 2 | IMPORT | M17, M17-first |
| L2-T13-B03 | Time from revoke to viewer cut, measured (no approved bound) | 1 | LOCAL | INJ-10 |
| **T14 recover** | | | | |
| L2-T14-F01 | Ownership survives a new connection pool | 1 | IMPORT | O10 |
| L2-T14-F02–F03 | Database stopped → new session refused / new read refused; both recover after restart | 2 | SPLIT | P08 |
| L2-T14-F04 | Database stopped during claim-secret issuance → refused, no partial row; works after | 1 | IMPORT | D11 |
| L2-T14-F05–F08 | Platform restart → ownership persists / login sessions persist / old viewers cut by reconcile / new session plays | 4 | SPLIT | P09 |
| L2-T14-F09 | Restart with a failing kick → retried every 15 s until cut | 1 | LOCAL | INJ-10 |
| **T15 audit** | | | | |
| L2-T15-F01 | Each event type (provision, claim, release, re-arm, credential issue, rotate, revoke) → every field exact, in order | 7 | MERGE + SPLIT | O02, O13, P10, D02, D15 |
| L2-T15-S01 | Whole-run output searched for every registered secret → none found, capture proven | 1 | IMPORT | D14 |
| L2-T15-S02 | No secret or digest in any database column | 1 | MERGE | O13, D15 |
| L2-T15-S03 | Correlation IDs distinct and non-secret | 1 | SPLIT | D15 |
| L2-T15-S04 | History of one tenant → no other tenant's events | 1 | LOCAL | rigs/postgres |
| L2-T15-S05 | Secret sentinels in encoded and partial forms → none found (INJ-13) | 1 | EXTEND | D14, Vault `FindShapes` |
| L2-T15-G01–G02 | Refused claim or release audited (G1) / refused admin request audited (G6) | 2 | IMPORT | G1, G6 |

**Level 2 leaves added in 0.2, revised in 0.3** (proposed; section 12). Each sits under the task named, after that task's 0.1 leaves. `ADOPT-R` leaves need code that is only on PR #10 and are outside Level 2's completion set until D16 (VVR-MOD-019). A leaf marked "may be a gap" is re-tagged `G` if its first run fails as the contract predicts (VVR-SEC-L2-09).

| Leaf | One input → expected outcome | n | Tag | From |
|---|---|---|---|---|
| **T01 start** | | | | |
| L2-T01-S07 | Lab routes (`/internal/lab/cameras/...`) in a non-development profile → not served | 1 | LOCAL | rigs/program (ARC-R-02) |
| **T02 enrol** | | | | |
| L2-T02-S11 | Device B's valid credential presented with device A's ID → 401, no ticket; A and B unchanged. Distinct from S01: the credential is valid, but bound to another device | 1 | ADOPT | INJ-05; ODM3-TC-ID-05, TR-07; H3-MUT-001 |
| L2-T02-S12 | Valid credential with a camera ID other than the provisioned one → refused, nothing bound | 1 | ADOPT | INJ-05; ODM3-TC-ID-04 |
| L2-T02-S13 | Unknown device ID → refused with the same answer as a wrong credential, nothing created | 1 | ADOPT | INJ-05; ODM3-TC-ID-02 |
| L2-T02-S14 | Credential store failing → bounded retryable refusal; the credential is not marked revoked; the peer's session continues | 1 | ADOPT | INJ-03, INJ-05; ODM3-TC-ID-15 (product test is supporting evidence) |
| L2-T02-S15 | Store restored after S14 → the same valid credential enrols | 1 | ADOPT | INJ-03, INJ-05; ODM3-TC-ID-15 |
| L2-T02-S16 | Signaling credential presented for enrolment → refused | 1 | ADOPT | INJ-05; ODM3-TC-ID-20 |
| L2-T02-S17 | Subscriber cookie or media pass presented for enrolment → refused (VVR-SEC-011) | 1 | LOCAL | INJ-05, INJ-08 |
| **T03 connect** | | | | |
| L2-T03-S12 | Credential rotated while the device is connected → the old session is closed | 1 | EXTEND | D17; ODM3-TC-ID-12 |
| L2-T03-S13 | After S12, the new credential → connects | 1 | EXTEND | D17; ODM3-TC-ID-12 |
| L2-T03-S14 | Session replaced by a new generation with a command pending → the command is not executed on the new session | 1 | ADOPT-R | INJ-06; ODM3-TC-CMD-09; CR-007 |
| L2-T03-S15 | Answer arriving from a retired generation → completes no request | 1 | ADOPT-R | INJ-06; ODM3-TC-CMD-10; CR-007 |
| L2-T03-B03 | Rotation racing reconnect at seeded offsets → only the version committed by the store authenticates | 1 | ADOPT-R | timing plan; ODM3-TC-ID-14 |
| **T04 command** | | | | |
| L2-T04-F02 | Two owners send commands to their two devices at once → each delivered to its own device only | 1 | ADOPT | INJ-06 ×2; ODM3-TC-CMD-12 |
| L2-T04-F03 | Command for a provisioned camera with a live device session → sent to the device, never to the control bridge | 1 | LOCAL | INJ-06, INJ-17 (ARC-R-02) |
| L2-T04-S08 | Credential store failing during command authorization → nothing dispatched; live session kept within the freshness bound (VVR-SEC-012) | 1 | ADOPT-R | INJ-03; ODM3-TC-ID-16; CR-008 |
| L2-T04-S09 | Caller cancelled while the credential lookup is held → cancelled, zero writes, nothing pending afterwards | 1 | ADOPT-R | INJ-03 hold; ODM3-TC-ID-17, CMD-06; CR-001, CR-006 |
| L2-T04-S10 | Caller deadline passes while the lookup is held → deadline error, zero writes, nothing pending afterwards | 1 | ADOPT-R | INJ-03 hold; ODM3-TC-ID-18, CMD-07; CR-002, CR-006 |
| L2-T04-S11 | Device disconnects while the command is written → one terminal outcome, `UNKNOWN` | 1 | ADOPT-R | INJ-06; ODM3-TC-CMD-08; CR-003, CR-004, CR-005 |
| L2-T04-S12 | Device credential revoked with a command pending → one terminal outcome; nothing dispatched after the revoke | 1 | ADOPT-R | INJ-04, INJ-06; ODM3-TC-CMD-11, REV-06; CR-004, CR-008 |
| L2-T04-S13 | Command with a logged-out subscriber session → refused, none delivered | 1 | LOCAL | INJ-08; ODM3-TC-CMD-04 |
| L2-T04-S14 | Command with an expired subscriber session → refused, none delivered | 1 | LOCAL | INJ-08; ODM3-TC-CMD-04 |
| **T07 query** | | | | |
| L2-T07-F03 | Camera list with the ONVIF and lab catalog sources configured, holding cameras of several tenants → only the caller's own cameras | 1 | LOCAL | INJ-18 (ARC-R-02) |
| **T11 publish** | | | | |
| L2-T11-G01 | Publish authorization for a camera whose device credential is revoked → refused (VVR-SEC-009; expected to fail: one shared publisher credential at the baseline) | 1 | LOCAL | INJ-09, INJ-03 |
| L2-T11-S11 | Publish authorization presented with a device enrolment credential → refused (VVR-SEC-011) | 1 | LOCAL | INJ-09; ODM3-TC-ID-19 |
| **T13 revoke** | | | | |
| L2-T13-G01 | Device credential revoked → no publish or read authorization for that camera succeeds after the revoke commits, and its established readers and publisher are ended, as seen by INJ-10; no other camera touched (VVR-SEC-009; expected to fail at the baseline) | 1 | LOCAL | INJ-04, INJ-10; ODM3-TC-REV-A at Level 2 |
| L2-T13-F16 | Viewing pass revoked while the device stays authorized → reader ended, publisher untouched | 1 | LOCAL | INJ-10; ODM3-TC-REV-05 |
| **T14 recover** | | | | |
| L2-T14-S01 | Revoke committed, then the store stopped → the device session refuses new commands once the freshness bound has passed (VVR-SEC-012; may be a gap) | 1 | LOCAL | INJ-03, INJ-04 (SEC-R-05) |
| L2-T14-S02 | Platform restart, then a ticket issued before it → refused | 1 | LOCAL | INJ-02, INJ-05 (SEC-R-12) |
| L2-T14-S03 | Platform restart, then a credential revoked before it → still refused | 1 | LOCAL | INJ-02, INJ-05 (SEC-R-12) |
| L2-T14-S04 | Platform restart, then a credential rotated out before it → still refused | 1 | LOCAL | INJ-02, INJ-05 (SEC-R-12) |
| **T15 audit** | | | | |
| L2-T15-S06 | Sentinels searched in error-path and debug-level output and in the evidence files before sealing → none found (VVR-REQ-025) | 1 | EXTEND | D14, INJ-13; ODM3-TC-EVID-25 |
| L2-T15-S07 | Control-bridge token and ONVIF device passwords → never in responses, logs or stand-in transcripts | 1 | LOCAL | INJ-13, INJ-17, INJ-18 |

**Level 2A leaves** *(0.4, proposed; FIND-R01)*. Program form against INJ-20 to INJ-22 (VVR-SCOPE-054). Each leaf's post-state includes the agent's processes and connections as seen by the host (H-18). Expected outcomes marked "inferred" come from the product's acceptance specification or the agent's code comments, not from contract text, and wait for the `contract-mapper` pass (VVR-REQ-010).

| Leaf | One input → expected outcome | n | Tag | From |
|---|---|---|---|---|
| **T01 start and configure** | | | | |
| L2A-T01-F01 | Complete secure configuration → agent starts and connects to the configured control endpoint over TLS | 1 | LOCAL | INJ-01, INJ-20 |
| L2A-T01-S01 | Plaintext control endpoint in a non-development profile → refuses to start | 1 | LOCAL | INJ-01; CAM-03-FR-001 |
| L2A-T01-S02 | Plaintext signaling endpoint in a non-development profile → refuses to start | 1 | ADOPT-R | INJ-01; M05 |
| L2A-T01-S03 | Insecure-development flag set in a production profile → refuses to start | 1 | LOCAL | INJ-01 |
| L2A-T01-S04 | Provisioning record for a camera other than the process's camera → refuses to start | 1 | ADOPT-R | INJ-01; M13 |
| L2A-T01-S05 | Unknown SDK profile → refuses to start | 1 | ADOPT-R | INJ-01; F07 (configuration part) |
| L2A-T01-S06 | No enrolment credential → refuses to start | 1 | LOCAL | INJ-01 |
| **T02 enrol and connect** | | | | |
| L2A-T02-F01 | Valid enrolment → one ticket used once, session established, heartbeats at the configured interval | 1 | LOCAL | INJ-20 |
| L2A-T02-S01 | Platform returns a ticket for another device → the agent does not connect | 1 | LOCAL | INJ-20; M01 |
| L2A-T02-S02 | Platform returns a ticket for another camera → the agent does not connect | 1 | LOCAL | INJ-20; M01 |
| L2A-T02-S03–S05 | Control endpoint certificate from an untrusted CA / for another host / expired → refuses; no credential sent | 3 | LOCAL | INJ-19, INJ-20; ODM3-TC-TR-01 to 03 |
| L2A-T02-S06 | Control endpoint redirects to plaintext → not followed; no credential sent | 1 | LOCAL | INJ-20 |
| **T03 keep and reconnect** | | | | |
| L2A-T03-F01 | Connection dropped repeatedly → each reconnect delay lies within the configured minimum and maximum, grows, and varies by jitter (CAM-03-FR-002) | 1 | LOCAL | INJ-20 |
| L2A-T03-F02 | Platform silent past the liveness window → the agent reconnects | 1 | LOCAL | INJ-20 |
| L2A-T03-S01 | Terminal refusal (credential revoked) → no further attempt (inferred: ODM-ACC-SEC-002) | 1 | LOCAL | INJ-20; M12; ODM3-TC-ID-11 |
| L2A-T03-S02 | Transient refusal (503) → retries, never sooner than the minimum delay | 1 | LOCAL | INJ-20 |
| L2A-T03-B01 | Drops at seeded offsets → delays stay in bounds | 1 | LOCAL | timing plan |
| **T04 execute commands** | | | | |
| L2A-T04-F01 | Allowed command → executed once; acknowledgement, then result | 1 | LOCAL | INJ-20; CAM-05-FR-001 |
| L2A-T04-S01 | Unknown command type → error result; nothing executed | 1 | LOCAL | INJ-20 |
| L2A-T04-S02 | The same request ID twice → executed at most once (CAM-05-FR-002; may be a gap) | 1 | LOCAL | INJ-20 |
| L2A-T04-S03 | Command naming another camera → refused; nothing executed | 1 | LOCAL | INJ-20 |
| L2A-T04-S04 | Oversize or malformed envelope → rejected; session continues | 1 | LOCAL | INJ-20 |
| L2A-T04-S05 | Handler exceeds the command timeout → failure result, never success | 1 | LOCAL | INJ-20 |
| **T05 signal and publish** | | | | |
| L2A-T05-F01 | Valid signaling credential → the agent publishes; the sink receives advancing stamped frames | 1 | ADOPT-R | INJ-21, INJ-22 |
| L2A-T05-F02 | Signaling connection cut → the agent publishes again within the configured reconnect bound | 1 | ADOPT-R | INJ-21; F04 |
| L2A-T05-S01 | Signaling refused terminally → no further attempt | 1 | ADOPT-R | INJ-21 |
| L2A-T05-S02–S04 | Signaling endpoint certificate from an untrusted CA / for another host / expired → refuses; no media sent (VVR-SEC-010) | 3 | ADOPT-R | INJ-19, INJ-21; SEC-R-08 |
| **T06 drive the SDK** | | | | |
| L2A-T06-F01 | Start-stream command → SDK initialised, encoder started, frames published in order | 1 | ADOPT-R | INJ-20, INJ-21, INJ-22 |
| L2A-T06-F02 | Stop, then start → encoder restarts without an SDK shutdown; frames resume | 1 | ADOPT-R | INJ-20; ODM-ACC-TC-015 |
| L2A-T06-S01 | Video input missing → start fails with an error result; nothing published | 1 | ADOPT-R | INJ-22; F08 |
| **T07 handle encoded media** | | | | |
| L2A-T07-F01 | 1,000 frames published → every access unit released: the agent's resident memory does not grow across the cohort | 1 | ADOPT-R | INJ-22; M11 |
| L2A-T07-S01 | Truncated input file → error result; no partial frame published | 1 | ADOPT-R | INJ-22; F11 |
| L2A-T07-S02 | Frame over the maximum encoded size → rejected; not published | 1 | ADOPT-R | INJ-22; F12, M09 |
| L2A-T07-S03 | Timestamp jump in the input → published timestamps stay monotonic (inferred: FAULTS-003 F13) | 1 | ADOPT-R | INJ-22; F13, H3-MUT-009 |
| **T08 cancel and shut down** | | | | |
| L2A-T08-F01 | SIGTERM → the agent exits within the declared bound and every child process is reaped | 1 | ADOPT-R | INJ-02 (signal); M10, M11 |
| L2A-T08-S01 | Input pipe that never delivers, then a stop command → stop completes within the bound | 1 | ADOPT-R | INJ-22; F09, F10 |
| L2A-T08-S02 | Start and stop commands at once → one final state; no leaked encoder process | 1 | ADOPT-R | INJ-20; F14 |
| L2A-T08-S03 | Stop while the input closes → no leaked process | 1 | ADOPT-R | INJ-20, INJ-22; F15 |
| L2A-T08-S04 | Media-source process killed → error reported; nothing left publishing; the next start works | 1 | ADOPT-R | INJ-02; F06 |
| **T09 supervise** | | | | |
| L2A-T09-S01 | Control client fails terminally → the media client stops within the declared bound (inferred) | 1 | ADOPT-R | INJ-20; M04 |
| **T10 keep secrets** | | | | |
| L2A-T10-S01 | Sentinel enrolment and signaling credentials → in no log line at any level, error message or process argument | 1 | LOCAL | INJ-13 |


**Level 3 leaves** (start only after Level 2 is complete, VVR-SCOPE-020).

| Leaf | One input → expected outcome | n | Tag | From |
|---|---|---|---|---|
| L3-T01-F01 | Server version and shipped configuration → 1.21.1, only RTSP/TCP and WebRTC | 1 | IMPORT | V01 |
| L3-T02-F01, S01–S02 | Publisher with correct credentials → accepted / wrong password / unmapped path → refused | 3 | SPLIT | V02 |
| L3-T03-F01 | Valid pass → browser decodes advancing frames | 1 | IMPORT | V03 |
| L3-T03-S01–S02 | Forged pass / pass used on another camera's path → refused | 2 | SPLIT | V05 |
| L3-T03-S03–S04 | Unassigned / other-tenant subscriber → refused | 2 | SPLIT | V06 |
| L3-T04-S01–S03 | Anonymous WHEP / anonymous RTSP read / anonymous API → refused | 3 | SPLIT | V04 |
| L3-T04-S04 | RTSP read with publisher or subscriber credentials → refused | 1 | LOCAL | rigs/mediamtx |
| L3-T05-F01 | Second reader on one pass refused while the first keeps decoding | 1 | IMPORT | V07 |
| L3-T05-F02 | Owner and a viewer of another camera both decode | 1 | MERGE | P04, D12 (decoding part) |
| L3-T05-F03 | Every matrix run: each allowed phone decodes its camera (VVR-MOD-026) | per run | LOCAL | rigs/mediamtx; INJ-12 headless form is `NEW` |
| L3-T06-F01 | Expired pass → viewer cut, new read refused | 1 | IMPORT | V08 |
| L3-T06-F02–F05 | Revoke by credential / camera / subscriber / closure → viewer cut, reconnect refused, other viewer keeps decoding | 4 | IMPORT | V09, V09-camera, V09-subscriber, V09-closure |
| L3-T06-F06 | Release and logout cut the viewer, other camera plays | 1 | MERGE | D12, P06, P07 (decoding parts) |
| L3-T06-F07 | Kick fails then retried → reader cut in the end | 1 | IMPORT | V12 |
| L3-T06-B01 | Reconnects racing a revoke → none succeeds | 1 | IMPORT | V10 |
| L3-T07-S01 | Callback unreachable → read refused | 1 | IMPORT | V11 |
| L3-T07-S02 | Callback failing (5xx, slow) → refused; restored → admitted | 1 | EXTEND | V11 |
| L3-T08-F01 | Platform restart → old readers cut, old pass refused | 1 | IMPORT | V13 |
| L3-T09-F01 | End of run → no reader sessions left | 1 | IMPORT | V14 |
| L3-T10-F01–F04 | Publisher stops / restarts / second publisher on the same path / pass for the path while unpublished | 4 | LOCAL | rigs/mediamtx publishers; INJ-11 |

**Level 3 leaves added in 0.2, revised in 0.3** (proposed; section 12). INJ-11 writes the source stamp of H-17 into every frame; INJ-12 reads it (VVR-REQ-035).

| Leaf | One input → expected outcome | n | Tag | From |
|---|---|---|---|---|
| L3-T04-S05 | Publish straight to MediaMTX without the platform's authorization → refused, no path or publisher | 1 | LOCAL | rigs/mediamtx; INJ-11; ODM3-TC-TR-10, MED-05 |
| L3-T04-G01 | Publish under another camera's identity with the shared publisher credential → refused (expected to fail at the baseline) | 1 | LOCAL | INJ-11; ODM3-TC-TR-10 |
| L3-T05-F04 | Two cameras, each watched for 60 s → each viewer's stamps advance and belong to its own camera | 1 | LOCAL | INJ-11, INJ-12; ODM3-TC-MED-02 |
| L3-T05-F05 | The same two feeds → their content differs | 1 | LOCAL | INJ-11, INJ-12; ODM3-TC-MED-02 |
| L3-T06-F08 | Viewing pass revoked while the camera keeps publishing → reader cut, publisher stays (one post-state) | 1 | LOCAL | INJ-12; ODM3-TC-REV-05 |
| L3-T11-G01 | Camera A's device credential revoked while A and B publish → A cannot publish again; B's reader and publisher unchanged (expected to fail at the baseline) | 1 | LOCAL | INJ-04, INJ-11, INJ-12; ODM3-TC-REV-A |
| L3-T11-G02 | The same with B revoked, A unaffected | 1 | LOCAL | ODM3-TC-REV-B |
| L3-T11-F01 | A revoked → cut latency for A measured from t_revoke (VVR-REQ-035); judged only once D13 sets a bound | 1 | LOCAL | ODM3-TC-REV-A; ODM-ACC-SEC-003 |
| L3-T11-F02 | B revoked → cut latency for B measured | 1 | LOCAL | ODM3-TC-REV-B |
| L3-T11-B01 | Revoke at seeded offsets around a publisher's reconnect → no reconnect succeeds after t_revoke | 1 | LOCAL | timing plan |

**Level 3 leaves for audio and talkback** *(0.4, proposed; FIND-R09)*. Two-way audio is "a first commercial product requirement" and "a pilot gate unless the product owner explicitly changes that decision" (`00-product-scope.md`, `verified` at `21b147a`). At the baseline talkback runs in a lab program (`cmd/camera-talkback-lab`), not in `cmd/camera-platform`, so these leaves wait for D10 to place the talkback service. Their expected outcomes are CAM-12's. The speaker end at the camera is undecided (OD-22), so delivery to a physical speaker is a gap for Stage 6.

| Leaf | One input → expected outcome | n | Tag | From |
|---|---|---|---|---|
| L3-T05-F06 | Camera profile with an audio track → the viewer receives synchronised audio; per-viewer mute affects only that viewer (CAM-12-FR-001) | 1 | LOCAL | INJ-11 (PCMU), INJ-12 |
| L3-T12-F01 | Owner explicitly starts push-to-talk → audio reaches only the selected camera's sink (CAM-12-FR-002) | 1 | LOCAL | D10; AUD-02A lab path |
| L3-T12-F02 | Ordinary release → microphone samples stop; the talkback session is retained (CAM-12-FR-003) | 1 | LOCAL | D10 |
| L3-T12-F03 | Explicit stop → capture and transport resources ended (CAM-12-FR-003) | 1 | LOCAL | D10 |
| L3-T12-S01 | Non-owner or other-tenant viewer starts talkback → refused | 1 | LOCAL | D10; CAM-12-FR-002, CAM-16-FR-001 |
| L3-T12-S02 | Talkback audio sent to another camera's path → refused | 1 | LOCAL | D10 |
| L3-T12-S03 | Access revoked during talkback → session ended; time to end measured (CAM-12-FR-003; NPR-07 proposed) | 1 | LOCAL | D10 |
| L3-T12-S04 | Talkback session past its expiry → ended (CAM-12-FR-003) | 1 | LOCAL | D10 |
| L3-T12-S05 | Second talker on the same camera while the first holds it → refused (OD-10; may be a gap) | 1 | LOCAL | D10 |
| L3-T12-S06 | Talk duration requested beyond the maximum → capped (OD-24; may be a gap) | 1 | LOCAL | D10 |
| L3-T12-G01 | Delivery to the camera's speaker acknowledged by the device → no device receive path at the baseline (OD-22); expected gap until Stage 6 | 1 | LOCAL | — |


**Level 4 leaves** *(0.2, revised in 0.3; proposed, not for approval until D10, D12, D16 and D19)*. Admitted under VVR-SCOPE-048: only cases whose oracle needs a real agent, the signaling server or a browser. Each leaf declares one post-state that includes its unaffected peer (VVR-REQ-021, 024) and records its timeline (VVR-REQ-030). Deadlines are the adopted case's unless a contract sets one. All are `ADOPT-R`: they need the unified agent on PR #10. "D10" marks leaves that judge the signaling server.

| Leaf | One input → expected outcome | n | Tag | From (alias) |
|---|---|---|---|---|
| **T01 isolate the assembled stack** | | | | |
| L4-T01-S01 | Each of the project's networks → external DNS and direct IP blocked, shared lab simulators unreachable | 6 (one per network) | ADOPT-R | ODM-ACC-TC-001 |
| L4-T01-S02 | Container configuration → no Docker socket mount, no privileged container, no added capability | 1 | ADOPT-R | ODM-ACC-TC-025; VVR-SCOPE-049 |
| L4-T01-S03 | Published ports → every one bound to 127.0.0.1 | 1 | ADOPT-R | ODM-ACC-TC-025 |
| L4-T01-S04 | Credentials per container → agents hold no admin, subscriber, database or MediaMTX credential; monitors hold no device credential | 1 | ADOPT-R | ODM-ACC SPEC-001 §ISO |
| L4-T01-S05 | Process command lines of every container → no secret | 1 | ADOPT-R | ODM-ACC SPEC-001 §ISO |
| L4-T01-S06 | Runtime directories and secret files → modes 0700 and 0600 | 1 | ADOPT-R | ODM-ACC SPEC-001 §ISO |
| L4-T01-S07 | Host trust store after the run → test CA absent; CA private key destroyed | 1 | ADOPT-R | VVR-SCOPE-049 |
| **T02 enrol real agents** (0.4: L4-T02-S01 to S06 moved to Level 2A and Level 2; see section 12.2) | | | | |
| L4-T02-F01 | Two agents enrol with their own claims → each session, credential version and owner binding matches its host-pinned identity | 1 | ADOPT-R | ODM3-TC-ID-01; M13 |
| L4-T02-F02 | A's credential rotated by the admin API while live → agent A reconnects with the new version; B unchanged | 1 | ADOPT-R | ODM3-TC-ID-12 |
| L4-T02-F03 | A's credential expires while live → agent A stops publishing; B unchanged | 1 | ADOPT-R | ODM3-TC-ID-10 |
| L4-T02-S07 | Agent's enrolment credential used as its signaling authorization → refused, no publisher (D10) | 1 | ADOPT-R | ODM3-TC-ID-19; H3-MUT-010 |
| L4-T02-S08 | Agent A's signaling credential used for camera B through WHIP → refused (D10) | 1 | ADOPT-R | ODM-ACC-TC-005 |
| L4-T02-S09 | Valid media token with a wrong enrolment credential → no stream starts (enrolment precedes media; D10) | 1 | ADOPT-R | ODM-ACC-TC-002 |
| L4-T02-B01 | Rotation racing the agent's reconnect at seeded offsets → only the committed version authenticates | 1 | ADOPT-R | ODM3-TC-ID-14 |
| **T03 secure transport at the signaling server** | | | | |
| L4-T03-S07 | Plaintext WS to the signaling server in secure mode → refused (D10) | 1 | ADOPT-R | ODM3-TC-TR-04 at signaling; SEC-R-08 |
| **T04 media end to end** | | | | |
| L4-T04-F01 | Both agents publish and both owners play → each browser decodes its own camera's stamps | 1 | ADOPT-R | ODM3-TC-MED-01 |
| L4-T04-F02 | 60 s of playback → each browser's stamps advance | 1 | ADOPT-R | ODM3-TC-MED-02, ODM-ACC-TC-007 |
| L4-T04-F03 | The same two feeds → their content differs | 1 | ADOPT-R | ODM3-TC-MED-02 |
| L4-T04-S01 | Unauthorized WHIP publish while both feeds play → no publisher; both feeds keep advancing (D10) | 1 | ADOPT-R | ODM3-TC-MED-05 |
| L4-T04-S02–S04 | WHIP publish with missing / invalid / revoked media authorization → refused, no publisher or path (D10) | 3 | ADOPT-R | ODM3-TC-TR-09; H3-MUT-011 |
| **T05 revoke end to end** | | | | |
| L4-T05-S01 | A's device credential revoked while both play → agent A cannot reconnect or restart into a session; B's frames advance (one post-state) | 1 | ADOPT-R | ODM3-TC-REV-A; ODM-ACC-TC-010; F19 |
| L4-T05-S02 | The same with B revoked, A unaffected | 1 | ADOPT-R | ODM3-TC-REV-B; ODM-ACC-TC-011 |
| L4-T05-F01–F02 | A revoked / B revoked → cut latency measured at the browser from t_revoke (VVR-REQ-035; judged per D13) | 2 | ADOPT-R | ODM-ACC-SEC-003; H3-MUT-004 |
| L4-T05-S03 | Logout of A while A plays → A's active reader is disconnected; B unaffected (VVR-SEC-003, CAM-15-FR-002) | 1 | ADOPT-R | ODM3-TC-REV-03 |
| **T06 commands end to end** | | | | |
| L4-T06-F01 | Owner A commands camera A → agent A receives it once and its result returns to A | 1 | ADOPT-R | ODM3-TC-CMD-01 |
| L4-T06-F02 | Independent commands to A and B at once → each agent receives only its own | 1 | ADOPT-R | ODM3-TC-CMD-12; H3-MUT-006 |
| **T07 survive external faults** (each: activation receipt, affected and unaffected ends to the fault's deadline, cleanup; 0.4: R06 and R07 moved to L2A-T08-S04 and L2A-T07-S01) | | | | |
| L4-T07-R01 | Agent A's process killed and restarted → A reconnects with the same identity and A's owner plays again within 120 s | 1 | ADOPT-R | F01; ODM-ACC-TC-013 |
| L4-T07-R02 | Agent A restarted after its credential was revoked → no session | 1 | ADOPT-R | F02 |
| L4-T07-R03 | A's control connection cut → A recovers within 60 s | 1 | ADOPT-R | F03; ODM-ACC-TC-014 |
| L4-T07-R04 | A's signaling connection cut → A's feed recovers within 60 s (D10) | 1 | ADOPT-R | F04 |
| L4-T07-R05 | A's network lost for a while → A recovers within 180 s | 1 | ADOPT-R | F05 |
| L4-T07-R08 | A's owner's browser interrupted → its reader is removed | 1 | ADOPT-R | F17; ODM-ACC-TC-018 |
| **T08 subscriber lifecycle in a browser** | | | | |
| L4-T08-F01 | Two OIDC subscribers in two tenants → each plays only its own camera | 1 | ADOPT-R | ODM-ACC-TC-006 |
| L4-T08-F02 | Two grant renewals → playback continues | 1 | ADOPT-R | ODM-ACC-TC-008 |
| L4-T08-F03 | Five stop and restart rounds → every round plays | 1 | ADOPT-R | ODM-ACC-TC-008 |
| L4-T08-F04 | After each stop → the reader is removed | 1 | ADOPT-R | ODM-ACC-TC-008 |
| L4-T08-F05 | Logout, then a fresh login → plays again | 1 | ADOPT-R | ODM-ACC-TC-012 |
| **T09 leave nothing behind** | | | | |
| L4-T09-F01 | End of run → zero task-owned containers, processes, networks and volumes; the user's own containers untouched | 1 | ADOPT-R | smoke cleanup record; M10, M11 |
| L4-T09-F02 | Cleanup run a second time → succeeds and changes nothing | 1 | ADOPT-R | ODM-ACC-TC-022 |
| L4-T09-F03 | After the agents stop → MediaMTX has no ready publisher and no reader, by host-side connection inventory | 1 | ADOPT-R | H3-CLEANUP-INVENTORY-001; M08 |

**Above the leaves.** Every task's leaves roll up into its check groups (`F`, `S`, `G`, `B`, and `R` at Level 4) and then the task. Then come the chained runs (subscriber side from `platform_flow`, tagged `IMPORT` as a chain once its leaves are complete; device side from `device_admin` D12 and D13, `MERGE`), the 8-run matrix, Phase A, Phase B, and the level (VVR-GOAL-002). None of them is built before its leaves. *(0.3)* At Level 4 the same applies with its own matrix (VVR-SCOPE-045); repeatability (VVR-REQ-029) and the qualification rerun (VVR-REQ-034) are promotion conditions of each phase node, not leaves (VER-R-09).


### 10.3 Stages

Order follows the charter roadmap, with two stated deviations: NEX-VV-API-001 is split from the mutation and fuzz stage because Stage 2 needs only the security-critical part of it first, and CI-001 is named NEX-SEC-CI-001 alongside NEX-SEC-STANDARD-001. Each stage is its own `vvr/<task-id>` branch from the approved baseline, approved separately.

| Stage | Task | Builds on | Indicative effort (charter) |
|---|---|---|---|
| 0 | NEX-VV-AUDIT-001 (draft written, under review) and NEX-SEC-AUDIT-001 (threat model, triage of the audit's section 7.2 candidates) | — | 3–4 days |
| 0b | NEX-VVR-SPEC-001 (this document): review and approval | Stage 0 | 2–3 days |
| 1 | NEX-VV-FRAMEWORK-001: move the existing core, rigs and six modules to the baseline; add VVR-REQ-003, 006, 008; fix the README; rerun and roll up | existing VVR work | 3–5 days (much already built) |
| 2 | NEX-SEC-STANDARD-001 / NEX-SEC-CI-001 (secure engineering policy, minimal security gates; CI only with approval) and NEX-VV-MUTATION-001 / NEX-VV-FUZZ-001: section 5.2. *0.2:* the standard also covers the supply-chain checks the product's acceptance work did not run (dependency and image scans, SBOM, image digests pinned in records; ODM-ACC-TC-025), for the product and for VVR's own tools; the mutation work applies VVR-REQ-026 and 027 and maps M01 to M19 and H3-MUT-001 to 012 to the leaves that must kill them (section 12.3) | Stage 1 | 3–5 days plus 5–9 days |
| 3 | NEX-VV-API-001: contract and API negative suites beyond Stage 2 (no OpenAPI exists; interfaces from `interfaces.json` after it is corrected) | Stage 1 | part of 5–9 days |
| 3a *(0.3)* | NEX-VV-FRAMEWORK-001 continued: Level 2 Phase A and B, then Level 3 (the levels of section 1.1 that need no new host) | Stages 1 and 2 | part of Stages 1 to 3 |
| 3b | NEX-VV-E2E-001 *(0.2, 0.3, proposed)*: Level 4 Phase A at N = 1 and 2 on the Mac; adopts the product's ODM acceptance cases after rebaseline. Level 4 matrix N = 3 and 4 and Phase B move to after Stage 4, on the Linux host | Level 3 complete; D10, D12, D16, D19 decided | to be estimated in its own revision; each run about 15 minutes or more, so Phase A with two runs per node (VVR-REQ-029) and an independent rerun (VVR-REQ-034) is days, not hours |
| 4 | NEX-VV-NET-001 / MEDIA-001: impairment and media measurement (startup, freezes, bitrate, latency) | Linux host | 6–10 days |
| 5 | NEX-VV-LOAD-001 / SOAK-001 / FAULT-001 | Linux host | 9–15 days |
| 6 | NEX-VV-HIL-001 / COMPAT-001 / DR-001 | approved hardware samples and SDK | 11–20 days |
| 7 | NEX-VV-PILOT-001: release qualification with GO / CONDITIONAL GO / NO-GO / BLOCKED | all above | 5–7 days |

**Resources and cost assumptions.**
- Stages 0 to 3: the existing Mac, no spend.
- Stages 4 and 5: the Linux host, size to be measured.
- Stage 6: hardware, programmable power, Wi-Fi control.
- Engineer-days are the charter's indicative figures and exclude remediation and elapsed soak time.

## 11. Specialist reviews and open decisions

Reviews required before approval: architecture or interface (`architecture_api_engineer`), security (`security_reviewer`), verification (`camera_testing_verification`). Disagreements are recorded here.

**Reviews of revision 0.2 (commit `6b29dd9`, 2026-12-10).** Three separate AI reviewer sessions, read-only, each in one role, without the author's context. They are advisory AI reviews, not independent human approval (VVR-REQ-034). Nothing was run.

| Review | Role | Verdict on 0.2 | Findings |
|---|---|---|---|
| Security | `security_reviewer`, `camera_security_privacy` | APPROVE WITH CHANGES; SEC-R-01 must be fixed before D12 | 15 (SEC-R-01 to 15) |
| Verification | `camera_testing_verification` | REJECT as written; revise as 0.3 | 15 (VER-R-01 to 15) |
| Architecture | `architecture_api_engineer`, `camera_architecture_odm` | APPROVE WITH CHANGES; Level 4 stays proposed until ARC-R-01, 03 to 05, 07, 08 are resolved | 9 (ARC-R-01 to 09) |

**Disposition in 0.3.** Section numbers in this table are those of 0.3: section 13 of 0.2 (gap closure) is section 12, and the approval record is section 13. "Applied" means the reviewer's proposed fix, or an equivalent, is in this revision. No finding was rejected.

| Finding | Severity | Disposition |
|---|---|---|
| SEC-R-01 Level 4 isolation controls missing | blocking for D12 | Applied: VVR-SCOPE-049, L4-T01-S02 to S07, §4, §7 |
| SEC-R-02 VVR-SEC-009 traced to product spec, not contracts; L2-T13-F15 states a mechanism | major | Applied: VVR-SEC-009 re-cited, publisher cut marked `inferred`; leaf reworded as L2-T13-G01 |
| SEC-R-03 Revocation leaves cannot fail; stamp is an agent self-report | major | Applied: VVR-REQ-035 defines t_revoke and B; stamps in VVR-supplied media; leaves split into judged (`G`, refusal, peer) and measured (latency) |
| SEC-R-04 Monitors read the system's own APIs; in-memory state unobservable | major | Applied: VVR-REQ-020, 021; Level 4 monitors; L0-T06-S08 |
| SEC-R-05 Store outage keeps stale sessions without bound | major | Applied: VVR-SEC-012 freshness bound; L2-T14-S01 |
| SEC-R-06 Level 4 secrets, browser traces, sentinel hit handling | major | Applied: VVR-REQ-025; INJ-16; L0-T06-S13 |
| SEC-R-07 VVR-SEC-013 conflicts with CAM-05 idempotency model | major | Applied: VVR-SEC-013 rewritten, re-cited, dependent leaves "may be a gap" |
| SEC-R-08 VVR-SEC-010 omits signaling and callback endpoints | major | Applied: VVR-SEC-010 cites CAM-26-FR-002; L4-T03-S04 to S07 (0.4: S04 to S06 are L2A-T05-S02 to S04) |
| SEC-R-09 M12 not killed; no agent backoff leaf | major | Applied: L4-T02-S04; §12.3 (0.4: now L2A-T03-S01) |
| SEC-R-10 VVR-SEC-011 one-directional, uncited | minor | Applied: both directions, citations; L2-T02-S17, L4-T02-S08 |
| SEC-R-11 L4-T05-S03 outcome not judgeable | minor | Applied |
| SEC-R-12 No replay checks across a restart | minor | Applied: L2-T14-S02 to S04 |
| SEC-R-13 Checksums beside the records; "independent" undefined | minor | Applied: VVR-REQ-033, 034 |
| SEC-R-14 Tool crash caused by the product hidden as `INVALID` | minor | Applied: VVR-REQ-036 |
| SEC-R-15 §12.2 incomplete; product code as VVR tools | minor | Applied: §12.2 lists every ODM-ACC-TC; VVR-SCOPE-046 |
| VER-R-01 Evaluator mutants mapped to product leaves | blocking | Applied: VVR-REQ-027 last sentence; L0-T06-S15 to S22; §12.3 "corresponds" |
| VER-R-02 Agent mutants mapped to stand-in leaves | blocking | Applied: L4-T02-S04 to S06; M01 to D20 (0.4: L2A-T03-S01, T01-S02, T09-S01; M01 at L2A-T02-S01) |
| VER-R-03 Gaps and cases without a home; CR mis-mapped | blocking | Applied: §12.1 rows added, CR-* distributed, TC-002, 022, 023 placed |
| VER-R-04 `INVALID` undefined | major | Applied: VVR-REQ-002 |
| VER-R-05 Leaves judging more than one thing | major | Applied: split; one declared post-state per leaf (VVR-REQ-021) |
| VER-R-06 Faults needing agent internals cannot be activated | major | Applied: VVR-SCOPE-044; D19 |
| VER-R-07 No negative controls at Level 4 | major | Applied: VVR-REQ-038 |
| VER-R-08 Gates, matrix and order inconsistent; ADOPT deadlock | major | Applied: VVR-MOD-019, `ADOPT`/`ADOPT-R`, VVR-SCOPE-045, task order, levels line |
| VER-R-09 L4-T10 rows are not leaves | major | Applied: L4-T10 removed; promotion condition |
| VER-R-10 "The cut" undefined | major | Applied: VVR-REQ-035 |
| VER-R-11 Requirements do not fit every level | major | Applied: VVR-REQ-037; VVR-REQ-021, 030 wording |
| VER-R-12 Requirements in L0-T06 scope without leaves | major | Applied: L0-T06-S13 to S22 |
| VER-R-13 Unmeetable on the 8 GiB Mac | major | Applied: VVR-REQ-026 mechanism, §7 per-run limit, D21 |
| VER-R-14 Latest-run rule masks flakiness | minor | Applied: VVR-REQ-029 |
| VER-R-15 Counts, † marks, duplicates, thresholds | minor | Applied: counts restated, † corrected, duplicates removed or justified (L2-T02-S11), REQ-036 threshold per stage |
| ARC-R-01 Signaling server on the path, in no level | blocking for Level 4 | Applied: VVR-SCOPE-040, 041; D10 precondition of D12 |
| ARC-R-02 VVR-SCOPE-015 inaccurate; outbound peers and lab routes uncovered | major | Applied: VVR-SCOPE-015 rewritten; INJ-17, 18; L2-T01-S07, L2-T04-F03, L2-T07-F03, L2-T15-S07 |
| ARC-R-03 `ADOPT` mixes origin and availability; gate deadlock | major | Applied: `ADOPT`/`ADOPT-R`; VVR-REQ-031 rebaseline rule; baseline-failing leaves tagged `G` |
| ARC-R-04 Agent judged yet "not judged"; internal faults | major | Applied: VVR-SCOPE-044 reworded; Level 2 note on the device agent; D19 |
| ARC-R-05 Level 4 duplicates lower levels | major | Applied: VVR-SCOPE-048; Level 4 cut from 92 to 62 leaves |
| ARC-R-06 Missing injectors, hand-offs, COMMAND-RACE input | major | Applied: INJ-04 reused, INJ-19, H-13 to H-17, Inputs row |
| ARC-R-07 Component model lacks process-level form | major | Applied: VVR-MOD-021 assembled form, VVR-MOD-050, 051 |
| ARC-R-08 Stage and resource plan unrealistic | major | Applied: Stages 3a and 3b, VVR-SCOPE-045, §7, D8, D11 |
| ARC-R-09 Structure and consistency | minor | Applied: approval record moved to section 13, ranges and titles updated, duplicate sentence removed |

**Open after 0.3.** A re-review of 0.3 by the same three roles is needed before the VVR lead decides. The applied fixes are the author's reading of each finding; a reviewer may disagree.

**Reconciliation with the NEX-VVR-SPEC-002 prompt (FIND-R01 to R10), in 0.4.** Revisions 0.2 and 0.3 were written from the gap review of section 12, not from the review findings in `docs/vvr/NEX-VVR-SPEC-002-CLAUDE-PROMPT.md` (Rupesh, 2026-12-08). Revision 0.4 dispositions them. The two conflicts were decided by the VVR lead on 2026-12-10 (R01: add an agent level; R02: early exploratory runs, gated counting).

| Finding | Disposition | Where in 0.4 |
|---|---|---|
| FIND-R01 ODM agent as a first-class domain | Addressed | Level 2A (VVR-SCOPE-050 to 055, 45 leaves, INJ-20 to 22); environment tiers E3, E8, E9 in section 4; real SDK and hardware stay Stage 6 (VVR-SCOPE-047). Resolves D19 and D20 |
| FIND-R02 Strict ordering delays integration feedback | Addressed as decided: leaf accounting and gates kept; execution separated from counting | VVR-GOAL-013, 014; VVR-REQ-043. The strict order is kept for counting because a parent result built on incomplete children would hide gaps (VVR-GOAL-003) |
| FIND-R03 Qualification manifests | Addressed | VVR-REQ-039; VVR-REQ-031 applies per manifest entry; audit baseline kept |
| FIND-R04 Latest-run aggregation hides intermittency | Addressed | VVR-REQ-040 (cohorts, history, retries, invalid share); VVR-REQ-029 |
| FIND-R05 Refine security invariants | Addressed in part | Side effects, not status codes: VVR-REQ-021. Revocation measurement: VVR-REQ-035, D13. One-time secret issuance: VVR-SEC-014. Audit failure: VVR-SEC-015, D22. Device and supply chain: VVR-SEC-016. Ownership against sharing and roles: unchanged, because sharing and roles are not built (gaps G2 to G5, D6) |
| FIND-R06 Mutation and fuzz beyond cloud authorization | Addressed | Agent mutants M01, M04, M05, M09 to M13 killed at Level 2A (section 12.3); D2 widened; protocol-specific fuzz oracles in section 5.2; VVR-REQ-042 adjudication |
| FIND-R07 Provider-neutral NEAF contracts | Addressed in part | Section 9 rewritten to NEAF role names, transitional adapters, result-state mapping. NEAF's contracts are proposed and its adapters not implemented, so pinning waits for D23 |
| FIND-R08 No approved targets | Addressed as proposals only | Section 6 table: every target `PROPOSED/TBD` with owner and gate, FIND-R08 figures beside the NPRs; D24 |
| FIND-R09 Two-way audio is a product requirement; resolve D10 | Addressed in part | Confirmed from `00-product-scope.md`; L3-T05-F06 and L3-T12 (11 leaves) from CAM-12. Where the talkback service runs remains D10 |
| FIND-R10 Separate completion from outcome and qualification | Addressed | VVR-REQ-041 |

Not taken from the SPEC-002 prompt: its task branch `vvr/nex-vvr-spec-002` (this work stayed on `vvr/nex-vv-audit-001`), and its separate report `reports/vvr/tasks/NEX-VVR-SPEC-002.md`; this table and section 11 take its place. Its coverage matrix deliverable is `docs/vvr/NEX-VVR-COVERAGE-MATRIX.yaml`, generated and checked by `docs/vvr/tools/spec_matrix.py`. The investigation of earlier intermittent four-subscriber failures it asks for needs the product team's records; it is listed under D8 with the Linux-host regression and is not asserted here.

| ID | Open decision |
|---|---|
| D1 | Location of VVR specifications (`docs/vvr/` proposed) |
| D2 | Approve the critical mutant list (section 5.2) and VVR-REQ-014 |
| D3 | Evidence storage and retention period; whether sanitized run summaries are committed |
| D4 | Whether any Stage 2 suite becomes a CI job (needs product and repository approval; `AGENTS.md` forbids expansion without it) |
| D5 | Claude adapters and a root `CLAUDE.md` (section 9) |
| D6 | The CAM-16 sharing question: record TC-001 and TC-003 as not passing while sharing is absent (current default), or define a reduced pilot case |
| D7 | Who corrects product traceability (FIND-006): product engineering (proposed), with VVR verifying |
| D8 | Linux host for Stages 4 and 5: size and budget. *(0.3)* Also the Level 4 matrix N = 3 and 4, Level 4 Phase B, the four-subscriber regression (ODM-ACC-TC-024) and, if D21 says so, mutation runs |
| D9 | Finding format: how the charter's fields and status flow map onto the `docs/reviews/` schema |
| D10 | Whether `cmd/camera-webrtc-server` and the talkback path are part of the camera platform (Level 2) or remain lab programs. *(0.4, FIND-R09)* Talkback is a pilot requirement (`00-product-scope.md`), so it is in scope either way; D10 now decides only where its service runs and so which level L3-T12 belongs to. *(0.3, ARC-R-01)* The signaling server is the media ingress on the camera flow path and the platform's fallback control target. D10 is now a precondition of D12 and of Level 4 (VVR-SCOPE-040) |
| D11 | Level 2 and 3 maximum size beyond the current 4 cameras and 4 phones (to be planned), and the time budget for Phase A (proposed: within the 1 to 5 minute smoke budget on the current Mac). *(0.3)* Also the Level 4 time budget and its matrix beyond N = 2 |
| D12 | *(0.2)* Adopt Level 4 (section 1.1) and Stage 3b, with the product's ODM acceptance harness as its rig once on the baseline; or keep end-to-end verification with product engineering and have VVR only re-derive and review its cases |
| D13 | *(0.2, 0.3)* The bound B for the device-revocation media cutoff (VVR-REQ-035): adopt the task-scoped 5 s of ODM-ACC-SEC-003, or leave B unset (latency reported, not judged) until NPR-07 or another target is approved. Proposed: leave it unset, and record the 5 s as the product team's limit, not a VVR verdict |
| D14 | *(0.2)* Whether sealed records are also signed (issuer authenticity beyond VVR-REQ-033), and with which key held where |
| D15 | *(0.2)* Whether the platform's use of `internal/camera/signaling` and `internal/camera/virtualcamera` (VVR-SCOPE-015) becomes its own Level 2 task, and whether WHIP publishing in device programs belongs to Level 3 or 4. Linked to D10 |
| D16 | *(0.2)* Rebaseline: when PR #10 (unified ODM agent, mock SDK, supervisor, connectivity changes) is merged, approve a new baseline in a revision of this specification; list the leaves to rerun (VVR-REQ-031) |
| D17 | *(0.2)* The test-only `stateEventObserver` added to `connectivity/server.go` on PR #10 (`c25f815`): raised with the product owner as a note (VVR-REQ-028); VVR does not use it either way |
| D18 | *(0.2)* CI for stacked branches: the product workflow runs only for pull requests to `main`, so PR #11 had no CI run. Whether to change this is the product owner's (root `AGENTS.md`); VVR-REQ-032 applies regardless |
| D19 | *(0.3; proposed resolution in 0.4: VVR-SCOPE-051, 052)* Whether the mock SDK and its fault controls are a test fixture rather than product code. If yes, faults F07 to F10 and F12 to F15 become Level 4 leaves with receipts from those controls; if no, they stay `NOT APPLICABLE` at Level 4 with the agent's developer tests as supporting evidence (proposed) |
| D20 | *(0.3; proposed resolution in 0.4: VVR-SCOPE-053, M01 killed at L2A-T02-S01, S02)* Mutant M01 (the agent's own check of the ticket it receives) can be caught only by an agent facing a platform that returns a wrong ticket, which VVR-SCOPE-042 forbids. Allow one named hostile-platform stand-in for one leaf, or leave M01 to the agent's developer tests (proposed) |
| D21 | *(0.3, VER-R-13)* Where mutation runs: in containers on the Mac meeting VVR-REQ-026, or on the Linux host. The product's containment self-checks failed on the Mac (C1-G09) |
| D22 | *(0.4, FIND-R05)* Behaviour when an audit record cannot be written for a security decision: refuse (fail closed) or allow with a durable fallback (VVR-SEC-015) |
| D23 | *(0.4, FIND-R07)* Which NEAF revision and contract versions (`VerificationResult`, `EvidenceManifest`, result states) VVR pins, once NEAF approves them |
| D24 | *(0.4, FIND-R08)* Approval of each proposed target in section 6, by its owner at its gate |
| D25 | *(0.4)* Whether H.264 becomes a supported codec requirement, beyond the VP8 emulator |

## 12. Gap closure: the product's ODM acceptance work *(added in 0.2, rewritten in 0.3, proposed)*

**Source.** Review of commit `637a53e` ("record harness 003 smoke and qualification gaps", `NEX-ODM-ACCEPTANCE-GAP-MATRIX-003.json`) and the HARNESS-003, 003A and 003A-C1 reports, at `7f04561` (PR #10) and `0388e12` (PR #11), on 2026-12-10, corrected after the reviews of section 11. Confidence: the gap list is `reported` (taken from those documents); scope facts marked `verified` were checked with `git` at the named SHAs; whether a leaf kills a mutant is `inferred` until the mutation stage runs. Nothing was run.

**Rule of this section.** Every gap those documents state as open, every case in their catalogues, and every mutant in their catalogues has a row below, naming what closes it in this specification, or why it is not adopted. A gap, case or mutant with no row is a defect of this specification.

### 12.1 Gap to specification

| Gap (as stated in the source) | Source IDs | Closed in this specification by | Open decision |
|---|---|---|---|
| Canonical credential lifecycle (mismatch, swap, expiry, rotation, revocation) not integrated or run | REV-H2-TEST-001, PARENT-TC-003, PARENT-TC-005, G04, A05, A06, C1-G03 | VVR-SEC-008, 011, 012; L2-T02-S11 to S17, L2-T03-S12, S13, B03; L2-T14-S02 to S04; L4-T02 | D16 |
| Active device revocation in both directions with media cutoff and peer continuity absent | PARENT-TC-010-011, G05, F02, F19 | VVR-SEC-009; VVR-REQ-024, 035; L2-T11-G01, L2-T13-G01; L3-T11; L4-T05-S01, S02, F01, F02; L4-T07-R02 | D13 |
| TLS and WSS negatives not run | PARENT-TC-004, G06 | VVR-SEC-010; L2-T01-S06, L2-T02-S05, L2-T03-S01 to S03 (platform side); L4-T03 (agent side) | D10 |
| Secure commands not end to end; cross-tenant command denial not integrated | PARENT-TC-009, G08, CR-001 to CR-010 | VVR-SEC-013; L2-T04-S02 to S05, F02, F03, S08 to S14; L2-T03-S14, S15; L4-T06 | — |
| Fault cases lack activation, affected and unaffected behaviour, recovery and cleanup; F13 has no test | F01-F19, PARENT-TC-013-018, G07 | VVR-REQ-023, 024; L4-T07 for faults that need the whole path (F01 to F05, F17); *(0.4)* F06 to F15 at Level 2A (L2A-T06-S01, L2A-T07-S01 to S03, L2A-T08-S01 to S04); F16 in L2-T14 and L3-T08; F18 in L3-T06-F01; F19 in L4-T05 | D19 (proposed resolved) |
| Mutants not run | M01-M19, H3-MUT-*, G13, G14, G20, A10, C1-G08 | VVR-REQ-013, 014, 026, 027; section 12.3; Stage 2 | D2, D20, D21 |
| Mutation runs not trustworthy on the host | C1-G09 | VVR-REQ-026; L0-T06-S11 | D21 |
| Repeated qualification and two consecutive cycles never run | G21, latest_execution | VVR-REQ-029 (promotion condition); L0-T06-S21 | — |
| Live acceptance only partial | G12 | Level 4 as a whole (VVR-SCOPE-040 to 049) | D12 |
| Single and four-subscriber regressions not run | PARENT-TC-024 | Carried-over `reported` evidence, rerun on the Linux host | D8 |
| Runtime isolation inspection (ports, mounts, capabilities, users, environment) | PARENT-TC-025 (runtime part) | VVR-SCOPE-049; L4-T01-S02 to S07 | — |
| Dependency and image scans, SBOM not run | PARENT-TC-025 (supply chain) | Stage 2 (NEX-SEC-STANDARD-001); NEX-SEC-AUDIT-001 | — |
| Evaluator negative traversal and run inventory incomplete | PARENT-TC-019-023, C1-G05, C1-G07 | VVR-REQ-012, 038; L0-T06 (the VVR scoreboard and judges, not the product's evaluator) | — |
| Evidence integrity proven by hashes only | C1 review | VVR-REQ-033; L0-T06-S01, S02 | D14 |
| No transition oracle | C1 review | VVR-REQ-021; L0-T06-S07, S08 | — |
| Case results not joined to host observations | C1-G03, C1-G04, A08, SEC-F-003 | VVR-REQ-020; L0-T06-S06 | — |
| Secret canaries not searched on error, debug and artifact paths | C1-G06, ODM3-TC-EVID-25 | VVR-REQ-025; L2-T15-S06, S07; L0-T06-S12, S13 | — |
| Reviews source-only | A12, C1-G11, G16, G17 | VVR-REQ-034 | — |
| Handler-level evidence counted as platform evidence | A07 caveat | VVR-REQ-022; L0-T06-S14 | — |
| No per-event timeline; stale timestamps accepted | 003A, C1 | VVR-REQ-030; L0-T06-S05 | — |
| No two-agent smoke for C1 | C1-G10 | Level 4 Phase A runs (Stage 3b) | D12 |
| CI did not run for PR #11 | C1-G12 | VVR-REQ-032 | D18 |
| Go not installed in the C1 environment | C1 report | VVR-REQ-006 (preflight gives `BLOCKED`) | — |
| Test-only observer in product code | `c25f815` | VVR-REQ-028 | D17 |
| Reports older than the code | review | VVR-REQ-001, 007 | — |
| The product code under test is not on `main` | review (`verified`) | VVR-REQ-031; tags `ADOPT`, `ADOPT-R` | D16 |
| Chromium crash and recovery stall unresolved | 003A residuals | VVR-REQ-036 | — |
| Cleanup must prove zero publishers and readers | H3-CLEANUP-INVENTORY-001 | L4-T09-F03; L3-T09-F01 | — |
| Cleanup must be safe to repeat | ODM-ACC-TC-022 | L4-T09-F02 | — |
| Buffered frames must be told from new ones after a revoke | ODM-ACC-SEC-003 | VVR-REQ-035 | D13 |
| Physical ODM hardware not qualified | G22 | Stage 6; VVR-SCOPE-047 | — |
| Platform's outbound peers and lab routes missing from Level 2 | review, ARC-R-02 (`verified`) | VVR-SCOPE-015; INJ-17, 18 | D15 |
| Signaling server on the flow path in no level | ARC-R-01 | VVR-SCOPE-040, 041 | D10 |

### 12.2 Case to leaf

| Case IDs | Where (VVR-SCOPE-048: Level 4 only when a real end is needed) |
|---|---|
| ODM-ACC-TC-001 | L4-T01-S01 |
| ODM-ACC-TC-002 | L4-T02-S09 |
| ODM-ACC-TC-003 | L2-T02-S02 to S04, S11 to S15; agent side L2A-T03-S01 |
| ODM-ACC-TC-004 | L4-T03; L2-T02-S05, L2-T03-S01 to S03 |
| ODM-ACC-TC-005 | L4-T02-S08 |
| ODM-ACC-TC-006 | L4-T08-F01 |
| ODM-ACC-TC-007 | L4-T04-F02 |
| ODM-ACC-TC-008 | L4-T08-F02 to F04 |
| ODM-ACC-TC-009 | L2-T07-S01, L2-T10-S09 to S12, L2-T04-S03, S04 |
| ODM-ACC-TC-010, 011 | L4-T05-S01, S02, F01, F02 |
| ODM-ACC-TC-012 | L4-T08-F05; L2-T06-S18 |
| ODM-ACC-TC-013 | L4-T07-R01 |
| ODM-ACC-TC-014 | L4-T07-R03 to R05 |
| ODM-ACC-TC-015 | L2A-T06-F02, S01; L2A-T07-S01 to S03; L2A-T08-S01, S04 |
| ODM-ACC-TC-016 | L2A-T08-S02, S03 (F14, F15) |
| ODM-ACC-TC-017 | L2-T14-F05 to F08; L3-T08-F01 |
| ODM-ACC-TC-018 | L4-T07-R08; L3-T06-F01 |
| ODM-ACC-TC-019 to 021, 023 | Not adopted: they test the product's evaluator, mutation runner and CLI. The VVR counterparts are L0-T06, VVR-REQ-026, 027 and the runner |
| ODM-ACC-TC-022 | L4-T09-F01, F02 |
| ODM-ACC-TC-024 | `reported` carry-over; Linux host (D8) |
| ODM-ACC-TC-025 | L4-T01-S02 to S07; Stage 2 for supply chain |
| ODM3-TC-ID-01, 05, 09, 10, 12, 13, 14, 19 | L4-T02-F01, S01, S02, F03, F02, S03, B01, S07 |
| ODM3-TC-ID-02, 04, 05, 15, 20 | L2-T02-S13, S12, S11, S14 and S15, S16 |
| ODM3-TC-ID-03 | L2-T02-S01 |
| ODM3-TC-ID-06 | L2-T08-S07 (claim replay), L2-T03-S02 (ticket replay) |
| ODM3-TC-ID-07 | L2-T02-S08, L2-T03-S07 |
| ODM3-TC-ID-08 | L2-T05-S10 to S24 |
| ODM3-TC-ID-10, 11, 12, 13, 14 | L2-T03-S10, L2-T02-S03, L2-T03-S12 and S13, L2-T02-S04, L2-T03-B03 |
| ODM3-TC-ID-16 to 18 | L2-T04-S08 to S10 |
| ODM3-TC-TR-01 to 03 | L2A-T02-S03 to S05 |
| ODM3-TC-TR-04 | L2-T02-S05 (platform); L4-T03-S07 (signaling) |
| ODM3-TC-TR-05, 06 | L2-T03-S01 |
| ODM3-TC-TR-07, 08 | L2-T02-S11; L2-T02-S02, S03 |
| ODM3-TC-TR-09 | L4-T04-S02 to S04 |
| ODM3-TC-TR-10 | L3-T04-S05, G01 |
| ODM3-TC-MED-01, 02, 05 | L4-T04-F01, F02, F03, S01; L3-T05-F04, F05 |
| ODM3-TC-MED-03, 04 | L2-T12-S01 to S06, L3-T03-S01 to S04; L2-T13-F07 |
| ODM3-TC-REV-A, REV-B | L4-T05-S01, S02, F01, F02; L3-T11; L2-T13-G01, L2-T11-G01 |
| ODM3-TC-REV-03 | L4-T05-S03 |
| ODM3-TC-REV-04 | L2-T08-F02, L2-T13-F13 |
| ODM3-TC-REV-05 | L3-T06-F08, L2-T13-F16 |
| ODM3-TC-REV-06 | L2-T04-S12 |
| ODM3-TC-CMD-01, 12 | L4-T06-F01, F02; L2-T04-F01, F02 |
| ODM3-TC-CMD-02 to 11 | L2-T04-S03 and S04, S02, S13 and S14, S05, S09, S10, S11, L2-T03-S14, S15, L2-T04-S12 |
| CR-001 to CR-009 | CR-001: L2-T04-S09. CR-002: S10. CR-003: S11. CR-004: S11, S12, S06. CR-005: S11, F01. CR-006: S09, S10 (nothing pending afterwards). CR-007: L2-T03-S14, S15. CR-008: L2-T04-S08, S12. CR-009: L2-T04-S06 and the error model of CAM-29-FR-002 |
| CR-010 | A method rule, not a case: VVR-MOD-012 (barriers and recorded rounds, no sleeps) |
| F01 to F19 | 12.1, fault row |
| ODM3-TC-ENV-01 | Runner preflight (VVR-REQ-006) |
| ODM3-TC-EVID-19 to 25 | VVR-REQ-020, 025, 033; L0-T06; L2-T15-S06 |
| ODM3-TC-EVAL-01 to 18, VI-001 to 008, VI-MUT-001 to 008, the 003A readiness and restore mutation catalogues | Not adopted: they test the product's evaluator and runner. VVR's own scoreboard, roll-up and judges are tested by L0-T06 |
| H3-CLEANUP-INVENTORY-001 | L4-T09-F03 |

### 12.3 Mutant to killing leaf

A mutant is killed only by the leaf named, at the gate of its stage (VVR-REQ-014, 027); a mutant killed only at Level 4 is gated by Stage 3b. † marks code that is not on the baseline (wait for D16). "Corresponds" means the product mutant weakens the product's evaluator; VVR builds the same weakening into its own judge, and an L0-T06 leaf kills that (VVR-REQ-027).

| Mutant | Target and behaviour | Killed by |
|---|---|---|
| M01 | Agent's own check of the ticket's device and camera (`connectivity/agent.go`) | L2A-T02-S01, S02 (hostile stand-in, VVR-SCOPE-053) |
| M02 | Credential expiry not checked (`credentials.go`) | L2-T02-S03 |
| M03 | Revocation ignored or active session not closed (`credentials.go`) | L2-T03-S09 |
| M04 † | Supervisor does not stop the media sibling after a terminal failure | L2A-T09-S01 |
| M05 | Agent allows `ws://` outside development (`signaling/agent.go`) | L2A-T01-S02 |
| M06 | Tenant ownership skipped for camera operations (`api/http.go`) | L2-T07-S01 |
| M07 | Absent, wrong-camera, expired or revoked grant accepted (`media/service.go`) | L2-T12-S01 to S06 |
| M08 | WHIP publisher or media-session cleanup skipped (`signaling/whip.go`) | L4-T09-F03 |
| M09 † | Maximum encoded frame size not checked (`video_source.go`) | L2A-T07-S02 |
| M10 † | Encoder not shut down on SDK close (`mock_sdk.go`) | L2A-T08-F01, S02; L4-T09-F01 (leaked encoder process) |
| M11 | Access unit not released or encoder process not reaped (`agent.go`) | L2A-T07-F01, L2A-T08-F01, L4-T09-F01 |
| M12 | Terminal authentication denial retried (`connectivity/agent.go`) | L2A-T03-S01 |
| M13 | Provision-to-process camera identity not matched (`cmd/camera-device-agent`) | L2A-T01-S04, L4-T02-F01 |
| M14 | Grant expiry not enforced | L2-T13-F07 |
| M15 | Grant camera and path binding removed | L2-T12-S01 |
| M16 | Cross-tenant command routing allowed | L2-T04-S04 |
| M17 | Frozen feed taken as advancing (product evaluator) | Corresponds: L0-T06-S16 |
| M18 | Missing evidence aggregates to PASS (product evaluator) | Corresponds: L0-T06-S03 |
| M19 | Identical feeds taken as distinct (product evaluator) | Corresponds: L0-T06-S17 |
| H3-MUT-001 | Credential of the opposite device accepted | L2-T02-S11 |
| H3-MUT-002 | Rotated-out credential accepted | L2-T02-S04 |
| H3-MUT-003 | Product test helper trusts an untrusted CA (test code) | Corresponds: the negative control of L2A-T02-S03 (VVR-REQ-038) |
| H3-MUT-004 | Revocation evaluator accepts control disconnect alone | Corresponds: L0-T06-S18 |
| H3-MUT-005 | Fault evaluator accepts no activation receipt | Corresponds: L0-T06-S09 |
| H3-MUT-006 | Command evaluator ignores target identity or counter | Corresponds: L0-T06-S19 |
| H3-MUT-007 | Peer continuity evaluator skips progression | Corresponds: L0-T06-S15 |
| H3-MUT-008 | Evidence from another run or source accepted | Corresponds: L0-T06-S01 |
| H3-MUT-009 | Source test observer drops the discontinuity marker (test code) | Corresponds: L2A-T07-S03 (F13) |
| H3-MUT-010, 011 | Publication evaluator accepts wrong-type or missing media authorization | Corresponds: L0-T06-S20 |
| H3-MUT-012 | Canary scan skips an output class | Corresponds: L0-T06-S12 |

### 12.4 What this revision does not close

- **The product's behaviour.** Five new leaves are expected to fail at the baseline (`G`): L2-T11-G01, L2-T13-G01, L3-T04-G01, L3-T11-G01 and G02, besides the 0.1 gap leaves. These are product findings (VVR-SEC-L2-10), not gaps in this specification.
- **Decisions D10 to D21.** Until they are taken, Level 4 and the leaves tagged `ADOPT-R` cannot start.
- **Agent internals** (F07 to F10, F12 to F15; M01, M09): closed by Level 2A in 0.4 if D19 and D20 are approved as proposed. Still open: a runtime SDK initialisation error with a valid profile (VVR-SCOPE-052), and anything that needs a real vendor SDK (Stage 6).
- **Network impairment, load, soak and capacity** stay with Stages 4 and 5; **hardware** with Stage 6.
- **Tags are `inferred`.** A `contract-mapper` pass confirms each tag before its leaf starts (VVR-GOAL-011).

## 13. Approval record

| Version | SHA | Approved by | Date | Notes |
|---|---|---|---|---|
| 0.1 | — | — | — | Draft for review |
| 0.2 | — | — | — | Draft for review. Adds VVR-SCOPE-015, 034, 040 to 047 (Level 4), VVR-SEC-008 to 013, VVR-REQ-020 to 036, 129 leaves, D12 to D18 and the gap-closure section (13 in 0.2, 12 in 0.3), from the gap review of the product's ODM acceptance work (2026-12-10). All additions are proposals by the architect; none is set by the VVR lead yet |
| 0.3 | — | — | — | Draft for review. Revises 0.2 after the architecture, security and verification reviews of 2026-12-10 (section 11): disposition of all 39 findings, `ADOPT`/`ADOPT-R` split, Level 4 admission and isolation rules, VVR-SEC-009 to 013 re-cited to contract text, VVR-REQ-020 to 038, the revocation cut defined, 127 leaves (411 in total), D19 to D21, section 12 rewritten. Still proposals; none set by the VVR lead |
| 0.4 | — | — | — | Draft for review. Reconciles FIND-R01 to R10 of the NEX-VVR-SPEC-002 prompt (section 11): Level 2A for the device agent (VVR-SCOPE-050 to 055, INJ-20 to 22, H-18, 45 leaves), 14 Level 4 leaves moved to it, talkback and audio leaves (L3-T12, L3-T05-F06), VVR-GOAL-013, 014, VVR-REQ-039 to 043, VVR-SEC-014 to 016, environment tiers, proposed targets, section 9 aligned to NEAF, protocol fuzz oracles, D22 to D25. 453 leaves. R01 and R02 options chosen by the VVR lead on 2026-12-10; everything else still proposals |
