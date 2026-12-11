# Requirements Traceability

## Machine-readable artifacts

- `contract-inventory.json`: all contract IDs, owners, dependencies, current status and requirement/test IDs.
- `requirements.json`: one row per numbered functional and measurable non-functional requirement with exact acceptance clause, interface owner, stable interface IDs when defined, boundary classifications, interface disposition or non-interface rationale, pilot priority, test and gate field.
- `test-traceability.json`: one row per test ID; all statuses are **NOT RUN** for this documentation task.
- `implementation-readiness.json`: requirement-by-requirement boundary classification, minimum logical interface contract or non-interface rationale, pilot priority, linked test details, acceptance gate, and unresolved approval/implementation conditions.
- `interfaces.json` and `component-dependencies.json`: interface inventory and logical dependency graph. The original 117 rows without mapped operations now have 75 proposed logical boundary contracts and 42 architecture-approved non-interface rationales. The proposed logical IDs in `implementation-readiness.json` are not deployed routes or approved API paths. A mapped ID never counts as implementation evidence.
- `requirements.json` selected rows now include `pilot_contract_trace`; `test-traceability.json` selected rows include `pilot_test_ref`. Both preserve existing IDs and execution statuses. Detailed P0 procedures are in [the pilot contract supplement](22-pilot-contract-completion.md); `interfaces.json` references the schema artifact `pilot-interface-schemas.json`.

Unique counts: 36 contract IDs; 108 functional requirement IDs; 36 measurable NFR IDs; 108 test IDs. IDs are generated in contract order. No implementation or test pass is implied.

## Business capability → contract → component → test → gate

| Business capability | Contract | Interface / implementation component | Test families | Acceptance gate |
|---|---|---|---|---|
| Device identity and secure connectivity | CAM-01–03 | Device identity service, `internal/cameraconnectivity`, firmware agent | Unit, device integration, credential adversarial, WAN | 1 prototype; 2 pilot candidate |
| Camera onboarding and capability | CAM-02,04,07,22 | Claim API, ODM bootstrap, `internal/adapters/onvif`, device registry | Claim flow, physical device, reset/reclaim, capability compatibility | 2 |
| Configuration, control and OTA | CAM-05–07 | Typed command API, device channel, updater | Authorization, idempotency, timeout/reconciliation, OTA interruption/recovery | 2/3 |
| Live media and traversal | CAM-08–11,23 | Media API/session coordinator, MediaMTX, Pion/WHIP/WHEP, ICE/TURN | Publisher/auth, decoded browser frames, multi-viewer, NAT and resource tests | 1 lab; 2/3 network |
| Two-way audio | CAM-12 | Audio session/control, WebRTC/WHIP/WHEP, device audio capability | Track, audible path, permission, arbitration, release, physical device | 2/3 if ADR requirement retained |
| Recording/events | CAM-13–14 | Recording and event/notification APIs/storage | Consent, authorization, retention/delete, dedupe, provider failure | Later premium scope; Gate 4 |
| Subscriber/ownership/experience | CAM-15–18 | IdP adapter, ownership API, browser/mobile SDK | Login/token, IDOR/cross-tenant, revoke-active-session, browser and OS lifecycle | 2 pilot; 4 full product |
| ISP operation and tenant product | CAM-19–21,34 | Tenant/admin APIs, brand config, optional OSS/BSS adapter | tenant isolation, operator RBAC/audit, second-ISP clean deployment | 2 single tenant; 4 multi-ISP |
| Registry, persistence and reliability | CAM-22–24,28 | Camera registry/twin, DB, session lifecycle | restart/restore, stale reconciliation, migration and cleanup | 2/3 |
| Security, observability, deployment | CAM-25–27,36 | metrics/log/audit, runtime deployment, data governance | security adversarial, log redaction, restore, privacy/deletion | 2/3/4 by exposure |
| Quotas, commercial capacity and pilot | CAM-30,33,35 | quota/metering API, operations and cost workbook | exact threshold/admission, reconciliation, incident drill, load/cost evidence | 3 pilot; 4 sale |
| Validation infrastructure | CAM-31–32 | VirtualCamera, MediaMTX, Playwright, Go test suites and CI | unit, API, browser functional, lab E2E, WAN, hardware, security | All gates |

## Traceability gaps and decision flags

Every numbered requirement now has a boundary disposition, linked verification method, test ID and gate. The generated logical interface drafts still require owner approval and implementation; requirements with architecture-approved non-interface rationales require their named acceptance evidence. Execution evidence must add commit, binary/image digest, config fingerprint, environment class, artifacts, status and reviewer. No test execution is claimed.

No circular dependency is required by the logical graph. Tenant identity, API governance and device registry may be cross-cutting: avoid dependency inversion by defining stable domain interfaces and trusted context. Optional ISP identity/billing adapters consume camera product contracts; core camera services must not call the ISP platform as a prerequisite.

