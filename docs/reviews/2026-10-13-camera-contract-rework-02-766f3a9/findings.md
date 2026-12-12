# Findings

The following specification inconsistencies were found during targeted review and corrected in this run. No remaining actionable F-002/F-004/F-005 consistency finding was reported in the final specialist reviews.

## P2 — IF-010 tenant context and request/header summaries disagreed with schema

Finding ID: REV-2026-10-13-camera-contract-rework-02-766f3a9-F-001
Severity: P2
Category: missing test
Specialist: API reviewer / contract_api_review
Component: Proposed pilot interface inventory and schema
Location: docs/camera-platform/contracts/interfaces.json:223
Evidence: The inventory had `tenant_context` and `idempotency_key` inside the IF-010 body summary, while the schema accepted only `device_claim_proof` and defined idempotency as a header. IF-020 and IF-028 summaries also disagreed with their schema body/header split.
Trigger: An implementer follows the inventory summary rather than the referenced schema.
Impact: Client/server payload mismatch and risk of treating caller tenant input as authoritative.
Recommendation: Align inventory body fields with schemas and identify request headers separately.
Regression test: Compare each selected interface summary, schema, and examples; reject tenant body authority.
Confidence: high
Verification: PASS — final independent API re-review confirmed IF-010/020/028 summaries and headers align.
Evidence provenance: specification
Attribution: independent specialist result
Status: FIXED — inventory summaries now distinguish principal-derived tenant identity from body input and place idempotency in headers.

## P2 — IF-033 path parameter was represented as a GET request object

Finding ID: REV-2026-10-13-camera-contract-rework-02-766f3a9-F-002
Severity: P2
Category: architecture defect
Specialist: API reviewer / contract_api_review
Component: Proposed talkback session status interface
Location: docs/camera-platform/contracts/pilot-interface-schemas.json:2465
Evidence: GET route carried `{sessionId}` in its path while the request schema/example represented `session_id` as a JSON request object.
Trigger: A client sends a GET body or an implementer interprets the identifier location inconsistently.
Impact: Interoperability ambiguity and inconsistent request authorization binding.
Recommendation: Define the identifier as a path parameter and make the GET body absent.
Regression test: Validate path parameter against its schema; require no request body.
Confidence: high
Verification: PASS — final API review confirmed explicit path parameter schema and no GET body.
Evidence provenance: specification
Attribution: independent specialist result
Status: FIXED — IF-033 now has `path_parameters_schema`, `request_parameter_location: path`, and a null body example.

## P2 — CAM-12 release skipped the server RELEASING state

Finding ID: REV-2026-10-13-camera-contract-rework-02-766f3a9-F-003
Severity: P2
Category: architecture defect
Specialist: Security/media and QA reviewers
Component: CAM-12 canonical lifecycle and L-06 talkback lifecycle
Location: docs/camera-platform/contracts/functional/CAM-12-two-way-audio.md:112
Evidence: The canonical state machine transitioned `TALKING → READY`, while the selected interface/supplement retained the server lease as `RELEASING` until receiver silence.
Trigger: A release request returns the session to ready before the receiver silence oracle succeeds.
Impact: The contract could report a reusable talk state while audio may still be flowing.
Recommendation: Model `TALKING → RELEASING → READY` only after silence; use STOPPING/FAILED for timeout or failure.
Regression test: Check diagram, transition table, IF-030/IF-033 states, and release test oracle for matching transitions.
Confidence: high
Verification: PASS — security/media and QA final reviews confirmed transition consistency.
Evidence provenance: specification
Attribution: independent specialist result
Status: FIXED — canonical state machine and table now distinguish browser gate-off from server receiver-silence confirmation.

## P2 — Talkback polling and cleanup acceptance bounds were conflated

Finding ID: REV-2026-10-13-camera-contract-rework-02-766f3a9-F-004
Severity: P2
Category: missing test
Specialist: QA reviewer / contract_qa_review
Component: CAM-12-TC-003 talkback revocation oracle
Location: docs/camera-platform/contracts/22-pilot-contract-completion.md:221
Evidence: The test originally required terminal status before local browser teardown and measured local teardown against the status polling bound, leaving revoke-to-detection and server cleanup latency ambiguous.
Trigger: A revoke occurs while the browser is polling and the server cleanup is delayed.
Impact: The acceptance oracle could pass without bounding when revocation becomes visible or could conflate browser-local and server-owned cleanup.
Recommendation: Bound authoritative revoke commit to first STOPPING/terminal observation; require immediate local track/peer teardown after observation; measure server resource cleanup with a separate bound.
Regression test: Exercise a deterministic revoke while polling, timestamp commit/status/local stop/server cleanup independently, and compare each to its approved bound.
Confidence: high
Verification: PASS — QA final review confirms the corrected ordering and separate bounds.
Evidence provenance: specification
Attribution: independent specialist result
Status: FIXED

## P3 — CAM-01 credential-revocation trace omitted IF-032

Finding ID: REV-2026-10-13-camera-contract-rework-02-766f3a9-F-005
Severity: P3
Category: missing test
Specialist: QA reviewer / contract_qa_review
Component: Requirement traceability inventory
Location: docs/camera-platform/contracts/requirements.json:91
Evidence: CAM-01-FR-003 referred to IF-015A/B in `pilot_contract_trace.interface_ids`, although its test and supplement cover IF-032 credential revocation.
Trigger: A traceability consumer starts from the requirement and fails to discover its revocation operation.
Impact: Incomplete requirement-to-interface navigation.
Recommendation: Add IF-032 to the requirement-level trace.
Regression test: Assert every pilot trace includes all interfaces exercised by its linked test.
Confidence: high
Verification: PASS — CAM-01-FR-003 now references IF-032.
Evidence provenance: specification
Attribution: independent specialist result
Status: FIXED

## Risks and deferred requirements (not confirmed defects)

- Proposed interface schemas do not establish that routes, authentication, media authorization, revocation, or talkback enforcement exist at runtime.
- OD-03, OD-06, OD-12, OD-21, OD-23, and OD-24 remain decision dependencies recorded in the contract register. Their effects are described in the pilot supplement.
- Acceptance tests are NOT RUN. Numeric bounds remain pending approval where stated.
