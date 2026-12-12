# Post-migration engineering backlog

> This backlog preserves open work. Its inclusion does not mean work has passed, been waived, or been authorized. G3 PARTIAL is accepted only as a migration baseline; full G4 remains deferred to separately authorized post-migration product development.

Machine-readable source: [`POST-MIGRATION-BACKLOG.json`](POST-MIGRATION-BACKLOG.json). Source product-obligation ledger: `e354d7d283f9a5cf2c84cc3229cf279e3f396aef:docs/camera-platform/migration/specification/component-reconciliation/engineering-obligation-traceability.json`.

## Original product obligations

| ID | Continuation | Current status | Next step |
|---|---|---|---|
| OBL-001 | HARNESS-003A A05/A06 | OPEN_CONTINUITY | NEX-MIG-VERIFY-001; later product acceptance task closes A05/A06 only against their contract. |
| OBL-002 | Identity cases ID-01–14 | OPEN_CONTINUITY | NEX-MIG-VERIFY-001 preserves ID-01–14 baseline; product identity qualification remains separately open. |
| OBL-003 | TC-002 terminal rejection evidence | OPEN_CONTINUITY | NEX-MIG-VERIFY-001; future harness correction must prove terminal rejection cause. |
| OBL-004 | HARNESS-003B through 003F | OPEN_CONTINUITY | NEX-MIG-RECONCILE-001 records continuity; future product tasks execute each harness contract. |
| OBL-005 | Subscriber acceptance/reliability | OPEN_CONTINUITY | NEX-MIG-VERIFY-001 reconciles commit-bound historical evidence; product reliability fixes remain separate. |
| OBL-006 | Physical ODM integration | OPEN_CONTINUITY | NEX-MIG-RECONCILE-001 preserves procurement/qualification blocker; physical qualification needs a separately authorized product task. |
| OBL-007 | SDK adapter qualification | OPEN_CONTINUITY | NEX-MIG-RECONCILE-001 retains rights/source blocker; future adapter qualification follows written rights. |
| OBL-008 | VVR specification v0.4 and 453 leaves | OPEN_DRAFT_NOT_QUALIFIED | After G2 authorization, NEX-MIG-VERIFY-001 may execute only its approved migration-equivalence scope; product qualification of draft VVR leaves remains separately authorized. |
| OBL-009 | Security, reliability and mutation testing | OPEN_CONTINUITY | NEX-MIG-VERIFY-001 runs migration-scoped applicable verifier/targeted mutations and preserves expected failures. |
| OBL-010 | Independent review findings | OPEN_TRACEABILITY; named interim REV-SPEC-SEC-F-001 is marked FIXED in the final G2 security receipt; no current finding is asserted by that old ID | NEX-MIG-VERIFY-001/NEX-MIG-RECONCILE-001; no finding auto-closes without review evidence and owner gate. |

## Migration, VVR, and environment continuity

| ID | Continuation | Status | Notes |
|---|---|---|---|
| G3-BLOCK-001 | Blocked SUB-PILOT dependent Python acceptance/verifier suites | OPEN_POST_MIGRATION | Preserve both suites and assertions; resolve the runner boundary without importing original ACS/SUB-PILOT topology; rerun both complete suites and report exact outcomes. |
| G3-LIMIT-002 | Optional D-Link relay source continuation | DEFERRED_OPTIONAL | Only include a coherent authorized source baseline or revise the optional service scope; do not claim physical D-Link qualification. |
| G3-LIMIT-003 | Hosted CI qualification | PENDING_OWNER_AUTHORIZATION | After separate authorization, enable/dispatch only the approved workflow and verify all required jobs against the exact published SHA. |
| G4-EQUIV-001 | Full functional and security equivalence | DEFERRED_POST_MIGRATION_PRODUCT_DEVELOPMENT | Use exact source/target baselines; preserve expected failures and incomplete cases; do not convert the migration baseline into pilot or release qualification. |
| VVR-CODE-001 | Recover the referenced VVR runner and verification modules | BLOCKED_SOURCE_NOT_RESOLVED | Pin and verify the actual runner, modules, rigs, dependencies and provenance; materialize them under `verification/`; retain source content and review debt; do not fabricate prior evidence. |
| VVR-STATE-001 | Recover or reinitialize the VVR workspace's ignored planning state | BLOCKED_SOURCE_STATE_ABSENT | Record exact state provenance and redaction; if unavailable, start only from an explicitly owner-approved new plan, preserving the old work as unavailable rather than complete. |
| VVR-REV-001 | Independent review of VVR specification 0.4 and unpublished review outputs | OPEN_REVIEW_RESULT_NOT_FOUND | Bind actual reviewer results to an exact VVR commit/blob; preserve all findings and owner decisions; do not treat prompts or author dispositions as completed review. |
| VVR-APPROVAL-001 | Owner disposition of VVR v0.4 and D1–D25 | DRAFT_PENDING_OWNER_DECISIONS | Approve a specific revision and digest, decide applicable D1–D25 items, and record any conditions before implementation; 453 draft leaves remain unqualified until then. |
| PRESERVATION-RESIDUAL-001 | Carry forward accepted G1 preservation uncertainties | ACCEPTED_RESIDUAL_RISK_PRESERVED | Do not claim unavailable refs or backups recovered; preserve original repository and backups; any future recovery is bounded and separately authorized. |
| SHARED-ISP-001 | Track remaining shared ISP concepts without redesigning product packages | DEFERRED_PRODUCT_ARCHITECTURE | Maintain camera operation without original TechMind runtime; any future refactor must preserve behavior and be separately tested/reviewed; no module rename in this migration task. |
| ACS-BOUNDARY-001 | Preserve optional ACS integration cleanup boundary | DEFERRED_OUTSIDE_TARGET_REPOSITORY | Keep camera platform operable without ACS; modify the legacy integration only under a separate task; never import original ACS implementation as a hidden dependency. |
| RUNTIME-INPUTS-001 | Provide secure runtime configuration and simulator media inputs | OPEN_BEFORE_RUNTIME_QUALIFICATION | Document safe secret injection and media provenance; never commit secrets or customer video; verify configuration when runtime work is separately authorized. |
| NEAF-OPTIONAL-001 | Keep NEAF integration optional and deferred | DEFERRED_OPTIONAL_NOT_A_BLOCKER | Do not make migration, VVR, or G6 cutover dependent on NEAF completion absent a new owner directive. |

## Execution boundary

The two blocked Python suites, optional D-Link image, and hosted CI requirement remain exactly as recorded by G3. No defect was repaired and no test was reclassified. VVR 0.4 remains draft with 453 proposed leaves; prompts are not review results. Full G4 is deferred; no pilot, production, or product qualification claim is made. `web_acs_integration/` remains outside this repository/task. NEAF is optional and deferred.

The G1 uncertainty about 18 absent worktrees and 24 unclassified unreachable objects remains an accepted residual preservation risk; source backups remain unchanged. No source recovery is claimed.

No backlog item authorizes G6 cutover, a default-branch change, hosted Actions, a module rename, Docker redesign, product implementation changes, or NEAF integration.
