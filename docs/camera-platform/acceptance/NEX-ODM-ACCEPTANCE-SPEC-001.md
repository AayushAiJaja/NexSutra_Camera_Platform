# NEX-ODM-ACCEPTANCE-SPEC-001

**Version:** 1.1.0  
**Status:** BASELINED for this engineering task after independent specification review  
**Baseline under review:** `934abe2bc1aefe1748c33ef36f9ccab7af365114`  
**Task:** NEX-ODM-ACCEPTANCE-HARNESS-001

## 1. Purpose and scope

Define the executable acceptance contract for two isolated unified camera agents using the mock ODM SDK, the canonical camera platform, MediaMTX, and two independent OIDC subscriber sessions. The acceptance must prove the media seen in each browser originated at the correspondingly enrolled agent. It qualifies only this emulator path. It does not qualify a physical SDK, camera, firmware, embedded target, public WAN, production capacity, or product release.

Requirements are normative for this task. Listed implementation details (Compose overlays, browser probes, runner structure) are candidate mechanisms, not requirements unless explicitly stated below. A failed gate does not authorize changing this specification; a requirement change requires a new reviewed version and explicit approval under repository governance.

## 2. System under test and architecture

System under test is the actual `camera-device-agent` executable in unified mode from the candidate SHA. Each process owns one device enrollment credential, one media-signaling credential, and one mock SDK profile. Device connectivity uses the platform's HTTPS enrollment and WSS connection interfaces. The agent's Pion media peer connects to the canonical camera signaling server; the server relays RTP to MediaMTX using the platform's existing WHIP publishing implementation. Two OIDC subscribers use the existing BFF, ownership APIs, media grants, and browser playback client. PostgreSQL stores the canonical credential, ownership, and BFF session state; Authentik is the isolated OIDC provider.

The host-side runner controls only its uniquely named Compose project and test inputs. No container mounts the Docker socket. Agents receive neither subscriber/administrator identities nor MediaMTX observer/API credentials. Browser clients receive no device credential. Test administration uses the canonical authorized device credential API; ownership is created through canonical ownership APIs. Direct database writes for test setup are prohibited. The mock SDK is the only substituted hardware boundary.

Trust boundaries: (1) host orchestrator ↔ isolated Docker project; (2) device agent ↔ HTTPS/WSS camera platform; (3) platform relay ↔ MediaMTX; (4) subscriber browser ↔ OIDC/BFF/media authorization; (5) tenant A ↔ tenant B. Every connection to the host is loopback-only; internal service traffic is scoped to project networks. External egress is denied and verified before provisioning.

## 3. Identity, ownership, and credential model

There are two distinct device identities (D-A/C-A and D-B/C-B), two short-lived, independently generated enrollment credentials, and two independently generated media-signaling credentials. Enrollment credentials are issued, rotated, expired, and revoked through the canonical authorized administration interface. Media credentials are scoped to a single camera identity and accepted only by the signaling endpoint. Credentials are fresh for each cycle, stored in a private runtime directory with restrictive permissions, redacted from subprocess diagnostics, and destroyed during cleanup. No credential appears in source, evidence, command-line arguments, browser storage, logs, or Git.

Two distinct synthetic OIDC subjects map through the existing server-side identity mapping to separate tenants. Ownership is assigned via the canonical API. A subscriber can discover and play only the camera owned by its trusted tenant mapping. Caller-supplied tenant or camera IDs never confer authority.

## 4. Network topology and infrastructure

Reuse the existing isolated subscriber Compose environment, BFF/browser test client, Authentik blueprint, Postgres, MediaMTX, runtime CA, network ownership checks, egress guards, result writer, and cleanup protocol. Add two agent services and a TLS-capable camera signaling endpoint/override only as required. Reuse existing platform processes and production authorization code. No SIM-01 or VirtualCamera-lab publisher may be attached to either qualified path. MediaMTX observer access is restricted to the host-side observer/test component and must not be available to agents or subscribers.

Expected network roles are: `edge` (browser/BFF/Authentik TLS ingress, loopback published only), `control` (agents to device control/signaling), `media` (platform/MediaMTX/subscriber WebRTC), `persistence` (platform/PostgreSQL), `identity-store` (Authentik/PostgreSQL/Redis), and `orchestrator` (host runner to scoped admin/observer endpoints). Actual network names may follow existing Compose conventions but every non-internal network must pass the runtime egress guard. External DNS/IdP access is not needed; test TLS roots are generated per cycle and trusted only by the test clients/services that need them.

## 5. Dependencies and test data

