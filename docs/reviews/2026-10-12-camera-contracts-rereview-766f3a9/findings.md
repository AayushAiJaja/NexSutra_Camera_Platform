# Findings

All findings concern the reviewed specifications. Known prototype security limitations are not newly introduced deployed vulnerabilities. Severity is calibrated to specification and implementation-handoff impact.

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-001 — Existing device endpoint is incorrectly documented

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-001
Severity: P2
Category: architecture defect
Specialist: Lead / architecture and API evidence
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/interfaces.json:21
Evidence: IF-015 is marked EXISTING_PROTOTYPE with /v1/camera/session. The actual Server.Handler registers POST /device/v1/enroll and GET /device/v1/connect in isp_management_abstraction/internal/cameraconnectivity/server.go:276. The enrollment step returns a connection token; the inventory merges these distinct steps into a nonexistent route.
Trigger: A firmware/client implementer follows IF-015 to reuse the existing device transport.
Impact: The client targets an unregistered path and lacks the enrollment-to-connect sequence needed to use the current prototype.
Recommendation: Correct the existing-interface inventory from handler evidence; describe enrollment and WebSocket connection separately, including token use, expiry and errors. Keep any future route explicitly proposed.
Regression test: Compare every operation marked existing against registered handlers and the request/response types; verify the documented enrollment/connect sequence against existing handler tests.
Confidence: high
Verification: FAIL — contract consistency or completeness check; no product failure is asserted.
Evidence provenance: source inspection
Attribution: lead synthesis
Status: OPEN

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-002 — Target interfaces are placeholders rather than implementable schemas

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-002
Severity: P2
Category: architecture defect
Specialist: Lead / architecture and API evidence
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/functional/CAM-29-api-sdk.md:90
Evidence: CAM-29 exposes a logical Compatibility operation and refers exact result schemas back to CAM-29 itself. IF-011 uses typed enum, operation-specific schema and typed result without defining them (interfaces.json:17). Shared request/response envelopes do not specify per-operation field constraints, HTTP semantics, idempotency retention/conflicts or deadline propagation. The interface document explicitly defers OpenAPI/JSON Schema creation to later implementation.
Trigger: Independent backend, firmware and client engineers start CAM-05, CAM-09 or CAM-29 from these contracts.
Impact: They must choose incompatible command payloads, state/error mappings and timeout semantics without a shared reviewed interface, contrary to the requested independently implementable handoff.
Recommendation: Define concrete schemas and operation tables for the approved pilot subset first. Give operations stable interface IDs; define required fields/enums, auth context, errors, state effects, deadlines and idempotency. Explicitly block undecided interfaces rather than describing the entire set as implementation ready.
Regression test: Validate positive/negative JSON instances against the schemas and run compatibility cases using separately built client/server fixtures without undocumented field decisions.
Confidence: high
Verification: FAIL — contract consistency or completeness check; no product failure is asserted.
Evidence provenance: specification
Attribution: lead synthesis
Status: OPEN

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-003 — Dependency inventory cannot be used as the promised implementation DAG

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-003
Severity: P2
Category: architecture defect
Specialist: Lead / architecture
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/functional/CAM-18-mobile-app.md:10
Evidence: CAM-18 depends on itself. The inventory has 29 mutual dependency pairs, including CAM-01/CAM-07 and CAM-15/CAM-20, plus non-ID entries All contracts and All; especially CAM-01. Meanwhile 04-dependency-map.md:13,26,31 places OTA before identity, recording before ownership and optional BSS before tenants; this disagrees with metadata and the live-only/optional-adapter roadmap. Related-contract references are not distinguished from hard prerequisites.
Trigger: A scheduler or engineering team topologically orders implementation using the inventory or follows the Mermaid arrows.
Impact: Scheduling stalls on cycles, or optional commercial features become apparent prerequisites of the core camera product. The published graph and inventory cannot both govern the work.
Recommendation: Separate hard implementation prerequisites, interface coordination, runtime dependencies and related references. Define one edge direction, remove self/cyclic hard dependencies, and derive the Mermaid DAG and roadmap from the same validated source.
Regression test: Require all hard dependency IDs to resolve, reject self/cyclic edges, produce a complete topological order, and prove core live viewing can be selected without recording or ISP BSS.
Confidence: high
Verification: FAIL — contract consistency or completeness check; no product failure is asserted.
Evidence provenance: specification
Attribution: lead synthesis
Status: OPEN

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-004 — All domain lifecycle machines are the same generic template

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-004
Severity: P2
Category: architecture defect
Specialist: Lead / lifecycle architecture
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/functional/CAM-06-firmware-ota.md:98
Evidence: All 36 State machine sections are byte-identical. OTA, onboarding, identity and playback all use UNCONFIGURED/PENDING/ACTIVE/UNKNOWN/STOPPED/REVOKED. CAM-06 has no download, verification, install, boot-confirmation, rollback or interrupted-update transitions; CAM-28 does not define separate publisher/path/reader states. Journey J-17 lists different OTA states without a normative mapping.
Trigger: Device and server implementers independently code lifecycle/recovery from CAM-06 or CAM-28.
Impact: Timeout, crash, rollback and re-entry behavior remain unspecified. Implementations may disagree about authoritative state and recovery ownership even while using the shared generic labels.
Recommendation: Replace the template with domain-specific transition tables containing events, guards, effects, deadlines, persistence and recovery. Reuse a common asynchronous-operation model only as an explicit supporting abstraction; map journey states to the authoritative domain machines.
Regression test: For each state/event pair test allowed transition and prohibited transition, including power loss at each OTA phase, failed publisher before readiness, late result and restart reconciliation.
Confidence: high
Verification: FAIL — contract consistency or completeness check; no product failure is asserted.
Evidence provenance: specification
Attribution: lead synthesis
Status: OPEN

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-005 — Acceptance steps and timing oracles do not establish the claimed outcomes

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-005
Severity: P2
Category: missing test
Specialist: Agent 08 / camera_testing_verification + lead synthesis
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/functional/CAM-06-firmware-ota.md:165
Evidence: 105 of 108 test Steps use the same generic exercise-operation/request-variants template. CAM-06-TC-003 expects recovery after power loss or failed boot but never causes either or inspects booted firmware. CAM-09 playback tests start with generic fake dependencies. CAM-28:77-85 leaves bounded recovery without a limit parameter, start/end events or observation window. Cross-cutting verification prose does not supply the missing per-case stimuli/oracles.
Trigger: QA follows the stated acceptance cases and marks a contract passing.
Impact: The written steps can pass without demonstrating OTA recovery, actual decoded playback or bounded recovery. Different teams can claim conformance using incompatible timing windows and evidence.
Recommendation: Specify domain-specific positive and negative stimuli and observable outcomes; separate fake-adapter tests from required real media/hardware tests. Add named deadline parameters or proposed numeric targets, approval owner, timing boundaries and exact pass/fail comparisons. Keep unapproved values clearly proposed.
Regression test: A dry-run reviewer can execute each case without inventing failure injection or acceptance thresholds; valid updates, corruption, boot failure, frame progression and below/above deadline cases have explicit observations.
Confidence: high
Verification: FAIL — contract consistency or completeness check; no product failure is asserted.
Evidence provenance: specification
Attribution: lead synthesis
Status: OPEN

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-006 — Login and account recovery require an already authenticated caller

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-006
Severity: P2
Category: architecture defect
Specialist: Agent 05 / camera_security_privacy
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/functional/CAM-15-subscriber-identity.md:39
Evidence: CAM-15-FR-001 must authenticate the subscriber, but its precondition already requires authentication. Account recovery repeats this at line 71 and the common interface assumes a principal injected by middleware at line 94. No unauthenticated initiation/challenge boundary is defined.
Trigger: A new browser has no session, or a user who lost all valid sessions starts recovery.
Impact: An implementer must reject the intended initial request or invent an undocumented exception to authentication and tenant selection.
Recommendation: Define anonymous initiation, validated challenge/federation response, and authenticated session issuance as distinct operations/states. Specify validated tenant/issuer selection before a trusted principal exists; retain authentication for ordinary camera operations.
Regression test: Fresh browser and sessionless recovery succeed with valid proof; invalid challenge, issuer/tenant substitution, replay and malformed federation response create no session and disclose no camera data.
Confidence: high
Verification: FAIL — lead specification consistency check; independent specialist behavior-verification status remains NOT RUN.
Specialist verification: NOT RUN — unchanged from the independent result; no runtime identity or authorization tests executed.
Evidence provenance: specification
Attribution: independent specialist result
Status: OPEN

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-007 — Blanket cross-subscriber denial contradicts household sharing

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-007
Severity: P2
Category: architecture defect
Specialist: Agent 05 / camera_security_privacy
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/functional/CAM-16-ownership-authorization.md:41
Evidence: CAM-16-FR-001 failure/acceptance criteria and TC-001 categorically deny cross-subscriber list/detail/command access. FR-003 and journey J-18 require an authenticated invitee to perform granted actions on another subscriber camera.
Trigger: Owner A shares a camera with subscriber B, who then lists or opens it with the granted role.
Impact: Supporting the required share flow fails the literal acceptance oracle; enforcing that oracle breaks sharing.
Recommendation: Deny subjects lacking an active authorized relationship. Distinguish owner, permitted same-tenant invitee, unshared subject, expired/revoked invitee and cross-tenant subject.
Regression test: Owner and active invitee succeed only for granted actions; unshared, expired, revoked and cross-tenant subjects fail at API/control/media boundaries. Revoke must terminate a previously successful invitee session.
Confidence: high
Verification: FAIL — lead specification consistency check; independent specialist behavior-verification status remains NOT RUN.
Specialist verification: NOT RUN — unchanged from the independent result; no runtime identity or authorization tests executed.
Evidence provenance: specification
Attribution: independent specialist result
Status: OPEN

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-008 — No authoritative permission matrix defines CONTROL or support access

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-008
Severity: P2
Category: architecture defect
Specialist: Agent 05 / camera_security_privacy
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/interfaces.json:19
Evidence: IF-013 offers VIEW|CONTROL share roles. J-13 requires talkback permission distinct from viewing, and J-18 calls for a role matrix, but no matrix defines talkback, privacy, reboot/reset, resharing, configuration or tenant-support live-media privileges.
Trigger: Separate teams implement household shares, commands, talkback and ISP administrative support.
Impact: Each must invent privilege semantics, creating incompatible checks and a risk of overly broad camera or microphone access. This is a contract gap, not evidence of a deployed escalation.
Recommendation: Publish one normative role-to-action matrix and action vocabulary owned by CAM-16. Include owner, household roles, support/admin and platform operator; define deny defaults and treat device capability as independent from permission. Record unresolved policy as an implementation blocker.
Regression test: Table-driven cases cover every role/action pair at API and applicable media/device boundary, including viewer talkback denial and explicit reset/reshare/support-media policy.
Confidence: high
Verification: FAIL — lead specification consistency check; independent specialist behavior-verification status remains NOT RUN.
Specialist verification: NOT RUN — unchanged from the independent result; no runtime identity or authorization tests executed.
Evidence provenance: specification
Attribution: independent specialist result
Status: OPEN

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-009 — Journey arrows assign authoritative actions to the wrong actors

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-009
Severity: P2
Category: architecture defect
Specialist: Lead / sequence and boundary review
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/11-end-to-end-journeys.md:134
Evidence: J-06 sends claim verification and atomic owner binding from registry to camera instead of performing an atomic server ownership transaction. J-14:325 sends device acknowledgement from command service to device. J-17:400-404 sends device download from bootloader to registry and install/reboot from registry to operator. Stray Markdown markers also occur in labels. Diagram presence was checked previously, but correct message direction was not.
Trigger: An implementation team uses the required sequence diagrams to assign responsibilities and integration messages.
Impact: It implements wrong trust/acknowledgement boundaries or must reconstruct the intended flow from prose. Merely rendering these diagrams cannot validate them.
Recommendation: Redraw each journey from actual participating roles with correctly directed requests/responses and local self-actions; use alt/timeout branches where required. Reconcile diagrams with interface IDs, state owners and transaction boundaries before implementation.
Regression test: Perform semantic walkthroughs for claim, PTZ and OTA showing correct sender/receiver, server-side ownership transaction and device-origin acknowledgement; render all diagrams with Mermaid tooling when available.
Confidence: high
Verification: FAIL — contract consistency or completeness check; no product failure is asserted.
Evidence provenance: specification
Attribution: lead synthesis
Status: OPEN

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-010 — The requirement count excludes mandatory non-functional obligations

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-010
Severity: P2
Category: missing test
Specialist: Agent 08 / camera_testing_verification + lead synthesis
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/13-requirements-traceability.md:6
Evidence: The inventory promises one row per normative requirement, but its 108 rows contain only FR IDs. Each of the 36 functional files adds an unnumbered latency SHALL at line 81. CAM-32-FR-001 requires every normative requirement to map to a test, yet these obligations have no stable IDs/mapping. Requirements interface fields are prose rather than inventory IF IDs; unresolved mappings are deferred rather than represented explicitly.
Trigger: Release tooling checks only the generated requirement inventory and reports full mandatory coverage.
Impact: The link check succeeds while timing and common mandatory obligations remain outside traceability. A count of 108 is accurate for numbered FRs, not a complete count of normative obligations.
Recommendation: Assign IDs to normative NFR/common obligations and reference them explicitly, or make repeated explanatory text non-normative. Link operational interfaces by stable IDs; mark justified non-interface requirements explicitly. Regenerate counts and traceability from one canonical source.
Regression test: Audit all normative clauses for identified requirements/common obligations and require a verification mapping or approved exception; reject dangling interface IDs and incomplete mandatory coverage.
Confidence: high
Verification: FAIL — contract consistency or completeness check; no product failure is asserted.
Evidence provenance: specification
Attribution: lead synthesis
Status: OPEN

