# Lightweight camera verification plan

**Task:** NEX-CAM-LIGHTWEIGHT-VVR-001
**Owner / risk / expiry:** Rupesh Basnet / LOW / `2026-12-15T22:00:00Z`

**Execution branch:** `codex/nex-cam-lightweight-vvr-001`
**Initial instruction commit:** `ddf374f0f327ee75b46bc4b5285f65a6b5a9a2c7`
**Continuation instruction commit:** `b235d612bd3e613959eb121cfd92e9e6eb79402d`

**Product baseline:** tag `v0.1.0-engineering.1`, commit `099d0828f252b6aba60d37204c8ba69734218da8`

**NEAF:** tag `v0.1.0-operational.2`, commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`

## Purpose and limits

Run only existing lightweight, local checks against the immutable product baseline and produce traceable evidence. Priorities are device identity and credential lifecycle, ownership and tenant isolation, subscriber identity/authorization, scoped media grants, and ODM agent recovery. This is not a full VVR, pilot qualification, hardware qualification, or integration acceptance. VVR 0.4 remains draft. No product behavior, test, dependency, service, Docker configuration, host trust, or shared runtime is changed.

The suspended subscriber acceptance gates B1/B2/B3 and PR #12 are out of scope and remain untouched. No Docker build, Compose command, service startup, external endpoint, live account, real credential, physical camera, FFmpeg media subprocess, or hosted CI is permitted in this task.

## Requirement-to-check plan

| Plan ID | Source contract / obligation | Observable verification focus | Planned check and result boundary |
|---|---|---|---|
| LVVR-01 | CAM-01-FR-002/003 and CAM-01-TC-002/003; `internal/camera/connectivity` | Device-bound credential authentication; expiry, rotation, revocation, replay/denial, active session closure and fail-closed persistence errors | Existing Go unit tests L3; PostgreSQL integration tests are inventory-only/L4. A local unit PASS does not establish manufacturing identity, durable production enrollment or WAN authentication. |
| LVVR-02 | CAM-16-FR-001..; CAM-16-TC-001..003; CAM-OWN-05A | Claim proof hashing/one-time use, tenant-bound ownership, denial without side effects, ownership release behavior | Existing ownership/media/connectivity unit tests L3; Postgres/MediaMTX integration is L4 and not eligible here. Coverage is implementation-specific; proposal/contract status remains distinct. |
| LVVR-03 | CAM-15-TC-001..003; CAM-16; subscriber BFF implementation | OIDC state/nonce/origin/CSRF/session checks and server-side authorization boundary | Existing identity unit tests L3; live IdP/browser tests are excluded. No claim that local mocks prove provider interoperability. |
| LVVR-04 | CAM-09-TC-001..003; CAM-MEDIA-AUTH-02E | Grant scope, expiry, renewal, revocation, reader/session cleanup and restart reconciliation | Existing in-process media service tests L3; MediaMTX/Postgres/browser integration is L4 and excluded. Unit behavior does not prove live media enforcement. |
| LVVR-05 | CAM-28-TC-001..003; CAM-EMU-C01-R01 and IF-015C | Agent startup/cancellation/reconnect, credential-revocation stop, mock SDK lifecycle, H.264 recovery where in-process | Existing deviceagent/signaling mock tests L3/L4. Only tests that do not launch external media processes or containers are eligible; no ODM/firmware qualification is implied. |
| LVVR-06 | CAM-29 and task harness contracts where applicable | Deterministic local parsers, semantic result validation, secret redaction, image boundary assertions | Existing isolated Python unit tests L1/L2, only after source and subprocess use are inspected. These verify harness/source invariants, not runtime product behavior. |

The CAM functional contracts and several design proposals are explicitly proposed or partially verified. This plan records test-to-contract relationships; it does not promote contract status or close product obligations.

## Gates

### L0 — inventory and preflight

1. Pin repository, branch, product commit, instruction commit and NEAF tag/commit.
2. Enumerate test files at the product baseline, including the exact filename pattern and counts.
3. Inspect each candidate test and imported helper for external services/processes, network, database, Docker, media tools, hooks, and side effects before allowing execution.
4. Record toolchain availability/versions, `go.mod` requirements, Python test framework availability, cached-module policy, Docker status, disk, host memory pressure and swap.
5. Classify every discovered test by dependency, gate, requirement mapping, eligibility and evidence reference. Do not execute imported hooks/agent configuration.

### Continuation Gate A — refined inventory and additional Python checks

This append-only continuation adds per-test resource classes U0/U1/U2/C1/I1/I2/H1/UNKNOWN. UNKNOWN is ineligible. The detailed per-function inventory is in `lightweight-test-inventory.json`; the original run evidence remains unchanged in `reports/engineering/tasks/evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/test-results.json`.

The Go inventory now separates 244 U0–U2 local tests (blocked by the absent host toolchain), 16 C1 external-process tests (not eligible until their exact child behavior is reviewed), and 23 I1 service integration tests (excluded because no services may start). The earlier aggregate description of 282 toolchain-blocked and one service-excluded Go test was inaccurate: it failed to separate 22 PostgreSQL integration cases. No Go test has run. The scan found no Go `init()` or `TestMain`; imported package initialization remains unverified without compilation.

Additional explicitly selected Python checks passed: virtual camera config (4), FFmpeg child-environment isolation (2), ONVIF protocol/authentication and one test-owned loopback case (8), and RTSP publisher/healthcheck containment using synthetic child tools (6). No real FFmpeg, external endpoint, Docker service, or subscriber acceptance runtime was used. Exact commands, outcomes, invocation corrections and host snapshots are in [continuation-gate-a.json](../../../reports/engineering/tasks/evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/continuation-gate-a.json).

The verifier suite remains blocked because it imports the historical subscriber runner both for reusable expected-result fixtures and for runner behavior (`apply_odm_browser_result`, `compute_acceptance_status`, and related constants). Moving fixtures alone would not unblock its behavioral tests. A future test-only decoupling should separate pure evidence fixtures and evaluator contracts from the missing runtime runner; do not restore the broad legacy runner or modify tests under this task.

### Gate B — owner decision required before toolchain preparation

The previously qualified and currently official security-maintained candidate is Go 1.27.5 for darwin/arm64. The official archive is 68,324,942 bytes with SHA-256 `fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0`; official release metadata is at `https://go.dev/dl/?mode=json`, and the security release notes are at `https://go.dev/doc/devel/release#go1.27.5`. This is the builder used by the accepted dependency-remediation evidence. `go.mod` declares Go 1.26.0 as the module minimum; it does not identify the previous qualified toolchain.

