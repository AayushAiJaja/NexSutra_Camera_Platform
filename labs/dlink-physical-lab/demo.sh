#!/usr/bin/env bash
# Physical D-Link DCS-8350LH lab launcher.
# Compatible with macOS Bash 3.2 and Linux Bash.
# Operator viewer only — does NOT validate subscriber login or authorization.
set -euo pipefail
umask 077

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
CONFIG="${DLINK_DEMO_CONFIG:-$HOME/.config/nexsutra/dlink-demo.env}"
OIDC_CONFIG="${DLINK_OIDC_CONFIG:-$HOME/.config/nexsutra/dlink-oidc.env}"
OIDC_COMPOSE_FILE="$SCRIPT_DIR/docker-compose.dlink-oidc.yml"
DEFAULT_TLS_DIR="${DLINK_PERSISTENT_TLS_DIR:-$HOME/.config/nexsutra/dlink-lab-tls}"
ACTION="${1:-}"

die() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }
warn() { printf 'WARN: %s\n' "$*" >&2; }
info() { printf '%s\n' "$*"; }
need() { command -v "$1" >/dev/null 2>&1 || die "Missing required command: $1"; }

usage() {
  cat >&2 <<EOF
Usage: $0 {setup|oidc-setup|start|status|stop|load-pin}

Commands:
  setup       One-time private configuration setup (outside repo, mode 0600).
              Discovers existing lab files/secrets when available and reuses them.
  oidc-setup  One-time private Authentik OIDC env setup (mode 0600, outside repo)
              for optional DLINK_OIDC=1 subscriber login testing at /subscriber.
  start       Preflight checks, start Mac Compose stack, Pi gateway, and viewer.
              Set DLINK_OIDC=1 to layer the isolated Authentik OIDC overlay.
  status      Report separate readiness for backend, gateway, stream, and viewer.
  stop        Stop only launcher-owned processes and this project's containers.
              Preserves database volumes and certificates.
  load-pin    Interactively load the camera PIN into the Pi gateway's in-memory
              CredentialVault via restricted Unix IPC (never saved to disk).
EOF
  exit 2
}

case "$ACTION" in setup|oidc-setup|start|status|stop|load-pin) ;; *) usage ;; esac

# Extract host/IP from user@host or host.
ssh_host() {
  local dest="$1"
  if [[ "$dest" == *@* ]]; then
    printf '%s\n' "${dest#*@}"
  else
    printf '%s\n' "$dest"
  fi
}

detect_mac_lan_ip() {
  local target="${1:-}" iface="" ip=""
  if [[ -n "$target" ]]; then
    if command -v route >/dev/null 2>&1 && command -v ipconfig >/dev/null 2>&1; then
      iface="$(route -n get "$target" 2>/dev/null | awk '/interface:/{print $2; exit}' || true)"
      if [[ -n "$iface" ]]; then
        ip="$(ipconfig getifaddr "$iface" 2>/dev/null || true)"
      fi
    elif command -v ip >/dev/null 2>&1; then
      ip="$(ip route get "$target" 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src"){print $(i+1); exit}}' || true)"
    fi
  fi
  if [[ -z "$ip" ]] && command -v ipconfig >/dev/null 2>&1; then
    for iface in en0 en1; do
      ip="$(ipconfig getifaddr "$iface" 2>/dev/null || true)"
      [[ -n "$ip" ]] && break
    done
  fi
  printf '%s\n' "$ip"
}

read_env_value() {
  local file="$1" key="$2" val=""
  [[ -f "$file" ]] || return 1
  val="$(awk -F= -v k="$key" '$1==k {sub(/^[^=]*=/, ""); gsub(/^["'\'']|["'\'']$/, ""); print; exit}' "$file")"
  [[ -n "$val" ]] || return 1
  printf '%s\n' "$val"
}

rand_hex() {
  openssl rand -hex "$1"
}

validate_cert_file() {
  local cert="$1" label="$2" expect_ip="${3:-}" expect_dns="${4:-}"
  [[ -r "$cert" ]] || die "Missing certificate: $cert ($label). Run '$0 setup' or restore the lab TLS directory."
  openssl x509 -in "$cert" -noout >/dev/null 2>&1 || die "Invalid X.509 certificate: $cert ($label)."
  openssl x509 -in "$cert" -noout -checkend 0 >/dev/null 2>&1 || die "Expired certificate: $cert ($label). Coordinate reprovisioning with the Pi gateway before replacing CA or gateway cert."
  if [[ -n "$expect_ip" ]]; then
    local sans
    sans="$(openssl x509 -in "$cert" -noout -ext subjectAltName 2>/dev/null || true)"
    if [[ "$sans" != *"IP Address:${expect_ip}"* ]]; then
      die "Certificate $cert ($label) is missing required IP SAN ${expect_ip}. Re-issue the leaf cert with SAN IP:${expect_ip} (do NOT silently replace the CA)."
    fi
  fi
  if [[ -n "$expect_dns" ]]; then
    local sans
    sans="$(openssl x509 -in "$cert" -noout -ext subjectAltName 2>/dev/null || true)"
    if [[ "$sans" != *"DNS:${expect_dns}"* ]]; then
      die "Certificate $cert ($label) is missing required DNS SAN ${expect_dns}."
    fi
  fi
}

