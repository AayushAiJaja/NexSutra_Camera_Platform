#!/bin/sh
set -u

CAMERA_INDEX=${CAMERA_INDEX:-0}
VIDEO_SIZE=${VIDEO_SIZE:-1280x720}
FRAME_RATE=${FRAME_RATE:-30}
RTSP_URL=${RTSP_URL:-rtsp://127.0.0.1:8554/macbook-cam}

if [ "$(uname -s)" != Darwin ]; then
  echo 'This publisher uses macOS AVFoundation and must run on the Mac.' >&2
  exit 1
fi
if ! command -v ffmpeg >/dev/null 2>&1; then
  echo 'FFmpeg is required. Install it with: brew install ffmpeg' >&2
  exit 1
fi
if [ "${1:-}" = --list-devices ]; then
  ffmpeg -hide_banner -f avfoundation -list_devices true -i ''
  exit 0
fi
if ! curl -fsS --max-time 2 http://127.0.0.1:9997/v3/paths/list >/dev/null; then
  echo 'MediaMTX is unavailable. Start the lab first: sh scripts/start-lab.sh' >&2
  exit 1
fi

echo "Publishing Mac camera index ${CAMERA_INDEX} (${VIDEO_SIZE} at ${FRAME_RATE} fps) to ${RTSP_URL}."
echo 'macOS may ask you to grant camera access to Terminal or your terminal app.'
echo 'Press Ctrl-C to stop publishing.'

while :; do
  ffmpeg -hide_banner -loglevel warning -nostdin \
    -f avfoundation -framerate "$FRAME_RATE" -video_size "$VIDEO_SIZE" \
    -i "${CAMERA_INDEX}:none" -an \
    -c:v libx264 -profile:v baseline -pix_fmt yuv420p -preset veryfast \
    -tune zerolatency -bf 0 -g "$FRAME_RATE" -keyint_min "$FRAME_RATE" \
    -b:v 1800k -maxrate 2200k -bufsize 2200k -threads 2 \
    -f rtsp -rtsp_transport tcp "$RTSP_URL"
  result=$?
  echo "FFmpeg camera publisher stopped (exit ${result}); retrying in 3 seconds. Ctrl-C to quit." >&2
  sleep 3
done