Proposed bounded preparation, subject to explicit owner approval:

| Control | Proposal |
|---|---|
| Risk / expiry | LOW, only within the existing `2026-12-15T22:00:00Z` expiry; no extension. |
| Artifact | `go1.27.5.darwin-arm64.tar.gz` from `https://go.dev/dl/go1.27.5.darwin-arm64.tar.gz` (redirect to the official Go distribution host); verify the exact SHA-256 above against the official JSON and release page before extraction. No installer or system path. |
| Isolated paths | Task-owned `/private/tmp/nex-cam-lightweight-vvr-001/{download,toolchain,gomod,gocache}`. Set `GOROOT`, `GOMODCACHE`, and `GOCACHE` explicitly; `GOTOOLCHAIN=local`. Remove only this task-owned directory at cleanup. |
| Module resolution | First verify the existing cache against exact `go.mod`/`go.sum`. Prefer offline `GOPROXY=off`. If incomplete, stop rather than fetch modules until the owner explicitly approves the exact module-proxy/checksum endpoints and cache bound. No `go.mod`/`go.sum` edits. |
| Disk | Archive is about 65.2 MiB. Proposed maximum task-owned footprint 4 GiB; require at least 8 GiB free before preparation and stop if free disk falls below 5 GiB. Current free disk is 9.2 GiB. |
| Memory / CPU | Require at least 35% memory-pressure free, at least 1 GiB free swap, and no competing task workload; run serially with `GOMAXPROCS=2`, later `go test -p 1`. Stop if free pressure drops below 30% or swap below 1 GiB. Current memory-pressure free was 40%; swap readback and process enumeration were denied by host permissions, so those gates are presently unverified. |
| Execution boundary | Gate B would only verify/extract the toolchain and inspect module-cache completeness. Go tests belong to a later explicitly authorized Gate C. No Docker or subscriber runtime work. |

