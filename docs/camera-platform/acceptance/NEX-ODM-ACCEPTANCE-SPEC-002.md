# NEX-ODM-ACCEPTANCE-SPEC-002

**Version:** 1.0.0  
**Status:** BASELINED BEFORE IMPLEMENTATION  
**Parent:** `NEX-ODM-ACCEPTANCE-SPEC-001` v1.1.0  
**Task:** `NEX-ODM-ACCEPTANCE-HARNESS-002`  
**Implementation baseline:** `84fe3e2ec8b1cc07c913d6b7b751bdf9203f4d1b`

## 1. Purpose, scope, and precedence

This addendum defines the verification implementation and evidence-integrity work authorized by NEX-ODM-ACCEPTANCE-HARNESS-002. It supplements, and does not replace or relax, any requirement in SPEC-001 v1.1.0. If an addendum requirement appears less strict than its parent, the parent requirement controls. This task completes reusable verification implementation and a bounded secure two-agent smoke; it does not claim complete ODM acceptance. Two complete consecutive ODM cycles and the full subscriber regression gates remain deferred to `NEX-ODM-LIVE-QUALIFICATION-001`.

The system under test remains the real unified camera-agent executable and canonical platform services. The mock SDK remains the only substituted hardware boundary. Existing identity, credential, ownership, signaling, media authorization, OIDC/BFF, tenant, network-isolation, and cleanup contracts remain authoritative. No production authorization path may be replaced by a harness mock.

## 2. Classification and normative language

“MUST” is mandatory. Requirements have classes: **SC** security critical, **FC** functionally critical, **RC** reliability critical, **OP** operational, and **IN** informational. Verification status is one of `IMPLEMENTED`, `PARTIAL`, `MISSING`, `BLOCKED`, `NOT APPLICABLE`; execution status is separately `PASS`, `FAIL`, `BLOCKED`, `SKIPPED`, `NOT RUN`. Implementation is not execution evidence.

## 3. Task requirements

### Specification and traceability

- **ODM-H2-SPEC-001 (OP):** Preserve every applicable SPEC-001 v1.1 requirement and stable identifier; record any interpretation in a reviewed change record. Verification: spec-diff review; case `H2-TC-SPEC`. Evidence: reviewed parent/addendum diff. Pass: no parent requirement removed or weakened.
- **ODM-H2-TRACE-001 (OP):** Map every parent and addendum requirement to executable test IDs, implementation paths, execution status and evidence reference. Verification: traceability validator; case `H2-TC-TRACE`. Pass: no mandatory requirement lacks a test mapping, and no test mapping is asserted implemented solely from documentation or a test name.
- **ODM-H2-REVIEW-001 (OP):** Obtain independent architecture, security and verification review of the spec before corresponding implementation and independent review of the final candidate. Verification: review receipt audit; case `H2-TC-REVIEWS`. Pass: actual reviewer outputs recorded, critical/high findings resolved or task remains incomplete.

### Machine-readable result and evidence integrity

- **ODM-H2-EVID-001 (SC):** Results use a versioned schema and bind task/spec versions, exact source SHA and fingerprint, test/case/requirement IDs, environment/dependency identity, timestamps, expected/observed values, verdict, duration, diagnostics, evidence hashes and cleanup state. Verification: schema and validator tests; `H2-TC-EVID-01`.
- **ODM-H2-EVID-002 (SC):** Missing, malformed, contradictory, stale, wrong-SHA, incomplete, skipped-mandatory, exception-terminated or hash-mismatched evidence MUST never produce aggregate PASS. Verification: evaluator mutation/self-tests; `H2-TC-EVID-02` through `H2-TC-EVID-08`.
- **ODM-H2-EVID-003 (SC):** Secret values, cookies, tokens, private keys, raw SDP/ICE credentials and raw media MUST be rejected/redacted before evidence publication. Verification: synthetic-secret scan tests; `H2-TC-SECRET`.
- **ODM-H2-EVID-004 (OP):** Exported evidence is independently retrievable through an approved repository or CI artifact location; local-only paths are not publication evidence. Verification: artifact readback and SHA-256; `H2-TC-EXPORT`.
- **ODM-H2-EVID-005 (SC):** Host aggregation MUST parse the browser's structured result and reconcile every criterion against its per-case verdict and cleanup status. Process exit code zero alone MUST NOT mark criteria PASS; contradictory `status: FAIL`, failed cleanup, missing result file, duplicate/missing case, or unsupported status fails closed. Verification: aggregation unit tests using contradictory and incomplete fixtures; `H2-TC-RESULT-CONSISTENCY`.

