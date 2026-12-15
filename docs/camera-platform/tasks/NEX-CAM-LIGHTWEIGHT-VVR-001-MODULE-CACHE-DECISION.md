# NEX-CAM-LIGHTWEIGHT-VVR-001 — bounded module cache preparation decision

**Status: PROPOSED — NOT AUTHORIZED.**

PR #13 exact source/evidence head: `d53831c35955eb2206084a6bde6a2a4fc132b537`. Product source baseline: `099d0828f252b6aba60d37204c8ba69734218da8`. NEAF: `v0.1.0-operational.2`, commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.

Source: `reports/engineering/tasks/NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PREFLIGHT.md`, `gate-c3-preflight.json` and `docs/camera-platform/verification/NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.json` at the pinned PR head.

## Decision

**D-MOD-01:** authorize **LOW-risk, task-scoped dependency cache preparation only**, conditional on a separate explicit owner message with absolute UTC expiry. **D-MOD-02:** defer.

This is NOT authorization for C3 compilation, test execution, broader software changes, Docker, hosted CI, merge or deployment. The previous Gate C3 approval stopped at Phase A and does not automatically cover a retry.

## Exact intent

Prepare verified module files for the exact existing `go.mod`/`go.sum` graph needed by the 17 C3 package roots, in the existing task-owned cache `/private/tmp/nex-cam-lightweight-vvr-001/gomod` on macOS ARM64. Missing direct roots observed at preflight:

- `github.com/coder/websocket@v1.8.15`
- `github.com/jackc/pgx/v5@v5.11.0`
- `github.com/pion/rtp@v1.10.5`
- `github.com/pion/webrtc/v4@v4.2.23`

This list is not the full transitive dependency closure. Do **not** broaden versions or edit `go.mod` or `go.sum`.

## Permitted preparation and controls

1. Recheck exact PR source/manifest identities, clean checkout, task-owned paths, Go 1.27.5 darwin/arm64 executable checksum `36596af896fb5cf4601a7a061e2df0df2a9367179692a0bf11a230908ffbf972`, owner authorization, free disk and memory pressure.
2. Inventory the exact required module closure using the pinned `go.mod` and `go.sum`; if exact closure cannot be determined or checksum records are missing, **stop and request direction** rather than editing manifests or adopting unpinned versions.
3. Network access only to official Go module proxy `https://proxy.golang.org` and checksum database `https://sum.golang.org`, over TLS, with redirects only to verified official Go-controlled endpoints. Do not fetch via direct VCS or arbitrary hosts. Use `GOPROXY=https://proxy.golang.org`, `GOSUMDB=sum.golang.org`, `GOTOOLCHAIN=local`, `GOENV=off`, `GOWORK=off` and the task-owned `GOMODCACHE`. Do not use `GOSUMDB=off` for acquisition. Respect `GOPROXY` without `,direct` fallback.
4. Download/cache only modules at exact required versions. Record module and archive hashes, official checksum verification status, download provenance, and any network endpoints used. Do not execute module build scripts or compile/tests. Use no package-manager, global Go installation, privileged action or host-trust changes.
5. Keep caches and transient files inside `/private/tmp/nex-cam-lightweight-vvr-001`. Limit additional task-owned bytes to **1 GiB** for this preparation; stop before exceeding it. Start only with at least 8 GiB free disk and 35% memory-pressure free; stop if disk drops below 5 GiB, memory-pressure free below 30%, unexplained pressure, unsafe process cleanup, or expiry. Monitor resource and child-process behavior and clean only task-owned partial artifacts on a failed acquisition.
6. Re-run **offline dependency listings only**, for all 17 exact manifest package roots using `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`; record per-batch resolution and cache usage. If any dependency still missing, report and stop. No compilation or tests.
7. Obtain an independent bounded review of source identity, module closure/sums, TLS origins, resources, and 17 offline listings; publish append-only evidence and report to existing draft PR #13. Do not represent a dependency listing as verification of code execution or security.

If resource constraints or authorization expire, stop and preserve the checkpoint. Avoid unauthorized cleanup of shared/global caches. A **fresh separate C3 authorization** is required before any package test executes.

## Explicit non-scope

No `go mod tidy`, `go get`, upgrades, lockfile changes, go directive/toolchain changes, module code modifications, product edits, external service startup, Docker, FFmpeg, subscriber B1/B2/B3, GitHub Actions or PR merge.