Do not begin Gate B until the owner accepts the exact artifact, network/cache scope, resource thresholds, risk, and unchanged expiry. If capacity gates cannot be measured or satisfied, defer Go execution to the approved remote engineering environment.

### L1 — syntax and static checks

Eligible commands after inspection:

- `python3 -c 'import ast,pathlib; [ast.parse(pathlib.Path(p).read_text(), filename=p) for p in paths]'` on inspected, scoped Python test and helper files; does not execute test bodies or write bytecode.
- `git diff --check` for this documentation-only change.
- `go vet` only if an already-installed matching Go toolchain and required dependencies are locally available under offline resolution. No toolchain or module downloads.

### L2 — eligible local unit checks

Run the inspected, standard-library-only Python unit suites explicitly listed in the inventory, one command at a time, with `PYTHONDONTWRITEBYTECODE=1`. Do not use blanket discovery. Tests that invoke Docker, external endpoints, browsers, arbitrary project hooks or real media processes are excluded even if they are named as unit tests.

For Go, use only `GOTOOLCHAIN=local GOPROXY=off go test -count=1 <explicit package list>` when the pinned Go toolchain and complete module cache already exist. Do not enable automatic toolchain download or network resolution. If unavailable, record the affected gates as BLOCKED, not PASS.

### L3 — focused identity, ownership, authorization and grant tests

Prioritize explicit in-process Go packages: `internal/camera/connectivity`, `internal/camera/identity`, `internal/camera/ownership`, `internal/camera/media`, and the local-server `internal/camera/api/http_test.go` cases. Include negative and lifecycle test names from the inventory. `internal/camera/api/mediamtx_integration_test.go` remains excluded. No PostgreSQL, MediaMTX, browser, or service startup is permitted at this gate.

### L4 — bounded ODM agent and recovery checks

Run only inspected in-process unit tests under `internal/camera/deviceagent` and `internal/camera/signaling` that use mock SDK/test servers and do not spawn external encoders, Docker, or media services. FFmpeg/media subprocess, file-backed integration and external-service suites remain excluded unless their implementation is already available and the individual test has been inspected and shown to be resource-safe. Do not run broad acceptance runners.

### L5 — gap analysis only

Record uncovered contract checks and propose exact existing or missing oracles, especially durable device identity/credential state, BFF-to-PostgreSQL ownership, real grant enforcement, and agent recovery across an actual process boundary. Do not write missing tests, mutation tests, fixtures, or product changes. Propose separately authorized follow-up tasks.

## Resource and stop policy

Use serial test execution. Record a timestamped host/Docker preflight and post-batch snapshot. During each suite, sample disk free, memory-pressure free percentage, host load, and the task process group's CPU/RSS where observable; record swap directly before/after if in-process sampling is unavailable. Do not start Docker services or alter the pre-existing Ollama workload. Stop immediately for unexplained memory/swap pressure, material disk decline, unexpected external process/service use, dependency install/network prompt, or task expiry. No fixed capacity threshold is invented; compare trends and task resource scope. No cache prune or unrelated cleanup.

## Evidence and disposition