### Fail-closed harness behavior

- **ODM-H2-HARNESS-001 (SC):** Independent synthetic fixtures prove the evaluator fails for no-start, frozen, identical, wrong-camera, unauthorized cross-tenant, ineffective revocation, leaked reader/publisher/process/container, missing evidence, malformed result, exception, skipped mandatory case, stale run, wrong source SHA, partial cycle and incorrectly successful mutation result. Verification: evaluator tests; cases `H2-TC-NEG-01`–`H2-TC-NEG-18`.
- **ODM-H2-HARNESS-002 (SC):** A case is PASS only when all required observations exist and each explicit predicate succeeds; absent observations and unknown statuses fail closed. Verification: property/table-driven evaluator tests; `H2-TC-AGGREGATE`.
- **ODM-H2-HARNESS-003 (RC):** Each asynchronous operation has a finite deadline, cancellation path and actionable timeout diagnostic; no unbounded retry or wait is introduced. Verification: bounded timeout tests and source review; `H2-TC-DEADLINES`.

### Security and reliability verification capability

- **ODM-H2-SEC-001 (SC):** Implement executable verification for every SPEC-001 mandatory identity, tenant, TLS/WSS, media-grant, command authorization, logout and device-revocation negative case; test must use canonical production-path handlers/services and valid opposite-tenant identities where required. Verification: mapped security test suite; `H2-TC-SECURITY`.
- **ODM-H2-SEC-002 (SC):** Device revocation checks both agents independently, active signaling and publication state, post-revocation newly generated media within parent bound, denied reconnect/restart, unaffected feed continuity, and cleanup. It MUST not infer media denial from control-channel closure. Verification: executable scenario definition and observation assertions; `H2-TC-REVOKE-A/B`.
- **ODM-H2-SEC-003 (SC):** Synthetic credential values supplied through Compose environment/env files MUST be treated as visible to principals with Docker daemon access; they MUST not appear in command traces, logs, inspect output retained as evidence, screenshots, test result JSON or published artifacts. Verification: synthetic canary scan of generated config/output/artifacts; `H2-TC-SECRET`.
- **ODM-H2-REL-001 (RC):** Implement bounded, separately reported fault cases F01–F19 from SPEC-001 §10, at the appropriate component or isolated platform boundary; do not aggregate away missing subcases. Verification: fault manifest and case tests; `H2-TC-FAULT-F01`–`F19`.
- **ODM-H2-REL-002 (RC):** Faults are restricted to test-owned resources; recovery is bounded and fail-closed, unaffected identities are observed, and cleanup is checked. Verification: fault adapter tests and ownership checks; `H2-TC-FAULT-SAFETY`.

### Mutation verification

- **ODM-H2-MUT-001 (SC):** Provide a deterministic manifest-driven runner operating on disposable copies/worktrees; apply one mutation at a time, prove target changed, execute the mapped behavioral assertion, classify only expected assertion failures as KILLED, and verify source restoration/fingerprint. Verification: runner tests and controlled mutation execution; `H2-TC-MUT-RUNNER`.
- **ODM-H2-MUT-002 (SC):** Retain parent M01–M13 unless independent source review marks a mutation invalid/equivalent with rationale. Add mutations for SPEC-001 required high-risk behaviors where no parent mutant covers them, including playback expiry/camera binding, unauthorized command, media source identity, frozen/identical frame evaluator and evidence omission. Verification: per-mutant manifest; `H2-TC-MUT-M01` onward.
- **ODM-H2-MUT-003 (SC):** Compilation errors, infrastructure failures, unrelated test failures, timeouts before target execution and missing dependencies are not kills. Score is `KILLED / (KILLED + SURVIVED)` over valid, non-equivalent, executed mutants; exclusions are enumerated. All mandatory security and harness-integrity mutants must be killed for their mapped reason. Verification: mutation result validator; `H2-TC-MUT-SCORE`.

