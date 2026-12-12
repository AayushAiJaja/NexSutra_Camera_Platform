# NEX-VV-AUDIT-001 — Independent verification audit

**Status:** DRAFT for review. Not approved. Nothing built, merged or released by this task.

| Field | Value |
|---|---|
| Task | NEX-VV-AUDIT-001 (charter "NexSutra VVR Engineering Charter" v0.1, 2026-12-06, section 12) |
| Owner | VVR engineering (Claude Code, accountable human: VVR lead) |
| Branch | `vvr/nex-vv-audit-001`, created from `origin/main` with no upstream |
| Audited baseline | `21b147ae0047d9bdd42f851a7a9a8c03721dc79b` (`origin/main`, merge of PR #9, 2026-12-05) |
| Also audited | Verification branch `test/verification-infra` at `95225d6` (based on product `c5dc51c`), with uncommitted changes (`core/record.go` modified, `core/workspace_test.go` untracked, workspace files untracked); kept separate, not merged |
| Coordinated with | NEX-SEC-AUDIT-001 (separate report, not part of this one) |
| Confidence labels | `verified` = read or run directly; `reported` = stated elsewhere, not checked; `inferred` = concluded from other evidence |

## 1. Baseline

- `origin/main` was `21b147a` on 2026-12-07 (`git ls-remote`, verified), matching the charter. It is 27 commits after `c5dc51c`, which is its ancestor (verified).
- Product Go changes between `c5dc51c` and `21b147a`: whitespace in `internal/camera/identity/oidc.go`; the virtual-lab publisher moved from H.264 to VP8 (`virtual-lab/http.go`, `manager.go`); CI Compose validation gained synthetic MediaMTX values. The rest is the subscriber acceptance harness and reports (verified, `git diff`).
- `test/verification-infra` merges onto `21b147a` without conflicts (`git merge-tree`, nothing written; verified). It was not merged.
- Qualification report on `main`: `reports/engineering/tasks/NEX-SUB-INTEGRATION-001.md`. Three consecutive four-subscriber cycles PASS on `c773eae`, simulated lab only, recommendation "READY FOR MERGE" pending review (verified). The charter's wording "GO for isolated ODM emulator integration only" was not found in the reports on `main` (verified by search; open point).

## 2. Governance and agent framework (A1)

Read at `21b147a` (verified):

- Root `AGENTS.md` routes engineering work through `.codex/agents/engineering_orchestrator.toml`. It also requires the four standard CI jobs to pass for every pushed SHA, and forbids CI expansion without approval.
- `isp_management_abstraction/AGENTS.md`: specifications come before code; one phase at a time; no work outside the product folder or on root instructions as product work.
- NEAF (`docs/engineering/neaf/README.md`) defines the handoff and result fields; `.codex/config.toml` caps concurrency at 2 and nesting depth at 2.
- 20 Codex agents (`gpt-6-luna`). Those relevant to VVR: `camera_testing_verification` (read-only; results PASS, FAIL, BLOCKED, NOT RUN, NOT APPLICABLE), `security_reviewer` and `camera_security_privacy` (read-only), `verification_ci_engineer` (writes tests in given paths), `camera_lifecycle_reliability`, `camera_webrtc_media`, `camera_deployment_observability`, `architecture_api_engineer`.
- Claude cannot execute the Codex TOML definitions. Claude-side adapters are proposed in NEX-VVR-SPEC-001, not created here.
- `docs/reviews/` is a review framework: five report artifacts per run, findings with 16 fields (ID, severity P0–P3, category, specialist, component, location, evidence, trigger, impact, recommendation, regression test, confidence, verification result, status, provenance, attribution), checked by `validate_report.py`. Six runs exist, all at `766f3a9`.
- Reports convention: `reports/<area>/tasks/<TASK-ID>.md`; this report follows it.

## 3. Existing verification capability on `main` (A2)

Source: read-only inventory (delegation W42), key claims re-checked by command (verified where marked).

| Area | What exists | In CI? |
|---|---|---|
| Go unit tests | 250 `func Test` in 25 packages (verified count) | yes, plus `-race` |
| PostgreSQL integration tests (identity, connectivity, ownership stores) | Skip unless a `*_TEST_DATABASE_URL` is set (verified for ownership) | no: CI has no database, so they always skip (verified) |
| MediaMTX authorization and revocation test | `internal/camera/api/mediamtx_integration_test.go`, launcher script | no |
| Talkback WHIP to MediaMTX to WHEP | `scripts/run-camera-talkback-poc.sh` | yes (`talkback` job) |
| SIM-01 browser suite | `simulators/mobile-client/test_simulator.py`: decoded frames, `getStats`, restart, isolation cases | nightly, "Browser functional" only |
| Subscriber acceptance runner | `scripts/run-subscriber-acceptance.py`: isolated Compose (Authentik, PostgreSQL, Playwright), egress checks, 21-criterion matrix, `latest-result.json` with source SHA, dirty state, fingerprint | no, manual |
| Harness self-tests | `test_acceptance_runner.py`, `test_harness_security.py` | no |
| Fault hooks | virtual-lab fault API, `docker compose stop`, platform restart | indirectly |
| Reports | `reports/ci`, `reports/engineering` (prose, SHAs, CI run IDs; raw results kept outside git) | — |

Absent (searched, verified for the items marked): security scanners (gosec, govulncheck, Gitleaks, Trivy, CodeQL and similar); dependency automation; image digest pinning (verified: no `@sha256` in compose or Dockerfiles); fuzz tests (verified: no `func Fuzz`); property and mutation tooling; network impairment; load tools; time-based soak; metrics or tracing; media latency, jitter or quality thresholds; coverage reporting.

## 4. Work already done and where it fits in the charter order

The VVR work done before the charter (steps S1 to S15 of the verification plan, branch `test/verification-infra`, evidence in `verification_workspace/evidence/`) is mapped here to the charter's stages, so finished work is reused at the right stage instead of redone. Reuse needs a rerun at the audited baseline: every result so far is at product `c5dc51c` (verified), and the last usable roll-up is at verification commit `45e139e` (reported, `test_status.md`).

### 4.1 By charter roadmap stage

| Charter stage | Already done (where) | Fit | What is missing for the charter | Reuse decision (proposed) |
|---|---|---|---|---|
| NEX-VV-AUDIT-001 (this task) | S1 module map: 12 modules, drive and observe points, blind spots, seams (plan "Module map (S1)", read at `c5dc51c`, reported); suspected-risk list; S8d static-read findings | Good input | Not re-read at `21b147a`; not in the finding format | Carry into sections 5 to 7 of this report, re-checked |
| NEX-SEC-AUDIT-001 | Candidate security findings from earlier VVR runs and reading (audit of refused decisions, claim-proof lifetime, device-lock behaviour, admin audit identity, credential revocation scope) | Security findings already exist | Not triaged, no severity | Hand to NEX-SEC-AUDIT-001 privately (section 7.2) |
| NEX-VVR-SPEC-001 | Verification plan: result labels, evidence levels, "skip is never a pass", uncommitted runs do not count, roll-up rules, levels L1 to L4, "independently verifiable" criteria, observation points; CAM-16 decisions | Many spec sections drafted in another form | No stable requirement IDs of its own, no thresholds, no resource budget, no approval record in charter form | Lift into the spec as its rules and test-matrix seed |
| NEX-VV-FRAMEWORK-001 (minimal runner, evidence schema, preflight, one independent scenario) | Built: `core/` (scoreboard, sealed `record.json`, redaction, roll-up with `record_sha256` per run), `run.sh` (command, exit code, output; result downgraded on test failure), three rigs (PostgreSQL, MediaMTX with browser viewer, real platform binary), six modules, 76 checks (M00–M18, V01–V14, O01–O14, P01–P12, D01–D17; some split into variants) and 6 gap checks (G1–G6); every module reviewed by mutation by a separate agent | Largely exists, beyond "one scenario" | Built before an approved spec; no seeds; tool versions other than Go not in the record; no artifact checksums inside a run; no preflight step; not on a `vvr/` branch; README evidence path stale (verified) | After spec approval, bring onto `vvr/nex-vv-framework-001` from `21b147a`, rerun, close the gaps listed |
| NEX-SEC-STANDARD-001 / CI-001 | None in VVR. Product side: NEX-CI-BASELINE-001 restored CI health (reported) | — | Everything | New work |
| NEX-VV-API-001 | API negative checks in modules: P01, P02 (uniform 404, tenant in body, replay, rate limit), P05 (CSRF and Origin), D04, D05, D16 (admin refusals) | Partial | No schema or contract-driven API testing | Reuse checks as the API suite seed |
| NEX-VV-MUTATION-001 | Control faults `VERIFY_FAULT` in each module (negative controls); reviewer mutations in scratch copies (W28 to W41) | Partial, informal | No killed, survived, equivalent counts or score | Reuse controls; add counted mutation runs |
| NEX-VV-FUZZ-001 | None | — | Everything | New work |
| NEX-VV-NET-001 | None (loopback only) | — | Everything | New work |
| NEX-VV-MEDIA-001 | `media_live`: real MediaMTX 1.21.1, decoded frames in Chromium, revocation closure time over 20 samples (under 60 ms on loopback; NPR-07 not approved, not claimed) | Partial | Startup time, freezes, bitrate, latency | Reuse rig and measurement |
| NEX-VV-FAULT-001 | Database stop and restart (O12, P08, P11, D11), platform restart (V13, P09), callback unreachable (V11), failed disconnect (M14, V12) | Partial | Network partition, encoder stall, disk exhaustion, identity-provider outage | Reuse as the fault suite seed |
| NEX-VV-LOAD-001 / SOAK-001 | Concurrency only: 20 claimants over 30 rounds (O05), revoke races (M17, V10) | Minimal | Load steps 4 to 1,000, soak profiles | New work |
| NEX-VV-HIL-001 / COMPAT-001 / DR-001 | Reference only: Tapo C200 analysis (`verification/reference/research/tapo-c200`) | — | Everything | Use the reference when hardware is approved |
| NEX-VV-PILOT-001 | Roll-up into per-case results; status summary tool | Seed | GO / CONDITIONAL GO / NO-GO / BLOCKED recommendation | Extend later |

### 4.2 By charter operating section

| Charter section | Already done | Gap |
|---|---|---|
| 02 Separation of implementation and verification | Writer never judges; separate reviewer agent; product code unchanged by VVR | — |
| 03 Record base, tested SHA, dirty state | `record.json` records product and branch commits and uncommitted changes; roll-up refuses a dirty tree | Tool versions, image digests, checksums |
| 04 NEAF | Handoff and result fields taken from NEAF; two-worker cap; delegation log W01 to W44 | Agents not linked to NEAF roles; no security role |
| 08 AI-generated code assurance | Negative controls; mutation review; "a test must be able to fail"; local-model output treated as inferred (the first S8c roll-up, built by a local model, was wrong and withdrawn) | Counted mutation, fuzz, property, metamorphic tests |
| 09 Result discipline | Five result labels; failed and withdrawn runs kept | Release recommendation labels |
| 10 Task index and status | Plan, status, saved state, `status.sh` summary, `plan.html`, `architecture.html` | Findings in `NEX-VV-FIND` form; shared on GitHub |

### 4.3 Earlier assignment TEST-ARCH-001 (branches `test/arch-001-*`)

Six branches on `origin`, one documentation commit each (2026-10-25), written against baseline `70065fc`, never merged (verified). They are an earlier answer to much of what the charter asks, and are reused at their stage:

| Branch (head) | Document under `docs/testing/` | Feeds | Reuse |
|---|---|---|---|
| `test/arch-001-inventory` (`732cafb`) | `test-inventory.md` | This audit (section 3) | Cross-check; take anything listed there and missed here |
| `test/arch-001-traceability` (`3eaf0db`) | `traceability-matrix.{md,json}`, renderer | This audit (section 5), FIND-006, spec VVR-REQ-008 | Seed for the generated traceability check; its 15 P1 and 30 P2 gaps re-checked at `21b147a` |
| `test/arch-001-strategy` (`78ce0aa`) | `testing-strategy.md` | NEX-VVR-SPEC-001 | Layers, flaky-test and CI rules folded into the next spec revision |
| `test/arch-001-environment` (`d84e03d`) | `test-environment-architecture.md` (design only) | NEX-VV-FRAMEWORK-001; later network and hardware | Deterministic fixtures and run-record fields compared with the VVR rigs and the product acceptance runner |
| `test/arch-001-scenarios` (`8f7f6e9`) | `scenario-catalog.md` (48 scenarios, SC-*) | Test matrix of Stages 2 to 6 | SC IDs cited beside CAM IDs |
| `test/arch-001-backlog` (`bafe910`) | `automation-backlog.md` (BL-01 to BL-18, 3 waves) | Spec staged plan | Waves folded into the stage order; items already done are dropped |

Thirteen product-code commits landed after `70065fc`, among them API session protection, MediaMTX playback authorization, persistent credentials and ownership, and OIDC login (verified, `git log`). Gaps and expected results in these documents, for example backlog item BL-07 (anonymous MediaMTX access), are re-checked before reuse.

## 5. Requirement coverage (A3)

Source: read-only check of the contracts against code and tests at `21b147a` (delegation W43). The claims marked verified were re-checked by command.

### 5.1 The product's own traceability is stale

1. All 108 test cases in `test-traceability.json` say `NOT RUN` with no execution evidence. The file was last changed in `12742f5` (2026-10-14) (verified). Since then, `ENGINEERING-STATUS.md` and the December reports record passing unit, integration and lab runs for CAM-09, CAM-15, CAM-16 and CAM-24 (reported).
2. CAM-15 is `NOT_IMPLEMENTED` in `contract-inventory.json` and `requirements.json`, but `IMPLEMENTED_PARTIALLY_VERIFIED` in `functional/CAM-15-subscriber-identity.md` (verified). OIDC login with PKCE, server-side sessions and logout exist in `internal/camera/identity/` (reported by W43).
3. `implementation_component` and `interfaces.json` name packages moved in the same commit that added them (`internal/cameraapi`, `internal/cameraconnectivity` and others) (reported).
4. Implemented routes are missing from `interfaces.json` or named differently: claim, ownership release, media-session renew and stop, logout, session, and the device admin routes (reported).
5. No Go test, Python test or report names a CAM test case ID (verified: no `CAM-NN-TC-` match). The link from tests to requirements is not recorded, so CAM-32-FR-001 cannot be checked mechanically.
6. `ENGINEERING-STATUS.md` was last updated 2026-10-22 and does not mention the December integration work (reported).
7. The acceptance result files are kept in `/private/tmp`, not in the repository (reported from NEX-SUB-INTEGRATION-001), which conflicts with CAM-32-FR-003.

### 5.2 Coverage by contract (summary)

Evidence levels: unit (U), integration with real PostgreSQL or MediaMTX (I), simulated lab (SL). No hardware (HW) evidence exists for any contract.

| Coverage | Contracts |
|---|---|
| Covered for the lab scope | CAM-09 functional requirements (U, I, SL; timings not recorded against NPR targets); CAM-31 |
| Partly covered | CAM-01, 02, 03, 04, 05, 08, 11, 12, 15, 16, 17, 23, 24, 25, 26, 27, 28, 29, 32 |
| None | CAM-06, 07, 10, 13, 14, 18, 19, 20, 21, 22, 30, 33, 34, 35, 36 |

Security-relevant gaps in coverage: CAM-16 has no role-scoped sharing (absent in code); CAM-26 has no threat model file; CAM-15 has no account recovery (absent).

### 5.3 Weak assertions, and where existing VVR work already closes them

| Weakness at `21b147a` (W43; path:line in its report) | Already covered by VVR work (`test/verification-infra`, at `c5dc51c`) |
|---|---|
| PostgreSQL and MediaMTX integration tests always skip in CI; `go test` without `-v` hides skips | Modules start their own PostgreSQL and MediaMTX, run with `-json`, and record each check; skips are visible. Not in CI either |
| Cross-tenant Go tests mostly bypass the real BFF (dev fixture header, config-only check) | `platform_flow` P03: media session refused for other subscriber, other tenant and same-named subscriber in another tenant, through the product's session handler and PostgreSQL |
| Live "owned camera listing" checks inclusion only | P03 (camera list shows only own cameras) and O11 (list scoped to subscriber and tenant) |
| Live "cross-tenant denial" probes one endpoint | P03, P05 (release refusals), V06 (MediaMTX read refused by policy), D12 (other tenant refused end to end) |
| Logout revocation accepts 401, 403 or 404 | P07 checks only the logged-out session's viewer is cut and its cookie refused |
| ID-token negative cases incomplete (no `alg: none`, key confusion, unknown `kid`, missing `sub`, future `iat`) | Not covered |
| Heartbeat and isolation tests rely on sleeps and check only "not online" | Not covered |
| Many acceptance-runner tests inspect source text, not behaviour | Not covered |
| Live cases turn missing configuration into a skip | VVR rule: missing dependency gives `BLOCKED`, never a pass |
| MediaMTX callback secret handling (`mediamtx.camera-only.yml`) | Not covered; candidate security finding (section 7.2) |
| `AllowedDemoSubscribers` still wired in `cmd/camera-platform/main.go:209,236` (verified) | Not covered; to be judged in A4 |

These VVR results are at product `c5dc51c`. The product code they exercise is unchanged in `21b147a` apart from whitespace (section 1), so they are expected to carry over (inferred); they count only after a rerun at the audited baseline.

## 6. Critical security paths and test quality (A4)

Source: read-only mutation review (delegation W44). For each decision point on the charter's priority paths, mutants were written on paper and judged against existing tests by reading; **no mutant was run**. The production policy wiring, the test double and the token-audience check were re-checked by reading (verified). Classes: killed in CI; killed only outside CI (by product integration tests that skip in CI, or by VVR modules that never run in CI); likely survives.

| Path | Decision point | Killed in CI | Killed only outside CI | Likely survives |
|---|---|---|---|---|
| Tenant and ownership (production policy) | `ownership/ownership.go:117`, `ownership/postgresstore/store.go:122,127,183,197` | — | all (store integration tests; O04, O06, O07, P02) | — |
| Tenant (development policy) | `api/http.go:116` | yes | — | — |
| Camera access | `api/http.go:350` (list filter), `:927` (`requireCamera`) | `:927` | `:350` (P03; CI catalogs hold one camera) | — |
| Fail-closed on policy error | `api/http.go:923` (`requireCamera`), `:346` (list), `:300` (callback) | — | `:346` (P11), `:300` (P08) | `:923` for detail, profiles, capabilities, commands |
| Session expiry | `identity/http.go:118` (memory), `identity/postgresstore/store.go:97` (production) | memory store | production store (P09 partly) | — |
| Media grant expiry and scope | `media/service.go:379,460,471,560` | expiry, path | tenant, protocol, revoke-by-tenant (M06, M10, M13) | — |
| Callback policy refusal | `api/http.go:303` | — | V06, P12 | — |
| Token audience and validity | `identity/oidc.go:186,190,196,205,276` | wrong `aud` | — | `azp` with several audiences; `iat`, `nbf`, lifetime; JWK `use` and `alg`; RSA key size |
| CSRF on API writes | `identity/http.go:306` | Origin refusal on authentication routes only (`identity/http_test.go:97-107,282-284`) | P05 (CSRF and Origin on a release route) | — |
| Device credential | `connectivity/server.go:486,515,561,813` | revoked, expiry | D17 | version checks (masked by state reset; matter only in races) |
| Admin source network | `cmd/camera-platform/device_admin_auth.go:56` | yes | D05 | — |
| Callback secret empty | `api/http.go:204,318` | — | — | yes (blocked only by secure-profile configuration) |

Why: in the secure profile the platform authorizes through `ownership.NewPolicy` with the PostgreSQL store (`cmd/camera-platform/main.go:243-244`, verified). The CI API tests use the development policy or a test double, `memoryOwnership` (`api/http_test.go:66-101`, verified), which compares camera, tenant and subscriber in Go itself. CI therefore tests the double's comparison, not the production SQL (`ownership/postgresstore/store.go:183`).

Other test-quality observations (W44, by reading): status-only assertions (`api/http_test.go:166,174,181,643`); earlier guards masking later ones in media scope tests (`media/service_test.go:164-175`); a race test that checks nothing if enrollment loses the race (`connectivity/credentials_test.go:577-589`); sleeps and wall-clock lifetimes (`connectivity/server_test.go:194,212,285,350`, `media/service_test.go:382`); kick errors discarded in the product (`media/service.go:479`) and untested.

Candidates for later stages:
- **Fuzz:** MediaMTX callback body (`api/http.go:1040`), ID-token parsing (`identity/oidc.go:166-216,246`), device envelope and provisioning parsing (`connectivity/protocol.go:79`, `server.go:228`), signaling messages and SDP (`signaling/protocol.go:42,79`, `server.go:301,353,496`), session-list paging and path checks (`media/service.go:178,838-875`), cursor, limit, claim-secret, origin and return-URI parsers.
- **Property:** a camera is allowed only for its exact claimed (tenant, subscriber) pair, checked through the production policy and HTTP routes with several cameras; a grant authorizes only its own path, protocol, first reader and lifetime; after any revoke variant no earlier credential works and unmatched grants are untouched; with a policy error injected at any call site, no route returns 2xx; a session is valid exactly within both idle and absolute limits in both stores; an ID token is accepted only when every claim is valid.
- **Mutation (counted):** the "likely survives" and "killed only outside CI" rows above are the first targets for NEX-VV-MUTATION-001.

## 7. Findings

Severities follow `docs/reviews/README.md` (P0 to P3; "do not inflate severity") and are proposed, for human triage. Every finding was raised against `21b147a`, is OPEN, and is not judged release-blocking by VVR (none is P0). Status flow, per the charter: OPEN → TRIAGED → FIXED → VERIFIED → CLOSED; at triage each is recorded in the full 16-field form of `docs/reviews/templates/findings.md`. Product engineering owns product and product-test fixes; VVR owns independent re-verification.

### 7.1 Verification findings (NEX-VV-FIND)

| ID | Severity | Finding (expected vs observed) | Evidence | Confidence | Affects |
|---|---|---|---|---|---|
| NEX-VV-FIND-001 | P2 | Expected: the production authorization path is exercised where it runs. Observed: the ownership policy with PostgreSQL and PostgreSQL session expiry have no CI coverage; their tests skip without a database, and CI provides none | Section 6; `ci.yml`; `ownership/postgresstore/store_integration_test.go:302` | verified | CAM-16, CAM-15, CAM-24 |
| NEX-VV-FIND-002 | P2 | Expected: a fail-open change on a policy error is detected. Observed: such a change in `requireCamera` (`api/http.go:923`) would pass CI for camera detail, profiles, capabilities and commands; no VVR module covers those routes during an outage. The code is correct today | Section 6 | verified (code), inferred (no test detects it; no mutant run) | CAM-16, CAM-26 |
| NEX-VV-FIND-003 | P2 | The CSRF token check on state-changing API calls (`identity/http.go:306`) has no negative CI test; Origin refusal is tested only on authentication routes; only VVR check P05 covers both on a release route | Section 6; `identity/http_test.go:97-107,282-284` | verified | CAM-15, CAM-26 |
| NEX-VV-FIND-004 | P2 | ID-token validation is thinly tested: `azp` with several audiences, `iat`/`nbf`/lifetime, JWK `use`/`alg`, key size, `alg: none` and key confusion have no test | Section 6; `identity/oidc_test.go` | verified | CAM-15 |
| NEX-VV-FIND-005 | P2 | Weak doubles and masked guards: the ownership test double reimplements the owner check instead of using the production store; CI catalogs hold one camera; media scope tests are rejected by an earlier check before reaching the one they name | Section 6; `api/http_test.go:66-101`; `media/service_test.go:164-175` | verified | CAM-09, CAM-16 |
| NEX-VV-FIND-006 | P2 | Product traceability is stale and cannot be checked mechanically: 108 cases `NOT RUN` since 2026-10-14, CAM-15 status disagrees between files, moved package paths, routes missing from `interfaces.json`, no test names a case ID | Section 5.1 | verified (main points) | CAM-32-FR-001, NPR-18 |
| NEX-VV-FIND-007 | P2 | Acceptance evidence is kept only in `/private/tmp` (volatile storage), not retained with the report; the product report's reason is that runtime diagnostics may include ephemeral identifiers | `reports/engineering/tasks/NEX-SUB-INTEGRATION-001.md:59` | verified | CAM-32-FR-003 |
| NEX-VV-FIND-008 | P2 | No security scanning, image digest pinning, fuzz, property or counted mutation testing exists | Section 3 | verified | CAM-26, charter section 08 |
| NEX-VV-FIND-009 | P3 | Timing-dependent tests (sleeps, wall-clock lifetimes) and a race test that can pass without checking anything | `connectivity/server_test.go:194,212,285,350`; `media/service_test.go:382`; `connectivity/credentials_test.go:577-589` | verified (read) | CAM-01, CAM-03, CAM-09 |
| NEX-VV-FIND-010 | P3 | VVR's own verification branch: results are at product `c5dc51c`, its README gives a stale evidence path, and its run records lack seeds, tool versions and per-run artifact checksums | Section 4 | verified | VVR framework |

### 7.2 Candidate security findings, for NEX-SEC-AUDIT-001

Listed by category and component only. Details are held privately by VVR for NEX-SEC-AUDIT-001 (not yet started) and are not published here. VVR judged none of them P0. Escalation to the product owner through a restricted channel is pending the product owner's choice of channel.

- Audit of refused security decisions (ownership store, device admin)
- MediaMTX callback secret handling (`mediamtx.camera-only.yml`)
- Claim proof lifetime (ownership migration)
- Device lifecycle lock during claim-secret issuance (`connectivity`)
- Identity of the admin audit actor (`cmd/camera-platform`)
- Scope of device credential revocation (ownership policy)
- Callback secret configuration outside the secure profile (`api`)
- Handling of disconnect errors (`media`)
- Threat model absent (CAM-26)
- Demo allowlist wiring in non-secure profiles (`cmd/camera-platform`)

## 7a. Recommendation

BLOCKED for any qualification claim beyond the simulated lab: the production authorization path is not covered in CI (FIND-001), no hardware, WAN or load evidence exists, and the product's traceability cannot be checked mechanically (FIND-006). BLOCKED here means missing evidence; it is not a product NO-GO. This audit makes no release recommendation for the product; it recommends reviewing and approving NEX-VVR-SPEC-001 so these gaps are closed in order.

## 8. Limitations

- Static reading and existing evidence only; no test was run for this report so far.
- Verification results cited are at product `c5dc51c`, not at the audited baseline.
- Simulated lab evidence only; no physical device, WAN or production evidence exists.
- Delegation reports W42 to W45 and the VVR plan, status and evidence are held locally and not published; claims resting only on them are `reported` for readers of this report.
- Every mutation result in section 6 comes from reading code and tests; no mutant was run.
