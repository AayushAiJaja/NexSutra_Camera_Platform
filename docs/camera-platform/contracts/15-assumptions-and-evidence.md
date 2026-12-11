# Assumptions and Evidence Register

## Repository baseline

- Root: `/Users/rbasnet/techmind_project_docker_space`.
- Branch: `main`.
- HEAD: `766f3a9508b564715d5d721fbb2048e43a99cf94` (`baseline before aud-02`).
- Initial Git status: modified `AGENTS.md`; untracked `.codex/` and `docs/reviews/`. Preserved throughout; no stage/commit/push/reset/stash.
- Governing files read: `AGENTS.md`, `PROJECT_CONTEXT.md`, `ARCHITECTURE.md`, `API_CONTRACTS.md`, `DATA_MODEL.md`, camera ADR, camera implementation roadmap, deferred deployment/validation roadmap, camera phase reports, and camera reviewer instructions.
- Frozen ISP middleware: `isp_management_abstraction/docs/01-product-architecture.md` through `08-deployment-discovery-onboarding.md`. Read as authoritative for their domain and not modified.

## Evidence sources by boundary

| Boundary | Source evidence | Qualification |
|---|---|---|
| Canonical model/adapters | `isp_management_abstraction/internal/domain/`, `internal/adapters/onvif/`, `internal/cameras/` | Types/read adapter and unit tests, no broad physical device validation. |
| Device control | `internal/cameraconnectivity/`, `cmd/camera-device-agent/`, `cmd/camera-platform/main.go` | Ticketed control prototype backed by static in-memory provisioning and lab bridge. |
| Media/session | `internal/media/service.go`, `internal/cameraapi/http.go`, `mediamtx.camera-only.yml` | Demo grants, in-memory state, direct URL; lab `user:any` path permissions. |
| Virtual cameras | `internal/virtualcameralab/`, `virtual-cameras.example.json`, Compose files | FFmpeg/RTSP and video fixture lab; no physical ODM conclusion. |
| Pion and audio | `internal/cameralink/`, `internal/cameratalkback/`, `docs/camera/phase-3c-5b-aud-*` | Local/synthetic transport tests, not production authorization, acoustic or hardware validation. |
| Web subscriber | `web_acs_integration/TechMind_GenieACS_Integration_FIXED/cameras.js`, `camera_service.py` | Demo assignment/API and MediaMTX iframe; control stop may be publisher-wide. |
| SIM-01 | `simulators/mobile-client/README.md`, `test_simulator.py`, fixtures | Browser test definitions and local fixture configs; this task did not execute live tests. |
| Deployment and CI | camera/ISP/combined Compose and `.github/workflows/ci.yml` | Local loopback mode and four current CI jobs; no CI run inspected here. |

## External evidence checked 2026-10-12

- MediaMTX product features/specification and licensing: [official docs](https://mediamtx.org/docs/misc/specifications), [license](https://mediamtx.org/docs/misc/license), and [security guidance](https://mediamtx.org/docs/misc/security). Pin release/image and validate exact config at implementation time.
- Pion WebRTC current implementation and MIT license evidence: [upstream repository](https://github.com/pion/webrtc). This does not establish transitive dependency or patent clearance.
- WHIP status: [RFC 9725](https://www.rfc-editor.org/info/rfc9725). WHEP status: [IETF WISH documents](https://datatracker.ietf.org/wg/wish/documents/) listed draft-ietf-wish-whep-04 as an active draft at inspection.
- ONVIF features and conformance: [profile list](https://www.onvif.org/profiles/) and [conformance process](https://www.onvif.org/profiles/conformance/). Check membership, exact product/firmware and mark terms before a conformance claim.
- Coturn alternative: [upstream project](https://github.com/coturn/coturn); no production deployment/cost evidence established.

## Explicit assumptions requiring approval

1. TechMind is the initial pilot partner but NexSutra identity and camera ownership are platform responsibilities.
2. Core live viewing is the first minimum commercial use case; the ADR currently requires two-way audio for first commercial product, so this plan treats it as a gate unless formally changed.
3. Camera-only, ISP-only and combined are deployment modes, not a final decision between dedicated-per-ISP and shared multi-tenant hosting.
4. PostgreSQL reuse is a candidate, not an approved camera persistence architecture.
5. MediaMTX remains a candidate/reuse component, subject to media authorization feasibility, license and operations review.
6. Numeric performance, scale, recovery, uptime and commercial values require measurement; ADR numbers are provisional test targets only.
7. Nepal jurisdiction, data residency, lawful access and consumer requirements require local legal review; this document makes no compliance claim.

## Verification status for this documentation task

| Check | Status | Result |
|---|---|---|
| Repository structure/status/HEAD inspection | PASS | Recorded above; no changes outside new contract docs. |
| Main instructions and camera specs read | PASS | Frozen ISP specs and provisional camera ADR preserved. |
| Independent read-only reviews | PASS | Architecture, media/security, device/ODM/ISP, QA/reliability, and commercial/product review inputs gathered; see run coverage artifact. |
| 36 functional files / ID inventory | PASS | Machine-generated counts validated after creation; later checks recorded in final. |
| Unit/integration/browser/Go tests | NOT RUN | Documentation-only task; tests do not validate these proposed contracts and no environment was altered. |
| Mermaid parser | NOT RUN | No Mermaid validation tool invoked. |
| Product code unchanged | PASS | Only new documentation below `docs/camera-platform/contracts/` is intended; verify final Git status/diff. |

