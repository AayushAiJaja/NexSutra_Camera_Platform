# FFmpeg launch-path inventory

## Application-managed camera processes

| Path | Classification | Environment disposition |
|---|---|---|
| `internal/camera/signaling/video_source_h264.go` synthetic H.264 source | Product camera media source; accepts an injectable command factory | Factory result passes through `ffmpegcmd.New`; child environment is non-nil and empty |
| `internal/camera/signaling/video_source.go` synthetic VP8 source | Product camera media source | Factory result passes through `ffmpegcmd.New`; audio samples are generated in Go, not a separate FFmpeg child |
| `internal/camera/signaling/media_file.go` media producer and `ffprobe` probes | Product camera media source | Producer factory passes through `ffmpegcmd.New`; both probes use `ffmpegcmd.CommandContext` |
| `internal/camera/virtual-lab/manager.go` file probe and RTSP publisher | Product virtual-lab relay | Both direct commands use `ffmpegcmd.CommandContext` |
| `virtual-camera/virtual_camera/service.py` capture worker and RTSP probe | Product simulator runtime | `Popen` and `run` pass explicit `env={}`; executable paths are already resolved |

## Tooling and external launch paths reviewed

| Path | Classification | Environment and argument boundary |
|---|---|---|
| `virtual-devices/camera-001/publish.sh` | Standalone synthetic RTSP publisher used by the virtual-device Compose lab; not the camera agent or virtual-lab manager | Shell and FFmpeg inherit the configured service environment. Current Compose supplies only `CAMERA_ID` and a credential-free `RTSP_URL`; if operators configure user-info in `RTSP_URL`, the value is passed in FFmpeg argv. Not covered by the application helper. |
| `virtual-devices/docker-compose.yml` camera healthcheck | Development-lab `ffprobe` launched by Docker's `CMD-SHELL`, outside the application subprocess factories | Inherits the camera container environment; current `RTSP_URL` default is credential-free, but configurable URL user-info would be expanded into ffprobe argv. |
| `virtual-devices/mac-camera/publish.sh` | Manual native macOS AVFoundation publisher/operator tool | FFmpeg inherits operator shell environment. Configurable `RTSP_URL` is printed to stdout and passed as argv, so user-info would be exposed in logs and process arguments. No environment isolation was added to this standalone tool. |
| `virtual-camera/scripts/list-cameras.sh` | Manual macOS AVFoundation device discovery | FFmpeg inherits operator shell environment; arguments contain no URL or credentials. |
| `virtual-camera/scripts/list-cameras.sh` | Manual macOS AVFoundation device discovery | FFmpeg inherits operator shell environment; arguments contain no URL or credentials. |
| `scripts/preprocess-camera-videos.sh` | Local developer/operator media conversion | FFmpeg and ffprobe inherit shell environment; local file paths/codec options only, no service credential source. |
| `internal/camera/signaling/*_test.go` | Test fixture generation | Test-only. Process helper controls formerly passed in environment now use arguments. The helper regression test verifies the shared Go boundary with a real child. |
| `scripts/test-mediamtx-browser-integration.py` MediaMTX `runOnInit` fixture | Test configuration consumed by third-party MediaMTX, which starts its own FFmpeg child | External process manager, not an application Go/Python subprocess factory. Its URL is a synthetic local test endpoint; not covered by the new helper. |

## Audit notes and limits

- Direct application Go FFmpeg/ffprobe command creation is routed through `internal/camera/ffmpegcmd`. Actual-child sentinel verification is at the shared helper boundary; direct observation of the child environment separately at every caller was not performed. Caller wiring was source-audited and the existing signaling/virtual-lab behavior suites passed.
- The helper calls the existing command factory first, preserving its executable lookup and resolved `Cmd.Path`, then assigns an explicit non-nil empty environment. It does not derive an environment from a denylist. The executable search still relies on the service process's trusted `PATH` at launch time; controlling that path is a deployment assumption, not a property established by this change.
- Python's `shutil.which`/configured path resolution remains unchanged and is completed before process creation. Actual synthetic-child environment checks passed, but executing the Python service's real AVFoundation capture worker with FFmpeg was unavailable on this Linux verification host and was not run.
- Environment inheritance at the standalone scripts and Docker healthcheck is outside this correction's application-helper boundary. The configurable RTSP URL argument behavior is disclosed above for follow-up review.
- Separate material finding: `virtual-lab/manager.go` embeds publisher user-info in the RTSP target argument passed to FFmpeg. Environment isolation does not remove a credential from an argument. This task did not alter that behavior; it requires a separate scoped correction and remains a Phase B integration blocker under the existing no-credentials-to-FFmpeg boundary.
- Environment isolation is not a process sandbox and does not prevent same-UID process inspection, filesystem access or credentials present in command arguments.
