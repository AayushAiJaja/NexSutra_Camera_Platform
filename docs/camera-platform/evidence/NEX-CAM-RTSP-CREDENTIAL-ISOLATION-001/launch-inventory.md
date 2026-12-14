# RTSP credential exposure inventory

| Path | Credential source / action | Exposure and control |
|---|---|---|
| `cmd/virtual-camera-lab/main.go` → `internal/camera/virtual-lab/manager.go` | Compose supplies `MEDIAMTX_PUBLISHER_USERNAME/PASSWORD`; `Manager.Start` inserts both into URL user-info | Full URL is passed as the last `ffmpeg` argument. PR #6 gives the child an empty environment. App diagnostics redact URL user-info before returning runtime errors. Actual child argv remains exposed. |
| `internal/camera/api/http.go:authorizeMediaMTX` | MediaMTX HTTP callback supplies action, path, user and password | `publish` is allowed only for exact configured publisher credentials and `AllowsPublishPath(path)`. Existing unit tests cover valid credentials, wrong credentials, wrong path and disallowed subscriber bearer. No authorization change made. |
| `internal/camera/virtual-lab/manager.go:launchFFmpeg` | FFmpeg stderr and process-start/wait failures | Bounded stderr is sanitized in `publisherExitError.Error` and manager error/state paths. Existing sanitizer test exercises URL redaction; captured runtime log absence for synthetic sentinels was not observed in this task. |
| `docker-compose.camera.yml` / `mediamtx.camera-only.yml` | Service starts `virtual-camera-lab` and configures MediaMTX callback auth | Lab service is present in Phase B Compose. Phase B's authorized acceptance runner does not invoke its RTSP `Start`; it drives a separate synthetic H.264 → Pion/WHIP path. |
| `Dockerfile.virtual-camera-lab` | Installs `ffmpeg` with `apk add --no-cache ca-certificates ffmpeg` from Alpine 3.22 | Package version is unpinned; exact runtime FFmpeg identity is NOT VERIFIED. |
| `virtual-devices/mac-camera/publish.sh` | Operator `RTSP_URL` | URL is printed and passed to FFmpeg argv; operator environment is inherited. Defaults are credential-free. User-info in configured URL would appear in stdout and argv. |
| `virtual-devices/camera-001/publish.sh` | Compose `RTSP_URL` | URL is passed to FFmpeg argv; service environment is inherited. Current default/configuration is credential-free; configured user-info would appear in argv. |
| `virtual-devices/docker-compose.yml` camera healthcheck | Expands service `RTSP_URL` into `ffprobe -i` | Current URL is credential-free. Configured user-info would be expanded into command arguments. |
| `virtual-camera/scripts/list-cameras.sh` | No RTSP URL; macOS FFmpeg device enumeration | Inherits operator environment, but passes no RTSP credentials. |
| `scripts/preprocess-camera-videos.sh` | Local input/output file names only | FFmpeg/ffprobe inherit operator environment; no service RTSP credential source is used. |
| `scripts/test-mediamtx-browser-integration.py` MediaMTX fixture | Third-party MediaMTX starts its own synthetic FFmpeg command | External process manager, synthetic local stream; not the virtual-lab manager or its publisher credentials. |

## Scope disposition

No standalone path was changed. Redacting the macOS publisher's printed URL would still leave any credentials in argv and therefore would not satisfy the task. Rejecting URL user-info would remove that optional credential channel without providing an authenticated replacement; changing that behavior requires an owner decision if those standalone paths are expected to support authenticated publishing.
