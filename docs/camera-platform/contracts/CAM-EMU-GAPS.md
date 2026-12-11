# CAM-EMU-GAPS — Platform Emulator Readiness and Future ODM Compatibility

**Status:** Discovery result for proposed CAM-EMU contract; no implementation, test, deployment, or supplier qualification was performed.
**Baseline:** HEAD `70065fcde0d645284c774acdddbf31c526baeb34` and current checkout. Existing worktree changes were preserved.
**Review:** This revision received independent read-only WebRTC/media and subscriber-simulator reviews. No tests or services were run.

## 1. Platform-validation emulator readiness

The repository already contains the core software camera persona and media path needed for platform validation: an independent IF-015C Pion agent, signaling server, platform-side WHIP relay, MediaMTX, and a browser subscriber simulator. The pieces are not yet wired into one automated subscriber-path acceptance fixture. The primary implementation gap is that SIM-01's live cases use the separate `virtual-camera-lab` RTSP publisher, do not complete OIDC login in each fresh browser context, and do not exercise the IF-015C agent. The Pion camera catalog path is currently configured as a single default camera; a consistent static ID/profile/token/path/media-session/subscriber fixture is needed for integration. No new external endpoint or second camera simulator is needed.

This is not a production security or ODM readiness verdict. Passing the software path cannot establish ownership authorization, media-plane authorization/revocation, WAN/TURN/direct P2P, physical interoperability, or supplier compatibility.

Status uses the repository's implementation categories. “Implemented but not verified” means code and tests or an executable lab path exist; those checks were inspected but not executed for this task.

### Phase 1 disposition and component status

Phase 1 explicitly selects **IF-015C** plus the existing platform-side Pion relay's **IF-016 WHIP** publication. The camera process sends RTP to the platform relay; the relay publishes to MediaMTX. The agent does not publish WHIP. IF-015B remains a separate future reference-device conformance profile. The mandatory acceptance contract is PVE-01–PVE-06 in [CAM-EMU-CONFORMANCE](CAM-EMU-CONFORMANCE.md#1-phase-1-platform-validation-acceptance).

`virtual-camera-agent` is the emulator device process and MUST run independently from camera-platform, Pion relay, and subscriber browser. It speaks actual IF-015C network protocol and receives no control/operator, subscriber, or MediaMTX API credentials. Current agent source is implemented; component auth, command, media producer and relay cleanup test sources exist but were not run for this revision. The multi-process isolation test, process-only boundary check, IF-015C-to-SIM-01 wiring, authenticated SIM-01 browser setup, and full recovery/reader cleanup acceptance are missing. `virtual-camera-lab` remains useful as a separate RTSP fixture/catalog source; its private operator API and RTSP publishing path are not IF-015C evidence.

PTZ/configuration (CAM-04/05; IF-011), local SD recording (CAM-13), events (CAM-14), OTA/firmware lifecycle (CAM-06/07), direct P2P and TURN/fallback (CAM-10; IF-018; hybrid media ADR), and physical ODM conformance (CAM-07 and ODM prerequisites) are future targets and wait until the corresponding platform implementation is ready. **Camera-side talkback (CAM-12; IF-028–033; OD-10/22) is the next high-priority increment after Phase 1**; the current synthetic reverse-audio/memory-speaker proof is not camera speaker implementation. None of these capabilities is required for Phase 1.