Use repository-pinned images and locally available images where possible. Pin or record Go, Python, Playwright/browser, PostgreSQL, Authentik, MediaMTX, TLS tool, scanner, and test image versions/digests. Each cycle gets a unique project, isolated volumes/networks, fresh DB state, fresh identities/credentials, unique camera paths, and synthetic media profiles. Agent A and B must produce independently recognizable, changing video (distinct pattern/marker plus changing sequence). Each browser records increasing decoded-frame counters and changing marker content. Source identity, platform session/path, MediaMTX reader, and browser observation are correlated without publishing secrets.

## 6. Requirements

### Functional and identity

- **ODM-ACC-FUNC-001:** Start two independent unified agents and keep their lifecycle/state isolated.
- **ODM-ACC-FUNC-002:** Enroll two distinct devices through canonical APIs and bind each enrollment identity, camera, signaling identity, and media path consistently.
- **ODM-ACC-IDENT-001:** Generate, issue, expire, rotate, and revoke enrollment credentials through the canonical authorized device credential API; never persist plaintext beyond the private cycle runtime. One-use connection tickets are separately observed. Current media-signaling credentials are configured static per-camera tokens; they are not represented as API-issued/revocable credentials by this specification. Their camera scope, identity binding, exchange resistance, and behavior after enrollment revocation must still be tested; inability to enforce the required revocation relationship is a security blocker, not a harness pass.
- **ODM-ACC-IDENT-002:** Reject invalid, expired, revoked, replayed, swapped, misbound, wrong-device, wrong-camera, or credential-type-substituted credentials without creating an authenticated session or publisher.
- **ODM-ACC-IDENT-003:** Require successful canonical enrollment before agent media becomes publish-ready; prove each credential cannot impersonate the other agent.
- **ODM-ACC-IDENT-004:** Enforce verified TLS for HTTPS/WSS and reject untrusted certificates, plain transport outside explicit development mode, missing authorization, and invalid signaling tokens.
- **ODM-ACC-IDENT-005:** Two real OIDC browser flows create separate BFF sessions and resolve to the intended trusted principal and tenant.
- **ODM-ACC-IDENT-006:** Canonical ownership APIs assign C-A to tenant A and C-B to tenant B; listing and actions derive authority from server-side tenant identity.

### Security and media

- **ODM-ACC-SEC-001:** Cross-tenant discovery, playback grant, WHEP read, control command, and direct media bypass are denied; denial does not reveal another tenant's camera existence beyond contract behavior.
- **ODM-ACC-SEC-002:** Revoke either device credential via the authorized API while both agents stream; its connectivity session and publication become unusable while the unaffected device continues.
- **ODM-ACC-SEC-003:** After the canonical revoke operation returns success, no newly generated frame from the revoked device may be decoded after 5 seconds. This is a task-scoped engineering acceptance limit, informed by proposed NPR-07; NPR-07 remains unapproved and this limit is not a platform/production SLA. Buffered pre-revocation frames are distinguished by source sequence/timestamp. Reports must retain that distinction.
- **ODM-ACC-SEC-004:** The revoked credential cannot reconnect, including after process restart; enrollment and media credentials cannot be exchanged or misbound. Repeat revocation with A/B roles reversed.
- **ODM-ACC-SEC-005:** Logout revokes active subscriber playback grants; expired/revoked grants cannot renew or establish playback; a fresh OIDC login can recover authorized playback.
- **ODM-ACC-MEDIA-001:** Two distinct VP8 feeds originate in their respective unified agent processes, pass through canonical signaling/relay and MediaMTX, and decode concurrently in their authorized subscriber browsers.
- **ODM-ACC-MEDIA-002:** Each browser decodes at least 60 seconds of advancing video, with increasing decoded-frame counts and changing, camera-specific marker content. HTTP success, WHEP connected state, static frame, or publisher registration alone is insufficient.
- **ODM-ACC-MEDIA-003:** Each subscriber completes at least two successful grant renewals and five viewer stop/restart rounds; each stop removes its reader and restarted playback remains bound to the correct camera.

### Reliability, isolation, observability, evidence, cleanup

