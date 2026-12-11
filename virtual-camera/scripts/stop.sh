#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
pidfile=run/virtual-camera.pid
if [ ! -f "$pidfile" ]; then
  echo 'virtual-camera is not running (no pid file).'
  exit 0
fi
pid=$(cat "$pidfile")
case "$pid" in ''|*[!0-9]*) echo 'Invalid PID file; remove run/virtual-camera.pid after checking processes.' >&2; exit 1;; esac
if ! kill -0 "$pid" 2>/dev/null; then
  rm -f "$pidfile"
  echo 'Removed stale virtual-camera PID file.'
  exit 0
fi
command=$(ps -p "$pid" -o command= 2>/dev/null || true)
case "$command" in *"virtual_camera"*) ;; *) echo 'PID does not appear to be virtual-camera; refusing to stop it.' >&2; exit 1;; esac
kill -TERM "$pid"
count=0
while kill -0 "$pid" 2>/dev/null && [ "$count" -lt 10 ]; do
  sleep 1
  count=$((count + 1))
done
if kill -0 "$pid" 2>/dev/null; then
  echo 'virtual-camera did not stop within 10 seconds; inspect logs before stopping manually.' >&2
  exit 1
fi
rm -f "$pidfile"
echo 'virtual-camera stopped.'
