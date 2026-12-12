# Findings

The original review's 11 findings and dispositions are in [the reconciliation matrix](../../camera-platform/contracts/21-contract-reconciliation.md#finding-closure-matrix). These three remain actionable after this targeted pass.

Finding ID: REV-2026-10-13-camera-contract-rework-766f3a9-F-001
Severity: P2
Category: architecture defect
Specialist: Lead synthesis; API reviewer checked affected API fields
Component: Pilot API contract schemas
Location: docs/camera-platform/contracts/functional/CAM-29-api-sdk.md:90
Evidence: CAM-29 correctly labels production schemas as proposed, but the pilot operation-specific request/response fields, field constraints, errors, deadlines, idempotency and compatibility details are not yet a complete approved wire contract. Shared logical envelopes do not settle those choices. API source mapping in `21-contract-reconciliation.md` separates actual lab routes from proposed production operations.
Trigger: Independent backend, camera-firmware and subscriber-client implementers begin an operation currently described only by a logical envelope.
Impact: Implementers must still decide wire behavior independently; implementation handoff can produce incompatible clients or undocumented authorization/error semantics.
Recommendation: Before handoff, approve concrete schemas for the selected P0 operations, or record an explicit per-operation rationale and owner-approved deferral. Keep unsupported routes labeled proposed.
Regression test: Validate representative valid/invalid request and response instances for each approved pilot operation and verify API documentation against route handlers; proposed operations must not be represented as existing.
Confidence: high
Verification: FAIL — source/specification reconciliation confirms remaining schema decisions; this is a contract-readiness finding, not a claim of a runtime defect.
Status: OPEN
Evidence provenance: source inspection and specification
Attribution: lead synthesis

Finding ID: REV-2026-10-13-camera-contract-rework-766f3a9-F-002
Severity: P2
Category: architecture defect
Specialist: Independent security/media reviewer; lead synthesis
Component: Camera lifecycle state transitions
Location: docs/camera-platform/contracts/functional/CAM-12-two-way-audio.md:120
Evidence: CAM-12 and CAM-16 transition tables retain generic state-effect, deadline/persistence and recovery prose. A transition label alone does not determine guards, authoritative state owner, cleanup effect or restart reconciliation. The independent semantic review marked this remaining gap partial; no lifecycle runtime tests were run.
Trigger: Two implementers derive talkback or sharing lifecycle behavior from the tables.
Impact: They can implement divergent cleanup, revocation and recovery behavior while claiming conformance.
Recommendation: Specify event-specific guards, owner, state mutation, side effects, deadlines, persistence and recovery for pilot lifecycle paths before implementing those paths.
Regression test: For each allowed and denied transition, assert resulting state, owned resources, timeout behavior, and recovery after dependency loss/restart.
Confidence: high
Verification: FAIL — specification inspection finds generic transition effects in affected pilot contracts.
Status: OPEN
Evidence provenance: specification
Attribution: independent specialist result and lead synthesis

Finding ID: REV-2026-10-13-camera-contract-rework-766f3a9-F-003
Severity: P2
Category: missing test
Specialist: Independent security/media reviewer; lead synthesis
Component: Talkback acceptance oracle and timing evidence
Location: docs/camera-platform/contracts/functional/CAM-12-two-way-audio.md:197
Evidence: CAM-12-TC-003 asks the harness to observe a “recorded bounded observation window” but supplies no approved bound or exact threshold. The NFR points to proposed NPR values; target approval is still pending. Wider contract tests also retain generic operation/request-variant templates, so the test corpus is not implementation-independent merely because each test has an ID.
Trigger: QA executes lifecycle tests and must decide whether the observed cleanup/recovery duration passes.
Impact: Different teams can use different observation windows and reach incompatible pass results; timing and lifecycle acceptance are not reproducible.
Recommendation: Approve named measurement boundaries/windows for pilot-critical cases, or keep the gate blocked and require evidence of the approved parameter. Replace generic test steps for selected P0 contracts with domain stimulus and observable outcomes.
Regression test: A dry-run tester can execute the case and determine pass/fail without inventing the stimulus, timing window or oracle; test just-below/at/above approved bounds using a deterministic clock where feasible.
Confidence: high
Verification: FAIL — specification inspection; no product execution was attempted.
Status: OPEN
Evidence provenance: specification
Attribution: independent specialist result and lead synthesis
