# Contract Review Remediation Record

This record maps the correction work to findings in `docs/reviews/2026-10-12-camera-contracts-rereview-766f3a9/`. The original review remains unchanged. These edits are specification corrections only; no product code or tests were executed.

| Finding | Disposition | Evidence in this contract set | Remaining boundary |
|---|---|---|---|
| F-001 — existing device endpoint mismatch | Corrected | `interfaces.json` separates IF-015A enrollment from IF-015B WebSocket connect, documents bearer-token placement and cites the handler source. | Prototype security/deployment caveats remain. |
| F-002 — interfaces insufficiently concrete | Partially corrected | Stable IF IDs and request/response/error/auth fields exist for defined operations. The readiness ledger classifies the 117 original gaps as 75 proposed logical boundary contracts and 42 architecture-approved non-interface rationales. | 75 proposed boundary contracts still require domain/security approval; 42 no-interface rationales are accepted only for the technical boundary and still need their verification evidence. Existing prototype interfaces are not production authorization contracts. |
| F-003 — dependency representation conflicts | Corrected structurally | `contract-inventory.json`, `component-dependencies.json`, `04-dependency-map.md` and `03-contract-index.md` use the same hard-prerequisite edges and direction. The graph has no self-edge or cycle. | Owners must approve the proposed prerequisite classification. |
| F-004 — generic lifecycle diagrams | Improved; semantic approval pending | Each functional contract has a domain state diagram and a transition table derived from its transitions, including event/guard, state effect, deadline/profile reference, persistence and recovery handling. | Transition tables still require domain-owner review; Mermaid rendering was not run. Proposed deadlines are not approved SLOs. |
| F-005 — generic acceptance tests | Improved; execution not performed | Test steps and expected results are domain-specific; CAM-06, CAM-09, CAM-11, CAM-15 and CAM-16 include explicit lifecycle, media, authorization, replay and concurrency evidence. NFR thresholds are named proposed profiles in `14-verification-strategy.md`. | Hardware, WAN, security and live-media cases remain NOT RUN; proposed thresholds require product/operations approval. |
| F-006 — authentication initiation and recovery preconditions | Corrected in target contract | CAM-15 and IF-019–IF-022 separate unauthenticated flow start, proof completion, session issuance and sessionless recovery; tenant/issuer hints are allowlisted and not trusted identity. | Requires an approved IdP, recovery-factor policy and implementation. |
| F-007 — missing active ownership/share relation | Corrected in target contract | CAM-16 distinguishes owner, active same-tenant invitee, unshared subject, expired/revoked invitee and cross-tenant denial. | Enforcement at every API and media boundary remains unverified. |
| F-008 — missing role/action matrix | Corrected in target contract | CAM-16 owns a role/action matrix; device capability is separate from authorization, and talkback/support access defaults are explicit. | Final household/support policy and any break-glass exception require product/security approval. |
| F-009 — journey actor/message direction | Corrected by specification edit | All 30 journeys were redrawn with named participants and corrected ownership, command acknowledgement, OTA and media actor boundaries. | Mermaid parser/rendering and domain walkthrough were NOT RUN. |
| F-010 — NFR and interface traceability gaps | Corrected in machine artifacts; coverage exposed | 36 measurable NFR IDs have requirement rows and test links; each requirement row includes mapped operation IDs, a proposed logical boundary, or an architecture-approved no-interface rationale, plus test/gate links. Counts are 36 contracts, 108 FRs, 36 NFRs and 108 test cases. | No requirement is marked implemented from traceability alone. Blanket security/resource policy statements still require owner review during contract approval. |
| F-011 — inconsistent implementation status | Corrected | CAM-03 has one `PROTOTYPE_ONLY` status across inventory and generated index; no duplicate `current_status` alias remains. | Status is repository evidence, not release readiness. |

## Validation performed

- JSON parsing and reference checks: PASS.
- Contract, requirement and test ID uniqueness/counts: PASS (36 / 144 / 108).
- Hard dependency edge equality across inventory, graph and diagram source: PASS (88 edges); cycle/self-edge check: PASS.
- Requirement-to-test and NFR-to-test references: PASS.
- Local Markdown links and fenced blocks: PASS; 30 journey diagrams and 36 contract state diagrams found.
- Mermaid rendering: NOT RUN.
- Go, browser, hardware, WAN, security and live-lab tests: NOT RUN; this is a documentation-only remediation.
- Git diff whitespace check: see final work report; newly created untracked files also receive a direct whitespace scan.

## Subsequent readiness audit (2026-10-13)

`implementation-readiness.json` extends the earlier remediation: the 117 original unmapped requirements are classified into 75 proposed logical boundaries and 42 architecture-approved non-interface rationales. The new [readiness report](19-implementation-readiness.md) keeps all product tests NOT RUN and the overall package NOT_READY. This does not retroactively alter the findings or imply production approval.

## CAM-CONTRACT-REWORK-01 reconciliation (2026-10-13)

The source-level reconciliation in [21-contract-reconciliation.md](21-contract-reconciliation.md) supersedes the earlier closure claims where they exceeded evidence. In particular, route ownership is now separated between `internal/cameraapi`, `internal/api`, `internal/cameraconnectivity`, and `internal/cameralink`; the latter is a distinct WebRTC signaling route. CAM-12 test procedures distinguish AUD-02B local synthetic lifecycle evidence from AUD-03 production authorization. F-004 and F-005 remain partial because generic transition/test boilerplate persists outside the targeted pilot cases. No implementation tests were run by the reconciliation task.

## CAM-CONTRACT-REWORK-02 update — 2026-10-13

The targeted P0 slice has since received interface schemas, explicit lifecycle transitions, and deterministic test stimuli in [22-pilot-contract-completion.md](22-pilot-contract-completion.md), with schema definitions in `pilot-interface-schemas.json`. F-002, F-004, and F-005 are now **RESOLVED for specification completeness of the selected pilot slice only**. The wider generic P1/P2 contract corpus remains unchanged. API, security/media, and QA specialists independently reviewed the focused corrections; all identified consistency points were corrected and the final targeted reviews passed. Acceptance tests remain NOT RUN, and implementation handoff remains blocked by the security/architecture decisions listed in the supplement and [open decisions](08-open-decisions.md). See [the review report](../../reviews/2026-10-13-camera-contract-rework-02-766f3a9/summary.md).
