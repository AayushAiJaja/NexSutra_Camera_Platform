# NEX-VVR-SPEC-003 — Codex engineering task prompt

Companion to `NEX-VVR-SPEC-002-CLAUDE-PROMPT.md`. Run it in Codex from the repository root. Codex starts as `engineering_orchestrator` and uses the NEAF specialist agents in `.codex/agents/`, at most two at a time (`.codex/config.toml`).

## Mission and authority

Act as the independent NexSutra VVR specification reviewer and reconciler under the NEAF roles, workflow, security and evidence contracts. You review NEX-VVR-SPEC-001 revision 0.4 as a model family other than the one that wrote it. You do not revise it.

Revisions 0.2 and 0.3 were not written from the NEX-VVR-SPEC-002 Claude prompt. They were derived from a gap review of the product's ODM acceptance work (HARNESS-003, 003A and 003A-C1). After that, three Claude reviewer sessions reviewed 0.2, and 0.3 disposes of their 39 findings (section 11 of the specification). As a result:
- 0.3 has had no review at all;
- revision 0.4 (2026-12-10) then reconciled the ten findings FIND-R01 to R10 of the SPEC-002 prompt, as its author's disposition (section 11, "Reconciliation with the NEX-VVR-SPEC-002 prompt"). For R01 and R02 it follows options chosen by the VVR lead: a new Level 2A for the device agent, and early exploratory runs that count only under the leaf-first gates. Neither the reconciliation nor 0.4 has been independently reviewed.

This task closes both. It is specification review only: not implementation, not approval and not release authorization. Treat every claim in the specification and in this prompt as a hypothesis to check against files, never as evidence.

## Starting point and preflight

- **Sources:**
  - Repository: `rupesh007/techmind_project_docker_space`; source branch: `vvr/nex-vv-audit-001`.
  - Source document: `docs/vvr/NEX-VVR-SPEC-001.md`, revision 0.4, commit `2846ac9`, blob `9b45a17e2a7067f8f4c56d3844ea840ed99ca36f`. Revision 0.3 is commit `fb19ee7`.
  - Earlier revisions: 0.2 at `6b29dd9`; 0.1 at blob `824f312a9cdc91ff66ac90b07254081eda4fc32f`, the one the SPEC-002 prompt reviewed.
  - Original product baseline: `21b147ae0047d9bdd42f851a7a9a8c03721dc79b`.
- **Fetch and record:** fetch remote refs, confirm a clean worktree, and record the exact branch head and source blob. If the document has changed since `2846ac9`, review the current blob and list the differences. Do not reset or overwrite anyone's work.
- **Read in full:**
  - `AGENTS.md`, `docs/engineering/neaf/README.md`, and `docs/reviews/README.md` (the finding schema);
  - the SPEC-002 Claude prompt;
  - the specification, above all:
    - section 1.1 (Levels 0 to 4);
    - section 3 (VVR-SEC-001 to 013, VVR-REQ-001 to 038);
    - section 10.2 (the leaves);
    - section 11 (review record, the FIND-R reconciliation, D1 to D25);
    - section 12 (gap closure);
  - `git diff 6b29dd9 fb19ee7 -- docs/vvr/NEX-VVR-SPEC-001.md` (0.2 to 0.3) and `git diff fb19ee7 2846ac9 -- docs/vvr/NEX-VVR-SPEC-001.md` (0.3 to 0.4).