| Acceptance area | Current source status | What remains to satisfy the contract |
|---|---|---|
| IF-015C agent, authentication, command response, synthetic/file media | Implemented; component tests exist, not run in this revision | Add acceptance checks for process boundary, config rejection, complete five-command lifecycle, multi-agent behavior, and source-vs-relay observations. |
| Platform Pion relay → IF-016 WHIP → MediaMTX | Implemented; signaling/WHIP lifecycle tests exist, not run | Capture publisher readiness/resource and negotiated codec/candidate evidence in subscriber-path test. |
| Subscriber simulator and media path | SIM-01 UI/fixture/browser harness implemented for RTSP VirtualCamera-lab cameras; live tests exist, not run | Add one IF-015C-backed fixture, issue existing start command, complete OIDC login for each fresh browser context, verify identity-to-fixture consistency, decoded frames and reader cleanup. Current fixture override may decouple ID/path; use one explicit mapping object. |
| Multi-camera Pion path | Signaling server accepts per-camera token/path maps; no end-to-end multi-agent test | Run two separate agent processes and prove identity, command, path, fault and cleanup isolation. Do not claim scalability. |
| CI coverage | Go, race, Compose validation and static Playwright browser tests exist | Live IF-015C→MediaMTX→SIM-01 case is not in CI. Add it to existing CI infrastructure only when an isolated service/OIDC fixture can run deterministically; static browser tests do not satisfy live path acceptance. |
| Camera-side talkback | Reverse-audio proof harness exists; no camera receiver or SIM-01 talkback route | Subsequent high-priority implementation: device-facing receive path, authorized lifecycle and deterministic audio assertions; physical speaker validation remains separate. |

| Requirement area | Current status | Reusable implementation | Required gap / dependency |
|---|---|---|---|
| Canonical camera identity/profile/capability | Implemented but not verified | `domain.Camera`, `CameraCapability`, `CameraProfile`; ONVIF, virtual-camera, and virtual-lab providers | Capability detail must remain vendor-neutral and distinguish device support, middleware support, unknown and unavailable. |
| Manufacturing identity/device trust | Partially implemented | Static provision-to-camera mapping, credential hashing, one-use enrollment ticket | Trusted manufacturer identity binding, hardware-backed key evidence, durable issuance/rotation/revoke, factory-reset/reclaim and hardware/firmware record. ODM/provision authority required. |
| Subscriber identity | Partially implemented | Current OIDC browser/session handler and static subject mapping in checkout | Durable identity, trusted tenant authority, production session store/provider operations, ownership lifecycle and adversarial integration evidence. |
| Subscriber-camera assignment/claim/share | Specification only | Configured demo/SIM assignment fixtures | Authoritative device claim, tenant assignment, transfer/unclaim, household role/share, persistence and revocation. CAM-02/16/22. |
| Outbound camera connectivity | Partially implemented | TLS-capable enroll + WebSocket, heartbeat, reconnect in Go agent, duplicate-session rejection | Physical firmware and public WAN/CGNAT/firewall/DNS/time/IPv4/IPv6 proof; durable liveness; cross-protocol fencing. |
| Control command lifecycle | Partially implemented | IF-015B has v1 bounded envelopes, allowlist, IDs, separate command ack/result, timeouts and in-memory dedupe. Selected Phase 1 IF-015C has a single correlated `command_response`, source-observed timeouts and in-memory session/status. | Unified/selected physical-device profile, durable idempotency and reconciliation, authorization context, expiry, PTZ/config/reboot operations. |
| Camera signaling and Pion agent | Implemented but not verified | Camera-originated Pion SDP over WS, ordered control DataChannel, audio/video tracks | ODM SDK/firmware fit, physical interoperability, WAN ICE path and complete protocol ownership. |
| MediaMTX relayed playback | Partially implemented | Separate WHIP publisher and browser WebRTC player; local decoded-frame/browser and simulator scenarios | Media-plane auth, path/session/tenant binding, active per-viewer revocation and physical codec/device/WAN acceptance. |
| Direct P2P / hybrid fallback / TURN | Specification only | Provisional hybrid ADR and target IF-018 | No implementation or WAN proof. Product/architecture must approve transport selection and fallback semantics after feasibility tests. |
| Camera microphone uplink | Implemented but not verified | Pion PCMU track using synthetic or file media in emulator | Real microphone and device privacy behavior, hardware/firmware support. |
| Push-to-talk to camera speaker | Specification only | Synthetic WHIP→MediaMTX→WHEP receiver/memory speaker proof; proposed IF-028–033 | Authenticated session/lease wiring, camera audio receive endpoint, arbitration policy, physical output acknowledgment. OD-10/22. |
| PTZ and settings | Missing | Broad descriptive capability model only; current virtual camera reports PTZ unsupported | Canonical operations, ranges/units/limits, stop behavior, authorization and physical motor tests. |
| Local SD recording | Missing | CAM-13 specification only | Capability, storage state, segment/playback/retention/error schema and physical card/power-loss tests. |
| Motion/device event protocol | Missing | Current status/heartbeat only; CAM-14 specification | Event identity, schema, delivery/replay/deduplication, history, sensor and reconnection semantics. |
| OTA/firmware lifecycle | Missing | ONVIF identity read can report firmware metadata | Approved manifest/signing, firmware rights, secure boot, update/rollback API, model match, physical interruption/recovery evidence. |
| Emulator engineering control plane | Partially implemented | Static config, start/stop/status, development-only fault hook, mobile simulator | Dynamic create/delete, profile and fixture selection, audio fixtures, isolated latency/loss/storage faults, scenario runner/evidence. |
| Automated conformance suite | Partially implemented | Go tests, CI definitions, browser and lifecycle scripts, simulator scenarios | This review did not run tests. Current checkout CI includes static SIM-01 browser-contract checks but not live IF-015C media acceptance; PTZ/SD/events/physical tests, direct-path denial and active-revocation suite remain absent. |

