# NEX-CAM-LIGHTWEIGHT-VVR-001 — consolidated Gate C3 resume

**Disposition: STOPPED BEFORE BATCH 1. No Go compilation or test ran.**

## Authorization and identities

- Owner decision: D-C3R-01 APPROVED, LOW risk, expiry `2026-12-15T22:00:00Z`.
- Execution branch: `codex/nex-cam-lightweight-vvr-001`.
- Owner approval: `0cd9270e99955425dedfb57653f8d947e479ba6c`.
- Execution commit for final preflight and reviewed runner: `b635ee6ef59f2f550f50cd1371d955e6be00e3ec`.
- Previous PR #13 head: `83d001caae83bf5566dc2c8bc6bda70e028f5027`.
- Product source baseline: `099d0828f252b6aba60d37204c8ba69734218da8`.
- NEAF: `v0.1.0-operational.2`, exact commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
- Immutable manifest SHA-256: `7b9609a3a511d2c1f5b96188ac45b318ea79036dd1275144081b83797d8c2911` (17 ordered batches, 241 tests; U0=70, U1=51, U2=120).

## Phase A result

The final preflight passed before sequence start. The 29 cached module archives and `.mod` files matched their recorded SHA-256 values and existing `go.sum` h1 checksums. Fresh offline `go list -e -test -deps -json` checks passed for all 17 exact package roots; root package paths and `ForTest` variants matched, with zero `.Error`/`.DepsErrors` and no stderr. No modules were downloaded. The accepted historical `go mod verify` limitation remains documented: its broader graph reaches `testify@v1.3.0`, outside these 17 closures.

Go 1.27.5 was reverified at `darwin/arm64`, executable SHA-256 `36596af896fb5cf4601a7a061e2df0df2a9367179692a0bf11a230908ffbf972`. The pinned archive SHA-256 matched `fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0`; all 15,674 regular files in the extracted GOROOT matched archive content, size and executable mode, with no links or mismatches.

Independent static review enumerated the selected test event oracle, including 17 selected `t.Run` parents and 60 possible child events. Host FFmpeg was `/opt/homebrew/Cellar/ffmpeg/9.0.2/bin/ffmpeg`, version 9.0.2, SHA-256 `c08f5692a92f78fb885771459b0a6777ef9a292bbe76a60903824ba2a0eb5257`; its encoder listing included `libx264` and `libvpx`. The reviewed runner pins this resolved executable through a controlled `PATH` and checks its identity before and after each batch.

The independent verification review of the final runner was **PASS**. It covered the immutable manifest, exact test/subtest and package-event oracle, offline settings, per-second resource/process monitoring, command/sequence/expiry bounds, fail-closed process-group cleanup, cache/disk/memory limits, FFmpeg identity, and no-execution preflight evidence. See [runner review evidence](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-resume-runner-review.json) and [reviewed runner](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-resume-runner.py).

## Stop condition and batch dispositions

At sequence start (18:10:15Z), disk free was 15,989,334,016 bytes, combined cache was 247,857,152 bytes, and memory-pressure free was exactly 35%, the minimum start value. The fresh per-batch check immediately before batch 1 returned a generic start-resource-threshold failure and stopped before launching Go. That specific per-batch disk, memory-pressure and cache sample was not persisted, so the failing metric and value are unknown. A later post-stop memory sample at 18:11:46Z was 37%, recorded only as context; it does not identify the earlier failure or trigger a retry.

| Batch | Package | Tests | Result |
|---:|---|---:|---|
| 1 | `./internal/domain` | 11 | BLOCKED before Go launch by generic start-resource gate |
| 2 | `./internal/camera/identity` | 17 | NOT RUN |
| 3 | `./internal/camera/connectivity` | 45 | NOT RUN |
| 4 | `./internal/camera/api` | 5 | NOT RUN |
| 5 | `./internal/camera/media` | 22 | NOT RUN |
| 6 | `./internal/camera/deviceagent` | 2 | NOT RUN |
| 7 | `./internal/camera/signaling` | 52 | NOT RUN |
| 8 | `./internal/camera/virtual-lab` | 30 | NOT RUN |
| 9 | `./internal/config` | 19 | NOT RUN |
| 10 | `./internal/camera/adapters/onvif` | 9 | NOT RUN |
| 11 | `./internal/camera/adapters/virtualcameralab` | 3 | NOT RUN |
| 12 | `./internal/camera/catalog` | 2 | NOT RUN |
| 13 | `./internal/camera/virtualcamera` | 3 | NOT RUN |
| 14 | `./internal/camera/mediaio` | 1 | NOT RUN |
| 15 | `./internal/camera/talkback` | 11 | NOT RUN |
| 16 | `./cmd/camera-device-agent` | 2 | NOT RUN |
| 17 | `./cmd/camera-platform` | 7 | NOT RUN |

All 241 test functions remain unexecuted: 11 were blocked before batch 1 could start and 230 were not run after the stop. There were zero Go test process launches, compilation attempts, test events, skips, failures, retries or downloads. The task cache remained at 242,048 KiB combined. Disk and cache thresholds were not the blocker. Swap remains unavailable through host readback; no swap compliance is claimed.

The runner summary lists batches 1–17 under `batches_not_run` because it emits no batch result row for a prelaunch block. This report classifies batch 1 as BLOCKED before Go launch and batches 2–17 as NOT RUN after the stop. The required automatic stop was honored. No software defect can be confirmed or ruled out because no test code compiled or executed. The observed blocker is an unsatisfied per-batch start-resource gate; the missing sample prevents attributing it to a particular metric.

## Evidence and next step

- [Final preflight](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-resume-preflight.json)
- [Execution and per-batch dispositions](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-resume-execution.json)
- [Updated 241-test inventory](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-resume-test-inventory.json)
- [Final independent verification review](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-resume-final-review.json)
- Runner output remains in the private task directory; the execution evidence records its path and SHA-256. It contains no Go test JSON because Go was never launched.

A fresh consolidated Gate C3 owner authorization is required before any later attempt. Preserve the existing resource thresholds; do not retry under D-C3R-01, lower its memory threshold, or infer qualification. This report does not qualify product behavior, camera acceptance, subscriber runtime, pilot readiness or production readiness.
