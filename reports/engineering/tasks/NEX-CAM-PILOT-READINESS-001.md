# NEX-CAM-PILOT-READINESS-001 — Pilot engineering readiness assessment

**Status:** assessment complete; no product implementation or owner decision approved

**Instruction:** `docs/nex-cam-pilot-readiness-001.md` at `8c3df74f0c40357b53a498acd8dd45520deb1d0b`

**Product baseline:** `893552e009eb16d41634d1d1c86b39cb5fe305f9`
**Execution branch:** `codex/nex-cam-pilot-readiness-001`

## Executive assessment

There is a credible software prototype for a camera-only service: OIDC-backed subscriber sessions, tenant-bound camera claim and ownership, device credentials and outbound WebSocket connectivity, scoped MediaMTX viewer grants, browser playback, and synthetic camera/ODM agents. Several of these areas have scoped historical passing evidence. That evidence is tied to older implementation commits and test environments; it is not a qualification of the product baseline or of a physical TechMind pilot.

The shortest technically sound path is a bounded **single-tenant, single-region, selected-ODM pilot**, with one camera model/firmware, a responsive branded web UI, secure claim and protected Wi-Fi credential bootstrap, live viewing, and a resolved firmware-update ownership path. CAM-06 is pilot-critical; the owner must accept a qualified vendor-managed update lifecycle or authorize and qualify a platform implementation. Two-way audio remains conditional on sponsor scope and physical ODM qualification. Start with a synthetic end-to-end baseline on the current exact commit, then complete device/identity/media acceptance on selected physical hardware and real WAN. Do not start recording or legacy NVR integration on the critical path. SD and cloud recording are candidate scope additions requiring separate policy, storage, lifecycle and acceptance work; they are not implemented. See the [roadmap](../../../docs/camera-platform/PILOT-ENGINEERING-ROADMAP.md) and [owner choices](../../../docs/camera-platform/PILOT-OWNER-DECISIONS.md).

TechMind willingness to consider a pilot is not a paid commercial commitment. No readiness gate is passed by this report. G3/G5 remain PARTIAL migration evidence, G4 remains deferred, VVR 0.4 remains draft, and the original backlog and obligations remain open.

## Repository and evidence boundary

The Go module remains `isp_management_abstraction`. Main implementation paths include `cmd/camera-platform/`, `internal/camera/{identity,ownership,connectivity,api,media,catalog,signaling,talkback}/`, `cmd/camera-device-agent/`, `simulators/mobile-client/`, `virtual-camera/`, and `legacy_subscriber_portal/`. The service entry points and recorded G3 commands are documented in the root [README](../../../README.md); this assessment ran no builds, tests, containers, or runtime checks.

Evidence labels used below:

- **Implemented, historical evidence:** code and a scoped report/test exist at a stated older commit; not current-HEAD qualification.
- **Implemented, current source unverified:** code exists in the assessed tree, but this task did not execute it and no exact-baseline acceptance artifact was found.
- **Partial/prototype:** only a portion or synthetic path is implemented.
- **Missing/unknown:** no product implementation or reliable evidence found in inspected paths. Absence is limited to this repository review, not a claim about external systems.

Important history includes CAM-OWN-05A at `8c2d52a2abe402ab2e1df8872b12fb5087db241c`; CAM-SESSION-RELIABILITY-01 documented on top of `d91a01175c0cc8d899ad5c11634789945b59d09c`; and the SIM-01 subscriber integration report's live runs on `c773eae0cdd5416230cefc3667125ae27bf1b65f`. These are useful implementation/evidence inputs, not evidence that the present baseline has passed those exact scenarios. G3's Go qualification was recorded against candidate `c6029f2decbceae3ba91331937ca90f0381fdbcc` and is also historical.

## Pilot capability evidence matrix