For each command record exact source SHA, command, tool version, exit code, test count, skipped/blocked count and a sanitized summary. Classify results PASS, FAIL, BLOCKED, NOT RUN or INCONCLUSIVE. Distinguish product test result from missing toolchain/dependency. Hash the final report and inventory after review. Independent verification checks inventory counts, requirement mapping, exclusions, command results, resource readings and claims. Owner acceptance remains separate; no merge or pilot qualification is authorized.


### Gate C1 execution record — D-C1 (2026-12-14)

**Gate C1 disposition: PASS for one selected domain identity smoke test only. Stop at Gate C2.** Owner approval D-C1 was verified at `3276f42c57971d196178a4ca6f9a17c9984eba18`; the prior execution branch and PR #13 head matched `d3d7b1ac5440a3e23a94735320ecb40d7774c5f1`, and the branch was fast-forwarded along the approved ancestry. The product source remains baseline `099d0828f252b6aba60d37204c8ba69734218da8`. NEAF remains `v0.1.0-operational.2` / `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.

Go 1.27.5 darwin/arm64 was reverified from the isolated Gate B toolchain: archive SHA-256 `fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0`; executable SHA-256 `36596af896fb5cf4601a7a061e2df0df2a9367179692a0bf11a230908ffbf972`. Before launch, committed Go sources and `go.mod`/`go.sum` matched the product baseline and the checkout had no tracked or untracked changes.

One wrapper invocation stopped before the selected test ran because the initial process inspector used unsupported macOS `ps sid`; it emitted no Go test JSON, and both task caches remained empty. The process group was terminated/reaped; a subsequent process-table filter found no Go/compiler/linker process. The wrapper was corrected to use macOS-supported PGID/process start-time fields, and the independent reviewer approved the bounded timeout, SIGTERM handling, offline policy, source binding, threshold monitoring, structured test proof and process-group cleanup before the successful run.

The successful exact selection was:

```text
/private/tmp/nex-cam-lightweight-vvr-001/toolchain/go/bin/go test -json -p=1 -count=1 -timeout=90s -run '^TestEntityIdentifierIsSourceScoped$' ./internal/domain
```

The `-json` option supplied structured proof without changing the selected package or test. Exit status was 0; the selected test emitted exactly one `run`, one `pass`, zero `fail`, and 0.177 seconds test elapsed. Whole-command wall time was 11.098 seconds. The package `start` event occurred about 10.007 seconds after command start; this approximates compile/startup time and is not separate compiler instrumentation. No stderr was emitted. `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, `GOENV=off`, and `GOWORK=off` were enforced; no module download occurred.

Fresh preflight had 11,311,452 KiB disk free and 45% memory-pressure free. Eleven one-second monitor samples recorded minimum disk free of 11,421,036,544 bytes, minimum memory-pressure free of 41%, maximum combined task cache allocation of 78,417,920 bytes (74.77 MiB), maximum sampled Go process-group RSS of 151,392 KiB and maximum `ps %cpu` sample of 97.2%. The latter is a sampled process value, not an interval CPU integral. Child-process usage including monitor helpers was 10.38378 user and 2.014488 system CPU seconds; macOS reported max-RSS platform units as 275,955,712. Post-run disk free was 11,221,664 KiB, memory-pressure free 42%, and the task directory occupied 421,444 KiB. Swap readback remained denied. No resource stop threshold was reached.

The Go process group ended naturally and process-table readback verified it empty; no signal was needed. Evidence, sanitized monitor aggregates, event counts, source/toolchain identities, wrapper checksum, prior startup failure and limitations are in [gate-c1-execution.json](../../../reports/engineering/tasks/evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c1-execution.json). Only this one test ran. No additional Go/Python tests, module downloads, product edits, Docker services or subscriber B1/B2/B3 work occurred.

### Gate C2 proposal — owner authorization required

Based on the small successful offline run and the inventory, propose one progressive batch containing only the two U0 in-process ownership proof tests in `./internal/camera/ownership`:

```text
go test -p=1 -count=1 -timeout=90s -run '^(TestNewClaimSecretIsHighEntropyEncodedAndHashOnly|TestClaimSecretParsersRejectWrongLengthAndEncoding)$' ./internal/camera/ownership
```

This package is small and its direct source imports standard-library crypto plus internal identity/domain packages; the PostgreSQL store is a separate package and its integration cases remain excluded. Before Gate C2, review the complete imported dependency/init graph again. If approved, reuse the pinned toolchain and reviewed wrapper, remain offline, start at 8 GiB disk / 35% free memory pressure, stop below 5 GiB / 30%, and keep the combined cache below 512 MiB with `GOMAXPROCS=2`, `-p=1`, a 90-second test timeout and a 120-second whole-command deadline. The current task cache is 74.77 MiB. No Gate C2 activity begins without separate owner approval.


### Gate C2 execution record — D-C2A (2026-12-14)

**Gate C2 disposition: PASS for exactly two owner-approved ownership tests. Stop before Gate C3.** D-C2A approval was verified at `307a97a2c5f439b3e741e8541a444e7694b560ed`; PR #13 and the clean execution branch were at `c558f3fcaad413c84e50d2ca3b30c6219927349f`, and the branch fast-forwarded without reset/rebase. Product source remained `099d0828f252b6aba60d37204c8ba69734218da8`. NEAF remained pinned and clean at `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.