validate_tls_bundle() {
  local dir="$1" lan_ip="$2"
  need openssl
  [[ -d "$dir" ]] || die "Missing TLS directory: $dir. Run '$0 setup' or set DLINK_TLS_HOST_DIR."
  local ca="$dir/internal-ca.crt"
  validate_cert_file "$ca" "internal CA"
  validate_cert_file "$dir/platform-server.crt" "platform server" "$lan_ip" "dlink-camera-platform"
  validate_cert_file "$dir/mediamtx-sidecar.crt" "MediaMTX sidecar" "" "dlink-mediamtx"
  validate_cert_file "$dir/edge-proxy.crt" "edge proxy" "$lan_ip"
  validate_cert_file "$dir/adm.crt" "admin client"

  local f
  for f in platform-server.key mediamtx-sidecar.key edge-proxy.key adm.key; do
    [[ -r "$dir/$f" ]] || die "Missing private key: $dir/$f. Restore the existing lab TLS directory; never commit private keys."
  done
  for f in platform-server.crt mediamtx-sidecar.crt edge-proxy.crt adm.crt; do
    openssl verify -CAfile "$ca" "$dir/$f" >/dev/null 2>&1 || die "Certificate $dir/$f does not verify against $ca."
  done
  if [[ -r "$dir/gw.crt" ]]; then
    validate_cert_file "$dir/gw.crt" "gateway client"
    openssl verify -CAfile "$ca" "$dir/gw.crt" >/dev/null 2>&1 || die "Gateway cert $dir/gw.crt does not verify against $ca. Reprovision gateway cert with matching CA on both Mac and Pi."
  fi
}

load_config() {
  [[ -f "$CONFIG" ]] || die "Missing private config: $CONFIG. Run '$0 setup' first (or copy demo.env.example)."
  # shellcheck disable=SC1090
  set -a
  . "$CONFIG"
  set +a

  : "${DLINK_COMPOSE_FILE:=$SCRIPT_DIR/docker-compose.dlink-lab.yml}"
  : "${DLINK_PROJECT:=nex-dlink-lab}"
  : "${VIEWER_LISTEN_ADDR:=127.0.0.1:28090}"
  : "${PI_GATEWAY_ID:=gw-dlink-1}"
  : "${DEMO_STATE_DIR:=$HOME/.local/state/nexsutra/$DLINK_PROJECT}"
  : "${PLATFORM_ADMIN_URL:=http://127.0.0.1:18444}"
  : "${PLATFORM_HEALTH_URL:=http://127.0.0.1:28080/readyz}"
  : "${PLATFORM_CA_FILE:=}"
  : "${PI_SSH:=}"
  : "${PI_LAB_DIR:=}"
  : "${MAC_LAN_IP:=}"
  : "${DLINK_TLS_HOST_DIR:=}"
  : "${EDGE_WHEP_BASE_URL:=}"

  if [[ -z "$MAC_LAN_IP" && -n "$PI_SSH" ]]; then
    MAC_LAN_IP="$(detect_mac_lan_ip "$(ssh_host "$PI_SSH")")"
  fi
  if [[ -z "$EDGE_WHEP_BASE_URL" && -n "$MAC_LAN_IP" ]]; then
    EDGE_WHEP_BASE_URL="https://${MAC_LAN_IP}:28443"
  fi
}

