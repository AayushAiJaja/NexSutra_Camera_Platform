#!/bin/sh
set -eu

rtsp_url=${RTSP_URL:-rtsp://mediamtx:8554/cam001}
unset RTSP_URL
if ! printf '%s\n' "$rtsp_url" | /bin/sh "$(dirname "$0")/reject-rtsp-url-userinfo.sh"; then
  exit 1
fi
env -i PATH="$PATH" ffprobe -v error -rtsp_transport tcp -i "$rtsp_url" \
  -select_streams v:0 -show_entries stream=codec_name -of csv=p=0 | grep -q h264
