# NEX-CAM-LIGHTWEIGHT-VVR-001 — baseline verification report

**Disposition: PARTIAL / NOT QUALIFIED.** The required inventory and verification plan are complete. Four inspected Python unit suites passed (32 tests total). One additional Python suite is blocked before discovery by a missing historical runner path. Of 283 declared Go test functions, 282 are blocked because required Go 1.26.0 is unavailable; one MediaMTX integration test is separately excluded because this task starts no services. All 283 remain unrun. No product behavior or dependencies changed, no Docker services were started, and subscriber runtime acceptance remains suspended.

## Authorization and baselines

- Accountable owner: Rupesh Basnet; LOW risk; authorization expires `2026-12-15T22:00:00Z`.
- Instruction branch/commit: `docs/nex-cam-lightweight-vvr-001` / `ddf374f0f327ee75b46bc4b5285f65a6b5a9a2c7`.
- Execution branch/base: `codex/nex-cam-lightweight-vvr-001`, created at the exact instruction commit.
- Product baseline: `v0.1.0-engineering.1` / `099d0828f252b6aba60d37204c8ba69734218da8`.
- NEAF: `v0.1.0-operational.2` / `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
- Working source tree for tests remained the pinned product baseline; changes in this branch are verification documents only.

## Verification plan and inventory

The structured L0–L5 plan is [LIGHTWEIGHT-VERIFICATION-PLAN.md](../../../docs/camera-platform/verification/LIGHTWEIGHT-VERIFICATION-PLAN.md). The machine-readable inventory is [lightweight-test-inventory.json](../../../docs/camera-platform/verification/lightweight-test-inventory.json). Inventory was generated from `git ls-tree` at the pinned main baseline, not from the modified working tree: **48 Go test files with 283 declared `Test*` functions**, and **17 Python test files with 284 test-named function definitions**. No Go test file declares a build tag.

The priority package inventory contains 57 credential/connectivity Go tests, 19 subscriber-identity tests, 7 ownership tests, 27 media/API grant tests (including five `internal/camera/api/http_test.go` cases), and 72 device-agent/signaling/recovery tests. These 182 priority test functions were not executed because Go is unavailable. The remaining 100 Go test functions in other packages and one separately excluded MediaMTX integration function are inventoried as well. The inventory records paths/packages, source-scanned build constraints and dependency markers, requirement links, execution gates and eligibility. API requirement links are path-based subject-matter candidates and still need per-test semantic validation. Filename inventory is not exhaustive coverage proof; a requirement mapping shows subject matter, not acceptance.

Historical verification was inspected as context only. `CAM-OWN-05A.md` records prior ownership, claim and release checks; `CAM-MEDIA-AUTH-02E.md` defines grant/restart behavior and limitations; prior agent codec and publisher reports record synthetic verification. Those results are not counted as current execution. The associated CAM contracts remain proposed or partially verified as documented; this report does not change their status.

## Environment and resource use

| Observation | Result |
|---|---|
| Host | macOS 15.7.4, arm64, 8 CPUs, 8 GiB RAM |
| Go | `go.mod` requires 1.26.0; `shutil.which("go")` returned `None`. No Go command or module/toolchain download was attempted. |
| Python | Python 3.15.2; standard-library `unittest` available; `pytest` unavailable. |
| OpenSSL | 4.1.0 (used only by the inspected temporary-certificate unit test). |
| Docker | Initial read-only `docker ps` showed only the pre-existing `ollama` container. Docker API `info` readback was denied by local permissions. No build, compose, service startup, stop or prune was run. |
| Before batch, 2026-12-14 20:24:57 +0200 | 9.1 GiB disk free, 36% memory-pressure free, 1,245.75 MiB swap free. |
| During monitored test processes | Minimum observed disk free 9,818,210,304 bytes; memory-pressure free 33%; 1-minute load average 2.96–3.45 on 8 CPUs. Maximum child RSS was 52.03 MiB; maximum child CPU consumption was 0.4396 seconds user+system. |
| After batch, 2026-12-14 20:29:23 +0200 | 9.2 GiB disk free, 36% memory-pressure free, 1,253.75 MiB swap free; 8 CPUs; load average 1.33/1.70/1.85. |

Swap samples inside the sandboxed monitor were unavailable, so direct snapshots before and after the batch are reported instead of an invented per-suite value. Resource figures describe these short local Python runs; they are not a capacity guarantee. No resource stop condition was reached.

## Results

| Gate / area | Status | Result |
|---|---|---|
| L0 inventory and preflight | PASS | Exact baseline and NEAF pins verified; 48 Go / 17 Python test files inventoried; dependencies, build tags, imported selected helpers and exclusions documented. |
| L1 Python syntax | PASS | `ast.parse` succeeded for all 17 Python test files and 6 imported helper files (23 sources total); no bytecode generated. `git diff --check` is recorded after staged review. |
| L2 canonical identity case harness | PASS | `python3 simulators/mobile-client/test_acceptance_identity_cases.py`: exit 0, 9 tests passed. Fake client only; no product HTTP server, agents or credentials. |
| L2 harness security helpers | PASS | `python3 simulators/mobile-client/test_harness_security.py`: exit 0, 8 tests passed. Docker/process operations were mocked; no service started. |
| L2 acceptance-image boundary oracle | PASS | `python3 scripts/tests/test_camera_device_agent_image_targets.py`: exit 0, 2 tests passed. Static text and test-local mutation check only; no image build/scan. |
| L2 ODM acceptance-runner unit tests | PASS | `python3 scripts/tests/test_camera_odm_emu_acceptance_runner.py`: exit 0, 13 tests passed. Mocks, temporary files and bounded OpenSSL certificate checks only; no Docker or camera agents. |
| L2 ODM verifier unit suite | BLOCKED | `python3 simulators/mobile-client/test_odm_acceptance_verifier.py` exited 1 before discovery: imported `test_acceptance_runner.py` requires absent `isp_management_abstraction/scripts/run-subscriber-acceptance.py`. Zero tests ran. No file recovery or workaround was attempted. This is a missing historical prerequisite, not a product assertion failure. |
| L3 device identity, subscriber identity, ownership and media grants | BLOCKED | Go is unavailable. The 57 credential/connectivity, 19 identity, 7 ownership and 27 media/API grant test functions in these priority packages were not run. Python harness passes above do not substitute for product Go tests. |
| L4 ODM agent recovery | BLOCKED / NOT RUN | Go is unavailable; 72 device-agent/signaling tests were not run. No agent, media service, browser or FFmpeg process was started. |
| External database/media/browser integration | NOT RUN | PostgreSQL, MediaMTX, real browser, FFmpeg and integration suites are excluded by this lightweight task and no-service rule. |
| L5 gap analysis | COMPLETE | Missing toolchain, missing historical runner path, untested product contracts and excluded integration coverage are itemized below. |

The exact per-suite exit codes, test counts, CPU/RSS and resource samples are in [test-results.json](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/test-results.json). Four suites passed 32 tests, with zero assertion failures. One suite failed during import and is classified BLOCKED with zero executed tests. Across the 284 statically identified Python test definitions, 20 in that blocked module were not executed and 232 elsewhere were not selected under the approved scope. Of 283 Go test functions, 282 are blocked by the absent toolchain and one integration function is excluded because no services may start; all 283 remain unrun.

## Requirement coverage and limits

- **Device credentials and identity (CAM-01-TC-002/003):** product credential expiry, rotation, revocation, replay, active-session closure and persistence tests are inventoried but not run. The nine Python identity-harness tests validate probe/case handling with fakes only.
- **Subscriber identity and authorization (CAM-15-TC-001..003):** Go OIDC/session/origin/CSRF tests and five candidate `internal/camera/api/http_test.go` cases are inventoried but not run. The API mapping is path-based and requires per-test validation. Harness helper tests do not establish live Authentik/BFF behavior.
- **Ownership and tenant isolation (CAM-16-TC-001..003):** claim, wrong-tenant, replay, release and durable-store tests are inventoried but not run. Historical CAM-OWN-05A results remain context only.
- **Media grants (CAM-09-TC-001..003):** scope, expiry, renewal, revocation and cleanup tests are inventoried but not run. No MediaMTX or browser media operation occurred.
- **ODM agent recovery (CAM-28-TC-001..003 / IF-015C):** device-agent supervisor, signaling lifecycle, cancellation and mock SDK recovery tests are inventoried but not run. The Python runner unit tests cover orchestration helpers, not an actual agent.
- **Other tests:** additional domain/config, ONVIF, virtual-lab, talkback, historical portal, FFmpeg containment, imported verification-workspace hooks, broad subscriber runner and external integration files remain listed with explicit reasons they were not run. `internal/camera/api/mediamtx_integration_test.go` is separately excluded because it requires MediaMTX.

No full coverage, end-to-end subscriber acceptance, ODM compatibility, pilot qualification, production qualification, or closure of OBL/VVR requirements is claimed. The suspended subscriber B1/B2/B3 work and PR #12 were not modified or resumed.

## Blockers and recommended follow-up

1. Provide an approved engineering environment with Go 1.26.0 and the required module cache already available. Under separate authorization, run targeted offline tests for connectivity/credentials, identity, ownership, media grants, device-agent and signaling recovery; only separately approve database/media integration.
2. Resolve the stale import path in the ODM verifier test as a narrowly scoped test-maintenance task. Do not recover the broad legacy acceptance runner as part of this verification task.
3. Keep browser/Authentik, PostgreSQL, MediaMTX, FFmpeg, physical ODM and subscriber runtime evidence as separate gates with their own approvals and resource preflight.

No product or test source changes, dependency installs, Docker service changes, host trust changes, hosted CI, merge or deployment occurred.

## Independent review and publication

Independent verification review: **PASS**. The reviewer confirmed the baseline and inventory counts, Python result arithmetic, missing-runner blocker, Go disposition, resource evidence, and no-service/suspended B1 boundaries. The reviewer’s correction to label API requirement links as path-level candidates and to split the 282 toolchain-blocked Go functions from the one no-service integration exclusion was incorporated before final review. The review does not qualify runtime behavior. Publication is a draft PR to `main`; merge is not authorized.


## Continuation checkpoint — Gate C1 (2026-12-14)

**Disposition: Gate C1 PASS for one selected smoke test; broader verification remains PARTIAL / NOT QUALIFIED. Gate C2 is not authorized.** The clean execution branch `codex/nex-cam-lightweight-vvr-001` was at owner approval commit `3276f42c57971d196178a4ca6f9a17c9984eba18`, fast-forwarded from exact prior PR #13 head `d3d7b1ac5440a3e23a94735320ecb40d7774c5f1`. The verified product source baseline is `099d0828f252b6aba60d37204c8ba69734218da8`; NEAF v0.1.0-operational.2 stayed at `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.