validate_config() {
  [[ "$DEMO_STATE_DIR" == /* ]] || die "DEMO_STATE_DIR must be an absolute path"
  [[ "$DLINK_PROJECT" =~ ^[a-z0-9][a-z0-9_-]*$ ]] || die "Invalid DLINK_PROJECT: $DLINK_PROJECT"
  [[ "$PI_GATEWAY_ID" =~ ^[A-Za-z0-9._-]+$ ]] || die "Invalid PI_GATEWAY_ID: $PI_GATEWAY_ID"
  [[ "$VIEWER_LISTEN_ADDR" =~ ^127\.0\.0\.1:[0-9]+$ ]] || die "VIEWER_LISTEN_ADDR must bind to 127.0.0.1:<port>"
  [[ -f "$DLINK_COMPOSE_FILE" ]] || die "Compose file missing: $DLINK_COMPOSE_FILE"
  [[ -n "${DLINK_TLS_HOST_DIR:-}" ]] || die "DLINK_TLS_HOST_DIR is not set in $CONFIG. Run '$0 setup'."
  [[ -n "${MAC_LAN_IP:-}" ]] || die "MAC_LAN_IP could not be detected. Set MAC_LAN_IP in $CONFIG."
  [[ "$MAC_LAN_IP" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "MAC_LAN_IP must be an IPv4 address: $MAC_LAN_IP"
  [[ -n "${PI_SSH:-}" ]] || die "PI_SSH is not set in $CONFIG (e.g. rbasnet@192.168.100.59)."
  [[ "$PI_SSH" =~ ^[A-Za-z0-9_][A-Za-z0-9_.@-]*$ ]] || die "Invalid PI_SSH destination"
  [[ -n "${PI_LAB_DIR:-}" ]] || die "PI_LAB_DIR is not set in $CONFIG."
  [[ "$PI_LAB_DIR" =~ ^/[A-Za-z0-9_./-]+$ && "$PI_LAB_DIR" != *..* ]] || die "PI_LAB_DIR must be a clean absolute path"

  local missing=""
  local var
  for var in DLINK_POSTGRES_PASSWORD CAMERA_GATEWAY_ADMIN_TOKEN CAMERA_DEVICE_OPERATOR_TOKEN CAMERA_GATEWAY_MEDIA_AUTH_SECRET CAMERA_GATEWAY_MEDIAMTX_API_USER CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD; do
    if [[ -z "${!var:-}" ]]; then
      missing="${missing:+$missing, }$var"
    fi
  done
  [[ -z "$missing" ]] || die "Missing required credential variable(s) in $CONFIG: $missing. Run '$0 setup' to restore from an existing lab or initialize a new one."
}

do_oidc_setup() {
  need openssl
  local cfg_dir
  cfg_dir="$(dirname "$OIDC_CONFIG")"
  mkdir -p -m 0700 "$cfg_dir"
  if [[ -f "$OIDC_CONFIG" && "${DLINK_FORCE_SETUP:-0}" != "1" ]]; then
    info "Private OIDC config already exists at $OIDC_CONFIG (preserving existing values; set DLINK_FORCE_SETUP=1 to rewrite)."
    return 0
  fi
  local issuer="${DLINK_OIDC_ISSUER:-http://127.0.0.1:29000/application/o/dlink-lab/}"
  local principals_json
  principals_json='[{"issuer":"'"$issuer"'","subject":"dlink-sub-owner","principal_id":"dlink-sub-owner","tenant_id":"tenant-dlink-lab"},{"issuer":"'"$issuer"'","subject":"dlink-sub-denied","principal_id":"dlink-sub-denied","tenant_id":"tenant-dlink-lab"}]'
  cat > "$OIDC_CONFIG" <<EOF
# Private NexSutra D-Link OIDC overlay config (mode 0600 — NEVER commit).
DLINK_AUTHENTIK_DATABASE_PASSWORD=$(rand_hex 24)
DLINK_AUTHENTIK_SECRET_KEY=$(rand_hex 32)
DLINK_AUTHENTIK_BOOTSTRAP_PASSWORD=$(rand_hex 18)
DLINK_AUTHENTIK_BOOTSTRAP_TOKEN=$(rand_hex 24)
DLINK_OIDC_CLIENT_SECRET=$(rand_hex 24)
DLINK_BFF_SESSION_ENCRYPTION_KEY=$(openssl rand -base64 32)
DLINK_MEDIAMTX_AUTH_CALLBACK_SECRET=$(rand_hex 24)
DLINK_MEDIAMTX_API_USERNAME=dlink-oidc-api
DLINK_MEDIAMTX_API_PASSWORD=$(rand_hex 24)
DLINK_MEDIAMTX_PUBLISHER_USERNAME=dlink-oidc-pub
DLINK_MEDIAMTX_PUBLISHER_PASSWORD=$(rand_hex 24)
DLINK_DEVICE_ADMIN_TOKEN=$(rand_hex 24)
DLINK_AUTH_PRINCIPALS_JSON='$principals_json'
EOF
  chmod 0600 "$OIDC_CONFIG"
  info "Wrote private OIDC config: $OIDC_CONFIG (mode 0600)"
  info "Next: run 'DLINK_OIDC=1 $0 start', then set passwords for dlink-sub-owner and dlink-sub-denied in http://127.0.0.1:29000/"
}

compose() {
  local extra_files=""
  local extra_env=""
  if [[ "${DLINK_OIDC:-0}" == "1" ]]; then
    [[ -r "$OIDC_CONFIG" ]] || die "Missing OIDC config: $OIDC_CONFIG. Run '$0 oidc-setup' first."
    [[ -r "$OIDC_COMPOSE_FILE" ]] || die "Missing OIDC Compose overlay: $OIDC_COMPOSE_FILE."
    extra_files="1"
    extra_env="$OIDC_CONFIG"
  fi
  if docker compose version >/dev/null 2>&1; then
    if [[ -n "$extra_files" ]]; then
      docker compose -p "$DLINK_PROJECT" --env-file "$CONFIG" --env-file "$extra_env" -f "$DLINK_COMPOSE_FILE" -f "$OIDC_COMPOSE_FILE" "$@"
    else
      docker compose -p "$DLINK_PROJECT" -f "$DLINK_COMPOSE_FILE" "$@"
    fi
  else
    if [[ -n "$extra_files" ]]; then
      docker-compose -p "$DLINK_PROJECT" --env-file "$CONFIG" --env-file "$extra_env" -f "$DLINK_COMPOSE_FILE" -f "$OIDC_COMPOSE_FILE" "$@"
    else
      docker-compose -p "$DLINK_PROJECT" -f "$DLINK_COMPOSE_FILE" "$@"
    fi
  fi
}

viewer_running() {
  local pid cmd
  [[ -f "$DEMO_STATE_DIR/viewer.pid" ]] || return 1
  pid="$(cat "$DEMO_STATE_DIR/viewer.pid")"
  [[ "$pid" =~ ^[0-9]+$ ]] || return 1
  kill -0 "$pid" 2>/dev/null || return 1
  cmd="$(ps -p "$pid" -o command= 2>/dev/null || true)"
  [[ "$cmd" == "$DEMO_STATE_DIR/gateway-viewer" || "$cmd" == "$DEMO_STATE_DIR/gateway-viewer "* ]]
}

subscriber_viewer_running() {
  local pid cmd
  [[ -f "$DEMO_STATE_DIR/subscriber-viewer.pid" ]] || return 1
  pid="$(cat "$DEMO_STATE_DIR/subscriber-viewer.pid")"
  [[ "$pid" =~ ^[0-9]+$ ]] || return 1
  kill -0 "$pid" 2>/dev/null || return 1
  cmd="$(ps -p "$pid" -o command= 2>/dev/null || true)"
  [[ "$cmd" == "$DEMO_STATE_DIR/gateway-viewer" || "$cmd" == "$DEMO_STATE_DIR/gateway-viewer "* ]]
}

check_networks() {
  need python3
  python3 - "$DLINK_PROJECT" "$DLINK_COMPOSE_FILE" <<'PY'
import ipaddress, json, subprocess, sys
project, file = sys.argv[1:]
def run(args):
    return subprocess.check_output(args, text=True, stderr=subprocess.PIPE)
def compose_config():
    for cmd in (["docker", "compose"], ["docker-compose"]):
        try:
            return run(cmd + ["-p", project, "-f", file, "config", "--format", "json"])
        except (subprocess.CalledProcessError, FileNotFoundError):
            continue
    raise RuntimeError("Could not render Compose configuration")
try:
    config = json.loads(compose_config())
    ids = run(["docker", "network", "ls", "-q"]).split()
    existing = json.loads(run(["docker", "network", "inspect", *ids])) if ids else []
    conflicts = []
    for name, net in (config.get("networks") or {}).items():
        for entry in (net.get("ipam") or {}).get("config") or []:
            subnet = entry.get("subnet")
            if not subnet:
                continue
            wanted = ipaddress.ip_network(subnet, strict=False)
            for other in existing:
                labels = other.get("Labels") or {}
                if labels.get("com.docker.compose.project") == project and labels.get("com.docker.compose.network") == name:
                    continue
                for pool in (other.get("IPAM") or {}).get("Config") or []:
                    occ = pool.get("Subnet")
                    if not occ:
                        continue
                    occupied = ipaddress.ip_network(occ, strict=False)
                    if wanted.version == occupied.version and wanted.overlaps(occupied):
                        conflicts.append(
                            f"Network '{name}' ({wanted}) overlaps existing Docker network '{other['Name']}' ({occupied}). "
                            f"To reuse that deployment, set DLINK_PROJECT to its project name in your private config."
                        )
    if conflicts:
        print("\n".join(conflicts), file=sys.stderr)
        sys.exit(1)
except (subprocess.CalledProcessError, ValueError, KeyError, RuntimeError) as exc:
    print(f"ERROR: Could not validate Docker networks or Compose configuration: {exc}", file=sys.stderr)
    sys.exit(1)
PY
}

ssh_run() {
  ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=8 "$PI_SSH" "$@"
}

pi_action() {
  ssh_run bash -s -- "$ACTION" "$PI_LAB_DIR" "$PI_GATEWAY_ID" "$MAC_LAN_IP" <<'REMOTE'
set -euo pipefail
umask 077
action="$1"; lab="$2"; gateway="$3"; lan="$4"
binary="$lab/legacy-gateway-arm64"
run="$lab/run/demo-launcher"
pidfile="$run/gateway.pid"
legacy_pidfile="$lab/run/gateway.pid"

matches_binary() {
  local pid="$1" exe="" target="" argv0=""
  [[ "$pid" =~ ^[0-9]+$ ]] || return 1
  kill -0 "$pid" 2>/dev/null || return 1
  target="$(readlink -f "$binary" 2>/dev/null || echo "$binary")"
  exe="$(readlink "/proc/$pid/exe" 2>/dev/null || true)"
  if [[ -n "$exe" ]]; then
    [[ "$exe" == "$target" ]]
    return
  fi
  # Hardened binaries with PR_SET_DUMPABLE=0 restrict /proc/<pid>/exe; fall back to exact argv[0].
  if [[ -r "/proc/$pid/cmdline" ]]; then
    IFS= read -r -d '' argv0 < "/proc/$pid/cmdline" || true
    [[ -n "$argv0" ]] && [[ "$(readlink -f "$argv0" 2>/dev/null || echo "$argv0")" == "$target" ]]
    return
  fi
  return 1
}

running() {
  [[ -f "$pidfile" ]] && matches_binary "$(cat "$pidfile")"
}

legacy_running() {
  [[ -f "$legacy_pidfile" ]] && matches_binary "$(cat "$legacy_pidfile")"
}

case "$action" in
  status)
    if running; then
      echo "Pi gateway: RUNNING (launcher PID $(cat "$pidfile"))"
    elif legacy_running; then
      echo "Pi gateway: RUNNING (existing PID $(cat "$legacy_pidfile"))"
    else
      echo "Pi gateway: STOPPED"
    fi
    ;;
  load-pin)
    load_config
    validate_config
    need ssh
    local_source_id="${PI_LOCAL_SOURCE_ID:-src-dlink-1}"
    camera_user="${CAMERA_USERNAME:-admin}"
    sock_path="${PI_LAB_DIR}/run/control.sock"
    info "Loading camera PIN into in-memory CredentialVault on $PI_SSH ($local_source_id)..."
    ssh -t -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=8 "$PI_SSH" \
      python3 -c "'import getpass,json,os,socket,sys; sock,src,user=sys.argv[1:4]; pin=getpass.getpass(\"D-Link camera PIN (\"+user+\"): \"); payload=json.dumps({\"operation\":\"start_local_source\",\"local_source_id\":src,\"principal\":f\"uid:{os.getuid()}\",\"operator_scope\":\"op:start_local_source\",\"endpoint_scope\":f\"ep:{src}\",\"username\":user,\"password\":pin})+\"\\n\"; s=socket.socket(socket.AF_UNIX,socket.SOCK_STREAM); s.connect(sock); s.sendall(payload.encode()); s.shutdown(socket.SHUT_WR); resp=s.recv(4096).decode(); s.close(); print(resp.strip()); sys.exit(0 if json.loads(resp).get(\"ok\") else 1)'" \
      "$(printf '%q' "$sock_path")" "$(printf '%q' "$local_source_id")" "$(printf '%q' "$camera_user")"
    ;;
  stop)
    if running; then
      pid="$(cat "$pidfile")"
      kill "$pid"
      for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
        running || break
        sleep 0.5
      done
      if running; then echo "Pi gateway (PID $pid) did not stop within 10s; inspect manually" >&2; exit 1; fi
      rm -f "$pidfile"
      echo "Pi gateway stopped (PID $pid)"
    else
      if [[ -f "$pidfile" ]]; then
        stale_pid="$(cat "$pidfile" 2>/dev/null || true)"
        if [[ "$stale_pid" =~ ^[0-9]+$ ]] && ! kill -0 "$stale_pid" 2>/dev/null; then
          rm -f "$pidfile"
        fi
      fi
      echo "Pi gateway: no launcher-owned process to stop (existing/manual processes preserved)"
    fi
    ;;
  oidc-setup)
    do_oidc_setup
    ;;
  start)
    if running; then
      echo "Pi gateway: already running (launcher PID $(cat "$pidfile"))"
      exit 0
    fi
    if legacy_running; then
      echo "Pi gateway: already running (existing PID $(cat "$legacy_pidfile")) — not starting duplicate"
      exit 0
    fi
    # Guard against any untracked duplicate instance of the same binary.
    for p in $(pgrep -f "$binary" 2>/dev/null || true); do
      if matches_binary "$p"; then
        echo "ERROR: another legacy-gateway-arm64 process is already running (PID $p). Stop it manually before starting." >&2
        exit 1
      fi
    done
    [[ -x "$binary" ]] || { echo "ERROR: Missing executable: $binary" >&2; exit 1; }
    for f in policy/endpoint-policy.json certs/gw.crt certs/gw.key certs/internal-ca.crt; do
      [[ -r "$lab/$f" ]] || { echo "ERROR: Missing Pi file: $lab/$f" >&2; exit 1; }
    done
    mkdir -p "$run" "$lab/state" "$lab/run"
    chmod 750 "$lab/run"
    nohup "$binary" \
      -gateway-id "$gateway" -state-dir "$lab/state" -socket-dir "$lab/run" \
      -installer-group "$(id -gn)" -endpoint-policy-file "$lab/policy/endpoint-policy.json" \
      -allow-h264-high-passthrough \
      -whip-endpoint "whip-dlink-edge=https://$lan:28443" \
      -whip-ca "$lab/certs/internal-ca.crt" \
      -cloud-enroll-url "https://$lan:18443/gateway/v1/enroll" \
      -cloud-wss-url "wss://$lan:18443/gateway/v1/connect" \
      -mtls-cert "$lab/certs/gw.crt" -mtls-key "$lab/certs/gw.key" \
      -mtls-ca "$lab/certs/internal-ca.crt" >"$run/gateway.log" 2>&1 </dev/null &
    echo "$!" >"$pidfile"
    sleep 2
    running || { echo "ERROR: Pi gateway failed; inspect $run/gateway.log" >&2; exit 1; }
    echo "Pi gateway: STARTED (PID $(cat "$pidfile"), log: $run/gateway.log)"
    ;;
esac
REMOTE
}

do_setup() {
  need openssl
  local cfg_dir
  cfg_dir="$(dirname "$CONFIG")"
  mkdir -p -m 0700 "$cfg_dir"

  local discovered_run="" discovered_tls="" discovered_env=""
  if [[ -f /tmp/nex-dlink-active-run-id ]]; then
    discovered_run="$(cat /tmp/nex-dlink-active-run-id 2>/dev/null || true)"
  fi
  if [[ -f /tmp/nex-dlink-active-tls-dir ]]; then
    discovered_tls="$(cat /tmp/nex-dlink-active-tls-dir 2>/dev/null || true)"
    if [[ -n "$discovered_tls" && -f "$discovered_tls/run.env" ]]; then
      discovered_env="$discovered_tls/run.env"
    fi
  fi

  local project="${DLINK_PROJECT:-}"
  if [[ -z "$project" ]]; then
    if [[ -n "$discovered_run" ]]; then
      project="nex-${discovered_run}"
    else
      project="nex-dlink-lab"
    fi
  fi

  local pi_ssh="${PI_SSH:-rbasnet@192.168.100.59}"
  local mac_ip="${MAC_LAN_IP:-$(detect_mac_lan_ip "$(ssh_host "$pi_ssh")")}"
  [[ -n "$mac_ip" ]] || die "Could not detect MAC_LAN_IP automatically. Re-run with MAC_LAN_IP=<ip> $0 setup"

  local pi_lab_dir="${PI_LAB_DIR:-}"
  if [[ -z "$pi_lab_dir" ]]; then
    local pi_user="${pi_ssh%%@*}"
    if [[ -n "$discovered_run" ]]; then
      pi_lab_dir="/home/${pi_user}/nexsutra-dlink-lab/${discovered_run}"
    else
      pi_lab_dir="/home/${pi_user}/nexsutra-dlink-lab"
    fi
  fi

  local tls_dir="${DLINK_TLS_HOST_DIR:-$DEFAULT_TLS_DIR}"
  mkdir -p -m 0700 "$tls_dir"

  # Reuse existing ephemeral TLS bundle by copying into persistent private dir ONLY if destination has no CA yet.
  if [[ ! -f "$tls_dir/internal-ca.crt" && -n "$discovered_tls" && -f "$discovered_tls/internal-ca.crt" ]]; then
    info "Copying existing lab TLS bundle from ephemeral directory into persistent $tls_dir (mode 0700/0600)..."
    local f
    for f in internal-ca.crt internal-ca.key platform-server.crt platform-server.key mediamtx-sidecar.crt mediamtx-sidecar.key edge-proxy.crt edge-proxy.key adm.crt adm.key gw.crt gw.key; do
      if [[ -f "$discovered_tls/$f" ]]; then
        cp -p "$discovered_tls/$f" "$tls_dir/$f"
        case "$f" in
          *.key) chmod 0600 "$tls_dir/$f" ;;
          *) chmod 0644 "$tls_dir/$f" ;;
        esac
      fi
    done
  fi

  # Reuse existing secrets if present in config or discovered run.env; generate random ONLY when absent.
  local pg_pass="" adm_tok="" op_tok="" auth_sec="" mtx_user="" mtx_pass=""
  pg_pass="${DLINK_POSTGRES_PASSWORD:-$(read_env_value "$CONFIG" DLINK_POSTGRES_PASSWORD || read_env_value "${discovered_env:-/nonexistent}" DLINK_POSTGRES_PASSWORD || true)}"
  adm_tok="${CAMERA_GATEWAY_ADMIN_TOKEN:-$(read_env_value "$CONFIG" CAMERA_GATEWAY_ADMIN_TOKEN || read_env_value "${discovered_env:-/nonexistent}" CAMERA_GATEWAY_ADMIN_TOKEN || true)}"
  op_tok="${CAMERA_DEVICE_OPERATOR_TOKEN:-$(read_env_value "$CONFIG" CAMERA_DEVICE_OPERATOR_TOKEN || read_env_value "${discovered_env:-/nonexistent}" CAMERA_DEVICE_OPERATOR_TOKEN || true)}"
  auth_sec="${CAMERA_GATEWAY_MEDIA_AUTH_SECRET:-$(read_env_value "$CONFIG" CAMERA_GATEWAY_MEDIA_AUTH_SECRET || read_env_value "${discovered_env:-/nonexistent}" CAMERA_GATEWAY_MEDIA_AUTH_SECRET || true)}"
  mtx_user="${CAMERA_GATEWAY_MEDIAMTX_API_USER:-$(read_env_value "$CONFIG" CAMERA_GATEWAY_MEDIAMTX_API_USER || read_env_value "${discovered_env:-/nonexistent}" CAMERA_GATEWAY_MEDIAMTX_API_USER || true)}"
  mtx_pass="${CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD:-$(read_env_value "$CONFIG" CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD || read_env_value "${discovered_env:-/nonexistent}" CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD || true)}"

  local generated=0
  [[ -n "$pg_pass" ]] || { pg_pass="$(rand_hex 24)"; generated=1; }
  [[ -n "$adm_tok" ]] || { adm_tok="$(rand_hex 32)"; generated=1; }
  [[ -n "$op_tok" ]] || { op_tok="$(rand_hex 32)"; generated=1; }
  [[ -n "$auth_sec" ]] || { auth_sec="$(rand_hex 32)"; generated=1; }
  [[ -n "$mtx_user" ]] || { mtx_user="mtx-dlink-lab"; generated=1; }
  [[ -n "$mtx_pass" ]] || { mtx_pass="$(rand_hex 24)"; generated=1; }

  if [[ -f "$CONFIG" && "${DLINK_FORCE_SETUP:-0}" != "1" ]]; then
    info "Private config already exists at $CONFIG (preserving existing values; set DLINK_FORCE_SETUP=1 to rewrite)."
  else
    cat > "$CONFIG" <<EOF
# Private NexSutra D-Link physical demo config (mode 0600 — NEVER commit).
DLINK_PROJECT=$project
DLINK_COMPOSE_FILE=$SCRIPT_DIR/docker-compose.dlink-lab.yml
DLINK_TLS_HOST_DIR=$tls_dir
MAC_LAN_IP=$mac_ip
PI_SSH=$pi_ssh
PI_LAB_DIR=$pi_lab_dir
PI_GATEWAY_ID=${PI_GATEWAY_ID:-gw-dlink-1}
VIEWER_LISTEN_ADDR=${VIEWER_LISTEN_ADDR:-127.0.0.1:28090}
PLATFORM_ADMIN_URL=${PLATFORM_ADMIN_URL:-http://127.0.0.1:18444}
PLATFORM_HEALTH_URL=${PLATFORM_HEALTH_URL:-http://127.0.0.1:28080/readyz}
EDGE_WHEP_BASE_URL=https://${mac_ip}:28443
DLINK_POSTGRES_PASSWORD=$pg_pass
CAMERA_GATEWAY_ADMIN_TOKEN=$adm_tok
CAMERA_DEVICE_OPERATOR_TOKEN=$op_tok
CAMERA_GATEWAY_MEDIA_AUTH_SECRET=$auth_sec
CAMERA_GATEWAY_MEDIAMTX_API_USER=$mtx_user
CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD=$mtx_pass
EOF
    chmod 0600 "$CONFIG"
    info "Wrote private config: $CONFIG (mode 0600)"
  fi

  if [[ "$generated" == "1" ]]; then
    warn "Generated one or more new random secrets because no existing values were found. If resuming an existing deployment/DB volume, restore the original values instead."
  fi
  if [[ -f "$tls_dir/internal-ca.crt" ]]; then
    validate_tls_bundle "$tls_dir" "$mac_ip"
    info "TLS bundle verified in $tls_dir (CA, server SANs, admin cert, and gateway cert OK)."
  else
    warn "No existing TLS bundle found in $tls_dir. Follow README.md Step 1 to generate isolated lab certs and coordinate gw.crt with the Pi."
  fi
  info "Setup complete: project=$project mac_ip=$mac_ip pi=$pi_ssh tls_dir=$tls_dir"
  info "Run: $0 start"
}

report_readiness() {
  local backend_ok="FAIL" viewer_ok="STOPPED" stream_state="UNKNOWN"
  if curl -fsS --max-time 2 "$PLATFORM_HEALTH_URL" >/dev/null 2>&1; then
    backend_ok="READY ($PLATFORM_HEALTH_URL)"
  fi
  if viewer_running && curl -fsS --max-time 2 "http://$VIEWER_LISTEN_ADDR/" >/dev/null 2>&1; then
    viewer_ok="READY (http://$VIEWER_LISTEN_ADDR/)"
  fi
  if [[ "$backend_ok" == READY* ]]; then
    stream_state="NOT_VERIFIED_AUTOMATICALLY (click Start then Watch in gateway-viewer; HTTP 200 on viewer does NOT confirm playback)"
  fi
  info "=== Readiness ==="
  info "Backend:            $backend_ok"
  pi_action || info "Pi gateway:         UNREACHABLE (check SSH and host keys for $PI_SSH)"
  info "Stream publication: $stream_state"
  info "Operator viewer:    $viewer_ok"
  info "Camera IDs:         gateway=$PI_GATEWAY_ID child=child-dlink-1 profile=main stream=st-dlink-1"
  info "Note:               Operator viewer only — subscriber Web UI login/auth is NOT validated here."
}

case "$ACTION" in
  setup)
    do_setup
    ;;
  oidc-setup)
    do_oidc_setup
    ;;
  start)
    load_config
    validate_config
    need docker
    need go
    need curl
    need ssh
    docker info >/dev/null 2>&1 || die "Docker is not running. Start Docker Desktop and retry."
    validate_tls_bundle "$DLINK_TLS_HOST_DIR" "$MAC_LAN_IP"
    check_networks
    ssh_run true || die "Cannot connect to Pi via SSH with verified host keys ($PI_SSH). Check SSH key/agent and known_hosts."

    mkdir -p -m 0700 "$DEMO_STATE_DIR"
    if ! viewer_running && ! subscriber_viewer_running; then
      (cd "$ROOT" && go build -o "$DEMO_STATE_DIR/gateway-viewer" ./cmd/gateway-viewer)
    fi

    if [[ "${DLINK_BUILD:-0}" == "1" ]]; then
      compose up -d --build
    else
      compose up -d
    fi

    info "Waiting for backend readiness ($PLATFORM_HEALTH_URL)..."
    backend_ready=0
    for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30; do
      if curl -fsS --max-time 2 "$PLATFORM_HEALTH_URL" >/dev/null 2>&1; then
        backend_ready=1
        break
      fi
      sleep 1
    done
    [[ "$backend_ready" == "1" ]] || die "Backend did not become ready at $PLATFORM_HEALTH_URL. Check: docker logs ${DLINK_PROJECT}-dlink-camera-platform-1"

    pi_action

    if ! viewer_running; then
      VIEWER_LISTEN_ADDR="$VIEWER_LISTEN_ADDR" PLATFORM_ADMIN_URL="$PLATFORM_ADMIN_URL" \
      PLATFORM_ADMIN_TOKEN="$CAMERA_GATEWAY_ADMIN_TOKEN" PLATFORM_CA_FILE="$PLATFORM_CA_FILE" \
      PLATFORM_BFF_URL="${PLATFORM_BFF_URL:-http://127.0.0.1:28080}" \
      EDGE_WHEP_BASE_URL="$EDGE_WHEP_BASE_URL" EDGE_CA_FILE="$DLINK_TLS_HOST_DIR/internal-ca.crt" \
        nohup "$DEMO_STATE_DIR/gateway-viewer" >"$DEMO_STATE_DIR/viewer.log" 2>&1 </dev/null &
      echo "$!" >"$DEMO_STATE_DIR/viewer.pid"
    fi

    viewer_ready=0
    for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
      if viewer_running && curl -fsS --max-time 2 "http://$VIEWER_LISTEN_ADDR/" >/dev/null 2>&1; then
        viewer_ready=1
        break
      fi
      sleep 0.5
    done
    [[ "$viewer_ready" == "1" ]] || die "Viewer failed to start; inspect $DEMO_STATE_DIR/viewer.log"

    report_readiness
    if [[ "${DLINK_OIDC:-0}" == "1" ]]; then
      sub_addr="${SUBSCRIBER_LISTEN_ADDR:-127.0.0.1:28091}"
      if ! subscriber_viewer_running; then
        VIEWER_MODE=subscriber \
        VIEWER_LISTEN_ADDR="$sub_addr" \
        PLATFORM_BFF_URL="${PLATFORM_BFF_URL:-http://127.0.0.1:28080}" \
        EDGE_WHEP_BASE_URL="$EDGE_WHEP_BASE_URL" \
        EDGE_CA_FILE="$DLINK_TLS_HOST_DIR/internal-ca.crt" \
          nohup "$DEMO_STATE_DIR/gateway-viewer" >"$DEMO_STATE_DIR/subscriber-viewer.log" 2>&1 </dev/null &
        echo "$!" >"$DEMO_STATE_DIR/subscriber-viewer.pid"
      fi
      sub_ready=0
      for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
        if subscriber_viewer_running && curl -fsS --max-time 2 "http://$sub_addr/subscriber" >/dev/null 2>&1; then
          sub_ready=1
          break
        fi
        sleep 0.5
      done
      [[ "$sub_ready" == "1" ]] || die "Subscriber viewer failed to start; inspect $DEMO_STATE_DIR/subscriber-viewer.log"
      info "Subscriber viewer:  READY (http://$sub_addr/subscriber, Authentik: http://127.0.0.1:29000/)"
    fi
    ;;
  status)
    load_config
    validate_config
    need docker
    need curl
    need ssh
    compose ps
    report_readiness
    if [[ "${DLINK_OIDC:-0}" == "1" ]]; then
      sub_addr="${SUBSCRIBER_LISTEN_ADDR:-127.0.0.1:28091}"
      sub_ok="STOPPED"
      if subscriber_viewer_running && curl -fsS --max-time 2 "http://$sub_addr/subscriber" >/dev/null 2>&1; then
        sub_ok="READY (http://$sub_addr/subscriber)"
      fi
      info "Subscriber viewer:  $sub_ok (Authentik: http://127.0.0.1:29000/)"
    fi
    ;;
  load-pin)
    load_config
    validate_config
    need ssh
    local_source_id="${PI_LOCAL_SOURCE_ID:-src-dlink-1}"
    camera_user="${CAMERA_USERNAME:-admin}"
    sock_path="${PI_LAB_DIR}/run/control.sock"
    info "Loading camera PIN into in-memory CredentialVault on $PI_SSH ($local_source_id)..."
    ssh -t -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=8 "$PI_SSH" \
      python3 -c "'import getpass,json,os,socket,sys; sock,src,user=sys.argv[1:4]; pin=getpass.getpass(\"D-Link camera PIN (\"+user+\"): \"); payload=json.dumps({\"operation\":\"start_local_source\",\"local_source_id\":src,\"principal\":f\"uid:{os.getuid()}\",\"operator_scope\":\"op:start_local_source\",\"endpoint_scope\":f\"ep:{src}\",\"username\":user,\"password\":pin})+\"\\n\"; s=socket.socket(socket.AF_UNIX,socket.SOCK_STREAM); s.connect(sock); s.sendall(payload.encode()); s.shutdown(socket.SHUT_WR); resp=s.recv(4096).decode(); s.close(); print(resp.strip()); sys.exit(0 if json.loads(resp).get(\"ok\") else 1)'" \
      "$(printf '%q' "$sock_path")" "$(printf '%q' "$local_source_id")" "$(printf '%q' "$camera_user")"
    ;;
  stop)
    load_config
    validate_config
    need docker
    need ssh
    if viewer_running; then
      kill "$(cat "$DEMO_STATE_DIR/viewer.pid")"
      rm -f "$DEMO_STATE_DIR/viewer.pid"
      info "Operator viewer stopped"
    else
      info "Operator viewer: not running"
    fi
    if subscriber_viewer_running; then
      kill "$(cat "$DEMO_STATE_DIR/subscriber-viewer.pid")"
      rm -f "$DEMO_STATE_DIR/subscriber-viewer.pid"
      info "Subscriber viewer stopped"
    else
      info "Subscriber viewer: not running"
    fi
    # Stop Compose first so the WSS control session closes and unblocks gateway shutdown promptly.
    compose stop
    pi_result=0
    pi_action || pi_result=1
    [[ "$pi_result" == "0" ]] || die "Pi stop failed; inspect the Pi manually"
    info "Demo containers stopped; database volumes and certificates preserved."
    ;;
esac