| Capability | Assessment at repository baseline | Evidence and limitation |
|---|---|---|
| Subscriber identity / tenant context | **Implemented, historical evidence; provider/production operation partial.** OIDC BFF flow validates server identity and binds tenant context; Authentik is a lab provider. | `internal/camera/identity/`; `cmd/camera-platform/main.go`. CAM-SESSION-RELIABILITY-01 documents PostgreSQL-backed hashed sessions and encrypted CSRF/ID-token fields, but key rotation and multi-replica operation remain unsupported. No production IdP/tenant mapping has been chosen. |
| Camera identity, enrollment and credentials | **Prototype / partial.** Device credentials, ticketed outbound WebSocket, heartbeat, commands, rotation and revocation code exist. | `internal/camera/connectivity/`, `cmd/camera-device-agent/`, `Dockerfile.camera-device-agent`. Device provisioning still uses operator/runtime configuration; secure manufacturing identity/key storage, protected Wi-Fi credential bootstrap (CAM-02-FR-002), reset and physical firmware behavior are not evidenced. |
| Claim and ownership | **Implemented, historical evidence, bounded scope.** One-time claim proof is tenant-bound, consumed atomically with ownership and audit data; wrong-tenant claim does not consume proof; owner release requires fresh proof. | `internal/camera/ownership/`, `internal/camera/api/http.go`, migration `003_camera_ownership.sql`; CAM-OWN-05A design/report at the commit above. Purchase/order validation, physical reset policy, subscriber transfer and support override remain open. |
| Tenant isolation | **Partially implemented and historically tested.** Authenticated principal/tenant plus persisted owner are used on protected camera operations. | CAM-OWN-05A has PostgreSQL and wrong-tenant claim evidence. No complete exact-baseline cross-tenant matrix or shared multi-ISP/multi-replica qualification is claimed. |
| Viewer grants and media revocation | **Implemented in a single-process MediaMTX path; exact-baseline qualification absent.** Grant scope, BFF session binding, renewal and active WHEP termination have code. | `internal/camera/media/service.go` (`CreateForSession`, `RenewForSession`, `AuthorizeMediaMTXRead`, revoke and reconciliation methods); `internal/camera/api/http.go` (`authorizeMediaMTX`); `mediamtx.camera-only.yml`. CAM-OWN-05A and CAM-SESSION-RELIABILITY-01 record isolated MediaMTX/browser evidence. Grants/session ownership are process-local; effective revoke target remains unapproved. |
| Persistence and audit | **Partial.** PostgreSQL stores device credentials, BFF sessions, ownership, claim proof hashes and linked ownership audit events. | `migrations/002_camera_device_credentials.sql`, `004_camera_bff_sessions.sql`, `003_camera_ownership.sql`; PostgreSQL stores under `internal/camera/**/postgresstore`. Talk leases and media grants are not durable; a general durable audit/outbox contract is unresolved. |
| Simulator / ODM agent | **Synthetic implementation, not ODM qualification.** Virtual camera, mock SDK path, signaling and acceptance topology exist. | `virtual-camera/`, `cmd/camera-device-agent/`, `docker-compose.odm-emu-acceptance.yml`, `scripts/run-camera-odm-emu-acceptance.py`. Physical model, firmware/API rights, protected Wi-Fi credential bootstrap, provisioning, OTA and codec/audio behavior remain unknown. |
| Subscriber UI | **Prototype, historically exercised.** SIM-01 and legacy portal provide browser flows; newer BFF and session renewal work is documented. | `simulators/mobile-client/app.js`; `legacy_subscriber_portal/cameras.js`. The legacy path has camera-wide `stop_stream` semantics (OD-20). SIM-01 disables talkback because no middleware-authorized grant is configured. No accepted branded production UX or mobile app. |
| WAN, NAT and TURN | **Missing / unverified.** Local Docker/loopback MediaMTX and synthetic/browser tests do not establish home-router, CGNAT, public TLS, ICE path, TURN availability or cost. | `docs/camera-platform/contracts/functional/CAM-10-nat-traversal.md`, `docs/camera-platform/contracts/08-open-decisions.md` (OD-01/07/09/17); no production TURN deployment evidence found. |
| Two-way audio | **Lab prototype only; pilot-critical if ADR remains unchanged.** Local AUD-02B gating and synthetic WHIP/audio transport are not server-authorized cross-client talkback. | `internal/camera/talkback/`, `internal/camera/signaling/`, CAM-12 contract; `AUD-03`, physical microphone/speaker, exclusive lease, authorized grants and finite lease/poll bounds are not implemented/qualified. OD-10/22/24. |
| SD / cloud recording | **Missing.** No recording storage/playback service or camera SD lifecycle found in inspected product code. | CAM-13 contract and OD-11 describe separate entitlement/retention decisions. Requires privacy, consent, encryption, quotas, storage/egress cost, deletion and recovery work. |
| Operations / deployment | **Local lab only, partial operational foundations.** Compose, health/readiness, migrations and logs exist; no production service operations proof. | `docker-compose.camera.yml`, `Dockerfile.camera-platform`, `internal/config/`, CAM-25/27/28. No approved SLO/capacity, backup/restore, incident/on-call, rollout/rollback, production secrets, data residency or support plan. |

