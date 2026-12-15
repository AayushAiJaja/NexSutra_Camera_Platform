# NEX-CAM-SOLUTION-DISCOVERY-001 — solution consolidation brief

Status: PROPOSED discovery; owner approved publication and product direction, not execution of implementation or architecture freeze. Date: 2026-12-15. Source: owner conversation and assistant architecture gap assessment/review; not independent VVR. Starting main: 099d0828f252b6aba60d37204c8ba69734218da8.

## Owner decisions
- CAM-AD-001: Commercial V1 is a complete surveillance solution including local SD and cloud recording.
- CAM-AD-002: NexSutra cloud hosting is supported; ISP-hosted media/storage is optional, not mandatory for V1. Select one pilot deployment profile; hybrid/full ISP profiles remain candidates.
- CAM-AD-003: Support continuous local SD, event-based cloud and configurable continuous cloud recording. Continuous cloud is not unconditional. Recording policy is per camera, subject to entitlement, quotas and capacity. Cloud AI primarily processes selected frames/clips independently of recording mode; live view remains on demand. Delivery milestone for continuous cloud remains to be decided.

## Discovery scope and candidate requirements
Inventory current requirements, architecture, decisions, code, tests, reports and branches; reconcile exact commit-bound evidence. Preserve all existing IDs, 23 backlog entries and OBL-001–010; see [migration backlog](../migration/POST-MIGRATION-BACKLOG.md). Do not infer completion from historical evidence. Classify each capability as specified/designed/implemented/verified/deferred/missing with evidence and release allocation.

| Gap ID | Capability and questions |
|---|---|
| GAP-01 | Product scope: indoor PTZ/outdoor, white label, multi-camera, sharing, web/mobile, accessibility/localization, pilot vs commercial vs expansion; validate with owner/ISP. |
| GAP-02 | Identity, ownership, tenant isolation, account recovery, transfer/resale/reset, quarantine/retirement; explicit independent lifecycle state machines. |
| GAP-03 | Secure Wi-Fi bootstrap/reprovisioning, factory identity injection, protected credentials, manufacturing traceability, hardware revisions, installer/RMA/warranty workflows. |
| GAP-04 | ODM rights, SDK reproducible build, vendor-cloud independence, bootloader, secure boot, hardware encoders, audio, SD APIs, RF/electrical/environmental qualification, patch and component lifecycle. |
| GAP-05 | Signed OTA, signing key custody/rotation/recovery, staged rollout, rollback/recovery, interrupted update, firmware/cloud compatibility and end-of-life. |
| GAP-06 | Fleet telemetry, uptime, signal, CPU/memory/thermal, SD health, encoder health, diagnostics, remote restart, safe bulk operations and support access. |
| GAP-07 | Desired/reported configuration, acknowledgement, protocol versioning, capability negotiation, idempotency, offline reconciliation, command authorization. |
| GAP-08 | Media paths: direct ICE/STUN, TURN and MediaMTX fan-out; revocation per path, grants, multi-view, congestion/bitrate, keyframes, main/sub streams, native H.264/H.265 vs VP8, browser/mobile compatibility, licensing and transcoding economics. |
| GAP-09 | Two-way audio/PTT, echo/noise/latency, PTZ accuracy and reliability, microphone/privacy controls. |
| GAP-10 | SD/cloud recording modes off/event/continuous, circular buffers, pre/post event, timeline, remote SD playback, cloud playback/export, integrity, corruption/endurance, interrupted uploads, retention, encryption, quotas, schedules, resolution/bitrate, audio settings, bandwidth limits, failure alerts. |
| GAP-11 | Edge motion/human/object detection and hardware acceleration while encoding/recording/streaming; motion-triggered fallback; selected cloud frames/clips, confidence, tracking, deduplication, sampling, false positive/negative qualification; independent storage and inference; biometric privacy. |
| GAP-12 | Unified events, notifications, tamper/offline alerts, rules/scheduling, event metadata and correlation; advanced AI/security response deferred candidates. |
| GAP-13 | Network resilience: WAN/CGNAT, loss/jitter, router/password/IP changes, power/brownout, offline SD, cloud/TURN outage, backoff/reconnect storms, clock sync and timestamp integrity. |
| GAP-14 | ISP OSS/BSS contracts, entitlements/suspension, metering, tenant branding, bulk onboarding, support roles, migration; avoid building billing system. |
| GAP-15 | Threat model across device/control/media/storage/operations; audit, privacy/consent, least privilege, rate limits, credential expiry/rotation, secure deletion, SBOM, supply chain, vulnerability disclosure, incident response, regulatory and licence review. |
| GAP-16 | Deployment profiles and trust boundaries, backup/restore, schema evolution, observability, disaster recovery, capacity and per-camera cost; CMS optional for pilot if secure simpler deployment suffices. |
| GAP-17 | VVR continuous traceability, unit/SIL/QEMU/container/HIL/network impairment/load/field tests; physical optical/day-night/WDR, thermal, power, Wi-Fi, audio, PTZ, SD, outdoor and soak qualification; preserve draft VVR and outstanding obligations. |
| GAP-18 | Legacy ONVIF/RTSP/NVR/DVR gateway, future AI and security automation; defer scope explicitly, avoid premature generic IoT abstractions. |
| GAP-19 | Commercial operations: installation, field acceptance, incident/support escalation, maintenance lifetime, release compatibility, secure returns and retirement. |