- **ODM-ACC-REL-001:** Agent process stop/restart and platform restart recover only authorized sessions and preserve correct device/path identity.
- **ODM-ACC-REL-002:** Inject control disconnect, signaling disconnect, network interruption, source process exit, SDK init/start failure, blocked read, cancellation, truncated/invalid IVF, invalid frame size, timestamp discontinuity, concurrent start/stop, and concurrent cancel/close. Each has bounded fail-closed behavior, diagnostics, no retry storm, and no effect on the unaffected agent/subscriber.
- **ODM-ACC-REL-003:** Expired playback authorization and active revocation terminate or deny access; browser interruption recovers only through valid authorization.
- **ODM-ACC-ISO-001:** Unique project, networks, volumes, identities, paths, and credentials per cycle; no shared SIM-01 dependency, public binding, Docker socket mount, host/production access, unrelated-workload access, or unapproved egress.
- **ODM-ACC-ISO-002:** All six existing project egress checks, plus any new non-internal network, pass before sensitive provisioning.
- **ODM-ACC-OBS-001:** Browser crashes, process disconnects, pending API requests, grant issuance/expiry, WHEP, decoded frames, agent identity, source identity, MediaMTX publishers/readers, revocation timestamps, container exit/OOM, resource consumption, clock discontinuity, and cleanup are observable with bounded deadlines and actionable diagnostics.
- **ODM-ACC-EVID-001:** Machine-readable, sanitized per-cycle evidence records spec version, requirement/case IDs, candidate SHA/source fingerprint, environment/image versions, timestamps/durations, expected/observed status, diagnostics, media/revocation observations, resource use, cleanup, and SHA-256 artifact hashes. Missing required evidence cannot yield PASS.
- **ODM-ACC-CLEAN-001:** Teardown removes only verified task-owned processes, containers, networks, volumes, temporary credentials, and files; zero unexplained publishers/readers/processes/resources remain. Cleanup-only mode is idempotent and project-scoped.
- **ODM-ACC-VVR-001:** CLI supports `preflight`, `run`, `scenario`, `security-negative`, `fault`, `mutate`, `export-evidence`, and `cleanup` operations with machine-readable output; scenarios/provisioning/orchestration/evidence/evaluation/cleanup are separate interfaces for later VVR consumption.

### Mutation and harness self-verification

- **ODM-ACC-MUT-001:** A deterministic, auditable, disposable-copy mutation run challenges identity matching, expiry, revocation, cancellation, TLS policy, tenant authorization, playback authorization, media cleanup, invalid frame-size rejection, encoder shutdown, resource release, terminal auth failure, and agent-camera binding. Every valid, non-equivalent security-critical mutation is killed by its mapped check; compilation or infrastructure failure is not counted as a kill.
- **ODM-ACC-MUT-002:** Controlled harness-negative runs (same feed, frozen feed, wrong identity, cross-tenant allow, ineffective revoke, leaked reader/container/process, missing required evidence) all fail closed and never emit overall PASS.

## 7. Requirement-to-case traceability

Each case below is an executable case. “Failure” means the expected predicate is false, required observation is absent, a secret leaks, an unrelated resource changes, or the case exceeds its deadline. Evidence is sanitized structured JSON plus required correlated platform/browser observations. Common prerequisite: isolated preflight PASS, exact candidate SHA, unique project, clock/suspension monitoring active, and no production credentials/data.

