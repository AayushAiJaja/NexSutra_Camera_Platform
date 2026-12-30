#!/usr/bin/env bash
# Physical D-Link lab launcher. macOS Bash 3.2 and Linux Pi Bash.
set -euo pipefail
umask 077

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
CONFIG="${DLINK_DEMO_CONFIG:-$HOME/.config/nexsutra/dlink-demo.env}"
ACTION="${1:-}"

die() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "Missing command: $1"; }

case "$ACTION" in start|status|stop) ;; *) echo "Usage: $0 {start|status|stop}" >&2; exit 2 ;; esac
[[ -f "$CONFIG" ]] || die "Missing config: $CONFIG (see demo.env.example)"
# This is a trusted, private shell configuration file.
set -a
. "$CONFIG"
set +a
: "${DLINK_COMPOSE_FILE:=$SCRIPT_DIR/docker-compose.dlink-lab.yml}"
: "${DLINK_PROJECT:=nex-dlink-lab}"
: "${VIEWER_LISTEN_ADDR:=127.0.0.1:28090}"
: "${PI_GATEWAY_ID:=gw-dlink-1}"
: "${DEMO_STATE_DIR:=$HOME/.local/state/nexsutra/$DLINK_PROJECT}"
: "${PLATFORM_ADMIN_URL:=http://127.0.0.1:18444}"
: "${PLATFORM_CA_FILE:=}"
: "${EDGE_WHEP_BASE_URL:=https://${MAC_LAN_IP:-}:28443}"