## OD-03, OD-06, OD-12 and OD-21

The canonical register is [08-open-decisions.md](../../../docs/camera-platform/contracts/08-open-decisions.md); the selected pilot contract details are in [22-pilot-contract-completion.md](../../../docs/camera-platform/contracts/22-pilot-contract-completion.md). Status below preserves owner authority.

| Decision | Exact source meaning / current implementation | Recommended owner disposition; alternatives and impact |
|---|---|---|
| **OD-03 — claim and ownership transfer** | Register asks for claim proof, purchase/account mapping, support override and factory-reset/transfer policy. CAM-OWN-05A owner-approved only the single-instance slice: operator assigns tenant at claim-secret issuance; one-time 256-bit proof; atomic claim/audit; release then fresh-proof re-claim. It does not implement order matching, physical reset semantics, subscriber transfer or support override. | Ratify that the *pilot* uses fulfillment/operator-verified tenant allocation, one-time QR/secret delivery, reset does not clear ownership, and support transfer is a controlled audited process—or choose integrated order matching / a different reset/transfer workflow. Keep self-service transfer out until designed. Without a trusted allocation/delivery and lost-camera recovery process, physical claim is blocked. |
| **OD-06 — media grant enforcement** | Register's wording says lab media is anonymous and recommends path-scoped short-lived grants validated at reader establishment plus active termination. Later code adds MediaMTX auth callback, one-session-scoped bearer grants, WHEP reader binding, revoke/kick, startup reconciliation; scoped historical integration/browser tests pass. Contract 22 still says unresolved mechanism blocks public media handoff. This status is stale/inconsistent and must be reconciled. | Review/ratify MediaMTX callback plus session-bound short-lived grants as the pilot enforcement mechanism, or select signed media tokens/trusted proxy. Preserve the required direct-path bypass denial and existing-reader termination oracle. Until owner/security ratifies the exact deployed topology and approves the revoke bound (OD-07), public media exposure remains blocked; current proof is single-process and local. |
| **OD-12 — persistence and session state** | Register initially says no camera DB decision and suggests assess reuse. CAM-OWN-05A selected existing PostgreSQL for ownership/claim/linked audit; CAM-SESSION-RELIABILITY-01 also uses PostgreSQL for BFF sessions. Media grants, active reader ownership, talk leases and general audit outbox remain process-local/unresolved. | Accept PostgreSQL for this bounded single-instance pilot and explicitly choose restart semantics (current behavior restores BFF sessions but revokes/reconciles media readers), or require durable/distributed grants/leases before pilot. Document backup/restore and encryption-key handling. Multi-replica deployment needs a separate design. |
| **OD-21 — sensitive-operation acknowledgement and durable audit** | Requires either audit-before-ack or transactional outbox with persistence, dispatch, retry, visibility and fail-closed behavior. Ownership claim/audit is atomic in its store, but no repository-wide guarantee covers credential, media, control, talkback and administrative mutations. CAM-12 and pilot lifecycle contracts require durable audit intent per approved choice. | Security/Operations/Product choose one guarantee, define which mutations it covers, outage response and observable evidence. Audit-before-ack is simpler but couples mutation availability to sink writes; outbox supports decoupling but adds delivery/retry/monitoring. Until selected, acceptance for sensitive mutation flows is blocked; do not infer closure from ownership's local transaction. |

The older open-decision table and newer CAM-OWN-05A/contract text are not fully synchronized: OD-03 and OD-12 display original general recommendations, while the later section records scoped owner-approved decisions; OD-06's “anonymous” claim predates the newer media authorization evidence. The readiness roadmap treats these as reconciliation tasks, not authority to change the decision register.

## Backlog mapping (all items remain open)

The 23 entries below preserve their source status in [`POST-MIGRATION-BACKLOG.md`](../../../docs/camera-platform/migration/POST-MIGRATION-BACKLOG.md). Classification is this pilot assessment only; it does not close, waive or reclassify backlog status.