## 2. Future ODM compatibility gap matrix (not Phase 1 implementation scope)

| Reference component | Already supported | Middleware work needed | Emulator-only work | ODM firmware/SDK or physical dependency | Cannot be established by emulator alone |
|---|---|---|---|---|---|
| C01 identity/provision | Static lab identity/camera binding; canonical IDs; secure-profile subscriber OIDC prototype | Authoritative claim/ownership, durable device credential lifecycle, tenant-scoped records, real media identity binding | Fixture identity creation and reset states | Secure key provisioning/storage, boot identity, reset/reclaim and firmware trust | Secure element, manufacturing uniqueness, ownership transfer on actual device |
| C02 connectivity | Device-initiated prototype enrollment/control and Pion signaling | Durable offline/recovery reconciliation and consistent duplicate fencing | Deterministic disconnect/latency/reconnect controls | Certificate/bootstrap/time/DNS/network behavior in target firmware | NAT/CGNAT, ISP firewall, radio and carrier-path behavior |
| C03 control | Small allowlist, command correlation, ack/result for current prototype | Typed authorized operations, durable idempotency and unknown-outcome reconciliation | Invalid, late, duplicate, unsupported and failure scenario injection | Actual control handlers and device effects | Physical reboot/config/PTZ behavior and actuator safety |
| C04 media | Pion→WHIP→MediaMTX→browser relayed media path | Media-plane grant enforcement, reader teardown/revocation, potential direct P2P/transport orchestrator | Deterministic video, multi-viewer, cleanup and failure profile | Vendor encoder, codec resource use and firmware signaling integration | Exact camera codec/thermal/uplink and WAN/ICE behavior |
| C05 audio | Synthetic device-to-viewer PCMU; isolated reverse-audio harness | Production talkback authorization, exclusive lease ownership, camera-directed audio route and interruption control | Deterministic audio track/sink and silence/failure injection | Real mic/speaker endpoints and privacy settings | Acoustic capture/output, speaker acknowledgment and physical audio quality |
| C06 PTZ/config | Generic feature flag only | Typed canonical PTZ/configuration service and audit/readback | Unsupported/bounds/error simulation | Per-model command SDK/firmware | Motor limits, movement, stall and physical state |
| C07 local recording | None beyond contract-only CAM-13 | Canonical recording metadata and authorized interface/storage ownership | SD-full/unavailable and segment fixture simulation | Device SD controller/filesystem/API | Real card wear, power-loss, retention and playback integrity |
| C08 events/telemetry | Heartbeat/status and basic canonical freshness | Event ingest/history/dedupe protocol and full health model | Synthetic motion/status events with disconnect/replay | Sensor and event firmware behavior | Motion accuracy, false positives, physical event persistence |
| C09 lifecycle | Connection status and observed firmware metadata via ONVIF | Typed reboot/OTA operation, durable lifecycle and verification | Simulated boot/update/recovery state machine | Secure OTA API, bootloader, A/B slots and recovery | Actual signature enforcement, anti-rollback and power-failure recovery |
| C10 security/isolation | Static allowlists, device-auth prototype, OIDC session checks, bounded message validation | Authenticated authoritative ownership, media-plane policy/revocation, durable credential revoke, end-to-end audit | Negative role/cross-camera/token/replay injection in isolated harness | Firmware secure boot/storage/network trust | Hardware key/boot integrity and exact supplier build provenance |
| C11 engineering harness | Static virtual lab, private operator hooks, browser test simulator | Stable isolated scenario/result lifecycle if required by approved CAM-31 extension | Dynamic device/profile/fixture management and deterministic fault controls | None for software harness behavior | Hardware or supplier certification claims |

