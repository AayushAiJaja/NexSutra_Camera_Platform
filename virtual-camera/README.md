# Native MacBook virtual camera

This is an independent macOS process. It captures the MacBook webcam with
FFmpeg's AVFoundation input, serves the read-only ONVIF Device and Media SOAP
operations used by the existing ISP middleware adapter, and publishes H.264
over RTSP to the existing MediaMTX lab path.

```text
MacBook webcam --AVFoundation--> native FFmpeg --RTSP publish--> existing MediaMTX
                                      |
                                      +-- separate ONVIF SOAP service :8081
                                                    |
                                                    +--> middleware ONVIF adapter
```

The ONVIF service advertises only Device and Media. It does not claim PTZ,
events, imaging controls, reboot, or video health. The stream URL is not
returned through the middleware API. The RTSP relay is the existing
`virtual-devices` MediaMTX service; this component does not create or configure
a second RTSP server. The existing MediaMTX path is `macbook-cam`.

## Dependencies

- **FFmpeg**: native AVFoundation capture, H.264 encoding, RTSP publishing, and
  RTSP status probing. Install with Homebrew using `brew install ffmpeg`.
  Homebrew currently declares its FFmpeg formula GPL-3.0-or-later; the installed
  binary reports GPL and `libx264` enabled. This local lab does not redistribute
  that binary. FFmpeg's license depends on enabled components; see the
  [FFmpeg license guidance](https://ffmpeg.org/legal.html) and
  [Homebrew formula](https://formulae.brew.sh/formula/ffmpeg.html).
- **Python 3 standard library**: ONVIF SOAP server, UsernameToken digest
  validation, process supervision, and tests. No Python packages are needed.
- **Existing MediaMTX lab**: accepts the RTSP publisher and makes its path
  readable at loopback port 8554. It is reused unchanged.

## Setup

1. Install FFmpeg and list actual AVFoundation devices:

   ```sh
   brew install ffmpeg
   cd virtual-camera
   ./scripts/list-cameras.sh
   ```

   Select the MacBook camera's listed index or exact name. The component does
   not assume camera index zero.

2. Copy the example configuration and edit it:

   ```sh
   cp .env.example .env
   ```

   Set `VIDEO_DEVICE` to the selected device, and replace
   `VIRTUAL_CAMERA_PASSWORD`'s example value with a local secret. The `.env`
   file is ignored by Git. Do not put credentials in endpoint URLs.

   The default video profile requests H.264, 1280x720, 30 fps. If the webcam
   cannot capture that mode, choose a supported size/rate or capture will
   fail. `GetProfiles` advertises the configured capture/encode settings.

3. Start the existing MediaMTX service (from the repository root) so the RTSP
   publisher target exists:

   ```sh
   docker compose -f virtual-devices/docker-compose.yml up -d mediamtx
   ```

   This starts only the already-defined MediaMTX service. Alternatively use
   the existing `sh scripts/start-lab.sh` workflow if the rest of the lab is
   also needed. Do not add a second media server for this component.

4. Start the native process:

   ```sh
   ./scripts/start.sh
   ./scripts/status.sh
   ```

   Logs are written to `logs/server.log` and `logs/capture.log`. Stop the
   camera process with `./scripts/stop.sh`; MediaMTX remains running.

## Endpoints

- ONVIF Device: `http://127.0.0.1:8081/onvif/device_service`
- ONVIF Media: `http://127.0.0.1:8081/onvif/media_service`
- ONVIF status: `http://127.0.0.1:8081/status`
- RTSP stream through existing MediaMTX:
  `rtsp://127.0.0.1:8554/macbook-cam`

ONVIF supports `GetDeviceInformation`, `GetCapabilities`, and `GetProfiles`.
Requests use WS-Security UsernameToken PasswordDigest. The server checks
timestamp age and rejects replayed nonces. Unsupported operations receive a
SOAP fault. The HTTP service does not implement ONVIF discovery, PTZ, controls,
`GetStreamUri`, or other ONVIF operations.

## macOS camera permission and troubleshooting

macOS camera permission is controlled by Privacy & Security. Grant camera
access to the terminal application that runs FFmpeg when macOS prompts, or
review **System Settings → Privacy & Security → Camera**. This process does not
bypass macOS privacy controls.

- **No AVFoundation devices listed**: confirm the built-in camera exists, close
  FaceTime/Zoom/Teams/other camera users, check the physical privacy shutter,
  and grant the terminal app camera permission. Re-run the enumeration command.
- **Permission denied**: grant the terminal application camera access in
  Privacy & Security, then restart the capture process. The process may need
  to be launched from the terminal app that received permission.
- **Wrong device**: select the desired listed index/name in `VIDEO_DEVICE` and
  restart. Do not assume device indices remain stable after hardware changes.
- **Camera already in use**: quit other video conferencing/camera applications.
- **Capture/encoder failure**: inspect `logs/capture.log`; verify the selected
  device supports `VIDEO_WIDTH`, `VIDEO_HEIGHT`, and `VIDEO_FPS`. Capture may
  retry automatically while ONVIF remains available.
- **ONVIF authentication failure**: use matching `VIRTUAL_CAMERA_USERNAME` and
  `VIRTUAL_CAMERA_PASSWORD` in the middleware's configured environment
  references. Passwords are never logged or returned by the API.
- **Middleware rejects advertised service origin**: `ONVIF_PUBLIC_HOST` must
  match the endpoint's HTTP scheme, host, and port. For middleware running
  natively, use `127.0.0.1:8081` for both. For Docker Desktop middleware, use
  `host.docker.internal:8081` for both the middleware endpoint and advertised
  host. The listener remains `0.0.0.0:8081` so Docker Desktop can reach the Mac.
- **RTSP unavailable**: confirm the existing MediaMTX is running and its
  publisher path `macbook-cam` is configured. Capture process running is not
  proof of an available RTSP stream; `./scripts/status.sh` probes each state
  separately.

The ONVIF listener binds `0.0.0.0:8081` by default for Docker Desktop access.
Keep it on a trusted development network and use the macOS firewall as
appropriate. Do not expose the local lab publicly.

## Verify ONVIF, RTSP, and middleware

ONVIF smoke test uses the same UsernameToken digest scheme as the middleware:

```sh
python3 scripts/smoke-onvif.py
```

Test a real video stream with FFplay (in a second terminal):

```sh
ffplay -rtsp_transport tcp rtsp://127.0.0.1:8554/macbook-cam
```

For Dockerized middleware, configure `isp_management_abstraction/.env` with
the matching origin and credential references. This example uses environment
variable names; set the two values in that local ignored `.env` file as well
as in `virtual-camera/.env`:

```dotenv
VIRTUAL_CAMERA_USERNAME=lab-camera
VIRTUAL_CAMERA_PASSWORD=replace-with-the-same-local-secret
ONVIF_CAMERAS_JSON=[{"key":"macbook-webcam","label":"MacBook Webcam","endpoint":"http://host.docker.internal:8081/onvif/device_service","source_system_id":"macbook-camera-lab","username_env":"VIRTUAL_CAMERA_USERNAME","password_env":"VIRTUAL_CAMERA_PASSWORD"}]
```

The middleware Compose service passes its local `.env` variables to the
container. Do not commit either `.env` file. Then start/restart the middleware
and query canonical endpoints:

```sh
cd ..
docker compose -f isp_management_abstraction/docker-compose.yml up -d --build
curl -sS 'http://127.0.0.1:8080/api/v1/cameras'
```

Use the returned `camera_id` for detail, profile, and capability reads:

```sh
curl -sS 'http://127.0.0.1:8080/api/v1/cameras/CANONICAL_CAMERA_ID'
curl -sS 'http://127.0.0.1:8080/api/v1/cameras/CANONICAL_CAMERA_ID/profiles'
curl -sS 'http://127.0.0.1:8080/api/v1/cameras/CANONICAL_CAMERA_ID/capabilities'
```

The API does not contain the configured endpoint, credentials, ONVIF profile
token, or RTSP URI. No subscriber/CPE ownership is inferred.

## Tests

Protocol/configuration tests do not require the webcam or MediaMTX:

```sh
python3 -m unittest discover -s tests -v
```

Run the live camera, ONVIF smoke, FFplay, and middleware checks separately as
described above. Capture availability, ONVIF management availability, and RTSP
stream availability are reported independently.
