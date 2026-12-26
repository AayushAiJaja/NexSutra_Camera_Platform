# `NEX-CP-PHASE2A-QUALIFICATION-EVIDENCE-003` — Durable Baseline Regression Evidence (Q06) & Proposed Owner Exception

> **Status:** `OPEN — OWNER DECISION REQUIRED` (do not self-approve).
> **Evidence type:** Synthetic / local unit and integration test comparison (`go1.27.5 darwin/arm64`).
> **Scope:** Supports [PR #24](https://github.com/NexSutra/NexSutra_Camera_Platform/pull/24) (`feat/phase2a-authoritative-sessions`). No secrets, credentials, or tokens included.

## 1. Comparison Setup

- **Baseline commit (isolated worktree `/tmp/nex-q06-base003`):** `4d606e1b8c8d35897f6b42859fd23851419540f4`
- **Candidate branch:** `feat/phase2a-authoritative-sessions` (production/migration diff vs accepted technical candidate `61d9f3c5cd61301e32d2acbd35252d4c5e2c23b0` is **EMPTY**)
- **OS / Architecture:** macOS (`darwin/arm64`, Darwin 24.6.0)
- **Go toolchain:** `go1.27.5 darwin/arm64`
- **Flags:** `-race`, identical commands on baseline and candidate, no live database/media environment variables required for these packages.

## 2. Exact Comparative Results

| Package / Test | Command | Reps | Baseline (`4d606e1`) | Candidate | Classification |
|---|---|---|---|---|---|
| `internal/camera/signaling` — `TestValidateMediaFileConfinesReadableRegularFiles` | `go test -race -count=3 -run TestValidateMediaFileConfinesReadableRegularFiles ./internal/camera/signaling` | 3 | **3/3 FAIL** (`0.296s`, rc=1) | **3/3 FAIL** (`0.284s`, rc=1) | Environment-specific / pre-existing |
| `internal/camera/virtual-lab` — `TestLoadConfigValidatesThreeIndependentSourcesAndPathsWithSpaces` | `go test -race -count=3 -run TestLoadConfigValidatesThreeIndependentSourcesAndPathsWithSpaces ./internal/camera/virtual-lab` | 3 | **3/3 FAIL** (`0.244s`, rc=1) | **3/3 FAIL** (`0.233s`, rc=1) | Environment-specific / pre-existing |
| `internal/camera/virtual-lab` — `TestCallerTimeoutCleansPublisherBeforeReturningAndAllowsRestart` | `go test -race -count=5 -run TestCallerTimeoutCleansPublisherBeforeReturningAndAllowsRestart ./internal/camera/virtual-lab` | 5 | **5/5 PASS** (`2.205s`, rc=0) | **5/5 PASS** (`2.216s`, rc=0) | Not reproduced (passing) |
| `cmd/camera-platform` — `TestServeCameraStartsAuthenticatedCallbackBeforeOpeningAPI` | `go test -race -count=5 -run TestServeCameraStartsAuthenticatedCallbackBeforeOpeningAPI ./cmd/camera-platform` | 5 | **FAIL** (`3.285s`, rc=1, stopped at first failure) | **FAIL** (`3.305s`, rc=1, stopped at first failure) | Pre-existing intermittent / shutdown timing |

## 3. Raw Failure Signatures

### 3.1 `TestValidateMediaFileConfinesReadableRegularFiles` (`internal/camera/signaling`)

```text
--- FAIL: TestValidateMediaFileConfinesReadableRegularFiles (0.00s)
    media_file_test.go:17: valid file: got "/private/var/folders/.../video with spaces.mov", err <nil>
```

Identical signature on both `4d606e1` (3/3) and candidate (3/3). Cause: on macOS, `t.TempDir()` returns a path under `/var/...` while `filepath.EvalSymlinks` resolves `/var` to `/private/var/...`.

### 3.2 `TestLoadConfigValidatesThreeIndependentSourcesAndPathsWithSpaces` (`internal/camera/virtual-lab`)

```text
--- FAIL: TestLoadConfigValidatesThreeIndependentSourcesAndPathsWithSpaces (0.00s)
    config_test.go:31: camera TM-CAM-0005 video file resolves outside the configured media directory
```

Identical signature on both `4d606e1` (3/3) and candidate (3/3). Cause: same macOS `/var` → `/private/var` symlink resolution mismatch against the un-evaluated `t.TempDir()` prefix.

### 3.3 `TestServeCameraStartsAuthenticatedCallbackBeforeOpeningAPI` (`cmd/camera-platform`)

```text
--- FAIL: TestServeCameraStartsAuthenticatedCallbackBeforeOpeningAPI (3.01s)
    boundary_test.go:108: serveCamera did not stop after context cancellation
```

Identical signature on both `4d606e1` (`3.285s`) and candidate (`3.305s`). Both hit the exact `3s` `time.After(3 * time.Second)` shutdown assertion on `boundary_test.go:108`. Standalone `-count=1` passes (`1.282s`). Cause: pre-existing shutdown timing sensitivity in `serveCamera` / `boundary_test.go` outside Phase 2a scope.

## 4. Proposed Bounded Owner Exception (NOT YET APPROVED)

- **Affected tests:**
  - `internal/camera/signaling.TestValidateMediaFileConfinesReadableRegularFiles`
  - `internal/camera/virtual-lab.TestLoadConfigValidatesThreeIndependentSourcesAndPathsWithSpaces`
  - `cmd/camera-platform.TestServeCameraStartsAuthenticatedCallbackBeforeOpeningAPI`
- **Known impact & root cause:** Two deterministic macOS `/var` → `/private/var` symlink test expectations and one pre-existing 3s shutdown timing sensitivity in `serveCamera` test harness. None touch `internal/camera/gateway` or Phase 2a session authority code.
- **Evidence failures predate Phase 2a:** All three reproduce identically with matching error signatures, exit codes, and durations on base commit `4d606e1b8c8d35897f6b42859fd23851419540f4`.
- **Residual risk:** Full `go test -race -count=1 ./...` exits non-zero on macOS until these three unrelated tests are remediated.
- **Proposed deferred remediation:** Follow-up scoped PR(s) normalizing `filepath.EvalSymlinks(t.TempDir())` in `signaling`/`virtual-lab` tests and investigating `serveCamera` shutdown keep-alive/close under `-race -count=N`.
- **Tracking reference:** `NEX-CP-PHASE2A-FINAL-QUALIFICATION-003` / Q06.
- **Pilot / production readiness impact:** Does not grant pilot or production readiness; Phase 2a evidence remains synthetic-only.
- **Approval status:** `OPEN — OWNER DECISION REQUIRED`.