## 3. Security and ownership

### Material source finding (current checkout)

The current checkout's secure camera wrapper checks the requested camera path against a configured principal camera allowlist. The media-session handler separately accepts `demo_subscriber_id` from the request body, and the media service uses that demo ID to check fixture assignment. There is no authoritative binding between that body field and the verified principal in this flow. This is a **P2 authorization-context mismatch risk in the current prototype**, based on source inspection only; it was not exercised and does not establish a demonstrated cross-camera compromise. The contract therefore requires verified server identity plus an authoritative ownership mapping and forbids caller-supplied subscriber IDs as authority. Resolve before production media grants; do not silently claim current OIDC wiring provides that mapping.

Evidence: `internal/camera/identity/http.go` principal/camera-path checks; `internal/camera/api/http.go` media-session request; `internal/camera/media/service.go` demo-assignment lookup. Independent camera security review identified this issue. No code changes were made under this task.

### Media and tenant boundary

Current demo media sessions are in-memory and return a MediaMTX playback URL. Expiry of that record does not itself close a MediaMTX reader or deny direct path access. The isolated MediaMTX configuration permits anonymous local access and is loopback-lab-only. Production media authorization, direct-path bypass denial, active revocation and tenant isolation are unverified. The target must enforce policy at media reader creation and teardown, not only at the Go API/session record.

### Device and emulator boundary

Static startup provision maps `device_id` to `camera_id` without tenant authority; subscriber OIDC and device credential are separate. Runtime device credential rotation/revocation and durable state are missing. The virtual-lab operator token/fault hook is an engineering interface; it must remain isolated from subscriber permissions and device-facing contract. Test credentials and SIM-01 identities must not be used for physical pilot enrollment.

## 4. Vendor compatibility: LEEKGOVISION

**LEEKGOVISION: UNVERIFIED.** The repository provides no primary vendor datasheet/SDK contract, selected SKU/hardware revision/firmware, or physical acceptance report. Generic ONVIF read support does not establish that a LEEKGOVISION device supports the platform's WebRTC, WHIP, direct P2P, talkback, PTZ, SD, events, OTA, secure outbound identity, or cloud independence. Do not market or test-assume any such feature until the exact model/firmware has documented evidence and bench results under CAM-07.

## 5. Unresolved decisions (retain existing ownership)