### Environment, isolation and reusable execution interface

- **ODM-H2-ENV-001 (OP):** Preflight records host/Docker context, CPU/memory, host and Docker storage, images, architecture, existing workloads, project ownership, ports/networks, suspension/clock safeguards and resource headroom. It must not change unrelated workloads. Verification: preflight unit and bounded runtime tests; `H2-TC-PREFLIGHT`.
- **ODM-H2-ENV-002 (SC):** Execution uses unique project-owned resources and credentials, no Docker socket mount, no public listener, verified egress isolation, no production access, and cleanup limited to positively identified task resources. Verification: Compose/static and bounded runtime guard tests; `H2-TC-ISOLATION`.
- **ODM-H2-VVR-001 (OP):** Provide documented machine-readable operations for preflight, full run, individual scenario, security-negative, fault, mutate, evidence export and cleanup, with separable provision, orchestrate, inject, evaluate, export and cleanup interfaces. Verification: CLI contract tests; `H2-TC-CLI`.
- **ODM-H2-CLEAN-001 (RC):** Cleanup-only is project-scoped and idempotent; ambiguity refuses deletion. Test-owned resources are removed, while unrelated containers/volumes including Ollama remain untouched. Verification: ownership/evaluator tests and smoke cleanup evidence; `H2-TC-CLEAN`.

### Resource and static verification

- **ODM-H2-RESOURCE-001 (OP):** Before build/smoke, measure resources and honor warning <30 GiB free, no new resource-intensive workload <25 GiB, abort <15 GiB. Resource limit breach is BLOCKED/environmental, never a pass or mutation kill. Verification: threshold unit tests and preflight; `H2-TC-RESOURCE`.
- **ODM-H2-STATIC-001 (OP):** Run applicable formatter, Go/Python tests, race, vet/static, Compose, secret, dependency/image scans and SBOM with tool/version/status recorded. Missing tools or registries remain NOT RUN/BLOCKED. Verification: command receipts; `H2-TC-STATIC`.
- **ODM-H2-SMOKE-001 (FC):** On the exact candidate SHA, a bounded secure smoke starts two agents, enrolls both through canonical APIs, establishes two independent authenticated subscriber sessions and owned protected playback, confirms distinct advancing agent-originated streams, and cleans only task-owned resources. Smoke is not the 60-second/two-cycle full qualification unless it actually meets those parent criteria. Verification: runtime evidence; `H2-TC-SMOKE`.

## 4. Traceability and executable case contract

The following rationale and pass criteria apply individually to every requirement. A stated pass criterion is necessary but does not replace execution evidence.

