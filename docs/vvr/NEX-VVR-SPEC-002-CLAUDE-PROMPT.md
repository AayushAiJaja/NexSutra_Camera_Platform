# NEX-VVR-SPEC-002 — Claude engineering task prompt

## Mission and authority

Act as the independent NexSutra VVR specification lead using the approved NEAF role, workflow, security and evidence contracts. Revise NEX-VVR-SPEC-001 v0.1 into a comprehensive, reviewable product VVR specification v0.2 for the cloud camera platform, ODM camera agent and their integration. This is specification work only, not implementation or release authorization. Treat the findings below as review hypotheses to validate, not instructions to invent requirements or evidence.

## Starting point and preflight

- Repository: `rupesh007/techmind_project_docker_space`; source branch: `vvr/nex-vv-audit-001`; source document: `docs/vvr/NEX-VVR-SPEC-001.md`; reviewed blob: `824f312a9cdc91ff66ac90b07254081eda4fc32f`; original product baseline: `21b147ae0047d9bdd42f851a7a9a8c03721dc79b`.
- Fetch remote refs, confirm clean worktree, record exact current branch head and source blob. If the source has changed, reconcile against this review and record differences. Do not reset or overwrite others' work.
- Read AGENTS.md, the VVR charter, audit, CAM contracts and traceability, existing verification infrastructure on `test/verification-infra`, current subscriber and ODM integration branches/reports, and approved contracts in `rupesh007/NexSutra_Engineering_Agentic_Framework`. Discover actual refs and approval status; do not assume latest branches are approved.
- Identify reusable tests and evidence, including SDK emulator, two-agent acceptance, subscriber multi-camera acceptance, H.264 experiments and talkback work. Distinguish implemented, demonstrated, proposed and missing functionality. Record exact paths/SHAs and evidence limitations.
- Create a dedicated task branch `vvr/nex-vvr-spec-002` from the verified source branch head, unless repository policy requires another naming scheme. Do not merge. If access or required approvals are missing, report BLOCKED for affected work; continue independent read-only analysis where safe.

## Review findings to address

| ID | Priority | Gap and required disposition |
|---|---|---|
| FIND-R01 | Critical | ODM agent is not a first-class verification domain. Define independent agent, SDK emulator, real SDK/target hardware and cloud–agent integration requirements and gates. |
| FIND-R02 | High | VVR-GOAL-003/004/006 and level sequencing may delay integration feedback. Preserve leaf-level coverage accounting, but propose explicit execution dependencies (DAG), early integration tests and separate qualification gates. Explain any retained strict ordering. |
| FIND-R03 | High | Single historical product baseline is insufficient for evolving components. Specify immutable qualification manifests binding platform, agent, clients, tests, NEAF, dependencies, SDK/firmware/hardware and configuration to exact revisions/digests as applicable. Preserve original audit baseline. |
| FIND-R04 | High | VVR-REQ-007 latest-run aggregation can hide intermittent failures. Define repeat-run cohorts, failure history, retry and flake policy, success rates, invalid runs and unresolved failure blocking rules. |
| FIND-R05 | High | Refine security invariants: ownership vs approved sharing/roles; denial must imply no unauthorized side effects, not merely non-2xx; define revocation measurement and pending target; allow intended one-time secret issuance while preventing leakage; define audit event requirements and failure handling. Extend to device and supply-chain threats. |
| FIND-R06 | High | Extend mutation/fuzz coverage beyond cloud authorization to agent, SDK, media, lifecycle, control, audio and recording as applicable. Critical mutants must be killed; define equivalent/invalid/timeout adjudication and risk-based noncritical thresholds. |
| FIND-R07 | High | Section 9 relies on Claude adapters referencing Codex definitions. Align with the dedicated NEAF repository's approved provider-neutral contracts. Identify transitional adapters and unresolved dependencies; do not fork or reimplement NEAF governance. |
| FIND-R08 | High | No approved performance/reliability targets. Propose measurable pilot and production targets with workloads, environments, sample sizes, measurement boundaries and approval owners. Do not silently approve numerical targets. |
| FIND-R09 | High | Resolve D10: two-way audio is a product requirement; distinguish production scope from current lab implementation. Define talkback verification, including authorization, isolation, interruption, latency and revocation. |
| FIND-R10 | High | Separate verification implementation completion from product outcome and release qualification. Define mechanical roll-ups, mandatory gate rules and approved exclusions. A completed failing test must never imply product readiness. |

## Required product coverage

Preserve the useful existing Level 2 platform task modules, Level 3 MediaMTX integration, injectors, declared hand-offs, independent oracles, negative controls and reuse-before-building approach. Extend the architecture into coordinated domains rather than duplicating working infrastructure.

For ODM, define stable requirements and traceable scenarios for provisioning/configuration; credential issue/rotation/revocation/expiry; TLS/WSS trust; signaling and replay; reconnect/backoff; SDK abstraction and capabilities; initialization/shutdown; encoder start/stop/restart; buffer ownership/release; cancellation and blocked reads; VP8/H.264 access units, SPS/PPS/IDR, RTP timestamps and packetization; ICE/STUN/TURN; PTZ/control acknowledgements and idempotency; audio; process supervision; resource limits; deployment/upgrade/rollback; vendor compatibility and device security. Distinguish currently supported codecs/features from experiments and future requirements. Verify with mocks before hardware where valid; never equate emulator evidence with real SDK or hardware qualification.