Static dependency and initialization review covered `ownership_test.go`, `ownership.go`, and the imported `identity`/`domain` source closure. The selected tests import `testing`; the production closure uses standard-library packages plus internal identity/domain. Third-party `pgx` imports occur only in sibling PostgreSQL store packages outside the selected package closure. No `init()` or `TestMain`, external-process invocation, or service startup was found in the selected path. `go.mod`/`go.sum` and tracked Go sources matched the immutable baseline; checkout was clean.

The exact two-test `go test -json -p=1 -count=1 -timeout=90s -run '^(TestNewClaimSecretIsHighEntropyEncodedAndHashOnly|TestClaimSecretParsersRejectWrongLengthAndEncoding)$' ./internal/camera/ownership` command ran with Go 1.27.5, serial compilation, `GOMAXPROCS=2`, and offline `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, `GOENV=off`, and `GOWORK=off`. Each selected test emitted one `run`, one `pass`, zero `fail`, zero `skip`; no unexpected tests ran. Command exit was 0, package elapsed 0.352s, wall time 9.094s. Package start occurred about 8.117s after launch, an approximation for compilation/startup rather than separate compiler timing. No modules were downloaded and stderr was empty.

Fresh preflight was 11,252,160 KiB free disk and 47% memory-pressure free. Nine one-second samples showed minimum disk 11,403,411,456 bytes, minimum memory-pressure free 43%, maximum cache 138,350,592 bytes (131.94 MiB), process-group RSS peak 155,744 KiB, and maximum sampled `ps %cpu` 110.2%. This is the OS sampled process value, not an interval CPU integral. Child usage including monitor helpers was 8.719092 user and 1.719268 system CPU seconds; macOS max-RSS platform units were 149,028,864. Post-run disk free was 11,196,744 KiB, memory pressure 46%, module cache 0 KiB, build cache 135,148 KiB, and whole task directory 480,056 KiB. Swap readback remained denied. No resource stop threshold was reached.

The isolated task process group ended naturally and was verified empty; no signal was needed. Independent wrapper review passed before execution, including the zero-skip oracle. Final independent result/evidence and Gate C3 plan review: **PASS after corrections**. The reviewer confirmed test counts, resource measurements, cleanup, and complete eligible-test manifest coverage. Detailed sanitized results and hashes are in [gate-c2-execution.json](../../../reports/engineering/tasks/evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c2-execution.json). No other test or product source change occurred.

### Gate C3 consolidated plan — not authorized

Prepared a 17-batch package-level progression manifest for the remaining 241 U0/U1/U2 local Go tests (70 U0, 51 U1, 120 U2), excluding the three test names already run in C1/C2. The [human-readable plan](NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.md) and [machine-readable manifest](NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.json) define exact test names, regex/argv per package, sequential automatic progression under one future owner authorization, and mandatory fail/stop conditions. Missing offline dependencies stop the sequence; no downloads are proposed. Gate C3 is not authorized and no C3 test ran.


### Gate B execution record — D-B1

D-B1 was verified at instruction commit `34cdd158b873dd9dba1a85427d8890ae2030d48c`; the execution branch was clean at exact PR #13 head `86b9e79b3d326ace6604551fe3909590531d2c9e` and fast-forwarded along the approved ancestry. Fresh preflight showed 9.25 GiB free disk and 39% memory-pressure free. Swap and process enumeration remained permission-denied.

Official release JSON was independently rechecked. Only `go1.27.5.darwin-arm64.tar.gz` was fetched over HTTPS from go.dev, redirecting to dl.google.com. The observed size was 68,324,942 bytes and SHA-256 matched the owner-approved digest before extraction. Archive inspection found 17,391 members, all under `go/`, no symlinks or unsafe paths. Safe extraction produced a 344,824 KiB task-owned footprint, below the 1 GiB limit. `go version` and `go env` identify Go 1.27.5, darwin/arm64, and the isolated GOROOT. No module, compilation, test, global setting, Docker or product source operation occurred. Full provenance/resource evidence: [`gate-b-toolchain.json`](../../../reports/engineering/tasks/evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-b-toolchain.json).

### Gate C authorization boundary — proposed first smoke test

Do not execute until separately authorized. Proposed exact command:

```sh
python3 - <<'PY'
import os
import subprocess
import sys