| Backlog ID | Pilot relationship | Rationale / handling |
|---|---|---|
| OBL-001 — A05/A06 | Pilot-critical | Execute the exact A05 live ID-01–08 and A06 live ID-09–14 sets in the scoped secure device lifecycle acceptance; missing cases leave the slice incomplete/blocked. Not closed by this assessment. |
| OBL-002 — ID-01–14 | Pilot-critical | These are ODM/device credential lifecycle cases, not subscriber OIDC cases. Preserve ID-01–08 (enrollment, unknown device, wrong claim, device/camera mismatch, swapped credential, claim replay, malformed input, unauthorized administration) and ID-09–14 (expiry, rotation, stale credential/session handling, concurrent rotation/reconnect) as individually evidenced cases. Test subscriber OIDC separately. |
| OBL-003 — TC-002 terminal rejection | Pilot-critical | Prove terminal rejection cause; a generic failure response is insufficient for device/security acceptance. |
| OBL-004 — HARNESS-003B–F | Pilot-critical / staged | Run each applicable harness against current camera contracts; preserve expected failures and scope individual harnesses. |
| OBL-005 — subscriber acceptance/reliability | Pilot-critical | The preserved report records one single-subscriber baseline and three consecutive four-subscriber cycles PASS on `c773eae0cdd5416230cefc3667125ae27bf1b65f`, simulated lab only. Correlation of that source SHA to this repository baseline/current code is not proven; exact-target and physical/WAN behavior need scoped evidence. |
| OBL-006 — physical ODM integration | Pilot-critical | Selected camera, firmware, credentials, reset, audio, thermal/network and recovery behavior are external prerequisites. |
| OBL-007 — SDK adapter rights/qualification | Pilot-critical only if selected ODM depends on SDK; otherwise parallel/deferred | Obtain written rights and supported source/firmware/API before choosing an adapter. Do not assume SDK is needed. |
| OBL-008 — VVR 0.4/453 leaves | Parallel assurance; not a prerequisite to ordinary product work | Draft approval/review unresolved; pilot-critical targeted verification remains required. Do not wait for all leaves or treat draft as approved. |
| OBL-009 — security/reliability/mutation | Pilot-critical, targeted | Negative authorization, race/lifecycle and mutation coverage for pilot path required; full historical mutation program can be staged. |
| OBL-010 — independent review | Pilot-critical for security-sensitive changes | Obtain exact-commit architecture/security/verification review for each implementation slice; old findings remain traceability records. |
| G3-BLOCK-001 — two Python suites | Parallel continuity | Resolve camera-only runner boundary separately; not a reason to import SUB-PILOT or block the first synthetic slice if equivalent contract evidence is available. |
| G3-LIMIT-002 — D-Link source | Deferred / non-pilot | Optional legacy emulator; no role in selected ODM pilot. |
| G3-LIMIT-003 — hosted CI | Parallel / owner controlled | CI disabled; local targeted checks can proceed. Hosted qualification requires separate authorization. |
| G4-EQUIV-001 — full equivalence | Deferred / non-pilot gate | Migration equivalence is not product pilot acceptance; keep G4 deferred as directed. |
| VVR-CODE-001 — VVR runner | Parallel assurance | Source unresolved; use approved, scoped existing harnesses while recovery/new framework is separately authorized. Do not fabricate. |
| VVR-STATE-001 — VVR state | Parallel assurance | Historical ignored state absent; new plan requires owner authorization. |
| VVR-REV-001 — independent VVR review | Parallel assurance | Review draft at pinned blob if authorized; it does not replace implementation acceptance. |
| VVR-APPROVAL-001 — VVR approval | Parallel assurance | Owner must disposition version/digest and D1–D25; leaves remain draft. |
| PRESERVATION-RESIDUAL-001 | Non-pilot / accepted residual | Historical source preservation uncertainty is not a product delivery dependency. |
| SHARED-ISP-001 | Deferred / non-pilot | Preserve camera independence; no package/module redesign needed for this pilot. |
| ACS-BOUNDARY-001 | Non-pilot / outside repository scope | Keep optional legacy portal isolated; no ACS dependency for the camera core. |
| RUNTIME-INPUTS-001 | Pilot-critical before runtime acceptance | Provide synthetic media and secure secret injection with provenance before tests; never commit secrets/customer media. |
| NEAF-OPTIONAL-001 | Deferred / non-pilot | NEAF is optional and not on the camera pilot critical path. |

## Candidate pilot scope and exclusions