### Approved execution

The isolated Go 1.27.5 darwin/arm64 archive and executable hashes matched the Gate B approved values. Committed Go sources and module manifests were identical to the product baseline; no local tracked or untracked source changes existed. Resource thresholds passed before and throughout the run. The only test command selected `TestEntityIdentifierIsSourceScoped` in `./internal/domain`, with `-json` for event evidence, serial compilation, a 90-second Go timeout, 120-second wall enforcement, `GOMAXPROCS=2`, and fully offline module/toolchain settings.

The test ran and passed exactly once: exit 0, one structured `run`, one structured `pass`, zero failures, 0.177 seconds test elapsed. Total command time was 11.098 seconds; the package-start event at 10.007 seconds is an approximation of compile/startup time. No Go module was downloaded. The task cache peaked at 74.77 MiB; minimum memory-pressure free was 41%, minimum disk free was 11,421,036,544 bytes, and the sampled process-group RSS peak was 151,392 KiB. The process group was verified empty after natural completion. Swap remained unreadable due host permission limits.

An initial wrapper invocation did not reach the selected test because macOS rejected the unsupported `ps sid` field. The wrapper terminated/reaped its process group; no test JSON was emitted, caches remained zero, and follow-up process readback found no Go/compiler/linker process. After correction, an independent verification reviewer passed the wrapper controls before the successful run. Final independent review of the result/evidence also passed after correcting the sanitized event timestamps to UTC and recording review status; it confirmed the test count, exit code, resource thresholds, cleanup, and C2 boundary.

