#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

if [ "$(uname -s)" != Darwin ]; then
  echo 'virtual-camera must run natively on macOS, not in Docker.' >&2
  exit 1
fi
if [ ! -f .env ]; then
  echo 'Create .env from .env.example, choose VIDEO_DEVICE, and replace the local ONVIF password.' >&2
  exit 1
fi
mkdir -p run logs
pidfile=run/virtual-camera.pid
if [ -f "$pidfile" ]; then
  oldpid=$(cat "$pidfile")
  if case "$oldpid" in ''|*[!0-9]*) false;; *) kill -0 "$oldpid" 2>/dev/null;; esac; then
    oldcmd=$(ps -p "$oldpid" -o command= 2>/dev/null || true)
    case "$oldcmd" in
      *"virtual_camera"*) echo "virtual-camera already running (pid $oldpid)"; exit 0;;
      *) rm -f "$pidfile";;
    esac
  else
    rm -f "$pidfile"
  fi
fi

nohup python3 -m virtual_camera >>logs/server.log 2>&1 </dev/null &
pid=$!
echo "$pid" > "$pidfile"
sleep 1
if ! kill -0 "$pid" 2>/dev/null; then
  rm -f "$pidfile"
  echo 'virtual-camera failed to start; inspect logs/server.log' >&2
  tail -30 logs/server.log >&2 || true
  exit 1
fi
echo "virtual-camera started (pid $pid); logs: logs/server.log and logs/capture.log"
echo 'Endpoint details are logged by the validated application configuration; credentials are never printed.'
