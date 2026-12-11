# NexSutra Wi-Fi Camera Platform — Contract Set

**Contract set:** `NXS-CAMERA-CONTRACTS` **Version:** 1.0.0 **Status:** Proposed; product-owner and architecture approval required for contract-set adoption. **Historical evidence baseline:** branch `main`, HEAD `766f3a9508b564715d5d721fbb2048e43a99cf94`, inspected 2026-10-12. Later implementation evidence is recorded in the [current engineering status](../ENGINEERING-STATUS.md) and linked milestone notes; the historical contract baseline is not a statement of current source status.

This collection defines implementation boundaries for the ISP-branded NexSutra camera product. It is deliberately separate from the frozen ISP middleware specifications in `isp_management_abstraction/docs/01-product-architecture.md` through `08-deployment-discovery-onboarding.md`. It does not amend those specifications or authorize code changes. Camera-only operation remains independent of ACS, OSS/BSS, OLT, BNG, RADIUS, and other network-management systems; optional ISP integrations are adapters.

## Contents

- [00 Product scope](00-product-scope.md)
- [01 Current implementation assessment](01-current-implementation-assessment.md)
- [02 End-to-end architecture](02-end-to-end-architecture.md)
- [03 Contract index](03-contract-index.md)
- [04 Dependency map](04-dependency-map.md)
- [05 Implementation roadmap](05-implementation-roadmap.md)
- [06 Readiness gates](06-readiness-gates.md)
- [07 Risk register](07-risk-register.md)
- [08 Open decisions](08-open-decisions.md)
- [09 Build versus buy](09-build-vs-buy.md)
- [10 Commercial readiness](10-commercial-readiness.md)
- [11 End-to-end journeys](11-end-to-end-journeys.md)
- [12 ODM integration prerequisites](12-odm-integration-prerequisites.md)
- [13 Requirements traceability](13-requirements-traceability.md)
- [14 Verification strategy](14-verification-strategy.md)
- [15 Assumptions and evidence](15-assumptions-and-evidence.md)
- [16 Interface inventory](16-interface-inventory.md)
- [Production readiness checklist](17-production-readiness-checklist.md)
- [Functional contracts](functional/README.md)
- [Implementation readiness assessment](19-implementation-readiness.md)
- [Performance target decisions](20-performance-target-decisions.md)
- [Contract reconciliation and pilot handoff](21-contract-reconciliation.md)
- [Pilot interface, lifecycle, and acceptance completion](22-pilot-contract-completion.md)
- [CAM-OWN-05A design and implementation record](../design-proposals/CAM-OWN-05A.md)
- [Current engineering status](../ENGINEERING-STATUS.md)

Machine-readable artifacts: `contract-inventory.json`, `requirements.json`, `test-traceability.json`, `interfaces.json`, `pilot-interface-schemas.json`, `component-dependencies.json`, and `implementation-readiness.json` at this directory level. Counts are 36 contracts, 144 normative requirements (108 FR + 36 NFR), 108 existing acceptance cases, and 35 interface IDs including 17 selected pilot schema profiles. The readiness assessment records the prior 117 unmapped rows as 75 proposed logical boundary contracts plus 42 architecture-approved non-interface rationales. The historical contract-authoring task did not run product tests. CAM-OWN-05A tests and remaining gates are recorded in current engineering status.

## Authority and change control

The frozen ISP specs remain authoritative for their domain. The camera ADR at `isp_management_abstraction/docs/decisions/ADR-camera-hybrid-media-topology.md` is **PROVISIONALLY ACCEPTED**, and its own header says **Implementation authorization: NOT GRANTED**. The camera roadmap is proposed, not an implementation authorization. Where this contract set clarifies or conflicts with either, record the conflict in `08-open-decisions.md`; do not silently revise either source. Before implementation, approve the contract set and issue phase-specific authorization.

The review artifacts under `docs/reviews/2026-10-12-camera-platform-contracts-766f3a9/` record evidence review and independent specialist inputs. They do not replace the normative contracts here.

## Status vocabulary

`IMPLEMENTED_AND_VERIFIED`, `IMPLEMENTED_PARTIALLY_VERIFIED`, `PROTOTYPE_ONLY`, `CONTRACT_ONLY`, `NOT_IMPLEMENTED`, `DEFERRED`, and `UNKNOWN` describe observed evidence at the baseline. Lab evidence is never equivalent to pilot, security certification, ODM compatibility, or production readiness.

## Requirement and test conventions

Normative statements use SHALL. IDs are stable: `CAM-XX-FR-NNN` and `CAM-XX-TC-NNN`. Every FR and TC is contract-level acceptance criteria; tests are currently **NOT RUN** in this documentation task. Numeric targets not present as approved product SLOs are explicitly `PROPOSED — REQUIRES VALIDATION`.

## Independent review

Architecture, media/security, and ODM/ISP/deployment reviews were delegated to native subagents. Their evidence is reconciled in the assessment and review artifacts. Reviews were read-only; no specialist modified the repository.