Evidence: [gate-c1-execution.json](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c1-execution.json). No product source changed, no other test ran, no modules were fetched, no Docker services were started, and subscriber B1/B2/B3 remained suspended. This result is not broad verification or product qualification.

### Gate C2 boundary and proposed next batch

Stop for owner authorization. The proposed next progressive batch is the two U0 claim-secret tests in `internal/camera/ownership`, using the exact command and preconditions in the [verification plan](../../../docs/camera-platform/verification/LIGHTWEIGHT-VERIFICATION-PLAN.md#gate-c2-proposal--owner-authorization-required). This small in-process package advances camera ownership coverage while avoiding the separately inventoried PostgreSQL integration tests. Confirm imported package initialization and dependency closure before any later Gate C2 approval.


## Continuation checkpoint — Gate C2 (2026-12-14)

**Gate C2 PASS for the two D-C2A-approved ownership tests. Gate C3 is not authorized. Overall verification remains partial and not qualified.** Owner approval commit `307a97a2c5f439b3e741e8541a444e7694b560ed` was verified; PR #13 head `c558f3fcaad413c84e50d2ca3b30c6219927349f` was clean locally and remotely before fast-forward. Execution branch is `codex/nex-cam-lightweight-vvr-001`, product source baseline `099d0828f252b6aba60d37204c8ba69734218da8`, NEAF `v0.1.0-operational.2` / `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.

### C2 results

The two selected U0 tests in `./internal/camera/ownership` both passed exactly once. Structured events showed two `run`, two `pass`, zero `fail`, zero `skip`, and zero unexpected test events. Go exit status was 0. Package test time was 0.352 seconds; whole command time was 9.094 seconds. The package start event was 8.117 seconds after launch, an approximate compile/startup interval. No module was downloaded, stderr was empty, and no product source changed.

Preflight: 11,252,160 KiB disk free and 47% memory-pressure free. During the nine one-second samples, minimum free disk was 11,403,411,456 bytes, minimum memory-pressure free 43%, peak task cache 131.94 MiB, peak process-group RSS 155,744 KiB, and peak sampled `ps %cpu` 110.2% (not an interval utilization integral). Post-run memory-pressure free was 46%, disk free 11,196,744 KiB, module cache 0 KiB, build cache 135,148 KiB, task directory 480,056 KiB. The process group was verified empty. Swap readback was denied. No threshold was violated.

Independent wrapper review passed before execution, including exact two-test selection, zero-skip enforcement, offline dependency closure, resource controls and task-scoped cleanup. Final independent result/evidence and Gate C3 plan review: **PASS after corrections**. The reviewer verified C2 outcomes and resource arithmetic, the 241-test manifest coverage across 17 batches, tier totals, regexes, command arguments, progression model and mandatory stop rules. Full evidence: [gate-c2-execution.json](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c2-execution.json).

### Gate C3 proposal

The [Gate C3 plan](../../../docs/camera-platform/verification/NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.md) and [machine-readable manifest](../../../docs/camera-platform/verification/NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.json) cover the remaining 241 eligible local Go tests in 17 sequential package batches. One future authorization will bind the exact manifest and allow automatic progression between passing batches. Any failed/skipped/unexpected test, missing offline dependency, resource violation, security concern, timeout, or uncertain cleanup stops the sequence and marks later batches `NOT_RUN`. The plan authorizes no execution; Gate C3 awaits a separate owner decision.


## Continuation checkpoint — Gate A (2026-12-14)

**Disposition: PARTIAL / NOT QUALIFIED; Gate A complete, Gate B not authorized.** The existing execution branch was clean at accepted PR #13 head `c287aa6d672a5e5f978b96b134c5b1bada3be282`, then fast-forwarded to verified continuation instruction commit `b235d612bd3e613959eb121cfd92e9e6eb79402d`. The source under verification remains the engineering baseline `099d0828f252b6aba60d37204c8ba69734218da8`; NEAF remains `v0.1.0-operational.2` / `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`. Existing LOW authorization expires `2026-12-15T22:00:00Z`.

### Gate A verification added

Four additional existing Python suites passed 20 tests: virtual-camera configuration 4/4, FFmpeg subprocess environment isolation 2/2, ONVIF protocol/authentication 8/8, and RTSP publisher containment 6/6. The FFmpeg tests used test-owned Python child helpers; the containment tests used synthetic executables placed on a temporary PATH. ONVIF used one ephemeral `127.0.0.1` listener. No real FFmpeg, external host, Docker service, product behavior, dependency or subscriber runtime was touched.

Invocation details are retained: direct `test_config.py` initially lacked its package path and was rerun with `PYTHONPATH=virtual-camera`; direct execution of `test_ffmpeg_environment.py` did not invoke unittest discovery and was replaced by explicit `unittest discover`; the first ONVIF run passed seven cases but sandbox socket policy denied its eighth loopback case, which then passed when that single inspected test was rerun outside the sandbox. These were invocation/environment corrections, not assertion failures.

### Go test classification correction

The refined individual inventory classifies all 283 Go test functions: **244 U0–U2** local tests, **16 C1** external-process tests requiring exact child review, and **23 I1** service integration tests (22 PostgreSQL plus one MediaMTX). The 244 U0–U2 tests are currently blocked because there is no Go executable and Gate B is not approved. C1 tests are not eligible until child-process behavior and exact commands are reviewed. I1 tests remain excluded because no services may start. This corrects the earlier aggregate statement that 282 Go functions were blocked only by toolchain availability and one integration function was excluded; 22 PostgreSQL integration cases had been incorrectly grouped with unit tests. No Go tests ran. A repository source scan found no `init()` or `TestMain`; imported package initialization was not runtime-verified.

### Go toolchain and resource preflight

`go.mod` declares Go `1.26.0`, the module language/toolchain minimum, while accepted dependency-remediation evidence identifies the actual qualified builder as Go `1.27.5` on ARM64. The official Go release index lists `go1.27.5.darwin-arm64.tar.gz` at 68,324,942 bytes and SHA-256 `fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0`. The release, dated 2026-12-08, contains standard-library security fixes. This version matches the prior accepted build provenance and is the proposed Gate B artifact. Sources: [official Go downloads and checksums](https://go.dev/dl/?mode=json) and [Go 1.27.5 release history](https://go.dev/doc/devel/release#go1.27.5).

At 2026-12-14T19:22:25Z, disk free was 9,632,392 KiB (about 9.2 GiB), host memory was 8 GiB, and `memory_pressure` reported 40% free. `go` was absent. `du -sk` measured the existing user Go module cache at 98,488 KiB and Go build cache at 177,100 KiB; module-by-module completeness could not be verified without Go. Docker API access and process enumeration were denied. `sysctl vm.swapusage` was denied, so free swap is unverified. These constraints block a full resource go/no-go for any later Go execution. No toolchain or module was downloaded or installed.

The proposed Gate B controls are in the updated [verification plan](../../../docs/camera-platform/verification/LIGHTWEIGHT-VERIFICATION-PLAN.md): official Go 1.27.5 ARM64 archive with checksum verification; task-owned `/private/tmp/nex-cam-lightweight-vvr-001` paths; no system install; no module fetch unless explicitly included in the owner-approved network/cache scope; bounded disk footprint; memory/swap stop thresholds; serial resource use; and the original expiry. Gate B is conditional and awaits explicit owner authorization.

### Historical verifier dependency finding

The 20-case verifier suite still fails during import before discovery because `test_acceptance_runner.py` eagerly loads the missing historical `isp_management_abstraction/scripts/run-subscriber-acceptance.py`. Inspection shows the import dependency is broader than reusable fixtures: verifier tests call runner behavior including `apply_odm_browser_result` and `compute_acceptance_status` and use runner constants. A separate future test-maintenance task could separate pure fixture data and evidence evaluation contracts from runtime orchestration. This task made no source/test change and did not restore the broad subscriber runner.

Previous evidence remains intact. The original 32-test result JSON was not altered; the continuation run is in [continuation-gate-a.json](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/continuation-gate-a.json), and the detailed per-test inventory is in [lightweight-test-inventory.json](../../../docs/camera-platform/verification/lightweight-test-inventory.json). The combined selected Python successes are 52; the historical 20-case verifier remains blocked and 212 other original Python cases remain unselected. No subscriber B1/B2/B3 work was resumed. Independent verification review: **PASS after corrections**. The reviewer confirmed the Go tier arithmetic, official artifact provenance, Python outcomes and Gate B stop. The review required preserving the ONVIF sandbox-denied invocation separately from the successful targeted rerun, recording exact cache allocation sizes, and describing Go eligibility as conservative static per-function triage using shared file fixtures rather than a call-graph proof; all were incorporated. Runtime qualification is not established. The continuation was published to draft PR #13 targeting `main`; GitHub readback confirmed the open draft state and published head. No merge is authorized.


## Gate B continuation — isolated Go 1.27.5 artifact (2026-12-14)

**Gate B disposition: PASS for toolchain acquisition and version/environment readback only. Stop at Gate C.** D-B1 approval was verified from exact commit `34cdd158b873dd9dba1a85427d8890ae2030d48c`, with decision parent `5d73199303c4080ea8f8e274abe79694c41c5c29`. The pre-fast-forward branch and PR #13 head both matched `86b9e79b3d326ace6604551fe3909590531d2c9e`; the branch was fast-forwarded without reset/rebase.

Fresh resource preflight at 2026-12-14T19:45:21Z reported 8 GiB RAM, 8 CPUs, 9,704,900 KiB free disk and 39% memory-pressure free. Swap and process enumeration remained inaccessible. The task-owned directory did not exist before this Gate B run.

The official Go download JSON was checked again and confirmed the stable native ARM64 archive size (68,324,942 bytes) and approved SHA-256 (`fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0`). The single archive download returned HTTP 200 after redirect from `go.dev` to `dl.google.com`, with exact approved byte count. SHA-256 was verified before extraction. Archive inspection found 17,391 entries, all rooted under `go/`, with no symlinks or path traversal. It was extracted using Python tarfile’s `filter="data"` into `/private/tmp/nex-cam-lightweight-vvr-001/toolchain`. The whole task-owned directory uses 344,824 KiB, below the 1 GiB approval ceiling; its root and download/toolchain directories have owner-only mode `0700`. The extracted executable hash is `36596af896fb5cf4601a7a061e2df0df2a9367179692a0bf11a230908ffbf972`.

Readback returned `go version go1.27.5 darwin/arm64`; `go env` returned the isolated GOROOT `/private/tmp/nex-cam-lightweight-vvr-001/toolchain/go`, `GOOS=darwin`, `GOARCH=arm64`, `GOTOOLCHAIN=local`, `GOPROXY=off`, and `GOSUMDB=off`. Post-readback at 19:47:54Z: 9,346,832 KiB free disk, 37% memory-pressure free, same 344,824 KiB task footprint. No module was downloaded, source compiled, Go test run, system-wide config changed, Docker service started, or subscriber runtime resumed.

The independent verification review passed Gate B and identified a missing enforcement mechanism in the proposed Gate C wall timeout. The command has been corrected to wrap `go test` in Python `subprocess.run(timeout=120)`, which also bounds compilation. Gate C remains unauthorized. The proposed wrapper bounds the Go parent; child-process cleanup on timeout is unverified and is an explicit Gate C owner decision. The proposed process cleanup is limited to a task-owned process group, with SIGTERM, a 5-second grace, then SIGKILL only to that group and required cleanup verification. The proposed first smoke test is `TestEntityIdentifierIsSourceScoped` in `./internal/domain`; source inspection found only standard-library imports. Proposed offline command, isolated cache paths, resource stop limits and required owner decision are in the updated verification plan. If module graph resolution asks for external modules, stop without fetching them and seek separate approval.

Evidence is in [gate-b-toolchain.json](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-b-toolchain.json). Gate B does not qualify product behavior, close verification gaps, or authorize Gate C.


## Consolidated Gate C3 — owner-authorized Phase A preflight (2026-12-15)

**Disposition: BLOCKED — Phase B NOT STARTED.** D-C3A approval commit `0f00c9e619d75febc900519fecd6b6e98146776c` was verified. The branch and PR #13 were clean at exact head `3e0de6cec91b0e82d083d41c24887bc34deb5f12`, the head was an ancestor of the approval, and the branch was fast-forwarded. Product source baseline `099d0828f252b6aba60d37204c8ba69734218da8` and pinned NEAF `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854` were preserved. The approved C3 manifest hash matched `7b9609a3a511d2c1f5b96188ac45b318ea79036dd1275144081b83797d8c2911`.

The 241 candidate tests across 17 manifest batches were inventoried as U0=70, U1=51 and U2=120. Existing individual classifications, package initialization notes, file-level external process/loopback/media/database markers, exclusions and exact manifest names were reviewed. No test-source `init()` or `TestMain` was listed in the inventory; imported initialization behavior is not runtime-verified. Static eligibility is not runtime safety evidence.

Go 1.27.5 darwin/arm64 integrity was rechecked (executable SHA-256 `36596af896fb5cf4601a7a061e2df0df2a9367179692a0bf11a230908ffbf972`). Fresh preflight measured about 13 GiB free disk, 50% memory-pressure free, 0 KiB task module cache and 135,984 KiB task build cache. A bounded offline `go list -e -test -deps` pass over all 17 package roots found missing required module roots in batches 3 (`internal/camera/connectivity`), 4 (`internal/camera/api`), 7 (`internal/camera/signaling`), 15 (`internal/camera/talkback`), 16 (`cmd/camera-device-agent`) and 17 (`cmd/camera-platform`). The missing direct module versions are `github.com/coder/websocket@v1.8.15`, `github.com/jackc/pgx/v5@v5.11.0`, `github.com/pion/rtp@v1.10.5` and `github.com/pion/webrtc/v4@v4.2.23`; their required transitive closure is also absent from the empty task cache. The remaining 11 package dependency listings resolved, but no subset execution is permitted after a Phase A dependency failure.

The command used `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, `GOENV=off` and `GOWORK=off`. The Go tool reported module lookup disabled; the task module cache remained 0 KiB. No module download, compilation or test execution occurred. All 241 C3 cases are recorded `NOT_RUN` in the updated [Gate C3 test inventory](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-test-inventory.json). The complete package/module mapping, identity and limitations are in [Gate C3 preflight evidence](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-preflight.json) and the [consolidated preflight report](NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PREFLIGHT.md).

### Independent review and required follow-up

Independent verification review: **PASS**. The reviewer independently checked the authorization/product/NEAF identity, exact manifest coverage and tier totals, the six-batch missing-module mapping, all-241 NOT_RUN accounting, and that no compilation, module download or Phase B execution occurred. The reviewer confirmed the mandatory stop is required and dependency preparation needs further authorization. Review evidence: [gate-c3-independent-review.json](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-independent-review.json).

Prepare an offline, provenance-recorded task module cache for the exact module closure already pinned by `go.mod` and `go.sum`, without editing those files. Verify module versions/checksums and demonstrate that all 17 dependency listings resolve offline before requesting a fresh Gate C3 execution authorization. No dependency preparation or testing is authorized by the current D-C3A after the mandatory Phase A stop. Independent verification review status and any required corrections are recorded in the accompanying Gate C3 review evidence before publication.


## Bounded module-cache preparation — D-MOD-01 (2026-12-15)

**Disposition: PASS for cache preparation and all 17 offline package dependency listings. Stop before compilation or tests; fresh consolidated Gate C3 authorization is required.** Approval commit `8812ce9627caa28ce10a1514f1a86901831ac84c` was verified; PR #13 was open/draft at exact pre-fast-forward head `d53831c35955eb2206084a6bde6a2a4fc132b537`, and the clean execution branch was fast-forwarded. Product source baseline, NEAF pin, Go 1.27.5 artifact and approved C3 manifest remain unchanged.

The exact set from the existing manifests is 29 module versions: four direct requirements (`coder/websocket v1.8.15`, `jackc/pgx/v5 v5.11.0`, `pion/rtp v1.10.5`, `pion/webrtc/v4 v4.2.23`) and the 25 indirect requirements listed with checksums in the [module-cache report](NEX-CAM-LIGHTWEIGHT-VVR-001-MODULE-CACHE.md). Before acquisition, each exact version had both archive and `/go.mod` h1 records in the pinned `go.sum`. Go returned 29 module records without errors; every reported archive and go.mod h1 matched that file, and independent archive SHA-256 values were recorded. `go.mod` and `go.sum` hashes remained unchanged.

Acquisition used only `https://proxy.golang.org` as GOPROXY, with no direct fallback, and `sum.golang.org` configured. Header-only checks of all 87 exact module `.info`/`.mod`/`.zip` endpoints returned 200 directly from the proxy with zero redirects. The original Go transfer did not emit an HTTP trace; this supplemental matrix verifies current routing for the same URLs. Existing sum records meant no separate sumdb lookup was needed. Go `Origin` VCS metadata is recorded separately from transport provenance. The isolated module cache is 104,868 KiB (about 102.4 MiB), below the 1 GiB preparation cap. The 17 offline `go list -e -test -deps -json` commands each exited 0, emitted a test package record, and had zero parsed `.Error` or `.DepsErrors` records. The reviewable checker and repeat evidence with stdout/stderr hashes are in [the offline listing evidence](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-offline-resolution-v2.json).


Independent verification: **PASS WITH DOCUMENTED PROVENANCE LIMITATION**. Reviewers confirmed dependency/checksum matching, all 17 parsed listings, the 87-endpoint matrix, resource arithmetic and execution boundary. One reviewer requires owner disposition if historical per-request redirect proof is mandatory because the original Go transfer lacked an HTTP trace; the other accepts proxy-only configuration plus the endpoint matrix for this bounded preparation. The root test-record suffix oracle and broad `go mod verify` scope remain disclosed. See [review evidence](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-module-cache-review.json).

No compilation or tests ran; Phase B remains NOT RUN. No product source, dependency manifest, C3 test manifest, Docker services, subscriber runtime, hosted CI or merge was changed or performed. Independent review findings are recorded with the module-cache deliverables before publication.
