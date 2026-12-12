# Follow-up

## Remediation tasks

| Finding ID | Action for separate implementation task | Suggested owner/component | Depends on |
|---|---|---|---|
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-001 | Correct the existing-interface inventory from handler evidence; describe enrollment and WebSocket connection separately, including token use, expiry and errors. Keep any future route explicitly proposed. | Architecture/product/domain owner | Contract correction before implementation |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-002 | Define concrete schemas and operation tables for the approved pilot subset first. Give operations stable interface IDs; define required fields/enums, auth context, errors, state effects, deadlines and idempotency. Explicitly block undecided interfaces rather than describing the entire set as implementation ready. | Architecture/product/domain owner | Contract correction before implementation |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-003 | Separate hard implementation prerequisites, interface coordination, runtime dependencies and related references. Define one edge direction, remove self/cyclic hard dependencies, and derive the Mermaid DAG and roadmap from the same validated source. | Architecture/product/domain owner | Contract correction before implementation |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-004 | Replace the template with domain-specific transition tables containing events, guards, effects, deadlines, persistence and recovery. Reuse a common asynchronous-operation model only as an explicit supporting abstraction; map journey states to the authoritative domain machines. | Architecture/product/domain owner | Contract correction before implementation |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-005 | Specify domain-specific positive and negative stimuli and observable outcomes; separate fake-adapter tests from required real media/hardware tests. Add named deadline parameters or proposed numeric targets, approval owner, timing boundaries and exact pass/fail comparisons. Keep unapproved values clearly proposed. | Architecture/product/domain owner | Contract correction before implementation |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-006 | Define anonymous initiation, validated challenge/federation response, and authenticated session issuance as distinct operations/states. Specify validated tenant/issuer selection before a trusted principal exists; retain authentication for ordinary camera operations. | Architecture/product/domain owner | Contract correction before implementation |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-007 | Deny subjects lacking an active authorized relationship. Distinguish owner, permitted same-tenant invitee, unshared subject, expired/revoked invitee and cross-tenant subject. | Architecture/product/domain owner | Contract correction before implementation |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-008 | Publish one normative role-to-action matrix and action vocabulary owned by CAM-16. Include owner, household roles, support/admin and platform operator; define deny defaults and treat device capability as independent from permission. Record unresolved policy as an implementation blocker. | Architecture/product/domain owner | Contract correction before implementation |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-009 | Redraw each journey from actual participating roles with correctly directed requests/responses and local self-actions; use alt/timeout branches where required. Reconcile diagrams with interface IDs, state owners and transaction boundaries before implementation. | Architecture/product/domain owner | Contract correction before implementation |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-010 | Assign IDs to normative NFR/common obligations and reference them explicitly, or make repeated explanatory text non-normative. Link operational interfaces by stable IDs; mark justified non-interface requirements explicitly. Regenerate counts and traceability from one canonical source. | Architecture/product/domain owner | Contract correction before implementation |
| REV-2026-10-12-camera-contracts-rereview-766f3a9-F-011 | Use one canonical implementation status and a separate contract-approval field if needed; reconcile derived artifacts and validate their schema. | Architecture/product/domain owner | Contract correction before implementation |

## Unresolved findings

All eleven findings in findings.md are OPEN. No corrections to the reviewed contracts were made. The previous report remains immutable; this run records the revised readiness disposition.

## Suggested correction order

1. Fix existing API evidence, dependency semantics and canonical inventory fields.
2. Define concrete pilot API/device schemas, permission matrix and login/sharing preconditions.
3. Replace lifecycle and journey templates with domain-specific authoritative transitions/messages.
4. Define executable acceptance stimuli and measurable policy parameters; inventory all mandatory obligations.
5. Regenerate linked artifacts, repeat semantic specialist review, then seek contract approval before code implementation.

ODM qualification evidence can proceed in parallel; it does not require treating the current target API schemas as approved. Commercial decisions already marked open remain with their designated owners.

## Deferred production requirements

Physical ODM/firmware proof, manufacturing provisioning, production authentication/media enforcement, WAN/TURN, OTA power-loss testing, metering/capacity, operational support, jurisdictional counsel and supplier terms remain future evidence requirements. They are not claimed verified by this documentation review.