| Case | Requirement IDs | Preconditions and execution | Expected result / failure predicate | Timeout | Required evidence |
| --- | --- | --- | --- | --- | --- |
| ODM-ACC-TC-001 preflight | ISO-001/002, OBS-001, CLEAN-001 | Check host/Docker/image/resources, project ownership, socket/ports, all network egress guards; no services provisioned yet. | PASS only when all checks pass and no unrelated resource is touched; otherwise BLOCKED/FAIL. | 180 s | Environment fingerprint, network probe matrix, resource snapshot. |
| ODM-ACC-TC-002 enrollment ordering | FUNC-001/002, IDENT-001/003 | Issue a valid enrollment credential and complete canonical camera ownership claim first. Start the camera agent with a valid per-camera media token but a wrong enrollment credential. Observe for the bounded signaling interval, record whether a media signaling session exists, and **always** have the authenticated owner issue canonical `start_stream` whether or not signaling appeared. Observe command result, MediaMTX publisher, and browser frames. Stop that process, then start it with the valid enrollment credential and repeat the command. | With invalid enrollment, the owner command cannot produce a publisher or decoded frame even though the media token is valid; absence of signaling does not skip the command attempt. With valid enrollment, the device session is established before publisher-ready and media is authorized. If the invalid-enrollment process publishes, fail as a security defect. | 150 s | Ordered monotonic enrollment/signaling/command/publisher/frame events, API outcomes, redacted identity IDs, process IDs. |
| ODM-ACC-TC-003 credential lifecycle and negatives | IDENT-001/002/003, SEC-004 | Test invalid, expired, revoked, replayed, swapped enrollment/media, wrong device/camera, and credential-type substitution. For enrollment rotation, authenticate with current credential, rotate through authorized API, verify the old active connection is terminated, deny reconnect with the old credential, and accept reconnect using only the new credential. After canonical enrollment revoke, restart the agent while its old media token remains configured and issue canonical owner `start_stream`. | Invalid credentials are denied; rotation closes the old session and invalidates the old credential; new credential works; revoked enrollment never yields a publisher or decoded frames, including process restart. If a valid static media token still publishes after failed/revoked enrollment, record a security defect and fail this gate. | 210 s | Status/error classes, session/publisher/frame counts, rotation/revoke event times, restart result, no secret values. |
| ODM-ACC-TC-004 TLS/WSS | IDENT-004 | Repeat device HTTPS/WSS with trusted test CA, then untrusted CA, invalid/missing auth, and forbidden insecure config. | Trusted transport succeeds; all invalid transport/auth cases fail closed without publication. | 60 s | TLS peer/cert fingerprints, handshake and denial telemetry. |
| ODM-ACC-TC-005 signaling identity isolation | IDENT-002/003, SEC-004 | Swap only A/B signaling credential or camera binding; replay ticket and wrong identity. | No cross-device session; neither agent can use other's path/token. | 60 s | Signaling auth result, mapped path, rejected-session evidence. |
| ODM-ACC-TC-006 OIDC and ownership | IDENT-005/006, SEC-001 | Fresh browser contexts perform Authentik OIDC; assign cameras via canonical ownership API; discover each camera. | Correct subject/tenant and one owned camera each; other tenant camera absent/denied. | 180 s | Redacted subject/tenant IDs, API status and ownership audit IDs. |
| ODM-ACC-TC-007 dual media decode | MEDIA-001/002, OBS-001 | Start both agent-originated streams; play each via protected subscriber session concurrently and observe source/reader/browser. | Correct distinct VP8 marker per subscriber; >=60 seconds advancing decoded frames each; identity/path correlation holds. | 150 s | SDP codec summary, source marker and sequence, decoded frame counters, reader/publisher IDs. |
| ODM-ACC-TC-008 grant lifecycle | MEDIA-003, SEC-005 | For both sessions renew twice, then perform five stop/restart rounds; inspect reader cleanup each stop. | Renewals succeed while authorized; stop reaches zero owned reader; each restart plays correct feed. | 240 s | Grant IDs redacted, expiry/renewal times, WHEP events, reader counts. |
| ODM-ACC-TC-009 subscriber authorization negatives | SEC-001 | Attempt cross-tenant discovery, grant, WHEP/direct path, and control command. | All denied; no media/control side effect and no actionable existence leakage. | 60 s | HTTP/status classes, policy decisions, before/after reader and command counters. |
| ODM-ACC-TC-010 device revoke A | SEC-002/003/004, OBS-001 | With both feeds active, revoke A through authorized API; measure control disconnect and last newly generated/decoded A frame; reconnect and restart A. | A connectivity and publication terminate; no new A frame after 5s; A cannot reconnect; B continues. | 90 s | Revoke accepted timestamp, frame sequence/times, session close, reconnect denial, B frame continuity. |
| ODM-ACC-TC-011 device revoke B | SEC-002/003/004, OBS-001 | In a separate fresh project with new credentials (or after authorized rotation has reactivated both identities), verify both agents and feeds are active, then revoke B through the canonical API. Observe B's control disconnect and last newly generated/decoded frame; attempt reconnect and process restart. | B publication ends within the same 5-second task-scoped bound; B cannot reconnect; A continues advancing throughout. The pre-revoke dual-active state is mandatory. | 120 s | Setup proof of both active feeds, revoke/frame timing, B denial/restart result, A frame continuity, project and credential version IDs (no secrets). |
| ODM-ACC-TC-012 logout and relogin | SEC-005 | Logout each subscriber during active playback; attempt grant renewal/replay; perform fresh OIDC login and authorized playback. | Old grants denied and readers removed; fresh login recovers owned camera only. | 120 s | Logout response, old grant denial, reader count, new subject/session correlation. |
| ODM-ACC-TC-013 agent stop/restart | REL-001 | Stop/restart each agent process independently while both feeds play. | Only target feed interrupts; identity/path retained; authorized recovery within 60s; no duplicate publisher. | 120 s | Exit/restart events, session IDs, path/source identity, resource counts. |
| ODM-ACC-TC-014 control/network faults | REL-002/OBS-001 | Execute subcases F03 control disconnect, F04 signaling disconnect, F05 temporary agent-network loss. Restore the fault once after capture. | Each subcase has its own status; bounded detection/recovery; no retry storm; unaffected camera remains advancing; no auth bypass. | 180 s per subcase | Fault ID/start/end, retry/backoff, frames and sessions for both cameras, bounded error. |
| ODM-ACC-TC-015 source/SDK faults | REL-002 | Execute subcases F06 source process exit, F07 SDK initialization failure, F08 encoder startup failure, F09 blocked read, F10 cancellation of blocked read, F11 truncated/invalid IVF, F12 invalid frame size, F13 timestamp discontinuity. | Each subcase recorded separately; failure surfaced; cancellation/cleanup bounded; malformed media never emitted; restart only per policy. | 60 s per subcase except F09/F10 15 s | Fault ID, SDK/source event, process tree, error class, emitted-frame count, released-buffer count. |
| ODM-ACC-TC-016 concurrent lifecycle | REL-002 | Execute subcases F14 concurrent start/stop and F15 concurrent cancellation/source closure under race-enabled component harness. | No deadlock/race/leak; bounded completion and stable final state. | 30 s per subcase | Fault ID, race output, goroutine/process counts, state trace. |
| ODM-ACC-TC-017 platform restart | REL-001/003 | Execute F16: restart only task-owned platform services while agents/subscribers active. | Restart is visible; agents/subscribers recover only through fresh valid auth; no stale grants/publishers. | 180 s | service exit/restart, ticket/grant state, reader/publisher timeline. |
| ODM-ACC-TC-018 browser interruption/expiry | REL-003, MEDIA-003 | Execute F17 browser interruption and F18 expired grant renewal/playback. | Expired grant denied; cleanup completes; user can recover only via live authorized session. | 120 s per subcase | Fault ID, browser lifecycle, expiry timestamps, denial, reader count. |
| ODM-ACC-TC-019 evidence self-check | EVID-001, MUT-002 | Remove one required observation in a disposable result; submit incomplete result. | Evaluator returns FAIL/BLOCKED, never PASS. | 30 s | Input mutation ID, evaluator status, missing-field diagnostics. |
| ODM-ACC-TC-020 harness negatives | MUT-002 | Inject same/frozen feed, wrong identity, cross-tenant allow, ineffective revoke, leaked reader/process/container, and missing evidence at the same orchestration/observation/evaluator boundaries used by live cases. Controlled test adapters may supply the failure at an approved boundary, but must traverse the actual case orchestration and aggregate evaluator. | Every injected bad condition is detected at case level and aggregate status is not PASS. A fake observation not consumed by live evaluator code is insufficient. | 180 s | Injection ID, boundary, evidence input hash, expected failure predicate, case result and aggregate evaluator result. |
| ODM-ACC-TC-021 mutations | MUT-001 | Apply each listed mutation in a disposable copy and run mapped test(s). | Every valid non-equivalent security mutation is killed; infrastructure/compile failures classified separately. | 15 min total | Per-mutant diff hash, test command, result/classification, score denominator. |
| ODM-ACC-TC-022 resource/cleanup | ISO-001, CLEAN-001, OBS-001 | Capture resource baseline; perform project cleanup, then cleanup-only again. | No task project resources/files/secrets remain; second cleanup is safe/idempotent; unrelated baseline unchanged. | 180 s | before/after resource IDs, cleanup actions, secret-path existence checks. |
| ODM-ACC-TC-023 VVR CLI/schema | VVR-001, EVID-001 | Invoke each documented CLI mode with valid and invalid arguments; validate JSON schema and exit status. | Modes are bounded, machine-readable, and errors do not yield success. | 120 s | CLI argv without secrets, exit code, schema validation result. |
| ODM-ACC-TC-024 subscriber regression | FUNC-002, SEC-001/005, CLEAN-001 | Run canonical standalone single-subscriber suite; then four-subscriber suite per existing contract. | Existing security gates pass; no regression or leftover resources. | Existing approved runner bounds | Sanitized source-matched result artifacts and hashes. |
| ODM-ACC-TC-025 runtime security | ISO-001, EVID-001 | Inspect Compose ports, networks, mounts, capabilities, users, environment redaction, and image/software inventories; run scans. | Loopback-only exposures, no socket/privilege/secret leaks, no unresolved blocking finding; unavailable scanners recorded NOT RUN. | 10 min | Sanitized Compose config, SBOM, scanner name/version, image/source digest, scan summary, and raw sanitized output digest. Artifact hashes are exported in a separate manifest to avoid self-referential hashing. |

