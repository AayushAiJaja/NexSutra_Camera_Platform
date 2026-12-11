# Implementation Readiness Assessment

**Assessment date:** 2026-10-13
**Contract set:** NXS-CAMERA-CONTRACTS v1.0.0-proposed
**Overall classification: NOT_READY**

This is a documentation and architecture assessment. It does not implement product code, execute product/runtime tests, approve the provisional ADR, or amend frozen ISP specifications. `implementation-readiness.json` is the row-level traceability artifact for all 144 normative requirements. Test statuses remain NOT RUN.

## Disposition of the original 117 traceability gaps

| Result | Count | Meaning |
|---|---:|---|
| Original requirements without mapped operation | 117 | Baseline count from the prior audit. |
| Traceability classification gaps addressed | 117 | Every row has a boundary disposition and is linked to verification evidence and a gate. |
| Minimum logical boundary contracts drafted | 75 | Includes input/trigger, result/effect, errors, owner, authorization, timeout/retry and compatibility. They are proposals, not approved or deployed endpoints. |
| Architecture-approved non-interface rationales | 42 | Six CAM-07/CAM-32 process requirements and all 36 NFR measurement obligations need supplier/process/measurement evidence, not separate runtime endpoints. Product/domain owners still approve the underlying evidence and targets. |
| Approved production interfaces | 0 | No new interface has product/security/domain approval or implementation evidence from this task. |
| Original requirements still awaiting implementation or verification evidence | 117 | 75 proposed interfaces need owner approval and implementation; 42 non-interface requirements need their specified acceptance evidence. Tests remain NOT RUN. |
| Implementation-ready / verified requirements | 0 | Existing partial lab implementations do not substitute for requirement-level acceptance. |

Thus the traceability classification gap is closed in draft form for all 117 items; implementation readiness remains unresolved. A named interface, even a complete logical contract, is not evidence of implementation, authorization enforcement or test success. See machine artifact `implementation-readiness.json` for every requirement, test details and disposition.

## Requirement classification and unresolved status

- Total normative requirements: **144** (108 FR + 36 NFR).
- Pilot-blocking requirement rows: **113**; this is a scope count, not a claim that each is a confirmed defect.
- Pilot-optional: **8**.
- Commercial-release-required: **15**.
- Future: **8**.
- Existing operation mappings: **27**; logical boundary drafts: **75**; non-interface rationales: **42**.

### Boundary type counts (overlapping)

| Boundary | Requirement assignments |
|---|---:|
| `CONFIGURATION_SCHEMA` | 68 |
| `DEVICE_PROTOCOL` | 36 |
| `EVENT_OR_MESSAGE` | 28 |
| `EXTERNAL_API` | 72 |
| `HARDWARE_OR_ODM_REQUIREMENT` | 28 |
| `INTERNAL_GO_INTERFACE` | 36 |
| `OPERATIONAL_PROCEDURE` | 72 |
| `PERSISTENCE_CONTRACT` | 64 |
| `SECURITY_POLICY` | 110 |
| `STATE_MACHINE_INVARIANT` | 68 |

Multiple classes are intentional where a single requirement crosses policy, protocol, persistence or operations boundaries. The JSON entry includes the requirement-specific rationale and logical interface fields. Proposed logical IDs use `BC-CAM-...`; they are catalog identifiers in this assessment only, not public endpoints or approved Go package names.

## Minimum pilot contract subset

The subset below is required for the stated TechMind pilot objectives. Requirements inherit their priority at row level in JSON; commercial and future functionality is excluded unless explicitly listed as a pilot dependency.

