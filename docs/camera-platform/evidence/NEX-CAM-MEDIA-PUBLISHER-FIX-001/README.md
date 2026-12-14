# NEX-CAM-MEDIA-PUBLISHER-FIX-001 Phase A evidence

This evidence is from the isolated synthetic acceptance only. It contains no product behavior change, subscriber data, physical camera material or generated credential values. Compose service inventories are reduced to service/state/health/exit-code fields; agent logs and browser output were redacted by the existing runner.

## Runs

- `run-001/`: first harness-oracle iteration. It exposed that the shared helper initially expected an IF-015C response envelope while the actual test call uses the connectivity bridge's `accepted` / `execution.state` envelope. This is a harness development error, not product acceptance evidence. The run stopped before `start_stream`; cleanup passed.
- `run-002/`: corrected semantic oracle and diagnostic reproduction. Camera A `get_status` and `get_capabilities` passed. `start_stream` returned HTTP 200, matching request ID, `accepted=true`, `execution.state=FAILED`, and safe `COMMAND_FAILED` / `stream could not be started`. Signaling status was `FAILED` / `media source failed`, video/audio counters were zero, and publisher inventory was empty. Camera B's start command and browser playback gates were not run after Camera A failed. Both agent processes were launched and cleanup passed.

## Files

Each run includes sanitized Compose startup/stop state, redacted browser and service logs, semantic command records, runtime diagnostics where the run reached a command or publisher failure, Compose security summary, graceful agent-stop and log-scan attestations, and cleanup inventory.

Exact product blob identities and the two built agent image IDs are in [`source-identities.json`](source-identities.json).

## Source basis for diagnosis

- The agent image copies only the Go agent binary into a distroless runtime: `Dockerfile.camera-device-agent`.
- Unified-agent configuration selects `mock-sdk` for the acceptance fixture: `docker-compose.odm-emu-acceptance.yml`.
- Mock SDK constructs the synthetic H.264 source: `internal/camera/signaling/mock_sdk.go`.
- Synthetic H.264 source executes external `ffmpeg`: `internal/camera/signaling/video_source_h264.go`.
- The command result and status evidence is in `run-002/command-results.json` and `run-002/runtime-diagnostics.json`.
- The proposed correction and required regression gates are in [`NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001.md`](../../tasks/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001.md).