## 8. Functional execution procedure

1. `preflight`: verify repository SHA/source fingerprint, required tools/images, architecture, Docker allocation and available disk, ports, host clock/uptime/sleep assertion, active workloads, no shared/production targets, and owned-resource baseline. Run network egress probes on each project network before issuing credentials. No sensitive service starts if this gate fails.
2. `run`: generate a unique project and runtime directory; create a private test CA; start isolated services; wait on bounded health/readiness endpoints; create two camera/device records and ownership through canonical APIs; create fresh credentials; start agents; verify authenticated status and distinct publishing identities.
3. Execute cases TC-002 through TC-018 in order, preserving failed and invalidated results. A case prerequisite failure blocks dependents; it cannot become a skipped pass.
4. Execute TC-001 through TC-018 and TC-022 in each of two consecutive fresh isolated projects. Every cycle uses a different project, new identities, newly issued credentials, new paths, and empty volumes. Each includes both revocation directions; TC-011 restores/reissues both identities and proves both feeds active before revoking B. Fault IDs F03–F18 are individually required per cycle where they are live-cycle behaviors; component-only SDK/source concurrency faults F07–F15 may use the controlled component harness but must be run independently for each cycle's source SHA. Any missing mandatory case invalidates that cycle. Any implementation change invalidates both results; any failed cycle is retained and requires investigation before a bounded restart.
5. Execute TC-019 through TC-021 and TC-023 through TC-025. Run the existing canonical single- and four-subscriber regressions sequentially with ODM acceptance due resource contention.
6. Export sanitized JSON and artifact hashes to an approved CI artifact or repository-approved report evidence directory. `cleanup` destroys only enumerated project-owned resources and private runtime data; cleanup is independently verified.