| Pilot capability | Minimum contract domains / requirements | Pilot classification and evidence condition | Open decisions |
|---|---|---|---|
| Secure ODM camera onboarding | CAM-01, CAM-02, CAM-04, CAM-06, CAM-07, CAM-22, CAM-26, CAM-36 | All listed requirements are PILOT_BLOCKING; physical model/firmware, claim, trust and reset evidence required. | OD-03, OD-04, OD-05, OD-18 |
| Camera-to-cloud connectivity | CAM-01, CAM-03, CAM-22, CAM-27, CAM-28 | PILOT_BLOCKING; authenticated outbound channel, reconnect and authoritative registry state. | OD-05, OD-09, OD-13 |
| Live video publish and remote view | CAM-08, CAM-09, CAM-10, CAM-15, CAM-16, CAM-23, CAM-26, CAM-29 | PILOT_BLOCKING; media publisher and viewer grants must be enforced at media boundary. | OD-01, OD-06, OD-07, OD-08, OD-09 |
| Subscriber and camera authorization | CAM-15, CAM-16, CAM-19, CAM-26, CAM-29 | PILOT_BLOCKING; trusted identity, ownership, sharing, tenant policy and active revocation. | OD-02, OD-03, OD-06, OD-07, OD-14 |
| Multi-camera operation | CAM-04, CAM-08, CAM-09, CAM-11, CAM-30-FR-002 | PILOT_BLOCKING; per-camera/session limits; isolated lifecycle and contention evidence. | OD-17, OD-20 |
| Two-way audio | CAM-04, CAM-12, CAM-16, CAM-26 | PILOT_BLOCKING while provisional ADR remains unchanged; physical audio capability and talker policy required. | OD-10 |
| Camera lifecycle and recovery | CAM-02, CAM-03, CAM-06, CAM-22, CAM-24, CAM-28 | PILOT_BLOCKING; reset, reconnect, OTA/recovery, durable state and orphan cleanup. | OD-03, OD-04, OD-05, OD-12 |
| ISP tenant administration | CAM-19, CAM-21, CAM-22, CAM-25, CAM-26 | PILOT_BLOCKING; pilot may use a single-tenant isolated deployment, but tenant scope/admin audit remains required. | OD-14 |
| Monitoring and diagnostics | CAM-25, CAM-28, CAM-31, CAM-32, CAM-33 | PILOT_BLOCKING; distinguish process/path/media state and operate incident/failure procedures. | OD-17 |
| Secure deployment and pilot acceptance | CAM-23, CAM-24, CAM-26, CAM-27, CAM-32, CAM-33, CAM-36 | PILOT_BLOCKING; private management, secrets, failure/rollback, consent, legal review and explicit acceptance. | OD-13, OD-18 |

### Priority disposition by contract

- **PILOT_BLOCKING:** CAM-01, CAM-02, CAM-03, CAM-04, CAM-06, CAM-07, CAM-08, CAM-09, CAM-10, CAM-11, CAM-12, CAM-15, CAM-16, CAM-17, CAM-19, CAM-21, CAM-22, CAM-23, CAM-24, CAM-25, CAM-26, CAM-27, CAM-28, CAM-29, CAM-30, CAM-31, CAM-32, CAM-33, CAM-36
- **PILOT_OPTIONAL:** CAM-05, CAM-20
- **COMMERCIAL_RELEASE_REQUIRED:** CAM-18, CAM-30, CAM-34, CAM-35
- **FUTURE:** CAM-13, CAM-14

Contract-level grouping is a convenience; the requirement-level overrides are authoritative. In particular, `CAM-30-FR-002` quota admission is pilot-blocking while metering/reconciliation requirements are commercial-release work. PTZ/control (`CAM-05`) and optional billing integration (`CAM-20`) are pilot-optional; the pilot can expose only verified capabilities and run standalone. Native mobile (`CAM-18`), recording/events (`CAM-13/14`) and full commercial metering/packaging (`CAM-30/34/35`) are not prerequisites to a bounded browser-based live-view pilot. Two-way audio remains pilot-blocking while the provisional ADR requires it; changing that requires product-owner/ADR approval.

## Pilot-blocking gaps

1. **ODM and firmware:** no selected physical model, signed endpoint/customization/OTA/redistribution/security-support rights, secure identity evidence, capability matrix or physical test report. `CAM-07` is a supplier qualification prerequisite; CAM-01/02/04/06 must then pass on that device.
2. **Production identity and claim:** the repository contains a device connectivity prototype and demo subscriber paths, not production subscriber identity, device credential lifecycle, or a proven claim/recovery flow.
3. **Media authorization:** local MediaMTX paths are directly accessible in the lab. No decision or evidence proves per-viewer publisher/read authorization, direct-path denial, or active revocation. Do not expose a pilot until OD-06/07 pass.
4. **Public-network traversal:** production TURN provider/listeners/credential policy, regional deployment and representative Nepal home/CGNAT path evidence are absent (OD-01/08/09/13).
5. **Two-way audio:** lab POCs do not prove physical ODM microphone/speaker routing, permission/arbitration or CAM-16 authorization (OD-10).
6. **Durable tenant state:** camera persistence/system-of-record, tenant deployment model, backup/restore and reconciliation decisions remain open (OD-12/14).
7. **Operations and privacy:** approved pilot cohort, support hours/runbooks, incident/rollback criteria, data retention/consent and Nepal/jurisdictional legal review are absent (OD-13/18).
8. **Performance and release approval:** all NPR targets remain proposed. No target or cohort limit is approved (OD-17).