| Requirement | Rationale | Pass criterion |
|---|---|---|
| ODM-H2-SPEC-001 | Parent acceptance criteria are the controlled source of product verification truth. | Reviewed diff shows every parent requirement retained at equal or stronger strength; no unapproved reinterpretation. |
| ODM-H2-TRACE-001 | Unmapped requirements and documentation-only claims can conceal untested behavior. | Validator finds zero mandatory requirements without executable code-level case IDs and truthful implementation/execution state. |
| ODM-H2-REVIEW-001 | Independent scrutiny reduces self-approval and specification gaps. | Required independent review receipts exist for exact spec/candidate SHAs; no unresolved Critical/High finding. |
| ODM-H2-EVID-001 | Evidence must be attributable and reproducible. | Valid fixture passes schema validation with every required provenance, result, cleanup and digest field. |
| ODM-H2-EVID-002 | Stale or incomplete evidence must not authorize a false pass. | Every invalid fixture returns non-PASS and identifies the failed invariant; a complete valid fixture remains evaluable. |
| ODM-H2-EVID-003 | Published evidence must not disclose authentication material or media. | Synthetic secret canaries are absent from all sanitized outputs and validator rejects a fixture containing one. |
| ODM-H2-EVID-004 | Reviewers need access to evidence and must be able to verify integrity. | Remote artifact is readable by an authorized reviewer and downloaded content matches recorded SHA-256. |
| ODM-H2-EVID-005 | Process status can disagree with the browser's semantic verdict. | Exit-zero with FAIL cleanup, missing/duplicate required case, or browser FAIL yields no criterion PASS and aggregate non-PASS. |
| ODM-H2-HARNESS-001 | A harness that accepts representative defects cannot establish product correctness. | All 18 named independent negative fixtures fail closed for the intended predicate, not an unrelated exception. |
| ODM-H2-HARNESS-002 | Three-valued or absent observations must not default to success. | Unknown, absent, duplicate, contradictory and unsupported values each yield non-PASS; explicit complete valid results can pass. |
| ODM-H2-HARNESS-003 | Hung subprocesses can consume resources or conceal a failed gate. | Deliberately blocked operation terminates by deadline, records actionable stage/timeout diagnostics and leaves no owned child process. |
| ODM-H2-SEC-001 | Identity, authorization and tenant boundaries require adversarial verification. | Every mapped mandatory parent security negative executes against its canonical boundary and is denied without unauthorized side effect. |
| ODM-H2-SEC-002 | Closing signaling alone does not prove media revocation. | Each direction proves no post-bound newly generated frames, denied reconnect/restart, unaffected feed continuity and owned-resource cleanup. |
| ODM-H2-SEC-003 | Docker daemon principals can inspect environment-injected secret values. | Documentation names that trust boundary and synthetic values are absent from retained logs/traces/results/artifacts; no claim that daemon administrators cannot inspect them. |
| ODM-H2-REL-001 | Grouped fault results can hide missing scenarios. | Every F01–F19 has its own implemented case definition and independently reportable result, with scope/boundary justified. |
| ODM-H2-REL-002 | Fault injection must not affect unrelated workloads or leave unsafe recovery. | Every injected fault is project-owned, bounded, leaves unaffected identity observed and cleanup verified; ambiguous ownership refuses action. |
| ODM-H2-MUT-001 | Mutation results need to prove a relevant detector caught a deliberate defect. | Runner tests demonstrate target fingerprint change, intended test invocation, reason-specific kill classification and exact restoration. |
| ODM-H2-MUT-002 | Existing high-risk scenarios must remain challenged as implementation evolves. | Parent M01–M13 are mapped; each exclusion is reviewed and justified; uncovered high-risk items have an added mutant. |
| ODM-H2-MUT-003 | False kills inflate mutation scores and mask weak verification. | Score validator excludes invalid/infrastructure/unexecuted cases and all mandatory security/harness mutants are KILLED for mapped reasons. |
| ODM-H2-ENV-001 | Docker and host conditions affect whether evidence is valid. | Preflight emits all required measurements, makes threshold decision correctly, and does not change unrelated runtime state. |
| ODM-H2-ENV-002 | Isolated test identities and networks protect other services and data. | Static and runtime checks find no socket mount/public bind/unauthorized egress/production reachability, and ownership checks scope cleanup. |
| ODM-H2-VVR-001 | A stable machine interface supports later independent VVR integration. | Each required operation has documented invocation/schema and contract tests; each delegates through the defined separate interface. |
| ODM-H2-CLEAN-001 | Cleanup bugs can leak credentials, processes or media resources. | Repeated cleanup of known-owned fixtures succeeds idempotently; ambiguous/unowned fixtures cause no deletion. |
| ODM-H2-RESOURCE-001 | The host has limited RAM and concurrent unrelated workloads. | Threshold boundary tests classify 30/25/15 GiB per §6 and live preflight prevents prohibited work below thresholds. |
| ODM-H2-STATIC-001 | Static and supply-chain checks expose defects not covered by runtime acceptance. | Each applicable tool has observed command/status/version and findings; unavailable checks are explicitly NOT RUN/BLOCKED. |
| ODM-H2-SMOKE-001 | Component coverage alone does not prove the integrated secure path starts. | Exact-SHA smoke evidence correlates two agents, two principals, distinct protected advancing streams and zero task-owned residue; otherwise non-PASS. |