- **Read the sources the specification relies on,** with `git show <ref>:<path>`:
  - the CAM contracts under `docs/camera-platform/contracts/` at the baseline;
  - the product code under `isp_management_abstraction/cmd/camera-platform` and `isp_management_abstraction/internal/camera/` at the baseline;
  - the ODM acceptance work on `origin/codex/nex-odm-acceptance-harness-001` (PR #10) and `origin/codex/nex-odm-acceptance-harness-003a-c1` (PR #11):
    - `docs/camera-platform/acceptance/NEX-ODM-ACCEPTANCE-SPEC-001.md`, `-SPEC-003.md`, `-GAP-MATRIX-003.json`, `-FAULTS-003.json`, `-MUTATIONS-002.json`, `-MUTATIONS-003.json`, `-HARNESS-003A-CASE-TRACEABILITY.json`;
    - `NEX-ODM-COMMAND-RACE-SPEC-001.md`;
    - `reports/engineering/tasks/NEX-ODM-ACCEPTANCE-HARNESS-003*.md`.
  - Discover the actual refs and their approval status. Do not assume the latest branch is approved.
- **Task branch:** create `vvr/nex-vvr-spec-003` from the verified source head. Do not merge. If access or an approval is missing, report the affected work as `BLOCKED` and continue with the read-only analysis that is safe.

## Work items

| ID | Item | Required disposition |
|---|---|---|
| T1 | Security re-review of 0.4. Delegate to `security_reviewer` with `camera_security_privacy`. | One line per earlier finding SEC-R-01 to 15: `FIXED`, `PARTLY FIXED` or `NOT FIXED`, with the reason. Check that VVR-SEC-008 to 016 quote CAM contract text, not the implementation or the product's acceptance spec (VVR-REQ-010). Check that VVR-SEC-014 (one-time secret issuance) leaves no unintended exemption from the sentinel search. Look for threats with no leaf: device side (now Level 2A), the signaling server, revocation reaching media, credential-type substitution, replay across restart, secrets in Level 4 evidence. Look for evidence loopholes in VVR-REQ-020, 021, 025, 033 and 035 and in VVR-SCOPE-049. |
| T2 | Verification re-review. Delegate to `camera_testing_verification`. | One line per finding VER-R-01 to 15. Test the "full proof" claim of section 12: every gap and gate (G01–G22, A01–A14, C1-G01–G12), case (ODM-ACC-TC-001..025, ODM3-TC-*, CR-001..010, F01–F19) and mutant (M01–M19, H3-MUT-001..012) has a correct home, and each mutant would really fail its named leaf. Check that every new leaf judges one input against one declared post-state (VVR-GOAL-001, VVR-REQ-021). Check consistency of the gates (VVR-MOD-017, 019; VVR-SCOPE-020, 040), the tags `ADOPT` and `ADOPT-R`, the labels (VVR-REQ-002, `INVALID`) and the matrix (VVR-SCOPE-045). Recount the stated totals: 0.3 added 127 leaves (411 in all; `ADOPT` 7, `ADOPT-R` 70; 5 new `G`); 0.4 adds 45 at Level 2A and 11 audio and talkback leaves and moves 14 from Level 4, for 453, with 48 at Level 4. Check that the cohorts, roll-ups and exploratory label (VVR-REQ-040, 041, 043) cannot let a flaky, failing or exploratory result count, and that the fuzz oracles of section 5.2 are protocol-specific. Check that requirements are testable on the 8 GiB Mac. |
| T3 | Architecture re-review. Delegate to `architecture_api_engineer` with `camera_architecture_odm`. | One line per finding ARC-R-01 to 09. Check VVR-SCOPE-015 against `cmd/camera-platform/main.go` at the baseline: every import, route and outbound peer is covered or placed out of scope. Check the Level 2A boundary and its faults-through-real-inputs rule (VVR-SCOPE-050 to 055; D19, D20 as proposed): can every L2A leaf really be activated without a product hook? Check the Level 4 boundary (VVR-SCOPE-044, 048), its injectors, hand-offs and monitors, and the assembled form (VVR-MOD-021, 050, 051). Check that every leaf depending on PR #10 code is tagged `ADOPT-R`, comparing with `git diff 21b147a origin/codex/nex-odm-acceptance-harness-001 -- isp_management_abstraction/internal isp_management_abstraction/cmd`. Check that stages 3a and 3b are realistic, and that the environment tiers and section 9's NEAF alignment are accurate against NEAF `main`. |
| T4 | Check the author's reconciliation of FIND-R01 to R10 in 0.4. Do this yourself as orchestrator, after T1 to T3. | For each finding, judge the author's disposition: `ADDRESSED`, `PARTLY ADDRESSED`, `NOT ADDRESSED` or `CONFLICTS`, citing the IDs in 0.4. Do not accept the author's table on trust: open each cited ID. For R01 and R02, the VVR lead chose the option; review whether 0.4 implements it soundly, not whether the option was right. Specifically check: R02, that `exploratory` evidence can never complete a leaf (VVR-GOAL-013, VVR-REQ-043); R03, that VVR-REQ-039 names everything a run depends on; R07, that section 9's statements about NEAF are true at NEAF `main`; R08, that every target is marked `PROPOSED/TBD` with an owner and gate; R09, that L3-T12 follows CAM-12 text and that D10 now decides only placement. |
| T5 | Consolidate the results. Do this yourself. | Spot-check at least two findings from each child against the files. Merge the three reviews and remove duplicates. Rank the new findings, with IDs `SEC-R2-nn`, `VER-R2-nn` and `ARC-R2-nn`. Map them to the open decisions D1 to D25. |

Give every child a structured handoff:
- task ID (`NEX-VVR-SPEC-003-T1`, `T2` or `T3`); objective; domain; base commit; exact read scope;
- dependencies; required specifications;
- acceptance criteria: the disposition above;
- prohibited actions: any write, test, container, product build, or network use beyond `git` reads;
- requested result format: role; base SHA read; files read; exact commands and outcomes; dispositions; findings in the `docs/reviews/README.md` schema, each with severity (blocking, major or minor), location, problem, evidence (quote or file and line) and fix in spec wording; verdict (`APPROVE`, `APPROVE WITH CHANGES` or `REJECT`); limits.

Children are read-only. Never claim that a child read, ran or found something unless you have its result.

## Deliverables

1. **Task report.** Publish `reports/vvr/tasks/NEX-VVR-SPEC-003.md`, containing:
   - preflight: exact refs, blobs and approval status found;
   - existing work checked;
   - T1 to T3: each reviewer's role, verdict and dispositions, recorded as actual delegation evidence. If native dispatch was unavailable, say so and say what was done instead;
   - T4: the FIND-R01 to R10 reconciliation table;
   - the merged new findings;
   - the decisions they affect;
   - the exact commands you ran, with their outcomes;
   - limits and confidence (`verified`, `reported` or `inferred`);
   - a one-paragraph recommendation to the VVR lead: approve, revise as 0.4, or split the specification. Say which changes are needed first.
2. **Specification.** Do not edit `docs/vvr/NEX-VVR-SPEC-001.md`. The author of 0.4 must not be its reviewer (VVR-REQ-011); you review, Claude authored 0.4 and will write 0.5. Proposed wording belongs in the report's findings.
3. **Checks.** Run only bounded, read-only checks:
   - unique IDs, and every cited leaf, requirement and decision defined;
   - the counts stated in the summary of section 10.2.

   Report the exact commands and outcomes. Review `git diff` and confirm that only the report file changed.
4. **Publish.** Commit the report on `vvr/nex-vvr-spec-003` and push it. Verify the remote head and the published file. Do not open a pull request unless repository policy or the owner authorizes it; otherwise give the branch and a compare link against `vvr/nex-vv-audit-001`.

## Acceptance and stop conditions

The task is complete only when all of the following hold:
- all 39 earlier findings have a disposition check;
- all ten FIND-R findings are reconciled with cited IDs;
- the new findings are ranked with evidence;
- the report is published with traceable revisions.

Report as such any reviewer that is unavailable, any evidence that cannot be reached and any unresolved conflict. Do not disguise them as passes. This is an AI review: advisory, not independent human approval (VVR-REQ-034), and not specification approval or product qualification.

Do not:
- modify the specification, product code, CI workflows, branch protection, root agent instructions, NEAF core, production configuration or credentials;
- run live acceptance, mutation or container workloads;
- merge, approve on behalf of the owner, or claim readiness.

Request explicit approval for any scope expansion. Finish with: branch, commit SHA, file link, the verdict table, the top findings, blockers and the next recommended action.

## Resource guardrails

This task needs no Docker, no browsers, no builds and no test runs. The workstation has 8 GiB of RAM, and the user's own containers and processes are left untouched. Run at most two child agents at once.