| Decision | Current evidence | Owner/source | Contract treatment |
|---|---|---|---|
| Physical ODM model, SoC, hardware/firmware and rights | None selected/evidenced | OD-04; procurement + device | No supplier-specific extension or qualification claim. |
| Manufacturing identity, tenant assignment and claim/transfer | Current provision is static and has no tenant; OD-23 | CAM-01/02/22; product + security + fulfilment | Treat manufacturer trust and ownership authority as separate records and unresolved integrations. |
| Required device control protocol | Phase 1 emulator selects IF-015C; IF-015B is a separate deferred profile. Both exist and differ. | CAM-03/05; architecture/device | This selects only the emulator acceptance profile; it does not decide physical supplier protocol or imply suppliers must implement both. |
| Direct P2P vs MediaMTX vs TURN ordering | Hybrid ADR provisional; direct P2P/WAN unvalidated | ADR D4; architecture/media/product | Current reference acceptance claims only relayed MediaMTX path. Keep P2P/TURN separate tests. |
| Device talkback receive endpoint and exclusive talker policy | Synthetic transport proof only; OD-10/22 open | CAM-12; product/security/ODM | Require physical receiver/speaker and selected arbitration before Gate 2. |
| PTZ semantics | Direction-duration proposal in IF-011; no canonical physical units or position schema | CAM-04/05; device/product | Mark configuration/ranges unresolved; capability must be honest. |
| SD recording behavior | CAM-13 contract only | CAM-13; product/device/security | Do not define segment/retention schema by inference. |
| Event delivery/replay and telemetry schema | CAM-14 contract only | CAM-14/24; platform/device | Delivery guarantee remains unresolved pending schema and persistence decision. |
| OTA signing/update/rollback | No implementation or vendor rights evidence | CAM-06/07; security/ODM | Simulated update is not firmware acceptance. |
| Browser/media revocation target | ADR provisional target; enforcement absent in lab config | OD-06, ADR D5, CAM-09/16 | Measure and approve target; do not claim lab TTL enforces it. |
| Test thresholds, concurrency and scale | Provisional ADR/NPR values | NPR register; product/operations | Treat thresholds as candidate measurements, not approved SLOs. |

These are the material unresolved product/architecture choices found. They do not block writing this proposed, evidence-bounded contract package; they do block implementing or claiming the corresponding production behavior.

## 6. Implementation-readiness verdict and concise implementation plan

**Verdict: Ready to begin the scoped platform-validation emulator implementation; automated end-to-end acceptance is not yet ready to pass.** Core IF-015C agent, relay, WHIP/MediaMTX and SIM-01 components exist, but integration and test gaps remain. Implement in this order:

1. Reuse the existing `virtual-camera-agent`; launch it as an independent process per camera with only IF-015C credentials/config. Do not pass `CAMERA_CONTROL_TOKEN` or use its internal-API healthcheck mode.
2. Configure matching camera ID/profile/token/path entries across the Pion signaling server, camera catalog/provider, MediaMTX media-session mapping and isolated subscriber fixture. Keep the existing RTSP VirtualCamera simulator as a distinct path.
3. Extend SIM-01's existing browser harness with one IF-015C-backed fixture. Complete the existing OIDC login in each browser context and assert fixture subject/assignment consistency before playing. Start the stream through the existing authorized test command route; do not add an endpoint.
4. Add the PVE-01–06 automation: config/auth negatives, all five commands, decoded-frame subscriber playback with negotiated codec/ICE evidence, two-process isolation, reconnect/failure recovery, and independent reader/WHIP/session cleanup. Reuse Go tests, Compose validation, Playwright harness and CI; live browser test becomes CI evidence only when isolated service and identity setup run deterministically.
5. After Phase 1, prioritize camera-side talkback as the next increment. Keep PTZ/config, SD, events, OTA, direct P2P/TURN and physical ODM conformance deferred until their platform interfaces exist.

**Phase 1 automation blockers:** no Pion-backed SIM-01 fixture, no live multi-agent acceptance test, and no authenticated SIM-01 browser setup in the current live harness. Resolve these within the emulator/test integration work; they do not require a new public API or architecture decision.

**Production subscriber blocker:** resolve the verified-principal versus caller-supplied `demo_subscriber_id` authorization-context mismatch; enforce media authorization at reader creation, direct-path denial, expiry and active revocation. This remains an explicit security follow-up and is not waived by synthetic playback. Physical ODM conformance and deferred feature protocols are separate future gates; no Phase 1 claim implies their completion.

