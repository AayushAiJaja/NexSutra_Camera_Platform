#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
if [ ! -f .env ]; then
  echo 'No .env found; set configuration before checking virtual-camera.' >&2
  exit 1
fi
status_url=${ONVIF_STATUS_URL:-$(python3 -c 'import os; from pathlib import Path; from virtual_camera.config import load_dotenv; e={}; load_dotenv(Path(".env"), e); print("http://127.0.0.1:{}/status".format(e.get("ONVIF_BIND", "0.0.0.0:8081").rsplit(":", 1)[-1]))')}
pidfile=run/virtual-camera.pid
if [ -f "$pidfile" ] && kill -0 "$(cat "$pidfile")" 2>/dev/null; then
  echo 'process: running'
else
  echo 'process: stopped'
fi
if command -v curl >/dev/null 2>&1 && curl -fsS --max-time 2 "$status_url" | python3 -m json.tool; then
  :
else
  echo "onvif: unavailable ($status_url)"
fi
