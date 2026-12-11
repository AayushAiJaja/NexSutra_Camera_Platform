#!/bin/sh
set -u

if [ "$(uname -s)" != Darwin ]; then
  echo 'AVFoundation camera enumeration must run natively on macOS.' >&2
  exit 1
fi
if ! command -v ffmpeg >/dev/null 2>&1; then
  echo 'FFmpeg is required. Install it with: brew install ffmpeg' >&2
  exit 1
fi

echo 'Available AVFoundation devices (use a listed video index or exact name as VIDEO_DEVICE):'
ffmpeg -hide_banner -f avfoundation -list_devices true -i '' 2>&1 || true
