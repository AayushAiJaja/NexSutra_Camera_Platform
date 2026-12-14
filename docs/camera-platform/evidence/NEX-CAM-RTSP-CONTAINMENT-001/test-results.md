# Test results — NEX-CAM-RTSP-CONTAINMENT-001

## Scope and environment

- Product instruction commit: `1824ee3e58012ad6ac95c7bec2ccca36ac29ee71`.
- Parent baseline: `f4766434ac9277a84e44a4b8184d63a78592a8b7`.
- NEAF: `v0.1.0-operational.2` at `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
- Host: macOS ARM64. Docker Desktop VM: Linux ARM64, 8 CPUs and about 4.1 GiB RAM.
- Go checks ran serially in the already cached `golang:1.25-alpine` ARM64 image, capped at 1 CPU and 1536 MiB RAM. Ephemeral containers used `--rm`.
- Synthetic user, password, provisioning and auth-token sentinel strings were generated only by tests. No real credentials or production endpoints were used.

## Results

| Check | Result | Observation |
|---|---|---|
| `python3 -m unittest virtual-devices.tests.test_rtsp_publisher_containment -v` | PASS | Six test methods passed. User-info, query-parameter and fragment sentinel forms were rejected before camera publisher, healthcheck/ffprobe and Mac publisher launch/logging. Mac `--list-devices` did not inherit `RTSP_URL` or sentinel values for all three URL forms. Credential-free camera publish/probe remained callable; actual child argv contained only the credential-free URL and child environments excluded sentinels. The container healthcheck entrypoint is executable. |
| `go test ./internal/camera/virtual-lab ./internal/camera/ffmpegcmd ./internal/camera/signaling` | PASS | All three packages passed after restoring both deliberate mutations. Existing lifecycle, command, auth and media-source regressions passed with the new containment tests. |
| `sh -n` on changed camera publisher, healthcheck, URL guard and Mac publisher scripts | PASS | All scripts parsed successfully. |
| `git diff --check` | PASS | No whitespace errors. |
| Mutation: remove `Manager.Start` fail-closed check, run `TestRTSPPublisherIsDisabledBeforeReadinessOrProcessCreation` | PASS (mutation detected) | Test failed because readiness was reached; implementation was restored. |
| Mutation: set `rtspPublisherRuntimeEnabled` to `true`, run `TestFFmpegFactoryIsDisabledBeforeLaunchingChildren` | PASS (mutation detected) | Test failed with a non-containment probe error instead of the required disabled error; implementation was restored. |
| Mutation: remove standalone raw query/fragment rejection, run standalone suite | PASS (mutation detected) | Query credentials reached fake ffprobe / FFmpeg and were exposed to the Mac tool; three query-form subtests failed. The guard was restored and the complete suite passed. |
| Direct authenticated API start command and capability discovery | PASS | New HTTP test confirms `start_stream` fails semantically, creates no process, exposes no configured sentinel URL text, and reports command `streaming:false` plus REST MEDIA unsupported. Config rejects RTSP base URLs containing user-info, raw query or fragment credentials. Existing auth tests remain passing. |
| Phase B call-path dependency review | PASS | The approved H.264 browser runner invokes the camera-agent signaling `start_stream` command; the approved synthetic H.264 source feeds `pipe:1` to the Pion/WHIP relay. The runner contains no virtual-camera-lab calls. This is source review, not a Phase B runtime qualification. |
| Actual RTSP publishing, MediaMTX path readiness or camera media reception | NOT RUN | This task deliberately disables the vulnerable virtual-lab publishing path; starting a runtime publisher would contradict the approved containment objective. |
| Full Phase B acceptance, integration or hosted CI | NOT RUN | Owner acceptance of this correction and controlled integration are pending. Hosted CI was not enabled or dispatched. |

The mutation experiments were temporary source edits and were reverted before the final test run. The two final Go package runs and the final standalone suite passed on the restored implementation.
