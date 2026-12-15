# NEX-CAM-LIGHTWEIGHT-VVR-001 — Gate C3 V2 execution decision

**PROPOSED — NOT AUTHORIZED.**

## Fixed inputs
- Repository: `rupesh007/NexSutra_Camera_Platform`.
- Execution branch: `codex/nex-cam-lightweight-vvr-001`, exact draft PR #13 head `4514b3635998c405079869fbc95b0a49e6573b0c`.
- Main/product baseline: `099d0828f252b6aba60d37204c8ba69734218da8`.
- NEAF `v0.1.0-operational.2`, commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
- Immutable C3 manifest `docs/camera-platform/verification/NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.json`, SHA256 `7b9609a3a511d2c1f5b96188ac45b318ea79036dd1275144081b83797d8c2911`.
- Corrected runner `reports/engineering/tasks/evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-resume-runner-v2.py`, evidence `gate-c3-resume-runner-v2-tests.json`, final independent review `gate-c3-runner-v2-independent-review.json`. Historical runner and previous failed-stop evidence remain immutable.
- Go 1.27.5 darwin/arm64 exact binary SHA256 `36596af896fb5cf4601a7a061e2df0df2a9367179692a0bf11a230908ffbf972`.
- Authorization of RUNNER-FIX (LOW, ending 2026-12-15T22:50:20Z) **does not authorize** C3 execution.

## Owner choice
- **D-C3V2-01** authorize one consolidated LOW-risk C3 execution of the unchanged 17 packages / 241 exact tests under the conditions below and a newly specified absolute UTC expiry. Automatic progress between passing batches; no micro-approvals.
- **D-C3V2-02** defer.

## Preconditions
1. Verify clean execution branch and exact PR head, instruction commit ancestry, source and manifest hashes, NEAF, toolchain and unchanged 29 pinned cached modules. Fast-forward only after explicit owner approval.
2. Check 17/17 package roots offline with `go list -e -test -deps -json`; inspect actual `.Error` and `.DepsErrors`, package identities, and selected test closure. Do not fetch dependencies or require unrelated broad `go mod verify` which has a documented testify metadata limitation.
3. Independently validate the exact corrected v2 runner and its 10 synthetic Python tests/review, timestamped resource-gate evidence persisted before evaluation, complete failed-metric reporting, fail-closed evidence writes, and distinct BLOCKED_PRELAUNCH / INCOMPLETE_AFTER_LAUNCH / NOT_RUN accounting.
4. Verify process group cleanup, batch/test/subtest Go event oracle, precise stop/deadline enforcement, permitted task-owned loopback fixtures, and required host observation. The documented historical proxy-transfer trace gap is bounded to previously verified cached modules; no fresh network acquisition.
5. Preflight when memory-pressure free is **comfortably above 35%** if possible, with no artificial threshold increase/decrease or falsified measurements; a measurement at exactly 35% remains formally eligible but has no headroom. Record every actual measured value. Stop on any measured failure. Swap unavailable is recorded; no claim of swap compliance.
6. Reuse prepared task-owned `/private/tmp/nex-cam-lightweight-vvr-001` cache; no system installs, host-trust changes, global cache mutations or other workload cleanup.

## Unchanged bounded execution limits
- 17 ordered manifest packages / 241 selected named tests, U0=70 U1=51 U2=120. Original run patterns and selected subtests unchanged. Zero broad/unlisted tests.
- `GOTOOLCHAIN=local GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOFLAGS=-mod=readonly`, task-owned GOMODCACHE and GOCACHE, `GOMAXPROCS=2`, `go test -json -p=1 -count=1 -timeout=90s`, selected immutable `-run` regex.
- **1 GiB combined Go module/build cache ceiling**; 8 GiB minimum disk and 35% minimum memory-pressure free at start, 5 GiB/30% stop. Per-second monitor. No thresholds changed.
- One batch at a time; per-batch wall cap 120 s; entire sequence max 45 min; stop at earliest of any command cap, 45-min deadline or approved UTC expiry. Before each batch, ensure sufficient time and revalidate all start and identity controls.
- First mandatory stop: insufficient resources, measurement/evidence write error, missing module, compilation/test failure or skip, unexpected/missing test event, unverified termination/cleanup, network/service side effect, or security concern. No automatic retry, bypass or threshold adjustment.
- No product/Go/test source or manifest edits, no downloads, no Docker/Mediamtx/postgres/Authentik/subscriber runtime, no external hosts, no hosted CI, no deployment or merge.

## Evidence and closure
Publish append-only preflight and per-batch evidence from v2: exact persisted resource metrics and comparison results, manifest/command/env, test and subtest event oracle, raw event artifact hash, exit, duration, stop, process-group cleanup, inventory accounting and independent review. Append consolidated report to draft PR13. Distinguish environment, harness and actual software findings. Stop at C3 boundary without claiming pilot or production qualification.

This document is a proposal only. Fresh owner approval, including an explicit UTC expiry, is mandatory before any Go compilation or C3 tests.
