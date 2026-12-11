# Current Implementation Assessment

**Historical baseline:** `main` at `766f3a9508b564715d5d721fbb2048e43a99cf94` (2026-10-12). This assessment began from that source snapshot; it is superseded for the ownership and persistence rows below by the CAM-OWN-05A evidence at `8c2d52a2abe402ab2e1df8872b12fb5087db241c` (2026-10-20). See [current engineering status](../ENGINEERING-STATUS.md). The original worktree notes above apply only to that historical assessment.

## Evidence-backed status

| Capability | Status | Repository evidence and limit |
|---|---|---|
| Canonical camera, profile, capability types | IMPLEMENTED_PARTIALLY_VERIFIED | `isp_management_abstraction/internal/domain/{entities,capability}.go`, validation tests; no durable camera registry proven. |
| ONVIF read-only camera/profile/capability adapter | IMPLEMENTED_PARTIALLY_VERIFIED | `internal/adapters/onvif/`; code and tests; no PTZ/config, stream URI, discovery, or ODM certification. |
| Camera API and MediaMTX browser playback | IMPLEMENTED_PARTIALLY_VERIFIED | `internal/cameraapi`, `internal/media`, existing portal and SIM-01; demo IDs and cross-origin MediaMTX player remain lab behavior. |
| RTSP/FFmpeg VirtualCamera publishing | IMPLEMENTED_PARTIALLY_VERIFIED | `internal/virtualcameralab`, Compose and prerecorded fixtures; not physical camera compatibility. |
| Outbound device enrollment/control channel | PROTOTYPE_ONLY | `internal/cameraconnectivity` WebSocket protocol, ticket, heartbeat and command tests; static in-memory provision and lab agent bridge, not camera firmware. |
| Direct P2P/hybrid transport orchestration | CONTRACT_ONLY | Provisional ADR and roadmap; no integrated path-selection/revocation proof. |
| Camera ownership and subscriber access | IMPLEMENTED_PARTIALLY_VERIFIED | Secure mode uses verified BFF principal/tenant plus PostgreSQL ownership and tenant-bound one-time claiming; wrong-tenant claims do not consume proof. Development fixtures remain isolated. Sharing, transfer, fulfillment integration and multi-operator administration are absent. Evidence: `internal/camera/ownership`, `internal/camera/api`, migration `003_camera_ownership.sql`; CAM-OWN-05A tests and isolated MediaMTX integration passed at commit `8c2d52a`. |
| Active media authorization/revocation | IMPLEMENTED_PARTIALLY_VERIFIED | MediaMTX external authorization and WHEP grant revocation are exercised by isolated integration tests; ownership release invalidates grants and terminates the active viewer through the MediaMTX API seam. Grant/session ownership remains process-local; multi-replica revocation is not implemented. |
| Two-way audio | PROTOTYPE_ONLY | AUD-01/02A/02B isolated synthetic audio, Pion and WHIP/WHEP tests; no physical mic/speaker, ODM, production auth or WAN proof. |
| Subscriber camera portal | IMPLEMENTED_PARTIALLY_VERIFIED | `web_acs_integration/TechMind_GenieACS_Integration_FIXED/cameras.js`; integrated demo flow and direct MediaMTX iframe. It can call camera-wide `stop_stream` when one viewer closes; it displays “Live” on iframe/grant setup rather than proving decoded frames. |
| SIM-01 four-client dashboard | IMPLEMENTED_PARTIALLY_VERIFIED | `simulators/mobile-client/`; tests and fixture docs exist; no current live run artifact in the baseline inspected. |
| Subscriber authentication, native mobile apps, tenant administration | IMPLEMENTED_PARTIALLY_VERIFIED | Authentik OIDC/BFF sessions and verified principal/tenant context protect the secure camera API, with login/session tests. Native apps, tenant-management console, production federation/operations and broad account recovery remain absent. |
| Persistent device/ownership/session state | IMPLEMENTED_PARTIALLY_VERIFIED | Device credentials and camera ownership/tenant assignments persist in PostgreSQL. Claim hashes and ownership audit events commit atomically. Media grants and live connectivity remain process-local and require restart reconciliation. |
| Deployment modes and Docker lab | IMPLEMENTED_PARTIALLY_VERIFIED | `docker-compose.camera.yml`, `docker-compose.isp.yml`, combined Compose, loopback-bound lab ports. Production public deployment is not established. |
| TURN / CGNAT / public WAN | DEFERRED | No configured production TURN evidence; repository docs explicitly require separate WAN validation. |
| OTA and physical ODM integration | UNKNOWN / EXTERNAL BLOCKER | No selected ODM, signed OTA path, firmware rights, device secure storage, or physical product evidence. |
| Recording, event notification, usage billing, compliance workflows | NOT_IMPLEMENTED | Contract/roadmap discussion only. |
| CI baseline | IMPLEMENTED_PARTIALLY_VERIFIED | `.github/workflows/ci.yml` contains Go, race, Compose config, and talkback integration jobs; lacks browser E2E, security/media-auth, WAN, ODM, load/soak and recovery acceptance jobs. Workflow presence is not a current run result. |

## Reuse map

- Canonical types and adapter boundaries: `internal/domain`, `internal/adapters`, `internal/cameras`.
- Read-only legacy device inspection: `internal/adapters/onvif`; keep it optional and separate from branded ODM direct connectivity.
- Device-control prototype: `internal/cameraconnectivity` and `cmd/camera-device-agent`; replace static lab provisioning/agent bridge with approved hardware provisioning rather than fork a second protocol without need.
- Camera catalog/API and MediaMTX grants: `internal/cameraapi`, `internal/cameras`, `internal/media`.
- WebRTC/media experiments: `internal/cameralink`, `internal/cameratalkback`, MediaMTX, `internal/virtualcamera` and `internal/virtualcameralab`.
- Browser UI reference: existing subscriber `cameras.js` and isolated SIM-01; production UI must not copy demo auth assumptions.
- CI and test infrastructure: Go unit/race/vet, Compose validation, existing Playwright Python harnesses and talkback lifecycle scripts.

## Confirmed blockers versus evidence gaps

**Confirmed implementation limitations at the historical baseline:** caller-supplied demo identity and no durable ownership. CAM-OWN-05A supersedes those findings for secure-mode ownership and tenant-bound claim. Current limitations include process-local media grants/session ownership, operator-supplied tenant allocation without independent inventory verification, no ownership transfer/support override flow, no OTA/update subsystem, no native mobile apps or camera billing/tenant admin. These do not imply that a loopback-only lab is currently publicly exposed.

**Unverified:** ODM firmware/API rights, public TLS termination, outbound path through real residential WAN/CGNAT, TURN necessity and cost, physical audio/PTZ/codec behavior, security audit, capacity, uptime, backups, support burden, legal obligations, price. Treat as gates, not defects asserted against unimplemented functionality.

## Architecture compatibility

The camera platform is a distinct product boundary within the existing `isp_management_abstraction` Go module. Keep the current modular Go repository unless data warrants extraction. The authoritative ISP middleware docs 01–08 are frozen and describe ISP operations; they do not supply NexSutra camera identity/media semantics. Implement optional ISP adapters at the boundary, not direct coupling from camera core to ACS or TechMind-specific subscriber IDs.
