# NEX-CAM-LIGHTWEIGHT-VVR-001 — Gate C3 resume decision

**PROPOSED — NOT AUTHORIZED.**

## Fixed identity
- Execution repository: `rupesh007/NexSutra_Camera_Platform`.
- Existing draft PR #13 and execution branch `codex/nex-cam-lightweight-vvr-001` start from exact head `83d001caae83bf5566dc2c8bc6bda70e028f5027`.
- Product source baseline: `099d0828f252b6aba60d37204c8ba69734218da8`.
- NEAF: `v0.1.0-operational.2`, resolved commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
- Original immutable C3 manifest: `docs/camera-platform/verification/NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.json`, SHA256 `7b9609a3a511d2c1f5b96188ac45b318ea79036dd1275144081b83797d8c2911`.
- Prepared cache/report: `reports/engineering/tasks/NEX-CAM-LIGHTWEIGHT-VVR-001-MODULE-CACHE.md` and linked evidence at pinned PR head.
- Isolated toolchain: Go 1.27.5 darwin/arm64, executable SHA256 `36596af896fb5cf4601a7a061e2df0df2a9367179692a0bf11a230908ffbf972`.
- Task-owned cache directory: `/private/tmp/nex-cam-lightweight-vvr-001`.

## Owner choice
- **D-C3R-01:** authorize **LOW-risk, one consolidated execution** of the exact 17 package batches / 241 distinct eligible local Go tests, with the controls below and an owner-specified absolute UTC expiry. Automatic progress between passing batches only; no per-batch approvals.
- **D-C3R-02:** defer.

The earlier Gate C3 owner approval ended with the missing-dependency mandatory stop. It does not authorize a retry.

## Preconditions
1. Read the original C3 plan and JSON unchanged, the latest preflight and module-cache report/evidence and independent reviews. Verify manifest SHA256 and all pinned source/NEAF/toolchain identities; verify the execution checkout is clean before any change, and fast-forward only after verifying ancestry and fresh owner approval.
2. Run fresh resource/host preflight, ensure all 29 cached pinned modules still match existing `go.sum` h1 records, and verify offline `go list -e -test -deps -json` for all 17 manifest roots with every JSON `.Error`/`.DepsErrors` inspected. Do not fetch modules or change `go.mod`/`go.sum`. Do not require unrelated full-graph `go mod verify` to pass as a precondition to this exact selected closure; retain the testify metadata limitation.
3. Verify approved group-owned runner (PGID identity and 5s SIGTERM→SIGKILL/reap/empty on timeout or stop), monotonic sequence timer, actual batch exact name/run/pass/skip/fail oracle (including selected subtests), offline-only module settings, permitted task-owned loopback fixtures, and independently reviewed static exclusions. If any safety precondition is not met, **stop before testing**.
4. Historical GET redirect tracing is unavailable, documented and accepted as a *bounded evidence limitation* for testing against the 29 existing pinned/verified cached modules; this is **not approval for new downloads, redirects or relaxing provenance checks**. Test package record evidence must identify the exact expected package path, not rely solely on a `.test` suffix. Full raw JSON test-event evidence or securely retained hash-verified raw output must support the run/pass oracle.
5. Preflight process/resource observation must work for task-owned descendants. Record unavailable host swap explicitly; never claim it met a threshold. Stop if unexpected pressure is observed. No service-process, external non-loopback network, database/MediaMTX or physical-device integration execution.

## Execution limits and stop
- **One batch at a time** in original order, 17 batches, 241 exact named tests (U0=70, U1=51, U2=120); no run outside the manifest.
- Go 1.27.5 pinned as above, `GOENV=off GOWORK=off GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOFLAGS=-mod=readonly`, task-owned `GOMODCACHE`/`GOCACHE`, `GOMAXPROCS=2`, compile `-p=1`, test `-count=1 -json -timeout=90s`, regex exactly from immutable manifest.
- Per-command wall timeout 120 seconds, **outer sequence budget 45 minutes**, and explicit owner absolute expiry. Before *each* package, check both expiry and remaining wall budget; during execution, stop at **the earliest of 120s per command, 45m outer deadline, and owner UTC expiry**; never allow a running batch to exceed the outer deadline or approval expiry.
- Start only if free disk >=8 GiB and `memory_pressure` free >=35%. Stop if disk <5 GiB or memory-pressure free <30% or unexplained resource pressure. Monitor per second. Increase combined task-owned **Go module + build cache ceiling to 1 GiB** (1,048,576 KiB); this is the *only numeric change* to the immutable original C3 manifest. Stop if exceeded; do not delete/reuse other task resources to evade limits. This ceiling is a maximum, not expected consumption.
- Stop on first failed, skipped, missing or unexpected test event, nonzero exit, compile failure, missing cached dependency, network request, child process escape, unexpected service side effect, security finding, resource breach, timeout, unverified cleanup, or any mismatch. No retry or bypass. Mark later batches NOT_RUN and preserve individual passing batch evidence.
- Strictly no dependency download, `go mod tidy`, `go get`, manifest/product/test source changes, Docker, hosted CI, subscriber B1/B2/B3, external service startup, deployment or merge.

## Evidence and termination
Append task-scoped immutable evidence for preflight, each batch argv/env, exact selected/run/pass/skip/fail, raw Go JSON event integrity, exit, time, resource samples, module/cache sizes, independent verification, stop/no-escape and failure disposition. Publish updated engineering report to the existing draft PR #13. Stop at C3 boundary. A completed 244/283 local Go test inventory is not code coverage or camera pilot/production qualification. A fresh owner decision is mandatory before execution; this document is a proposal only.
