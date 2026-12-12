# TechMind virtual camera lab

Adds an independent media plane to the existing lab. No changes to GenieACS,
CWMP provisioning, CPE firmware, management containers, or their networks.

```text
Management: OpenWrt CPE -> TR-069 -> GenieACS -> TechMind Python API -> UI
Media:      FFmpeg camera -> RTSP/TCP -> MediaMTX -> WebRTC -> browser iframe
Correlation: cameras.json maps cameraId -> cpeId -> existing ACS device ID
```

The camera is a real continuously publishing IP video source. Its Wi-Fi RF,
MAC and `192.168.1.110` LAN address are simulated inventory metadata, not a
physical radio or a routable QEMU LAN attachment. Video travels on the separate
`techmind-media_media` Docker network, not through the OpenWrt guest or TR-069.
The source is a moving FFmpeg test pattern labeled **TechMind Virtual Camera**,
**TM-CAM-0001**, and an advancing elapsed-time clock. It contains no audio.

## Start from the repository root

Docker Desktop must be running. This resumes the **existing** lab containers;
it does not provision a fresh OpenWrt lab or recreate existing containers.

```sh
sh scripts/start-lab.sh
```

The script starts the existing `genieacs-mongo`, `genieacs`, `openwrt-qemu`,
`openwrt-ryan`, and `openwrt-basnet`, builds/starts only the media stack, waits
for its health checks, and starts the existing Python backend if absent.
An already running camera-capable backend is reused. If an older backend owns
8080, stop that known backend process first; the script refuses to kill it.
The existing runtime `genieacs` container is outside the checked-in Compose
project's service listing, so this script uses `docker start` to preserve its
actual network configuration and avoid a container-name conflict.

Individual commands, if preferred:

```sh
docker start genieacs-mongo genieacs openwrt-qemu openwrt-ryan openwrt-basnet
docker compose -f virtual-devices/docker-compose.yml up -d --build --wait
python3 scripts/start-techmind.py
```

Browser URLs:

- Techmind: http://localhost:8080/TechMind_ACS_Operations_Lab.html
- GenieACS: http://localhost:3000
- Direct MediaMTX WebRTC player: http://localhost:8889/cam001

In Techmind select **Live ACS**, select **Rupesh**, scroll to **Connected Cameras**,
and click **View Camera**. The modal displays the live video and camera metadata.
Close it or switch subscriber to release the WebRTC connection. Camera inventory
polls every five seconds; the existing ACS polling does not restart the video.

## Publish the MacBook's built-in camera

The Mac camera publisher runs directly on macOS using FFmpeg's AVFoundation
input. It sends H.264 over RTSP to the existing MediaMTX loopback port; the
browser still receives video from MediaMTX over WebRTC. This is a real camera
feed, independent of the generated `cam001` feed, and is associated with
`TM-CPE-0001` as `TM-CAM-0002`.

Start the lab first, then from the repository root install FFmpeg if needed and
list available camera indexes:

```sh
brew install ffmpeg
sh virtual-devices/mac-camera/publish.sh --list-devices
```

Grant camera permission to Terminal (or the terminal app you use) in macOS
Privacy & Security settings if prompted. Then publish camera index 0:

```sh
sh virtual-devices/mac-camera/publish.sh
```

If the built-in camera has a different index, set it explicitly. Resolution and
frame rate can also be adjusted:

```sh
CAMERA_INDEX=1 VIDEO_SIZE=1280x720 FRAME_RATE=30 sh virtual-devices/mac-camera/publish.sh
```

Keep this command running while viewing the feed. Press Ctrl-C to stop. The
publisher retries if FFmpeg loses the camera or RTSP connection. After it starts,
open `http://localhost:8080/TechMind_Subscriber_Portal.html`, select the
Rupesh / `TM-CPE-0001` connection, and click **View Camera** on **MacBook Camera**.
The camera entry appears offline until FFmpeg successfully publishes; the
Subscriber page refreshes stream status every five seconds. No Wi-Fi RSSI, MAC,
or subscriber-LAN IP is invented for the Mac camera.

Useful checks:

```sh
curl -s http://localhost:8080/api/cpes/TM-CPE-0001/cameras
curl -s http://localhost:9997/v3/paths/list
ffplay -rtsp_transport tcp rtsp://127.0.0.1:8554/macbook-cam
```

## Ports and networks

All new published ports bind only to `127.0.0.1` for this local prototype.

| Port | Purpose |
|---|---|
| 8554 TCP | RTSP ingest/read and independent diagnostics |
| 8889 TCP | MediaMTX browser player and WHEP signaling |
| 8189 UDP | WebRTC media / ICE |
| 8189 TCP | WebRTC fallback transport |
| 9997 TCP | MediaMTX status API used by the host Techmind backend |

No HLS, RTMP, SRT, or MoQ listeners are enabled. RTSP uses TCP. WebRTC advertises
`127.0.0.1`, not container IPs; Docker Desktop forwards the published media ports.
No external STUN/TURN service is needed for the same-Mac browser. The new Docker
network is separate from existing `bridge` and `genieacs-lab_default` networks.
MediaMTX's API is unauthenticated for this loopback-only lab; do not expose these
ports publicly. LAN/remote viewing requires deliberate host/candidate, CORS,
bind-address and authentication changes, not just a different browser URL.

## Add the physical D-Link DCS-8350LH

The lab also supports the configured physical D-Link at `192.168.100.31` as
`TM-CAM-0003`. `dlink-relay` reads the RTSP stream over TCP, copies the H.264
video without transcoding, drops its AAC audio for compatibility with the
current WebRTC path, and publishes to MediaMTX path `dlink-cam`. The Go
middleware remains on the ONVIF management path and never proxies video.

The local ignored `isp_management_abstraction/.env` holds only camera
configuration and credential *environment-variable names*. The password is
injected from the shell, never stored in Compose, camera inventory, or source.
Export the already configured values before starting/recreating either stack:

```sh
export ONVIF_HOST=192.168.100.31
: "${ONVIF_USERNAME:?ONVIF_USERNAME must already be exported}"
: "${ONVIF_PASSWORD:?ONVIF_PASSWORD must already be exported}"
docker compose -f virtual-devices/docker-compose.yml up -d --build --wait
docker compose -f isp_management_abstraction/docker-compose.yml up -d --build middleware
```

The `TM-CAM-0003` ONVIF entry uses the generic read-only adapter and an explicit
canonical ID. Its demo media mapping authorizes `TM-SUB-0003`; select **Demo
Subscriber 3** in the portal. The `TM-CAM-0003 -> TM-CPE-0003` row in
`cameras.json` is likewise an explicit lab assignment, not discovered
subscriber/CPE ownership. Inspect the middleware camera and profile before playback:

```sh
curl -sS http://localhost:8080/api/v1/cameras/TM-CAM-0003
curl -sS http://localhost:8080/api/v1/cameras/TM-CAM-0003/profiles
curl -sS http://localhost:9997/v3/paths/list
ffprobe -v error -rtsp_transport tcp -i rtsp://127.0.0.1:8554/dlink-cam \
  -select_streams v:0 -show_entries stream=codec_name,width,height,r_frame_rate -of json
```