| Case ID | Requirements | Preconditions / required assertion | Failure criteria | Deadline | Evidence |
|---|---|---|---|---:|---|
| H2-TC-SPEC | SPEC-001, SPEC-002 | Compare all normative parent requirements and verify no weakening | Any dropped/weakened parent requirement | 60s | Spec diff + review record |
| H2-TC-TRACE | TRACE-001 | Validate each requirement has code-level case mapping | Missing or doc-only mapping | 30s | Matrix/validator output |
| H2-TC-REVIEWS | REVIEW-001 | Verify actual independent reviewer receipts/findings | Fabricated/missing review or unresolved blocking finding | 30s | Review receipt IDs |
| H2-TC-EVID-01 | EVID-001 | Validate complete valid result | Schema rejects valid fixture | 5s | Test output |
| H2-TC-EVID-02..08 | EVID-002 | Wrong SHA, missing mandatory, stale, invalid status, partial, missing observation, bad hash | Any fixture aggregates PASS | 5s each | Evaluator output |
| H2-TC-RESULT-CONSISTENCY | EVID-005 | Browser result says FAIL or cleanup FAIL while subprocess exits zero; omit or duplicate a required case | Any host criterion is PASS or aggregate PASS | 5s per fixture | Input result, reconciled matrix, evaluator output |
| H2-TC-SECRET | EVID-003 | Place synthetic secret canaries in inputs/logs/artifacts | Canary survives export or leaks in result | 5s | Redaction scan |
| H2-TC-EXPORT | EVID-004 | Publish/read back approved sanitized artifact | Artifact inaccessible or digest differs | N/A | URL + SHA256 |
| H2-TC-NEG-01..18 | HARNESS-001 | One independent negative fixture per listed failure mode in §3 | Any defective fixture yields PASS | 5s each | Fixture/result pair |
| H2-TC-AGGREGATE | HARNESS-002 | Unknown/missing/duplicate/inconsistent results | Aggregate PASS | 5s | Validator output |
| H2-TC-DEADLINES | HARNESS-003 | Hold operation beyond deadline and cancel | Unbounded wait, no useful diagnostic, goroutine/process leak | 15s | Timeout and cleanup receipt |
| H2-TC-SECURITY | SEC-001 | Execute each mapped security-negative test against canonical route/service | Required case absent, wrong principal, or side effect | Defined parent deadline | Per-case policy and side-effect evidence |
| H2-TC-REVOKE-A/B | SEC-002, SEC-003, SEC-004 | Active dual feeds; revoke each direction; observe media and unaffected continuity | Any unauthorized new frame/reconnect, or wrong side effects | Parent 90/120s | Timeline, frame sequence, reader/publisher evidence |
| H2-TC-FAULT-F01..F19 | REL-001/002 | Execute each separately with stated injection/recovery contract | Missing case, uncontrolled retries, timeout, leak, auth bypass | Parent §10 deadline | Per-fault JSON |
| H2-TC-MUT-RUNNER | MUT-001/002 | Disposable source; one auditable mutation; behavioral test; restoration | Mutated tracked tree or unrelated failure counted killed | Per-mutant budget | Patch hash, test output, restored fingerprint |
| H2-TC-MUT-M01 onward | MUT-002/003 | Parent and added mutation catalog | Surviving mandatory mutant or false kill | Per-mutant budget | Mutation ledger |
| H2-TC-MUT-SCORE | MUT-003 | Validate denominator/exclusions and kill reason | Incorrect score or infrastructure counted | 30s | Score JSON |
| H2-TC-PREFLIGHT | ENV-001/RESOURCE-001 | Read-only preflight and threshold classification | Missing resource/ownership fields or unsafe threshold pass | 180s | Environment snapshot |
| H2-TC-ISOLATION | ENV-002 | Static/runtime ownership, socket, ports, egress guards | Public bind, socket mount, unrelated access, egress | Parent preflight budget | Isolation matrix |
| H2-TC-CLI | VVR-001 | Exercise each supported operation and schema | Unsupported/ambiguous interface or unsafe cleanup | 30s | CLI help and fixtures |
| H2-TC-CLEAN | CLEAN-001 | Repeat task-owned cleanup and simulate ambiguous ownership | Unrelated deletion or non-idempotent cleanup | 30s | Before/after inventory |
| H2-TC-RESOURCE | RESOURCE-001 | Test threshold boundaries and live preflight | Build/run begins under abort threshold | 5s + preflight | Threshold tests/snapshot |
| H2-TC-STATIC | STATIC-001 | Execute supported checks and record missing tooling honestly | Missing status falsely PASS | N/A | Command manifest |
| H2-TC-SMOKE | SMOKE-001 | Two-agent secure path, distinct decode, teardown | Missing agent identity/playback proof or cleanup | 10m cap | Sanitized run manifest |

