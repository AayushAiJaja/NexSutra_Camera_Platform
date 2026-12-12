# Phase B dependency review

The Phase B H.264 browser acceptance runner at `scripts/run-camera-h264-browser-acceptance.py` starts two camera-agent sessions, sends `start_stream` over the authenticated signaling/control channel, waits for independent MediaMTX WHIP paths, and verifies decoded browser H.264 frames. Its source does not call `virtual-camera-lab`, the virtual-lab REST API, or `virtual-lab.Manager.Start`.

The approved synthetic H.264 source at `internal/camera/signaling/video_source_h264.go` produces encoded access units through FFmpeg stdout (`pipe:1`). The Pion relay publishes through the existing WHIP path. It does not construct an RTSP publishing URL. The virtual-camera-lab is present in the general camera Compose stack, but its file-backed RTSP publisher is not a dependency of this Phase B runner.

This finding is based on source and task-contract review only. No Phase B or MediaMTX runtime was started for this containment task. The source review does not qualify Phase B, approve integration, or satisfy its packaging, provenance, image-scan or runtime gates. The paused Phase B branch remains unchanged pending owner acceptance and the controlled integration step authorized by the task contract.