env = os.environ.copy()
env.update({
    "GOROOT": "/private/tmp/nex-cam-lightweight-vvr-001/toolchain/go",
    "GOENV": "off",
    "GOWORK": "off",
    "GOTOOLCHAIN": "local",
    "GOPROXY": "off",
    "GOSUMDB": "off",
    "GOMODCACHE": "/private/tmp/nex-cam-lightweight-vvr-001/gomod",
    "GOCACHE": "/private/tmp/nex-cam-lightweight-vvr-001/gocache",
    "GOMAXPROCS": "2",
})
command = [
    "/private/tmp/nex-cam-lightweight-vvr-001/toolchain/go/bin/go", "test",
    "-p=1", "-count=1", "-timeout=90s",
    "-run", "^TestEntityIdentifierIsSourceScoped$", "./internal/domain",
]
try:
    result = subprocess.run(command, env=env, timeout=120, check=False)
except subprocess.TimeoutExpired:
    print("Gate C smoke command exceeded 120-second wall limit", file=sys.stderr)
    raise SystemExit(124)
raise SystemExit(result.returncode)
PY
```

The selected package and test were inspected and import only the Go standard library. Run with offline module resolution. If the Go command requests a missing module or network access, stop; no module download has been authorized. Proposed Gate C limits: at least 8 GiB free disk before starting; stop below 5 GiB; maximum 512 MiB task-owned cache; at least 35% memory-pressure free before, stop below 30%; `GOMAXPROCS=2`, `-p=1`, 90-second test timeout and a Python `subprocess.run(timeout=120)` wall limit that covers compilation and test execution. Swap access is currently denied, so readback should be attempted before any Gate C run and recorded. `subprocess.run(timeout=120)` bounds the Go parent; child-process group cleanup on timeout is unverified. Gate C authorization must approve a task-owned child cleanup policy (proposed SIGTERM, 5-second grace, then SIGKILL only within that task-owned process group) and require cleanup verification. Obtain explicit owner authorization of the exact command, cache/network policy, limits, timeout cleanup, and unchanged absolute expiry `2026-12-15T22:00:00Z`.