## 9. Credential and execution safety

The runner must avoid unrestricted shell tracing. Secret-bearing subprocess arguments are prohibited; use protected env files or stdin and redact diagnostics. Runtime directories are mode 0700 and secret files mode 0600. Each project uses new random values and fresh volumes. TLS client verification is mandatory. No service is host-published except loopback-only subscriber/Auth/observer endpoints needed by the host browser/runner; production and public endpoints are prohibited. Containers run non-root where supported, with read-only filesystems/capability drops/resource limits evaluated. Docker socket is never mounted. Egress is deny-by-default and verified at runtime. Cleanup refuses ambiguous ownership and never runs global prune.

## 10. Fault injection and mutation protocol

Fault injection is restricted to mock SDK, test agent processes, project-scoped connections, browser contexts, and Compose services owned by the current project. Every injected fault is named, reproducible, time-bounded, recorded before and after, and followed by a leak/identity/isolation check. No host-wide or unrelated workload faults are permitted.

Mutation testing uses disposable source copies/worktrees and a deterministic manifest. Required mutants have a fixed map before execution:

| Mutant | Source location and behavior changed | Requirement | Detector and expected signature |
| --- | --- | --- | --- |
| M01 | `internal/camera/connectivity/agent.go`: remove enrollment ticket device/camera match | IDENT-002/003 | `TestEnrollmentAndAuthenticatedCommandCorrelation` plus TC-005 rejects wrong identity; assertion reports invalid ticket / no authenticated session. |
| M02 | `internal/camera/connectivity/credentials.go`: bypass expiry check | IDENT-002 | Credential expiry component test and TC-003 must observe unauthorized enrollment rejection. |
| M03 | `internal/camera/connectivity/credentials.go`: ignore revoked record or skip session invalidation | SEC-002/004 | Credential revoke integration test and TC-010/011 must observe session closed and reconnect denied. |
| M04 | `internal/camera/deviceagent/supervisor.go`: remove sibling cancellation | SEC-002/REL-002 | Supervisor test and TC-010 must observe publisher remains active, causing intended assertion failure. |
| M05 | `internal/camera/signaling/agent.go`: allow plain WS outside explicit development | IDENT-004 | Config security unit test and TC-004 must accept invalid config (test failure signature). |
| M06 | `internal/camera/ownership` or API authorization path: skip tenant check | SEC-001 | Ownership API integration test and TC-009 must observe cross-tenant response/side effect. |
| M07 | `internal/camera/media` grant authorization: accept absent/wrong grant | SEC-001/005 | Media authorization test and TC-009 must observe unauthorized read. |
| M08 | `internal/camera/signaling/whip.go`: bypass publication cleanup | MEDIA-003/CLEAN-001 | WHIP lifecycle test and TC-008/022 observe publisher/path/resource retained. |
| M09 | `internal/camera/signaling/video_source.go`: remove frame-size limit | REL-002 | IVF malformed-frame test and TC-015 observe invalid access unit emitted or unchecked allocation. |
| M10 | `internal/camera/signaling/mock_sdk.go`: skip encoder shutdown | REL-002/CLEAN-001 | SDK lifecycle test and TC-015 observe encoder still active after close. |
| M11 | `internal/camera/signaling/video_source.go`: omit access-unit `Release` or subprocess reap | REL-002/CLEAN-001 | buffer ownership/process lifecycle test and TC-015/022 observe unreleased buffer/process. |
| M12 | `internal/camera/connectivity/agent.go`: retry terminal credential denial | IDENT-002/SEC-004 | terminal auth unit test and TC-003/010 observe retry after authoritative denial. |
| M13 | `cmd/camera-device-agent/main.go`: remove provision camera-to-process identity match | IDENT-002/003 | provision validation unit test and TC-002/005 observe mismatched identity start/session. |