Define integrated scenarios for enrollment through playback, multiple cameras and tenants, subscriber login/logout/relogin, grant renewal/expiry, stop/restart, revocation of active readers and device sessions, platform/database/media restart, network disruption, publisher recovery, cross-camera frame identity, reader cleanup, audio and recording where in approved scope. Include race conditions, fault injection, long-running resource behavior and negative authorization cases. Investigate prior intermittent four-subscriber acceptance failures and incorporate regression requirements without asserting root causes not supported by evidence.

Define environment tiers: isolated cloud packages; real platform/PostgreSQL; platform/MediaMTX; agent/mock SDK; recorded encoded video; multi-agent/cloud; browser end-to-end; network impairment; real SDK/target processor; indoor PTZ and outdoor camera HIL; pilot-scale and controlled field pilot. Keep ISP management/access infrastructure out of scope; network conditions and camera-side ISP interfaces remain testable. Distinguish pilot-required features from future scope (including legacy gateways, recording variants or mobile clients if not approved).

## Cross-cutting specification requirements

- Requirements traceability: stable requirement IDs, source contract, scenario, oracle, evidence class, environment, dependencies, gate, owner and status. Identify missing/conflicting product requirements as findings; do not derive expected behavior solely from code.
- Evidence: immutable run identity, clean source/test revisions, manifest, seeds, tool versions, timestamps, measurements, artifact hashes, redaction, cleanup, limitations, and retained failed runs. Resolve contradictions around authorized secret issuance, stored digests, transcript redaction and replayability. Specify evidence retention/access and integrity; distinguish checksums from authenticated provenance.
- Security: threat-model-based negative cases, tenant isolation, fail-closed behavior, TLS validation, credential cloning/replay, malformed signaling/media, resource exhaustion, dependency and firmware integrity, secret storage, privacy, audit and revocation. Define observable side effects and negative controls.
- Mutation: include tenant bypass, fail-open policy, replay acceptance, disabled TLS validation, omitted SDK buffer release, keyframe/timestamp errors, disabled backoff, missing shutdown synchronization, unauthorized commands/audio, expired grants and cross-tenant recordings where applicable. Specify isolated execution and critical survivor/timeout handling. Fuzz oracles must be protocol-specific, not universally HTTP 200.
- Reliability: specify cohorts, repeat counts, failure classification, time budgets, recovery and resource leak criteria; no silent retries or latest-pass masking. Separate exploratory evidence from qualification evidence.
- Targets for discussion only: p95 startup <=3 s, glass-to-glass latency <=1 s, nominal active-viewer revocation <=2 s, reconnection <=30 s, command response p95 <=2 s, 72-hour continuous stream and 7-day soak, zero unauthorized access/cross-tenant leakage, no orphaned sessions after defined cleanup deadline, no unbounded resource growth. Validate feasibility and scope; label all unapproved targets PROPOSED/TBD, with owner and decision gate.
- Governance: independent test author/reviewer, human approval for high-risk actions and release, explicit provider-neutral NEAF contracts and version pins, actual delegation evidence, bounded write scopes and no fabricated tool execution. Keep VVR independent of product remediation.
- Resource guardrails: current developer workstation 8 GiB RAM, Docker historically ~3.83 GiB available; verify current resources before any execution. No privileged runs, global pruning, production access, real credentials or unnecessary builds. This task requires no live acceptance or mutation runs. Propose isolated Linux and HIL resource profiles for later approval.
- Roadmap: explicit dependencies, parallelizable cloud and ODM tracks, integration feedback early, stage entry/exit criteria, ownership, estimates and blockers. Do not make later-stage detailed implementation mandatory before foundational work can begin; clearly identify what must be approved before each stage.

## Deliverables

1. Revise `docs/vvr/NEX-VVR-SPEC-001.md` to v0.2, status DRAFT — pending human approval. Preserve existing stable IDs where possible; provide mapping for changes. Use companion documents if needed to keep the core readable.
2. Publish a machine-readable or mechanically checkable requirements/coverage matrix (proposed `docs/vvr/NEX-VVR-COVERAGE-MATRIX.yaml`, adapt to existing schema). Include explicit gaps, dependencies, environments and gates. Validate references and unique IDs.
3. Publish `reports/vvr/tasks/NEX-VVR-SPEC-002.md` with preflight, exact source refs, existing work checked, each FIND-R01–R10 disposition (addressed/partially addressed/deferred/rejected with rationale and document references), new findings, unresolved decisions, reviewer evidence, validation commands/results, resource assumptions and next recommended task.
4. Obtain independent architecture, security and verification review where available under NEAF. Record actual reviewers and disagreements. If unavailable, explicitly mark review pending; do not simulate independent approval.
5. Run bounded documentation/schema/link/traceability checks as applicable; report exact commands and outcomes. Review git diff and ensure only authorized specification/report files changed. Commit and push the task branch; verify remote head and published files. Open a PR only if authorized by repository policy/task approval; otherwise provide branch and compare link.

## Acceptance and stop conditions

The task is complete only when all ten findings have an explicit evidence-backed disposition, the cloud and ODM verification architecture is coherent, existing useful coverage is preserved, required pilot scope and open decisions are visible, and the draft and report are published with traceable revisions. Unresolved product targets, inaccessible evidence and unavailable reviewers must be reported, not disguised as PASS. Distinguish task completion from specification approval and product qualification.

Do not modify product code, CI workflows, branch protection, root agent instructions, NEAF core, production configuration or credentials. Do not merge, approve the specification on behalf of the owner, or claim product readiness. Request explicit approval for scope expansion or any high-risk action. Finish with branch, commit SHA, file links, findings summary, blockers and next recommended action.