## ODM dependencies

A physical ODM is a hard blocker for Gates 2 and 3. Require the exact SKU, hardware revision, firmware version, endpoint/cloud independence rights, key provisioning and secure storage evidence, signing/OTA and rollback behavior, media/audio/control capability matrix, support/security response terms, redistribution rights and commercial terms. A VirtualCamera, RTSP/ONVIF read, or MediaMTX lab result cannot close these conditions. See [ODM prerequisites](12-odm-integration-prerequisites.md) and [CAM-07](functional/CAM-07-odm-integration.md).

## Performance decisions

All 20 NPR entries are still proposals. [20-performance-target-decisions.md](20-performance-target-decisions.md) records the metric boundary, rationale, method, environment, cost implication, recommended pilot target and approval owner for each. None is approved as an SLO. The 5-second startup and 5-second revocation values are proposed test oracles only.

## Recommended first implementation contract

**CAM-07 — ODM Integration and Certification** is first because device identity, bootstrap, firmware, media, audio, control and security requirements depend on actual firmware and contractual access. Its dependency graph has no hard prerequisite; its acceptance tests require a candidate selection, not a prior implementation. Obtain and verify the vendor evidence packet, then run `CAM-07-TC-001`, `CAM-07-TC-002`, and `CAM-07-TC-003` against signed documents and a physical candidate. In parallel, obtain product/security approval for CAM-29 API conventions and CAM-15/16 identity/authorization policy. If no candidate meets CAM-07, stop before device integration and revisit the product/ODM decision.

## Validation and evidence

- Machine audit: **PASS** — 144 unique requirement rows, each linked to a test ID, verification method, boundary disposition and acceptance gate; 108 test IDs remain NOT RUN.
- Dependency ordering: **PASS** — inventory and component DAG agree; 88 hard edges, no self-edge or cycle.
- Interface compatibility: **PARTIAL** — 27 requirement rows map to existing/proposed operation IDs; remaining logical contracts are proposals and include common authorization/error/timeout/compatibility obligations. This does not prove runtime compatibility.
- Shared-state ownership: **PARTIAL** — owning contract/service recorded; database/system-of-record and transaction semantics remain unresolved for CAM-24/22/19.
- Authentication/authorization: **BLOCKED** for pilot — CAM-15/16 policies are specified; implementation and API/media boundary enforcement are not verified.
- Error/timeout semantics: **PARTIAL** — stable error vocabularies and proposed timeout/reconciliation rules recorded; operation-specific deadlines and owner approval still required.
- Testability: **PARTIAL** — every requirement maps to one of 108 specified test cases and required evidence; no tests executed for this documentation task.
- Pilot blockers: **PRESENT** — see list above and OD-01 through OD-18.
- Product/runtime/Go/browser/ODM/WAN tests: **NOT RUN** by scope.
- Mermaid rendering: **NOT RUN** unless a renderer is found installed; static block and reference checks are not parser validation.
- Frozen ISP specifications and product code: **unchanged**.

## Decisions requiring product-owner approval

- Select the candidate ODM/model and accept vendor rights, security support and firmware lifecycle (`OD-04`, `OD-05`).
- Approve identity source, claim/transfer/recovery policy and role/action matrix (`OD-02`, `OD-03`).
- Choose and security-approve media authorization/revocation design before implementation (`OD-06`, `OD-07`).
- Approve MediaMTX-first pilot and decide separately whether/when P2P may be introduced (`OD-01`, `OD-08`).
- Select TURN and hosting/data region after cost and WAN evidence (`OD-09`, `OD-13`).
- Confirm two-way audio remains mandatory and select concurrency policy (`OD-10`).
- Approve tenant isolation/deployment model and persistence ownership (`OD-12`, `OD-14`).
- Decide responsive-browser pilot vs native application requirement (`OD-15`).
- Approve performance profile and pilot cohort/support limits (`OD-17`).
- Obtain Nepal legal review before customer data collection (`OD-18`).
- Confirm scope exceptions for optional PTZ/billing and future recording/events.