If the exact detector name differs after source review, update this map in a reviewed spec revision before running mutations. Classification is KILLED only if the mapped behavioral assertion fails for the intended reason; SURVIVED is a blocker; INVALID, EQUIVALENT, infrastructure failure, and NOT RUN are excluded from the score denominator with justification. Report killed / valid non-equivalent executable mutants and list exclusions.

Required fault subcases (each is a separate result object; a grouped case cannot hide a missing result): F01 agent process termination and restart (TC-013, 120s); F02 agent restart after credential revocation (TC-003, 60s); F03 device connectivity interruption (TC-014, 60s); F04 media signaling interruption (TC-014, 60s); F05 temporary agent network loss (TC-014, 180s); F06 media-source subprocess termination (TC-015, 60s); F07 mock SDK initialization failure (TC-015, 30s); F08 encoder start failure (TC-015, 30s); F09 blocked encoder read (TC-015, 15s); F10 cancel blocked read (TC-015, 15s); F11 invalid/truncated IVF (TC-015, 30s); F12 invalid frame size (TC-015, 30s); F13 timestamp discontinuity (TC-015, 30s); F14 concurrent start/stop (TC-016, 30s); F15 concurrent cancellation/source close (TC-016, 30s); F16 platform restart (TC-017, 180s); F17 subscriber browser interruption (TC-018, 120s); F18 expired playback grant (TC-018, 120s); F19 revocation during playback (TC-010/011, 90s). Every fault result includes fault ID, prerequisite snapshot, injection timestamp, expected behavior, observed status, timeout/deadline result, unaffected-agent continuity, cleanup, and evidence references.

## 11. Evidence schema

Top-level JSON contains `schema_version`, `task_id`, `spec_id`, `spec_version`, `run_id`, `cycle`, `source_sha`, `source_fingerprint`, `environment`, `dependencies`, `start_utc`, `end_utc`, `cases[]`, `mutations[]`, `resources_before`, `resources_after`, `cleanup`, `artifact_manifest_ref`, and aggregate status. Each case contains `case_id`, `requirement_ids[]`, `status`, `start_utc`, `duration_ms`, `prerequisites[]`, `expected`, `observed`, `diagnostics[]`, `evidence_refs[]`, and optional sanitized `failure_class`. Status is exactly PASS, FAIL, BLOCKED, SKIPPED, or NOT RUN. Aggregate PASS is impossible if any mandatory case is not PASS. A separate manifest hashes evidence artifacts and is itself published as an artifact with a detached checksum. No secret values, session cookies, bearer tokens, private keys, raw SDP/ICE credentials, or raw A/V are permitted.

## 12. Resource requirements

Run preflight against actual host state. The previous lab had about 3.83 GiB Docker memory and limited host storage; those are not assumed sufficient. Require capacity supported by measured estimates for the entire stack plus two agents and two browsers, reserve headroom for unrelated workloads, and reject execution if memory pressure/OOM risk or disk/virtual-disk availability is unsafe. Do not prescribe a higher Docker allocation or change persistent settings without approval. Runs are sequential. Record actual peak CPU, memory, disk, process counts and container OOM/exit state.

## 13. Static analysis and supply chain

Run gofmt, go vet, Go tests and race tests, Python tests/compile, Compose validation, dependency vulnerability checks, static security checks, secret scans, focused fuzz/cancellation/resource-leak checks, container vulnerability scan and SBOM generation using repository-approved/version-pinned tools when available. Missing tooling or registries are NOT RUN/BLOCKED, never PASS. Review the Alpine+FFmpeg runtime change for supported base/image pinning, package exposure, non-root, capabilities, writable paths, limits, secret env exposure, and emulator-vs-production separation. Do not make a production security claim from image build success.