The requested white-label Wi-Fi camera, indoor PTZ and outdoor camera, subscriber UI, secure onboarding, live view, two-way audio, SD recording and basic cloud recording are **candidate requirements**, not approved scope. Product choices still needed:

- Select one physical camera/firmware for the first cohort. Treat indoor PTZ and outdoor models as separate qualification profiles unless one selected model genuinely covers both.
- Scope a responsive browser experience with ISP branding; native mobile is absent and OD-15 is open.
- Require secure onboarding, authenticated ownership, protected live view, logout/revoke, support diagnostics and recovery for any live pilot.
- Include two-way audio only after the sponsor confirms the ADR requirement and OD-10/22/24 plus physical speaker/microphone acceptance are resolved. It is not safe to substitute synthetic AUD-02B evidence.
- Defer SD/cloud recording from the earliest live-view pilot unless the owner explicitly prioritizes it and funds CAM-13 policy, storage, retention/deletion, consent, playback authorization, quota and operations work.
- Keep legacy RTSP/ONVIF/NVR/DVR integration as a **parallel optional track**, outside the first Wi-Fi ODM critical path. No selected gateway/NVR qualification is evidenced. AI face recognition and advanced anti-theft are later-phase candidates and create additional privacy/security scope.

## Assessment limitations and genuine blockers

No product source was changed; no build, unit/integration/browser test, mutation, runtime, WAN, container or CI execution occurred. The independent reviewers' comments and repository claims are not substitutes for checks. This task did not inspect external vendor rights, legal obligations, physical hardware, owner commitments, live services or cloud accounts.

Genuine blockers before a controlled physical pilot are: selected ODM and documented rights/firmware; protected Wi-Fi credential bootstrap; trusted tenant allocation and claim-secret delivery/recovery; an owner-approved OTA lifecycle (vendor-managed or platform-owned) with signing, staged rollout, failure recovery and rollback evidence; owner/security disposition and exact deployment proof for OD-06/OD-07; resolved OD-21 audit guarantee for sensitive mutations; selected identity/provider and tenant operations; physical talkback if retained; WAN/TURN behavior and cost; approved privacy/support/incident/data-location/SLO plan; exact-baseline acceptance evidence for auth, cross-tenant denial, direct-media bypass, effective revoke, restart recovery and subscriber playback. Recording adds a separate block if included.

The two blocked SUB-PILOT Python suites, optional D-Link source, hosted CI authorization, VVR assets/state and G4 equivalence remain as recorded. They are not silently converted into pilot passes or made wholesale prerequisites where a scoped alternative can establish the necessary product behavior.

## Independent review and documentation validation

The requested architecture/ODM and verification reviews found the following material gaps, which were incorporated before publication: add protected Wi-Fi credential bootstrap (CAM-02-FR-002) to physical onboarding; make CAM-06 OTA ownership and acceptance an explicit pilot decision/gate; correctly identify OBL-002 ID-01–14 as device credential lifecycle cases rather than subscriber sign-in; enumerate A05 ID-01–08 and A06 ID-09–14 in the proposed baseline; and state the historical four-subscriber result and its source-lineage limitation. The reviewers confirmed these corrections on re-review; their assessment is independent documentation review, not product acceptance or runtime evidence.

Documentation checks: all local Markdown links in the three deliverables resolve; the assessment maps all 23 unique backlog IDs; reviewer and product-source citations were checked for internal consistency; `git diff --check` passes. No implementation tests, builds, runtime checks, CI or containers were run, as required by the task boundary.

## Recommendation

Next task: **NEX-CAM-PILOT-SLICE-001 — exact-baseline synthetic end-to-end acceptance and decision reconciliation**. First bind a targeted runtime baseline to this product commit; reuse the current camera Compose/ODM-emulator topology and existing harnesses. Verify startup/ready, OIDC or approved deterministic identity fixture, tenant-bound claim, device enrollment/session, publisher readiness, authenticated playback with decoded frames, negative cross-tenant and direct-media attempts, logout/ownership revoke with an active viewer, restart recovery and no orphan resources. Record exact config/image/source identities and sanitized results. Include a talkback branch only if owner confirms it is pilot scope; include no recording. In parallel, obtain the ODM evidence packet and owner decisions, then execute the physical/LAN/WAN acceptance stages in the roadmap.

Run only checks required by that scoped acceptance contract; do not rerun every historical suite by default. This is a recommended next task, not authorization to begin it.
