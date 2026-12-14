# Lightweight camera verification plan

**Task:** NEX-CAM-LIGHTWEIGHT-VVR-001
**Owner / risk / expiry:** Rupesh Basnet / LOW / `2026-12-15T22:00:00Z`

**Execution branch:** `codex/nex-cam-lightweight-vvr-001`
**Instruction commit:** `ddf374f0f327ee75b46bc4b5285f65a6b5a9a2c7`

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