## 14. Limitations and future VVR integration

All video is generated by a mock SDK, not hardware. The test validates local lab TLS and WebRTC/media behavior, not arbitrary WAN/NAT/TURN or public trust roots. The acceptance CLI/evidence schema must be stable and machine-readable, with separable provisioner, orchestrator, fault adapters, evaluator, artifact exporter, and cleanup interfaces. It must not implement an independent VVR framework or alternate identity/authorization logic.

## 15. Merge qualification criteria

Candidate can be declared PASS — READY FOR INDEPENDENT MERGE APPROVAL only when every mandatory TC in this specification passes on the final identical executable SHA, including two fresh consecutive ODM cycles, all subscriber regressions, negative/fault/mutation checks, cleanup, hosted CI, complete evidence, and independent reviews. Any valid surviving security-critical mutation, missing mandatory observation, untested revocation path, unauthorized media continuation, isolation failure, resource leak, or unresolved P0/P1 finding blocks qualification. Physical hardware and production readiness remain explicitly out of scope.

## Appendix A — Traceability coverage

| Requirement family | Cases |
| --- | --- |
| FUNC | TC-002, TC-024 |
| IDENT | TC-002–006 |
| SEC | TC-003–012, TC-018, TC-020, TC-021 |
| MEDIA | TC-007–008 |
| REL | TC-010–018 |
| ISO | TC-001, TC-022, TC-025 |
| OBS | TC-001, TC-007, TC-010–018, TC-022, TC-025 |
| MUT | TC-019–021 |
| EVID | TC-019, TC-021–023, TC-025 |
| CLEAN | TC-001, TC-008, TC-013–022, TC-024 |
| VVR | TC-023 |

## Appendix B — NEAF specification review and baseline record

This specification was drafted before implementation on the isolated task branch. Independent reviews were completed against base `934abe2bc1aefe1748c33ef36f9ccab7af365114`:

| Registered specialist | Responsibility | Review result |
| --- | --- | --- |
| `camera_architecture_odm` | Canonical interfaces, vendor boundary, VVR separation, requirements feasibility | Re-reviewed v0.3; no remaining specification blocker. The source startup-order and revocation behavior remain runtime hypotheses to test. |
| `camera_security_privacy` | Device/media identity, credential lifecycle, revocation, tenant security, secrets, isolation | Re-reviewed v0.3; prior specification findings addressed. Emphasized the unverified static media-token/revocation relationship as a security blocker if publication survives revoked enrollment. |
| `camera_testing_verification` | Traceability, per-cycle completeness, fault/mutation determinism, fail-closed result evaluation | Re-reviewed v0.3; no remaining mandatory traceability gap. |
| `camera_architecture_odm` | TC-002 command reachability and mandatory negative-test sequence | Reviewed the v1.1 delta; clarified that the owner command is always attempted after the bounded signaling observation, whether or not a session appeared. Acceptable to baseline; runtime remains unverified. |
| `camera_security_privacy` | Enrollment/media credential separation and revocation-test sufficiency | Reviewed the v1.1 delta; TC-002 and TC-003 make the potential static-media-token bypass testable. Acceptable to baseline; source behavior remains a runtime hypothesis. |

All listed roles are registered in `.codex/agents/` and were actually invoked as read-only native subagents. They changed no paths and ran no tests. Version 1.0.0 was committed before implementation began; version 1.1.0 was re-reviewed after clarifying the TC-002 owner-command attempt. Findings from initial review were addressed as follows: architecture F-001–004 and security F-001–005 are covered by TC-002/003, TC-011, TC-020, TC-025 and the evidence manifest rules; verification F-001–003 are covered by §8 per-cycle completeness and §10 fault/mutation manifests. The P1 source concern remains a mandatory executable investigation; specification review does not qualify implementation behavior.

The engineering orchestrator baselines version 1.1.0 under the scope authorized by this task. Version 1.0.0 was reviewed and committed before implementation; v1.1.0 clarifies that the negative enrollment test must invoke the canonical owner command after camera ownership has been established, making the separate media-token bypass observable. This baseline does not approve the proposed five-second engineering oracle as a platform or production SLA, does not approve an architecture/security-policy change, and does not qualify implementation behavior. Any acceptance requirement change after observed test failures requires a reviewed new version and applicable Product-owner approval.