In the subscriber portal, use the existing configured demo subscriber and its
**View Camera** flow. It requests canonical camera metadata and a media session
from the middleware; the returned WebRTC URL points to MediaMTX. It does not
receive ONVIF or source RTSP credentials. The ONVIF profile advertises 2560x1440
at 20 fps, while the observed RTSP stream is H.264 1280x720 at about 25 fps;
the UI profile metadata is device-reported metadata, not a probe of the relayed
stream. MediaMTX WebRTC supports Opus/G.722/G.711 audio, not AAC, so AAC is
intentionally omitted in the relay. See [MediaMTX WebRTC codec support](https://mediamtx.org/docs/read/webrtc).

To stop only the physical-camera relay:

```sh
docker compose -f virtual-devices/docker-compose.yml stop dlink-relay
```

## Camera-initiated WebRTC agent (Phase 3C.3)

The ISP middleware repository contains an optional Go/Pion camera agent and
receiver. They run as separate Docker services. The agent initiates an
authenticated WebSocket signaling session; an ordered reliable DataChannel
carries status, heartbeat and the bounded `get_status`, `get_capabilities`,
`start_stream`, `stop_stream`, and `ping` commands. The deterministic lab
stream is generated in the container (VP8 test video plus PCMU tone), so this
does not depend on Mac camera/microphone permissions. The receiver forwards
RTP tracks to MediaMTX through its WHIP publishing endpoint without transcoding.
Go does not proxy video bytes to the portal.

Before enabling the optional services, create/update the ignored
`isp_management_abstraction/.env` and generate separate secrets:

```sh
openssl rand -hex 32
openssl rand -hex 32
```

Set the first result as `CAMERA_AUTH_TOKEN`, the second as
`CAMERA_CONTROL_TOKEN`, and set `CAMERA_CONTROL_SERVICE_URL` to
`http://camera-webrtc-server:8095`. Add the `TM-CAM-0004` mapping shown in
`isp_management_abstraction/.env.example` to the existing
`MEDIA_SESSION_MAPPINGS_JSON` without removing existing camera mappings. This
explicitly assigns the lab camera to demo subscriber `TM-SUB-0003`; it is not
discovered ownership. Set `MEDIAMTX_WEBRTC_BASE_URL=http://localhost:8889` for
the local browser.

Start the existing MediaMTX network and the optional camera services:

```sh
docker compose -f virtual-devices/docker-compose.yml up -d --build --wait mediamtx
docker compose -f isp_management_abstraction/docker-compose.yml --profile camera-webrtc up -d --build middleware camera-webrtc-server virtual-camera
```

The Middleware API then lists the virtual fixture and runtime endpoints return
camera online/streaming state. In the subscriber portal choose demo subscriber
3, select **TechMind Virtual Wi-Fi Camera**, then **Start live video**. The
portal starts the agent stream through the authorized middleware route and
receives the actual video/audio directly from MediaMTX WebRTC. **Stop live
video** sends the stop command. The camera and session service are reachable
only on the Compose network; browser code never sees either token.

Check the separate lifecycle surfaces:

```sh
docker compose -f isp_management_abstraction/docker-compose.yml --profile camera-webrtc ps
curl -sS http://localhost:8080/api/v1/cameras/TM-CAM-0004
curl -sS 'http://localhost:8080/api/v1/demo-subscribers/TM-SUB-0003/cameras/TM-CAM-0004/runtime'
curl -sS http://localhost:9997/v3/paths/list
```

To stop only the optional agent/server services:

```sh
docker compose -f isp_management_abstraction/docker-compose.yml --profile camera-webrtc stop virtual-camera camera-webrtc-server
```

The local Compose network verifies only same-host connectivity. Public hosting
requires HTTPS/WSS, explicit production authentication/authorization, TURN
configuration where direct ICE fails, public MediaMTX candidate configuration,
and deployment-specific network/firewall controls. No public-internet or NAT
traversal behavior is claimed here.

### File-based virtual camera source (Phase 3C.3b)

The virtual camera defaults to its synthetic test pattern. To play a local MOV
or MP4 instead, put the source in the host `sim_videos/` directory and set the
following in the ignored `isp_management_abstraction/.env`:

```dotenv
SIM_VIDEOS_HOST_DIR=../sim_videos
VIRTUAL_CAMERA_MEDIA_SOURCE=file
VIRTUAL_CAMERA_VIDEO_FILE=/sim_videos/IMG_1309.MOV
VIRTUAL_CAMERA_OUTPUT_WIDTH=640
VIRTUAL_CAMERA_OUTPUT_HEIGHT=360
VIRTUAL_CAMERA_OUTPUT_FPS=15
```

The host directory is mounted read-only at `/sim_videos`; source files are not
copied into the image or repository. File mode only accepts readable regular
files under that mounted directory (including filenames with spaces); the
camera command protocol cannot provide filesystem paths. To return to the
existing generated source, set `VIRTUAL_CAMERA_MEDIA_SOURCE=synthetic` and
clear `VIRTUAL_CAMERA_VIDEO_FILE`.

To preprocess one file once (or omit the filename arguments to process all
MOV files), run this on macOS with FFmpeg installed:

```sh
isp_management_abstraction/scripts/preprocess-camera-videos.sh sim_videos sim_videos/optimized IMG_1309.MOV
```

The script writes a separate Matroska `.mkv` asset containing VP8 and PCMU,
preserves aspect ratio with padding, and never alters the original. Existing
assets are skipped; append `--force` to regenerate. Select an optimized asset
using `VIRTUAL_CAMERA_VIDEO_FILE=/sim_videos/optimized/IMG_1309.mkv`. The agent
detects already-normalized VP8/PCMU and stream-copies those codecs into the
existing IVF and raw PCMU pipes; original HEVC/AAC files are decoded and
transcoded during playback. Both modes still pace from the file clock and use
continuous Pion sample durations across loops.

Recreate only the virtual camera after changing its source configuration:

```sh
docker compose -f isp_management_abstraction/docker-compose.yml --profile camera-webrtc up -d --build --force-recreate virtual-camera
docker compose -f isp_management_abstraction/docker-compose.yml --profile camera-webrtc logs -f virtual-camera
```

Then click **Start live video** in the portal. The file is decoded and paced
by the container's FFmpeg; video is scaled with aspect-preserving padding and
encoded as VP8, while the first audio stream is converted to 8 kHz mono PCMU.
Files without audio receive a silent PCMU track. Both use the existing Pion
tracks, DataChannel commands, WHIP receiver, MediaMTX path and browser player.
The source is looped by FFmpeg without replacing the PeerConnection. Pion
sample durations advance continuously, so RTP timestamps do not reset at a
file-loop boundary. To stop playback, use **Stop live video** in the portal.

Check the container can see the file and inspect its decoded output:

```sh
docker compose -f isp_management_abstraction/docker-compose.yml --profile camera-webrtc exec -T virtual-camera ls -l /sim_videos/IMG_1309.MOV
docker compose -f isp_management_abstraction/docker-compose.yml --profile camera-webrtc exec -T virtual-camera ffprobe -v error -show_entries stream=codec_type,codec_name,width,height,r_frame_rate -of json /sim_videos/IMG_1309.MOV
curl -sS http://localhost:9997/v3/paths/list
```

Container logs intentionally omit FFmpeg stderr and host paths from public
status. Missing files and unsupported inputs report a sanitized actionable
message without including the path; inspect the file with the `ffprobe`
command above.
The image includes Alpine FFmpeg with HEVC and AAC decoding. Live HEVC-to-VP8
transcoding is CPU intensive; one 640x360/15 fps stream is the target, not a
multi-camera performance claim. Pretranscoding is a future optimization if
measured CPU use is too high.

## Camera data and API

`cameras.json` is the registry; mappings are development fixtures, not UI literals.
The initial mapping is `TM-CAM-0001 -> TM-CPE-0001`. The explicit CPE mapping maps
that identity to `001122-Generic-TM%2DCPE%2D0001`. The backend adds `cpeId` to
existing device summaries without changing their existing `id` fields or routes.

```sh
curl -s http://localhost:8080/api/cpes/TM-CPE-0001/cameras
curl -s http://localhost:8080/api/cpes/TM-CPE-0002/cameras
```

The first returns the camera metadata plus `status`, `statusSource`,
`statusMessage`, and `playerUrl`. CPE002/003 initially return `[]`; unknown CPEs
return HTTP 404. The response contains no RTSP URL or credentials. The camera
API does not call GenieACS and remains available if ACS is unavailable.

`online` means MediaMTX reports the configured stream ready; `offline` means no
ready publisher; `unknown` means the media status API is unreachable. Camera
state is independent of a CPE's cached Inform recency. The iframe reports its
own playback/connectivity errors; stream readiness alone is not proof of decoding.

Optional backend environment variables (export before starting the backend):

- `TECHMIND_CAMERA_REGISTRY`: absolute registry JSON path.
- `TECHMIND_MEDIA_API`: defaults to `http://127.0.0.1:9997`; backend-only status API.
- `TECHMIND_MEDIA_PUBLIC_URL`: defaults to `http://localhost:8889`; browser-reachable player base.
- Existing `GENIEACS_NBI`, `TECHMIND_PORT`, and `TECHMIND_WEB_ROOT` remain supported.

The registry is reread on requests. To add camera002, add its record associated
with `TM-CPE-0002`, add `cam002: {source: publisher}` to `mediamtx.yml`, and add a
Compose publisher using the same camera build with `CAMERA_ID=TM-CAM-0002` and
`RTSP_URL=rtsp://mediamtx:8554/cam002`. No UI or API redesign is needed.

## Failure simulation

Stop the actual publisher; within five seconds the UI reports offline and removes
its player. Starting it again restores availability and an open panel reconnects.

```sh
docker compose -f virtual-devices/docker-compose.yml stop virtual-camera-001
docker compose -f virtual-devices/docker-compose.yml start virtual-camera-001
```

Change simulated RSSI (healthy, weak, very poor). This changes only metadata,
not actual bandwidth, packet loss, encoding, or video quality. SNR remains its
separately configured simulated value.

```sh
python3 virtual-devices/set-rssi.py TM-CAM-0001 -75
python3 virtual-devices/set-rssi.py TM-CAM-0001 -85
python3 virtual-devices/set-rssi.py TM-CAM-0001 -57
```

## Diagnostics

All commands below run from the repository root. Keep log output bounded.

```sh
docker ps
docker compose -f virtual-devices/docker-compose.yml ps
docker compose -f genieacs-lab/docker-compose.yml ps
docker compose -f virtual-devices/docker-compose.yml logs --tail 20 virtual-camera-001
docker compose -f virtual-devices/docker-compose.yml logs --tail 20 mediamtx
# Legacy TechMind server log is not included in this repository snapshot.
curl -s http://localhost:8080/api/health
curl -s http://localhost:9997/v3/paths/list
curl -I http://localhost:8889/cam001
```

Camera health probes RTSP video using ffprobe; MediaMTX health probes its API.
Inspect `ready`, `tracks`, and increasing `bytesReceived` in the path response.

Independent RTSP verification, with no local FFmpeg installation:

```sh
docker compose -f virtual-devices/docker-compose.yml exec -T virtual-camera-001 \
  ffprobe -v error -rtsp_transport tcp -i rtsp://mediamtx:8554/cam001 \
  -select_streams v:0 -show_entries stream=codec_name,profile,width,height,r_frame_rate -of json
```

With FFmpeg installed on the Mac, play the exposed RTSP endpoint directly:

```sh
ffplay -rtsp_transport tcp rtsp://127.0.0.1:8554/cam001
```

Stop only the new media plane (management remains running):

```sh
docker compose -f virtual-devices/docker-compose.yml down
```

## Tests and implementation notes

## ISP middleware camera media session

The media lab already runs one H.264 test-pattern source at `cam001` and
MediaMTX WebRTC at `http://localhost:8889`. Start or resume the media plane
from the repository root:

```sh
docker compose -f virtual-devices/docker-compose.yml up -d --build
docker compose -f virtual-devices/docker-compose.yml ps
curl -s http://localhost:9997/v3/paths/list
```

Start the middleware and its PostgreSQL dependency:

```sh
docker compose -f isp_management_abstraction/docker-compose.yml up -d --build
curl -s http://localhost:8080/api/v1/cameras
```

Copy the canonical `camera_id` and a `camera_profile_id` from the camera
profiles endpoint. Add a server-side mapping to the ignored local
`isp_management_abstraction/.env` file; do not put camera credentials, RTSP
URLs, or camera addresses in it:

```dotenv
MEDIA_SESSION_TTL=15m
MEDIAMTX_WEBRTC_BASE_URL=http://localhost:8889
MEDIA_SESSION_MAPPINGS_JSON=[{"camera_id":"<canonical-camera-id>","path":"cam001","allowed_demo_subscriber_ids":["TM-SUB-0001"]}]
```

Restart the middleware and ask it for the configured demo camera list:

```sh
docker compose -f isp_management_abstraction/docker-compose.yml up -d --force-recreate middleware
curl -s http://localhost:8080/api/v1/demo-subscribers/TM-SUB-0001/cameras
```

Create a browser playback grant using the profile ID returned by the
canonical profiles endpoint:

```sh
curl -s -X POST http://localhost:8080/api/v1/cameras/<canonical-camera-id>/media-sessions \
  -H 'Content-Type: application/json' \
  -d '{"demo_subscriber_id":"TM-SUB-0001","profile_id":"<canonical-profile-id>","preferred_protocol":"WEBRTC"}'
```

The response contains a short-lived middleware session and a WebRTC player URL
on MediaMTX. The subscriber portal uses that URL as an iframe target; browser
video traffic goes directly to MediaMTX. The portal obtains camera metadata
from canonical middleware camera endpoints and labels the subscriber-camera
assignment as demo configuration. The legacy backend's `playerUrl` is not used
by the subscriber portal.

For the current test pattern, the mapping path is `cam001`. A future real
MacBook publisher can use `macbook-cam` without changing the middleware's
canonical Camera model. Set its mapping path accordingly only after the RTSP
path is publishing successfully.

The session TTL currently expires the middleware grant record only. The
loopback MediaMTX lab still permits direct reads of configured paths and does
not validate that grant, so this is development-only playback access, not
transport-enforced subscriber authorization. Keep the middleware and media
ports bound to loopback. The selected `TM-SUB-*` value is a demo identity claim,
not authenticated subscriber identity.

Legacy subscriber portal tests (the tracked camera test currently cannot import the absent `test_status` module; the excluded `virtual-devices/cameras.json` registry fixture is also unavailable):

```sh
(cd legacy_subscriber_portal && PYTHONPATH=. python3 -m unittest discover -s tests -v)
```

Optional browser tests use the installed Google Chrome with an isolated profile.
Playwright is a test-only dependency kept in the workspace, not in the app:

```sh
python3 -m pip install --target virtual-devices/.test-deps playwright
python3 virtual-devices/tests/browser_camera.py
python3 virtual-devices/tests/camera_failures.py
```

The browser test clicks the real View Camera button, checks increasing decoded
frames/time, verifies playback across ACS refresh, and tests subscriber isolation.
The failure test temporarily changes RSSI and stops/restarts only the camera,
checks offline UI and recovery, and restores the original metadata. Artifacts
are under `virtual-devices/test-artifacts/` and excluded from version control.
Chrome on macOS was tested; Safari was not directly tested. H.264 baseline with
no B frames is chosen for browser compatibility. There is no server transcoding:
FFmpeg generates H.264 and MediaMTX delivers it over WebRTC.

The player boundary is `cameras.js`'s `player()` function, using MediaMTX's own
iframe player. It can be replaced without changing camera mappings or management.

References: [MediaMTX Docker installation](https://mediamtx.org/docs/kickoff/install),
[WebRTC networking and codec guidance](https://mediamtx.org/docs/features/webrtc-specific-features),
[official iframe player](https://mediamtx.org/docs/read/web-browsers).

## Live ACS telemetry fault injection

In the dashboard choose **Live ACS**, select a CPE, then use **Live CPE
telemetry fault**. Packet loss reports 35% loss / 95 ms latency / 24 ms jitter;
high latency reports 260 ms / 65 ms / 0%; congestion reports 185 ms / 48 ms /
18%; DNS failure reports an unavailable DNS timing. **Clear injected fault**
removes the profile and the API/UI returns to the ACS-cached probe values.
`GET /api/devices/{acsDeviceId}/telemetry` includes `probes.faultInjection`
with `simulated: true`, source and timestamp while active. Profiles are accepted
only for devices mapped to a TechMind CPE in `cameras.json`; state is in memory
and clears if TechMind restarts.

This injects a labeled lab overlay into normalized telemetry so the UI and API
can exercise fault reporting. It does **not** shape/drop live packets, change a
CPE, or claim that the measured network is impaired. Testing actual packet loss
requires installing a traffic-control tool such as `tc` in the OpenWrt guest
and a separately authorized guest-side traffic-shaping control.