## Review corrections (IR-01–13)
IR-01 define release boundaries; IR-02 progressive freeze; IR-03 measurable acceptance; IR-04 ODM evidence; IR-05 system threat model; IR-06 media economics; IR-07 lifecycle state machines; IR-08 hosting/tenancy; IR-09 quantified NFRs; IR-10 continuous verification; IR-11 avoid premature shared abstraction; IR-12 reconcile existing evidence; IR-13 release and maintenance. These are review inputs, not confirmed code defects or independent reviewer acceptance.

Candidate NFRs for owner review (not commitments): p95 startup <=3s, glass-to-glass <=1s, one-way talkback <=500ms, reconnect <=30s after restoration, offline detection <=90s, media revocation <=5s, 7-day soak, zero unauthorized cross-tenant access, initial 5,000-camera control plane, 99.9% monthly control-plane availability, database RPO <=15min/RTO <=2h, OTA success target >=99%. Define conditions, sample size, workload and evidence; five devices cannot establish fleet-level reliability.

## Master plan structure (candidate)
Eight workstreams: WS-01 architecture/requirements; WS-02 cloud platform; WS-03 embedded/ODM; WS-04 subscriber experience; WS-05 ISP operations/infrastructure; WS-06 verification/qualification; WS-07 pilot/commercial readiness; WS-08 expansion. Map original proposed 25 packages and existing tasks into these, not duplicate them. Milestones M0 consolidation, M1 engineering qualification, M2 physical ODM, M3 pilot readiness, M4 TechMind pilot, M5 commercial readiness, M6 expansion; allow parallel work and continuous verification. TechMind pilot readiness is not a paid commitment.

Progressive architecture baselines: A1 logical scope/responsibilities/trust; A2 interfaces/contracts (hardware-dependent portions conditional); A3 physical hardware/firmware after ODM evidence; A4 deployment after capacity/ISP validation. No freeze before owner approval. Candidate outputs: product specification, system architecture, architecture decisions, implementation master plan, canonical requirements traceability JSON, verification/acceptance plan. Reuse existing authoritative files rather than duplicating. Each requirement maps to release, workstream, dependency, acceptance method, evidence and disposition.

Recording economics: 5,000 cameras at 1.5 Mbps for 7 days continuous = 567 decimal TB raw; at 5% event duty cycle = 28.35 TB. Mixed mode fraction = continuous subscriber fraction + remaining fraction * event duty cycle. Excludes audio, overhead, replication, live views and peak bursts. Validate actual duty cycle, retention and costs. Continuous cloud recording must be separately capacity-qualified.

## Execution and acceptance
1. Inspect repository and applicable NEAF guidance; identify authoritative artifacts, exact baseline and gaps. Produce evidence-backed gap register, current-vs-target architecture and owner decision list.
2. Stop for owner decisions; no implementation or automatic approval of candidate requirements.
3. Separately authorize NEX-CAM-SOLUTION-BASELINE-001 to consolidate architecture, plan and acceptance strategy.
4. Separately authorize independent NEX-CAM-SOLUTION-VVR-001; resolve findings, then owner acceptance and optional annotated solution-baseline tag (not software release).
5. Existing authorized work continues unless material conflict is identified; do not alter its branches or authorization.

Publication only: no code/config changes, tests, provisioning, CI activation, merges, tags or closure of obligations. Discovery execution requires applicable NEAF authorization. This brief is not a complete repository audit, frozen architecture, or formal VVR.