Each runtime case MUST carry source SHA, start/end UTC, monotonic duration, prerequisite snapshot, expected and observed behavior, status, failure category, bounded deadline, evidence references, resource status and cleanup state. Cases may be `BLOCKED`/`NOT RUN` when infrastructure is unsuitable; omission is forbidden.

## 5. Failure classification

Use the predecessor's categories without conflation: platform defect, camera-agent defect, security defect, harness defect, environment/infrastructure limitation, external dependency limitation, specification ambiguity, or unresolved intermittent failure. An implementation gap is not a runtime failure; a missing test is not a product defect; environmental failure is not a killed mutation. Preserve original failures.

## 6. Resource and execution controls

Use sequential mutation and live smoke execution. Re-read measured host and Docker state immediately before any resource-intensive operation. Host free storage below 30 GiB is a warning, below 25 GiB prohibits a new build/acceptance cycle, and below 15 GiB requires controlled abort. Never stop Ollama, prune globally, or change persistent Docker settings. Only task-owned resources may be cleaned. Retain the prior six-network runtime egress check.

## 7. Completion gates and deferred qualification

This task may complete only when specification and traceability review, verification implementation, applicable local tests, resource-safe preflight, secure smoke runtime, evidence integrity, and independent review are all evidenced. SPEC-001's full live acceptance, two consecutive complete ODM cycles and full subscriber regression remain separate runtime qualification gates and MUST remain `DEFERRED TO NEX-ODM-LIVE-QUALIFICATION-001` here. Physical ODM hardware remains out of scope. Implementation completion or ordinary CI alone cannot satisfy smoke or full qualification.

## 8. Independent review record

Baseline review was completed against the exact draft content on base `84fe3e2ec8b1cc07c913d6b7b751bdf9203f4d1b`, before implementation. These were actual read-only native specialist reviews; no services/tests were run and no reviewer changed files.

| Registered specialist | Responsibility and evidence | Result |
|---|---|---|
| `camera_architecture_odm` | Checked system boundary, preservation of SPEC-001, task deferrals, architecture/policy changes; rechecked all 26 requirement rationale/pass rows for exact ID coverage. | Approved for baseline; no unapproved interface, identity or policy changes; no missing rationale/pass rows. |
| `camera_security_privacy` | Checked credential/revocation/TLS/tenant/media controls, five-second task bound, and Docker daemon secret-inspection trust boundary. | Approved for baseline; no policy/threshold changes; environment-injected secret exposure is explicitly represented. |
| `camera_testing_verification` | Checked parent traceability, execution/deferred distinctions, negative-case coverage and structured result aggregation. | Approved for baseline; zero-exit plus browser FAIL/cleanup FAIL/missing or duplicate result is explicitly fail-closed. |

These reviews establish specification readiness only, not implementation correctness or test execution. After implementation, independent reviewers must inspect the actual diff and applicable evidence. A review is not test execution.

## 9. Change control

This addendum is a draft until the required independent review is complete and the version is committed before corresponding implementation. Any change to acceptance behavior, security boundary, revocation bound or parent requirement requires a reviewed version update. No live result may be reclassified by changing the spec after observing failure.