## REV-2026-10-12-camera-contracts-rereview-766f3a9-F-011 — CAM-03 implementation status contradicts itself

Finding ID: REV-2026-10-12-camera-contracts-rereview-766f3a9-F-011
Severity: P3
Category: unverified assumption
Specialist: Agent 08 / camera_testing_verification
Component: NexSutra implementation contracts
Location: docs/camera-platform/contracts/contract-inventory.json:51
Evidence: CAM-03 has status IMPLEMENTED_PARTIALLY_VERIFIED at line 51 and current_status PROTOTYPE_ONLY at line 69. The functional document and requirement inventory use PROTOTYPE_ONLY. Other contract records normally use status as the current implementation classification.
Trigger: A roadmap/reporting consumer reads the normal status field.
Impact: It reports a more mature implementation than the reviewed document, and different consumers produce incompatible readiness summaries.
Recommendation: Use one canonical implementation status and a separate contract-approval field if needed; reconcile derived artifacts and validate their schema.
Regression test: Compare canonical status across contract, requirement inventory and index; reject conflicting aliases.
Confidence: high
Verification: FAIL — contract consistency or completeness check; no product failure is asserted.
Evidence provenance: source inspection
Attribution: independent specialist result
Status: OPEN

## Risks and deferred requirements (not confirmed defects)

ODM access/rights, physical firmware capability, public WAN/TURN behavior, production authentication, media revocation, hardware OTA recovery, commercial cost inputs and local legal approval remain external or future implementation requirements. Their absence alone is not a defect introduced by this documentation. Existing open decisions may remain open if affected implementation is explicitly blocked. No legal/licensing or deployed-security certification was performed.
