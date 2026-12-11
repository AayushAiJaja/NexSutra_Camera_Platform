# NEX-ODM-ACCEPTANCE-HARNESS-003A-C1 — Credential lifecycle runner and evaluator

**Task:** `NEX-ODM-ACCEPTANCE-HARNESS-003A-C1`  
**State:** Authorized C1 implementation; decisions inherit parent requirements  
**Repository:** `rupesh007/techmind_project_docker_space`  
**Base branch / revision:** `codex/nex-odm-acceptance-harness-001` at `e69e1556528ab320525cee8ea52210f26ec72404`  
**Task branch:** `codex/nex-odm-acceptance-harness-003a-c1`  
**Authorization start:** `2026-12-09T20:32:35Z`; expiry no later than `2026-12-10T20:32:35Z`  
**Parent task:** `NEX-ODM-ACCEPTANCE-HARNESS-003A`; this slice does not start 003B.

## 1. Purpose and precedence

Integrate `ODM3-TC-ID-01` through `ODM3-TC-ID-14` into the canonical acceptance runner and authoritative evaluator so that every case is present in the mandatory denominator, has a controlled disposition, carries host-established identity/source/run/specification context, and cannot pass on incomplete or untrusted evidence. This specification supplements the existing parent acceptance requirements. `NEX-ODM-ACCEPTANCE-SPEC-001@1.1.0`, `NEX-ODM-ACCEPTANCE-SPEC-002@1.0.0`, `NEX-ODM-ACCEPTANCE-SPEC-003@1.0.1`, `NEX-ODM-ACCEPTANCE-HARNESS-003A@1.0.1`, the case mapping and case traceability at the base revision, `NEX-ODM-VERIFIER-INTEGRITY-SPEC-001`, its schema v1.2.0, and `NEX-ODM-COMMAND-RACE-SPEC-001` remain authoritative. Where this C1 document is silent, parent requirements control. No acceptance criterion is weakened or removed.

Normative terms **MUST**, **MUST NOT**, and **SHALL** are mandatory. Registration is not execution. A case that lacks its complete required execution and observations is `BLOCKED` or `NOT_RUN`; it cannot be promoted to `PASS` by a helper result, HTTP status, smoke run, or test fixture.

## 2. Baseline reconciliation

- PR #10 is open and draft; its exact remote head is `e69e1556528ab320525cee8ea52210f26ec72404`, matching the authorized expected base. The current task branch is created from this object.
- Current remote `main` is `844fffc35a766b5aeef6240e98abcb4ce2e2f043`, advanced from common ancestor `21b147ae0047d9bdd42f851a7a9a8c03721dc79b` by `eda68ec` and `844fffc`. That delta contains deployment/VVR documentation and vendor reference manuals only; it has no path overlap with the C1 runner, evaluator, case mapping or evidence contracts. C1 is stacked on PR #10’s branch as instructed and does not rebase or change PR #10.
- The prior executable candidate is `5e78cad9b2c8f824573200c9bb6537eb354e285b`; its evidence is historical and does not qualify this task SHA.
- Baseline source review confirms no import/registration/call of `identity_cases` or `ODM3-TC-ID-*` in the canonical runner/evaluator. The evaluator's strict ODM path is currently selected using the older `ODM-ACC-` prefix, so C1 identifiers require explicit strict schema dispatch.
- The existing helper observes only identities A/B and omits global/task-owned credential, ownership and connection-ticket state; it leaves ambient proxy handling enabled; some failing `subcheck_status` values are hidden beneath top-level `BLOCKED` aggregation. These gaps are to be reproduced and fixed only in harness/evaluator code.

## 3. Authorized implementation scope

The authorized implementation is limited to the following files/areas where necessary:

- Canonical orchestration: `isp_management_abstraction/scripts/run-subscriber-acceptance.py`.
- Credential lifecycle fixture: `simulators/mobile-client/fixtures/acceptance/identity_cases.py`.
- Canonical result evaluator and existing evidence schema: `simulators/mobile-client/odm_acceptance_verifier.py`, `docs/camera-platform/acceptance/NEX-ODM-VERIFIER-INTEGRITY-SCHEMA-001.json`.
- Focused runner/evaluator/helper tests and disposable mutation support under `simulators/mobile-client/`.
- Case registration/traceability and sanitized task evidence/report specified for C1.

The existing parent case mapping remains the source of each case's normative steps, evidence level, timeout and expected behavior. Runtime registration SHALL load/verify that mapping or preserve a generated representation with a deterministic consistency check; C1 MUST NOT create a contradictory second case definition.

## 4. Prohibited changes