[[ "$DEMO_STATE_DIR" == /* ]] || die "DEMO_STATE_DIR must be absolute"
[[ "$DLINK_PROJECT" =~ ^[a-z0-9][a-z0-9_-]*$ ]] || die "Invalid Compose project name"
[[ "$PI_GATEWAY_ID" =~ ^[A-Za-z0-9._-]+$ ]] || die "Invalid gateway ID"
[[ "$VIEWER_LISTEN_ADDR" =~ ^127\.0\.0\.1:[0-9]+$ ]] || die "Viewer must listen on 127.0.0.1"
[[ -f "$DLINK_COMPOSE_FILE" ]] || die "Physical lab Compose file missing: $DLINK_COMPOSE_FILE"
: "${DLINK_TLS_HOST_DIR:?Set DLINK_TLS_HOST_DIR in the private config}"
: "${CAMERA_GATEWAY_ADMIN_TOKEN:?Set CAMERA_GATEWAY_ADMIN_TOKEN in the private config}"
: "${PI_SSH:?Set PI_SSH in the private config}"
: "${PI_LAB_DIR:?Set PI_LAB_DIR to an absolute path on the Pi}"
: "${MAC_LAN_IP:?Set MAC_LAN_IP in the private config}"
[[ "$PI_SSH" =~ ^[A-Za-z0-9_][A-Za-z0-9_.@-]*$ ]] || die "Invalid SSH destination"
[[ "$PI_LAB_DIR" =~ ^/[A-Za-z0-9_./-]+$ && "$PI_LAB_DIR" != *..* ]] || die "Use a simple absolute Pi lab path"
[[ "$MAC_LAN_IP" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "Use the Mac's IPv4 LAN address"
need docker
need ssh
compose() { docker compose -p "$DLINK_PROJECT" -f "$DLINK_COMPOSE_FILE" "$@"; }

viewer_running() {
  local pid cmd
  [[ -f "$DEMO_STATE_DIR/viewer.pid" ]] || return 1
  pid="$(cat "$DEMO_STATE_DIR/viewer.pid")"
  [[ "$pid" =~ ^[0-9]+$ ]] || return 1
  kill -0 "$pid" 2>/dev/null || return 1
  cmd="$(ps -p "$pid" -o command= 2>/dev/null || true)"
  [[ "$cmd" == "$DEMO_STATE_DIR/gateway-viewer" || "$cmd" == "$DEMO_STATE_DIR/gateway-viewer "* ]]
}

pi_action() {
  # Arguments are restricted above to shell-safe characters.
  ssh -o BatchMode=yes -o ConnectTimeout=8 "$PI_SSH" \
    bash -s -- "$ACTION" "$PI_LAB_DIR" "$PI_GATEWAY_ID" "$MAC_LAN_IP" <<'REMOTE'
set -euo pipefail
umask 077
action="$1"; lab="$2"; gateway="$3"; lan="$4"
binary="$lab/legacy-gateway-arm64"
run="$lab/run/demo-launcher"
pidfile="$run/gateway.pid"
running() {
  local pid exe
  [[ -f "$pidfile" ]] || return 1
  pid="$(cat "$pidfile")"
  [[ "$pid" =~ ^[0-9]+$ ]] || return 1
  kill -0 "$pid" 2>/dev/null || return 1
  exe="$(readlink "/proc/$pid/exe" 2>/dev/null || true)"
  [[ "$exe" == "$(readlink -f "$binary")" ]]
}
case "$action" in
  status)
    if running; then echo "Pi gateway: running (launcher PID $(cat "$pidfile"))"; else echo "Pi gateway: no verified launcher process"; fi
    ;;
  stop)
    if running; then
      pid="$(cat "$pidfile")"
      kill "$pid"
      for i in {1..20}; do running || break; sleep 0.5; done
      if running; then echo "Pi gateway did not stop; inspect it manually" >&2; exit 1; fi
      rm -f "$pidfile"
      echo "Pi gateway stopped"
    else
      echo "Pi gateway: no verified launcher process to stop"
    fi
    ;;
  start)
    if running; then echo "Pi gateway already running"; exit 0; fi
    [[ -x "$binary" ]] || { echo "Missing executable: $binary" >&2; exit 1; }
    for f in policy/endpoint-policy.json certs/gw.crt certs/gw.key certs/internal-ca.crt; do
      [[ -r "$lab/$f" ]] || { echo "Missing Pi file: $lab/$f" >&2; exit 1; }
    done
    mkdir -p "$run" "$lab/state" "$lab/run"
    nohup "$binary" \
      -gateway-id "$gateway" -state-dir "$lab/state" -socket-dir "$lab/run" \
      -installer-group "$(id -gn)" -endpoint-policy-file "$lab/policy/endpoint-policy.json" \
      -allow-h264-high-passthrough \
      -whip-endpoint "whip-dlink-edge=https://$lan:28443" \
      -cloud-enroll-url "https://$lan:18443/gateway/v1/enroll" \
      -cloud-wss-url "wss://$lan:18443/gateway/v1/connect" \
      -mtls-cert "$lab/certs/gw.crt" -mtls-key "$lab/certs/gw.key" \
      -mtls-ca "$lab/certs/internal-ca.crt" >"$run/gateway.log" 2>&1 </dev/null &
    echo "$!" >"$pidfile"
    sleep 1
    running || { echo "Pi gateway failed; inspect $run/gateway.log" >&2; exit 1; }
    echo "Pi gateway process started; log: $run/gateway.log"
    ;;
esac
REMOTE
}

check_networks() {
  need python3
  # Inspect rendered configuration in memory. Never print it because it contains secrets.
  python3 - "$DLINK_PROJECT" "$DLINK_COMPOSE_FILE" <<'PY'
import ipaddress, json, subprocess, sys
project, file = sys.argv[1:]
def run(args):
    return subprocess.check_output(args, text=True, stderr=subprocess.PIPE)
try:
    config = json.loads(run(["docker","compose","-p",project,"-f",file,"config","--format","json"]))
    ids = run(["docker","network","ls","-q"]).split()
    existing = json.loads(run(["docker","network","inspect",*ids])) if ids else []
    conflicts = []
    for name, net in config.get("networks", {}).items():
        for entry in (net.get("ipam") or {}).get("config") or []:
            if not entry.get("subnet"): continue
            wanted = ipaddress.ip_network(entry["subnet"], strict=False)
            for other in existing:
                labels = other.get("Labels") or {}
                if labels.get("com.docker.compose.project") == project and labels.get("com.docker.compose.network") == name:
                    continue
                for pool in (other.get("IPAM") or {}).get("Config") or []:
                    if not pool.get("Subnet"): continue
                    occupied = ipaddress.ip_network(pool["Subnet"], strict=False)
                    if wanted.version == occupied.version and wanted.overlaps(occupied):
                        conflicts.append(f"{name} ({wanted}) overlaps {other['Name']} ({occupied})")
    if conflicts:
        print("\n".join(conflicts), file=sys.stderr)
        sys.exit(1)
except (subprocess.CalledProcessError, ValueError, KeyError) as exc:
    print("Could not validate Docker networks or Compose configuration; check Docker and required environment variables.", file=sys.stderr)
    sys.exit(1)
PY
}

case "$ACTION" in
  start)
    need go
    need curl
    need openssl
    docker info >/dev/null 2>&1 || die "Docker is not running"
    [[ -r "$DLINK_TLS_HOST_DIR/internal-ca.crt" ]] || die "Missing lab CA in TLS directory"
    openssl x509 -in "$DLINK_TLS_HOST_DIR/internal-ca.crt" -noout -checkend 0 >/dev/null 2>&1 || die "Lab CA is invalid or expired"
    check_networks
    # Check SSH before starting containers.
    ssh -o BatchMode=yes -o ConnectTimeout=8 "$PI_SSH" true || die "Cannot connect to Pi using SSH"
    mkdir -p "$DEMO_STATE_DIR"
    if ! viewer_running; then
      (cd "$ROOT" && go build -o "$DEMO_STATE_DIR/gateway-viewer" ./cmd/gateway-viewer)
    fi
    compose up -d --build
    pi_action
    if ! viewer_running; then
      VIEWER_LISTEN_ADDR="$VIEWER_LISTEN_ADDR" PLATFORM_ADMIN_URL="$PLATFORM_ADMIN_URL" \
      PLATFORM_ADMIN_TOKEN="$CAMERA_GATEWAY_ADMIN_TOKEN" PLATFORM_CA_FILE="$PLATFORM_CA_FILE" \
      EDGE_WHEP_BASE_URL="$EDGE_WHEP_BASE_URL" EDGE_CA_FILE="$DLINK_TLS_HOST_DIR/internal-ca.crt" \
        nohup "$DEMO_STATE_DIR/gateway-viewer" >"$DEMO_STATE_DIR/viewer.log" 2>&1 </dev/null &
      echo "$!" >"$DEMO_STATE_DIR/viewer.pid"
    fi
    for i in {1..20}; do
      if viewer_running && curl -fsS --max-time 2 "http://$VIEWER_LISTEN_ADDR/" >/dev/null 2>&1; then
        echo "Viewer available at http://$VIEWER_LISTEN_ADDR/"
        echo "Check gateway connection and click Start, then Watch in the viewer."
        echo "Viewer availability alone does not confirm camera playback."
        exit 0
      fi
      sleep 0.5
    done
    die "Viewer not ready; inspect $DEMO_STATE_DIR/viewer.log"
    ;;
  status)
    compose ps
    if viewer_running; then echo "Viewer: running at http://$VIEWER_LISTEN_ADDR/"; else echo "Viewer: stopped"; fi
    pi_action
    ;;
  stop)
    # Stop only processes started by this launcher. Preserve volumes and certificates.
    if viewer_running; then
      kill "$(cat "$DEMO_STATE_DIR/viewer.pid")"
      rm -f "$DEMO_STATE_DIR/viewer.pid"
    fi
    pi_result=0
    pi_action || pi_result=1
    compose stop
    [[ "$pi_result" == 0 ]] || die "Pi stop failed; inspect the Pi manually"
    echo "Demo containers stopped; volumes and certificates preserved."
    ;;
esac
