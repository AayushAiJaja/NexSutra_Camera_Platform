# Test results

All Go package tests used the Go 1.25 Alpine container, `-p=1`, `-parallel=1`, and a 2 CPU / 2 GiB cap. The repository and approved FFmpeg executables were mounted read-only. FFmpeg 9.0.2 and ffprobe were used from the previously approved immutable image digest `sha256:f5d100184884eb3e82b0eb14bb5ebf98da99826ac824989720297fb9ef21c822`; no image was published.

| Check | Command/method | Outcome | Notes |
|---|---|---|---|
| Go environment-isolation helper and actual child test | `go test -p=1 -parallel=1 -count=1 ./internal/camera/ffmpegcmd` | PASS | Parent test set synthetic device-provision, auth-token and arbitrary-name sentinels. Child environment was empty. |
| Signaling/media/lifecycle regression | `go test -p=1 -parallel=1 -count=1 ./internal/camera/signaling` | PASS | Ran with FFmpeg available. Synthetic H.264, VP8, mock-SDK, file media, cancellation, restart and cleanup tests passed. |
| Virtual-lab relay regression | `go test -p=1 -parallel=1 -count=1 ./internal/camera/virtual-lab` | PASS | Existing process/lifecycle tests passed. |
| Combined final Go regression | `go test -p=1 -parallel=1 -count=1 ./internal/camera/ffmpegcmd ./internal/camera/signaling ./internal/camera/virtual-lab` | PASS | Re-run after the final factory wiring simplification. |
| Go static analysis | `go vet -p=1 ./internal/camera/ffmpegcmd ./internal/camera/signaling ./internal/camera/virtual-lab` | PASS | No findings. |
| Python virtual-camera suite | `python3 -B -m unittest discover -s tests -v` from `virtual-camera/` | PASS (14 tests) | Ran outside the sandbox so the pre-existing loopback HTTP test could bind localhost. |
| Python actual-child environment checks | Included in the Python suite | PASS (2 tests) | Parent held three synthetic sentinel variables. Capture and probe child process environments contained no unexpected names. This host Python runtime added only `LC_CTYPE` and `__CF_USER_TEXT_ENCODING` after the empty environment was passed. |
| Per-caller Go child-environment observation | Not run | NOT RUN | Actual child verification is on the shared command helper; all caller wiring was source-audited and caller behavior suites passed. No claim of separate environment observation for each launch callsite. |
| Python service real FFmpeg/AVFoundation launch | Not run | NOT RUN | The verification host was Linux; tests used synthetic helper executables. Python service subprocess boundaries were source-audited and their actual child environments were tested. |
| Targeted mutation | Temporarily removed `cmd.Env = []string{}` from `internal/camera/ffmpegcmd.New`; ran `go test -p=1 -parallel=1 -count=1 -run '^TestCommandEnvironmentIsEmptyForRealChild$' ./internal/camera/ffmpegcmd` | Expected FAIL observed | Test reported 13 inherited variable names, including the three synthetic sentinels. Values were not printed. The mutation was restored; the focused and final combined Go tests passed afterward. |
| Go formatting and whitespace | `gofmt` on changed Go files; `git diff --check` | PASS | Final diff check is repeated before publication. |

## Runtime cleanup

The Go test containers were invoked with automatic removal and had no published ports. The task-owned FFmpeg artifact image and extracted `/private/tmp/nex-cam-ffmpeg-env-isolation-ffmpeg` binaries were removed after verification. Final Docker container/network/image inventory and temporary-path absence are recorded in `cleanup-attestation.md`. The pre-existing unrelated `ollama` container was retained.

No real secrets, production endpoints, public ports, Phase B image packaging, hosted CI or browser acceptance were used in this task.