- Do not start HARNESS-003B, C2, C3, or any unrelated phase.
- Do not merge PR #10 or the C1 stacked PR; do not change or force-push the integration branch.
- Do not change production credential authorization semantics, public APIs, identity policy or lifecycle thresholds. A production defect requires a reproduced failure, failing regression, security review, separate specification update where required, and owner approval if the trust boundary or policy would change.
- Do not claim that helper/unit/component tests satisfy a case whose mapping requires canonical live or two-agent evidence.
- Do not fabricate observer results, expected identities, host inventories, authenticated sessions, lifecycle barriers, or passing case evidence.
- Do not publish credentials, token values, private keys, authorization headers, session cookies, connection tickets or raw browser/session artifacts.
- Do not claim full M01–M19 mutation qualification, complete 003A qualification, parent HARNESS-003 closure, physical ODM qualification, or independent runtime qualification from this C1 task.
- Do not modify unrelated ISP subsystems, neighboring project repositories, global dependencies, Docker state unrelated to this task, branch protections, secrets, or CI workflows.

## 5. Normative C1 requirements

The machine-readable counterpart `NEX-ODM-ACCEPTANCE-HARNESS-003A-C1.json` is normative with this document and is validated by `NEX-ODM-ACCEPTANCE-HARNESS-003A-C1.schema.json`.

1. **C1-REQ-001 — Complete registration.** Register each canonical `ODM3-TC-ID-01..14` exactly once in the runner's required case set and evaluator registry. Preserve parent case IDs, requirement IDs, evidence levels, timeouts and expected outcomes. Missing/duplicate/unregistered cases fail closed.
2. **C1-REQ-002 — Explicit dispositions.** Canonical results use only `PASS`, `FAIL`, `ERROR`, `BLOCKED`, `NOT_RUN`, `INCONCLUSIVE` internally and map to parent statuses without treating any non-PASS as satisfying mandatory qualification. A case without a complete handler/observation remains BLOCKED or NOT_RUN.
3. **C1-REQ-003 — Host-established context.** The host establishes exact source SHA/fingerprint, run ID, isolated project ID, specification tuple/digest, case and requirement IDs, expected devices/cameras/subscribers/tenants, credential versions/generations, and artifact inventory before child execution. The child cannot redefine expectations.
4. **C1-REQ-004 — Identity and correlation binding.** Each result binds actual observed device, camera, subscriber, tenant, credential version/generation, session generation, publisher, reader and command correlation identities to the host tuple when applicable. Missing, malformed, contradictory, duplicate, stale, cross-run or foreign observations are controlled non-PASS.
5. **C1-REQ-005 — Complete denial side effects.** Denial cases compare task-owned before/after inventories for credentials, ownership/claims, connection tickets, sessions, publishers, readers and commands as applicable; attempted identities are separately recorded. An unchanged A/B pair alone is insufficient if an unauthorized third identity or resource could be created. Unaffected peer continuity is required where specified.
6. **C1-REQ-006 — Canonical observation boundary.** PASS requires observations from canonical runtime interfaces or approved authoritative host observation mechanisms. Child-authored/fabricated inventories and helper-only results cannot qualify a canonical case. The evidence explicitly distinguishes supported, blocked and not-run portions.
7. **C1-REQ-007 — Safe helper transport.** The helper preserves certificate and hostname verification, rejects redirects, prevents ambient proxy routing/endpoint escape, enforces the isolated service identity, uses task-local otherwise-valid credentials for swap/expiry/rotation tests, and returns bounded sanitized outcomes.
8. **C1-REQ-008 — Sub-observation integrity.** Multi-direction and multi-step observations are individually retained and bound. Any failed mandatory sub-observation makes the case FAIL; a top-level BLOCKED or aggregate result cannot mask it. HTTP denial alone does not prove absence of side effects.
9. **C1-REQ-009 — Source-bound evidence.** Every authoritative result binds source SHA/fingerprint, run, project, specification revision/digest, case and requirement IDs, host expected identities, actual observations, credential generation/action, UTC and monotonic times, sanitized outcomes, before/after state, peer continuity, cleanup receipt and exact artifact digests. The evaluator independently validates all bindings and rejects replay, malformed data, duplicate records, missing/tampered artifacts and wrong tuples.
10. **C1-REQ-010 — Fail-closed gate.** Every mandatory case and sub-observation must have valid required-level evidence. `BLOCKED`, `NOT_RUN`, `ERROR`, `INCONCLUSIVE`, missing, skipped or helper-level evidence cannot satisfy a canonical mandatory gate. Smoke cannot be promoted to full qualification; cleanup failure prevents the applicable gate from passing.
11. **C1-REQ-011 — Credential confidentiality.** Evidence and diagnostics are allowlisted and sanitized. Synthetic canaries MUST be scanned across PASS, FAIL, ERROR, exception, debug, artifact and mutation paths. No secret value is permitted in published output; any leak blocks qualification.
12. **C1-REQ-012 — Canonical-path tests.** Positive and negative controls exercise the actual case orchestration, evaluator ingestion, artifact validation, run summary and final aggregate—not merely helper predicates. Every requested attack mutation must reach its intended validation boundary and assert the intended failure signature.
13. **C1-REQ-013 — Targeted mutations and restoration.** Execute targeted C1 mutations for registration, identity/source/run binding, missing observations, third-identity effects, hidden sub-failures, helper-to-live promotion, artifact tampering, secret filtering and cleanup. Use disposable copies, verify restoration, rerun VI-MUT-001..008 if an affected path changed, and preserve explicit results. H3-MUT-001/002 may be NOT_RUN only where their active runtime path belongs to C2. No critical C1 mutation may survive for C1 completion.
14. **C1-REQ-014 — Regression, smoke and reviews.** Run the existing 196-test Python inventory, all focused tests, applicable Go unit/race/vet and PostgreSQL tests, applicable VI controls, targeted mutations and one sequential secure two-agent smoke when resource gates allow. Obtain security/privacy and verification review against the exact final executable candidate. Review/execution authority and limitations are reported accurately.
15. **C1-REQ-015 — Honest dispositions and publication.** Update the ID-01..18 disposition and parent gate matrices without replacing prior evidence. Publish sanitized evidence and the report on an isolated PR targeting the integration branch. Record exact executable/source and publication SHAs, hosted CI status, resource/cleanup evidence, unresolved cases and owner decisions. Close C1 authorization after publication and stop; do not start 003B.

