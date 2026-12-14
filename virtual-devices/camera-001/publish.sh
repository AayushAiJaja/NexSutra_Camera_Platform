#!/bin/sh
set -eu
: "${CAMERA_ID:=TM-CAM-0001}"
: "${RTSP_URL:=rtsp://mediamtx:8554/cam001}"
rtsp_url=$RTSP_URL
unset RTSP_URL
if ! printf '%s\n' "$rtsp_url" | /bin/sh "$(dirname "$0")/reject-rtsp-url-userinfo.sh"; then
  exit 2
fi
# H.264 baseline, no B frames, 1-second GOP: browser-compatible low-latency video.
# testsrc2 moves continuously; elapsed time verifies that the source is live.
exec env -i PATH="$PATH" ffmpeg -hide_banner -loglevel warning -nostdin \
  -re -f lavfi -i 'testsrc2=size=960x540:rate=15' \
  -vf "drawtext=fontfile=/usr/share/fonts/ttf-dejavu/DejaVuSans.ttf:text='TechMind Virtual Camera':x=24:y=24:fontsize=30:fontcolor=white:box=1:boxcolor=black@0.7,drawtext=fontfile=/usr/share/fonts/ttf-dejavu/DejaVuSans.ttf:text='${CAMERA_ID} | LIVE | %{pts\:hms}':x=24:y=66:fontsize=24:fontcolor=white:box=1:boxcolor=black@0.7" \
  -an -c:v libx264 -profile:v baseline -pix_fmt yuv420p -preset ultrafast \
  -tune zerolatency -bf 0 -g 15 -keyint_min 15 -sc_threshold 0 \
  -b:v 900k -maxrate 1100k -bufsize 1100k -threads 2 \
  -f rtsp -rtsp_transport tcp "$rtsp_url"