## 6. Evidence contract and privacy

Every emitted C1 record is a closed object. At minimum it binds `task_id`, parent task/specification tuple, C1 spec identity/revision/digest, source SHA/fingerprint, `run_id`, isolated `project_id`, `case_id`, requirement IDs, required evidence level, disposition, host expected identity digest/reference, actual observed identity tuple, credential version/generation/action (never secret), session generation, publisher/reader/command correlation where applicable, UTC and monotonic timing, sanitized request/error class, before/after inventory digests and side-effect verdict, peer continuity, cleanup receipt, exact artifact list and SHA-256 values, and `evidence_authority` classification.

Artifact integrity is not issuer authenticity. Browser/container output is untrusted. Host inventory and canonical runtime observations are trusted only to the extent declared by the parent trust boundary. Do not claim cryptographic authenticity unsupported by the existing verifier.

## 7. Verification and mutation traceability

The JSON specification maps each C1 requirement to canonical test IDs and targeted mutation IDs. Required negative controls are the 18 cases listed in the user authorization: omitted and duplicate case; wrong source/fingerprint, run/project, spec, device/camera/subscriber/tenant; absent session/publisher/reader; fabricated observer/third identity; hidden failed subcheck; HTTP-only proof; missing/tampered artifact; replay; secret leakage; cleanup failure; helper evidence promoted to live; mandatory case made optional. Positive controls accept complete valid evidence. Each control must assert the final integrated disposition and targeted failure reason.

Mutation runs use one isolated task-owned source copy at a time, require an unmodified positive baseline, record mutation diff and source fingerprint, execute exact mapped test, classify killed/survived/invalid/timeout, restore and re-hash. Infrastructure errors do not count as kills.

## 8. Resource limits

Before testing, record macOS physical/available memory and memory pressure, swap when accessible, CPU, free disk, Docker memory/CPU/context, active relevant workloads and Ollama preservation. One isolated acceptance topology and one Docker-intensive job at a time; no parallel acceptance cycles. Every case/subprocess is bounded by the case mapping timeout or a shorter explicit command timeout. Do not start the topology if the runner's 25 GiB free-storage preflight fails, if Docker is unavailable, or if memory pressure is unsafe. Do not prune or remove unrelated containers/resources. Ensure task-owned cleanup and preserve sanitized failure evidence.

## 9. C1 acceptance gates

The 12 C1 gates in the machine-readable specification map to the user-provided C1-G01..C1-G12. C1 may be reported PASS only if every applicable gate passes and no critical C1 mutation survives. If a parent-required live lifecycle path lacks an approved mechanism, register it and preserve a `BLOCKED`/`NOT_RUN` case record; report C1 PARTIAL/BLOCKED as appropriate. Do not claim A05/A06 or full 003A qualification unless their parent-required live executions actually complete.

## 10. Review and change control

`camera_security_privacy` reviews identity binding, observation trust, side effects, transport, confidentiality and fail-closed behavior. `camera_testing_verification` reviews registration, evaluator integration, positive/negative controls, evidence requirements and mutation adequacy. Both inspect the final exact executable candidate; their roles, findings, commands and limitations are attributed. Source review is advisory unless independent execution authority and environment are established. Any production authorization-policy/security-boundary change is out of scope and requires owner approval.

