#!/usr/bin/env bash
# One-command synthetic local developer demo for NexSutra Legacy Gateway.
# Starts PostgreSQL 16, MediaMTX v1.12.2 (authHTTPExclude: []), sidecar,
# TLS edge proxy, camera-platform, legacy-gateway-e2e, two synthetic ffmpeg
# RTSP cameras (testsrc2 + smptebars), and gateway-viewer on http://127.0.0.1:18090/.
#
# Usage:
#   ./dev-demo.sh start   # build, launch, provision, and start both streams
#   ./dev-demo.sh status  # show running containers and PIDs
#   ./dev-demo.sh stop    # stop all processes, containers, and remove /tmp/nex-live-demo
#
# Synthetic/local dev only — NOT for production, physical cameras, or pilot use.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PLATFORM_ROOT="$(cd "${SCRIPT_DIR}/../../.." && pwd)"
LEGACY_GATEWAY_DIR="${LEGACY_GATEWAY_DIR:-$(cd "${PLATFORM_ROOT}/../../NexSutra_Legacy_Camera/NexSutra_Legacy_Gateway" 2>/dev/null && pwd || true)}"
DEMO="${DEMO_DIR:-/tmp/nex-live-demo}"
NET="nex-demo-net"
CONTAINERS=(nex-demo-pg nex-demo-mtx nex-demo-sidecar nex-demo-edge nex-demo-cam-src nex-demo-adm-proxy)
VIEWER_URL="http://127.0.0.1:18090/"

require_cmd() {
  command -v "$1" >/dev/null 2>&1 || { echo "ERROR: required command '$1' not found" >&2; exit 1; }
}

rand_hex() {
  openssl rand -hex "$1"
}

stop_demo() {
  echo "Stopping NexSutra Legacy Gateway dev demo..."
  if [[ -d "${DEMO}/pids" ]]; then
    for pf in "${DEMO}/pids"/*.pid; do
      [[ -f "$pf" ]] || continue
      pid="$(cat "$pf" 2>/dev/null || true)"
      if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
        kill "$pid" 2>/dev/null || true
      fi
    done
    sleep 1
    for pf in "${DEMO}/pids"/*.pid; do
      [[ -f "$pf" ]] || continue
      pid="$(cat "$pf" 2>/dev/null || true)"
      if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
        kill -9 "$pid" 2>/dev/null || true
      fi
    done
  fi
  for c in "${CONTAINERS[@]}"; do
    docker rm -f "$c" >/dev/null 2>&1 || true
  done
  docker network rm "$NET" >/dev/null 2>&1 || true
  rm -rf "$DEMO"
  echo "Stopped and cleaned ${DEMO}."
}

status_demo() {
  echo "=== Docker containers ==="
  docker ps --filter name=nex-demo --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'
  echo "=== Local processes ==="
  if [[ -d "${DEMO}/pids" ]]; then
    for pf in "${DEMO}/pids"/*.pid; do
      [[ -f "$pf" ]] || continue
      name="$(basename "$pf" .pid)"
      pid="$(cat "$pf" 2>/dev/null || true)"
      if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
        echo "  ${name}: running (pid ${pid})"
      else
        echo "  ${name}: stopped"
      fi
    done
  else
    echo "  (none)"
  fi
}

start_demo() {
  for cmd in docker go openssl curl ffmpeg python3; do
    require_cmd "$cmd"
  done
  if [[ -z "${LEGACY_GATEWAY_DIR}" || ! -d "${LEGACY_GATEWAY_DIR}/cmd/legacy-gateway-e2e" ]]; then
    echo "ERROR: set LEGACY_GATEWAY_DIR to a checkout of NexSutra_Legacy_Gateway containing cmd/legacy-gateway-e2e" >&2
    exit 1
  fi

  stop_demo >/dev/null 2>&1 || true
  mkdir -p -m 0700 "${DEMO}" "${DEMO}/tls" "${DEMO}/state" "${DEMO}/pids" "${DEMO}/logs"

  AUTH_SECRET="$(rand_hex 24)"
  ADMIN_TOKEN="$(rand_hex 24)"
  OP_TOKEN="$(rand_hex 24)"
  API_USER="mtx-demo"
  API_PASS="$(rand_hex 16)"
  PG_PASS="$(rand_hex 16)"

  echo "[1/6] Generating synthetic TLS certificates in ${DEMO}/tls..."
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
    -keyout "${DEMO}/tls/internal-ca.key" -out "${DEMO}/tls/internal-ca.crt" \
    -days 2 -subj "/CN=NexSutra-Demo-CA" 2>/dev/null
  chmod 0600 "${DEMO}/tls/internal-ca.key"

  for spec in \
    "platform-server:127.0.0.1:DNS:localhost,IP:127.0.0.1" \
    "mediamtx-sidecar:mediamtx:DNS:mediamtx,DNS:localhost,IP:127.0.0.1" \
    "edge-proxy:localhost:DNS:localhost,IP:127.0.0.1"; do
    name="${spec%%:*}"; rest="${spec#*:}"; cn="${rest%%:*}"; san="${rest#*:}"
    openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
      -keyout "${DEMO}/tls/${name}.key" -out "${DEMO}/tls/${name}.csr" -subj "/CN=${cn}" 2>/dev/null
    printf "subjectAltName=%s\n" "${san}" > "${DEMO}/tls/${name}.ext"
    openssl x509 -req -in "${DEMO}/tls/${name}.csr" -CA "${DEMO}/tls/internal-ca.crt" \
      -CAkey "${DEMO}/tls/internal-ca.key" -CAcreateserial \
      -out "${DEMO}/tls/${name}.crt" -days 2 -extfile "${DEMO}/tls/${name}.ext" 2>/dev/null
    chmod 0644 "${DEMO}/tls/${name}.key"
  done

  openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
    -keyout "${DEMO}/tls/adm.key" -out "${DEMO}/tls/adm.csr" -subj "/CN=demo-admin" 2>/dev/null
  openssl x509 -req -in "${DEMO}/tls/adm.csr" -CA "${DEMO}/tls/internal-ca.crt" \
    -CAkey "${DEMO}/tls/internal-ca.key" -CAcreateserial \
    -out "${DEMO}/tls/adm.crt" -days 2 2>/dev/null
  chmod 0644 "${DEMO}/tls/adm.key"

  openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
    -keyout "${DEMO}/tls/gw.key" -out "${DEMO}/tls/gw.csr" -subj "/CN=gw-xrepo-1" 2>/dev/null
  chmod 0600 "${DEMO}/tls/gw.key"

  cat > "${DEMO}/mtx.yml" <<'EOF'
logLevel: info
api: true
apiAddress: 127.0.0.1:9997
authMethod: http
authHTTPAddress: http://127.0.0.1:18080/internal/gateway/media/authorize
authHTTPExclude: []
rtsp: false
rtmp: false
hls: false
srt: false
webrtc: true
webrtcAddress: 127.0.0.1:8889
webrtcLocalUDPAddress: :8189
webrtcLocalTCPAddress: :8189
webrtcIPsFromInterfaces: false
webrtcAdditionalHosts: [127.0.0.1]
webrtcICEServers2: []
paths:
  "~^gw/[A-Za-z0-9._-]+/child/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$":
    source: publisher
EOF

  cat > "${DEMO}/cam-src-mtx.yml" <<'EOF'
logLevel: warn
api: false
rtsp: true
rtspAddress: :8554
rtspTransports: [tcp]
rtmp: false
hls: false
srt: false
webrtc: false
paths:
  synthetic-cam-1:
    source: publisher
  synthetic-cam-2:
    source: publisher
EOF

  cat > "${DEMO}/adm-proxy.conf" <<'EOF'
server {
    listen 8080;
    location / {
        proxy_pass https://host.docker.internal:18443;
        proxy_ssl_certificate /tls/adm.crt;
        proxy_ssl_certificate_key /tls/adm.key;
        proxy_ssl_trusted_certificate /tls/internal-ca.crt;
        proxy_ssl_verify on;
        proxy_ssl_name localhost;
        proxy_set_header Host 127.0.0.1:18443;
    }
}
EOF

  echo "[2/6] Building camera-platform, gateway-viewer, and legacy-gateway-e2e..."
  (cd "$PLATFORM_ROOT" && go build -o "${DEMO}/camera-platform" ./cmd/camera-platform && go build -o "${DEMO}/gateway-viewer" ./cmd/gateway-viewer)
  (cd "$LEGACY_GATEWAY_DIR" && go build -tags e2e -o "${DEMO}/legacy-gateway-e2e" ./cmd/legacy-gateway-e2e)

  echo "[3/6] Starting Docker infrastructure..."
  docker network create "$NET" >/dev/null
  docker run -d --name nex-demo-pg --network "$NET" \
    -e POSTGRES_DB=nexsutra_camera -e POSTGRES_USER=nexsutra -e POSTGRES_PASSWORD="$PG_PASS" \
    -p 127.0.0.1:15432:5432 postgres:16-alpine >/dev/null
  docker run -d --name nex-demo-mtx --network "$NET" --network-alias mediamtx \
    --add-host=host.docker.internal:host-gateway \
    -p 127.0.0.1:19443:9443 -p 127.0.0.1:8189:8189/udp -p 127.0.0.1:8189:8189/tcp \
    -v "${DEMO}/mtx.yml:/mediamtx.yml:ro" bluenviron/mediamtx:1.12.2 /mediamtx.yml >/dev/null
  docker run -d --name nex-demo-sidecar --network container:nex-demo-mtx \
    -e NGINX_ENVSUBST_FILTER='^(CAMERA_GATEWAY_MEDIA_AUTH_SECRET|CAMERA_PLATFORM_INTERNAL_HOST)$' \
    -e CAMERA_GATEWAY_MEDIA_AUTH_SECRET="$AUTH_SECRET" \
    -e CAMERA_PLATFORM_INTERNAL_HOST="host.docker.internal:18080" \
    -v "${SCRIPT_DIR}/nginx-mediamtx-sidecar.conf.template:/etc/nginx/templates/default.conf.template:ro" \
    -v "${DEMO}/tls:/run/gateway-tls:ro" nginx:1.27-alpine >/dev/null
  docker run -d --name nex-demo-edge --network "$NET" \
    -p 127.0.0.1:28443:8443 \
    -v "${SCRIPT_DIR}/nginx-edge-proxy.conf:/etc/nginx/conf.d/default.conf:ro" \
    -v "${DEMO}/tls:/run/gateway-tls:ro" nginx:1.27-alpine >/dev/null
  docker run -d --name nex-demo-cam-src \
    -p 127.0.0.1:28554:8554 \
    -v "${DEMO}/cam-src-mtx.yml:/mediamtx.yml:ro" bluenviron/mediamtx:1.12.2 /mediamtx.yml >/dev/null
  docker run -d --name nex-demo-adm-proxy \
    --add-host=host.docker.internal:host-gateway \
    -p 127.0.0.1:18444:8080 \
    -v "${DEMO}/adm-proxy.conf:/etc/nginx/conf.d/default.conf:ro" \
    -v "${DEMO}/tls:/tls:ro" nginx:1.27-alpine >/dev/null

  for _ in $(seq 1 30); do
    if docker exec nex-demo-pg pg_isready -U nexsutra -d nexsutra_camera >/dev/null 2>&1; then
      break
    fi
    sleep 0.5
  done

  echo "[4/6] Starting camera-platform and provisioning gateway + 2 bindings..."
  APP_ENV=development \
  DATABASE_URL="postgres://nexsutra:${PG_PASS}@127.0.0.1:15432/nexsutra_camera?sslmode=disable" \
  MIGRATIONS_DIR="${PLATFORM_ROOT}/migrations" \
  HTTP_ADDR="127.0.0.1:18080" \
  CAMERA_DEVICE_ALLOW_INSECURE=true \
  CAMERA_DEVICE_ADDR="127.0.0.1:18097" \
  CAMERA_DEVICE_OPERATOR_TOKEN="$OP_TOKEN" \
  CAMERA_GATEWAY_ENABLED=true \
  CAMERA_GATEWAY_TLS_ADDR="127.0.0.1:18443" \
  CAMERA_GATEWAY_SERVER_CERT_FILE="${DEMO}/tls/platform-server.crt" \
  CAMERA_GATEWAY_SERVER_KEY_FILE="${DEMO}/tls/platform-server.key" \
  CAMERA_GATEWAY_CLIENT_CA_FILE="${DEMO}/tls/internal-ca.crt" \
  CAMERA_GATEWAY_SIGNER_CA_CERT_FILE="${DEMO}/tls/internal-ca.crt" \
  CAMERA_GATEWAY_SIGNER_CA_KEY_FILE="${DEMO}/tls/internal-ca.key" \
  CAMERA_GATEWAY_ADMIN_TOKEN="$ADMIN_TOKEN" \
  CAMERA_GATEWAY_ADMIN_ALLOWED_CIDRS="127.0.0.1/32" \
  CAMERA_GATEWAY_ADMIN_TENANT_ID="tenant-demo" \
  CAMERA_GATEWAY_MEDIAMTX_API_USER="$API_USER" \
  CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD="$API_PASS" \
  CAMERA_GATEWAY_MEDIA_AUTH_SECRET="$AUTH_SECRET" \
  CAMERA_GATEWAY_WHIP_ENDPOINT_ID="whip-edge" \
  "${DEMO}/camera-platform" >"${DEMO}/logs/camera-platform.log" 2>&1 &
  echo $! > "${DEMO}/pids/camera-platform.pid"

  for _ in $(seq 1 30); do
    if curl -sf http://127.0.0.1:18080/readyz >/dev/null 2>&1; then
      break
    fi
    sleep 0.5
  done

  CSR_JSON="$(python3 -c 'import json,sys; print(json.dumps({"csr_pem": open(sys.argv[1]).read(), "validity_days": 7, "reason": "initial_provision"}))' "${DEMO}/tls/gw.csr")"
  curl -sfS --cacert "${DEMO}/tls/internal-ca.crt" --cert "${DEMO}/tls/adm.crt" --key "${DEMO}/tls/adm.key" \
    -X POST "https://127.0.0.1:18443/gateway/admin/v1/gateways/gw-xrepo-1/credentials/issue" \
    -H "Content-Type: application/json" \
    -H "Authorization: Bearer ${ADMIN_TOKEN}" \
    -H "Idempotency-Key: demo-issue-1" \
    -d "$CSR_JSON" > "${DEMO}/issued.json"
  python3 -c 'import json,os,sys; d=json.load(open(sys.argv[1])); open(sys.argv[2],"w").write(d["certificate_pem"]); os.chmod(sys.argv[2],0o600)' "${DEMO}/issued.json" "${DEMO}/tls/gw.crt"

  for idx in 1 2; do
    curl -sfS --cacert "${DEMO}/tls/internal-ca.crt" --cert "${DEMO}/tls/adm.crt" --key "${DEMO}/tls/adm.key" \
      -X POST "https://127.0.0.1:18443/gateway/admin/v1/bindings" \
      -H "Content-Type: application/json" \
      -H "Authorization: Bearer ${ADMIN_TOKEN}" \
      -H "Idempotency-Key: demo-bind-${idx}" \
      -d "{\"gateway_id\":\"gw-xrepo-1\",\"site_id\":\"site-default\",\"local_source_id\":\"src-x${idx}\",\"child_id\":\"child-x${idx}\",\"profiles\":[{\"local_profile_id\":\"main\",\"profile_id\":\"main\"}],\"operator_confirmation_ref\":\"demo-ok-${idx}\"}" >/dev/null
  done

  echo "[5/6] Starting synthetic RTSP cameras, legacy-gateway-e2e, and gateway-viewer..."
  ffmpeg -re -v error -f lavfi -i testsrc2=size=640x360:rate=25 \
    -c:v libx264 -profile:v baseline -level 3.1 -pix_fmt yuv420p -g 25 -keyint_min 25 -bf 0 \
    -tune zerolatency -f rtsp -rtsp_transport tcp rtsp://127.0.0.1:28554/synthetic-cam-1 \
    >"${DEMO}/logs/ffmpeg-1.log" 2>&1 &
  echo $! > "${DEMO}/pids/ffmpeg-1.pid"

  ffmpeg -re -v error -f lavfi -i smptebars=size=640x360:rate=25 \
    -c:v libx264 -profile:v baseline -level 3.1 -pix_fmt yuv420p -g 25 -keyint_min 25 -bf 0 \
    -tune zerolatency -f rtsp -rtsp_transport tcp rtsp://127.0.0.1:28554/synthetic-cam-2 \
    >"${DEMO}/logs/ffmpeg-2.log" 2>&1 &
  echo $! > "${DEMO}/pids/ffmpeg-2.pid"
  sleep 2

  "${DEMO}/legacy-gateway-e2e" \
    -state-dir "${DEMO}/state" \
    -gateway-id gw-xrepo-1 \
    -boot-id boot-demo-1 \
    -cloud-enroll-url https://127.0.0.1:18443/gateway/v1/enroll \
    -cloud-wss-url wss://127.0.0.1:18443/gateway/v1/connect \
    -mtls-cert "${DEMO}/tls/gw.crt" \
    -mtls-key "${DEMO}/tls/gw.key" \
    -mtls-ca "${DEMO}/tls/internal-ca.crt" \
    -whip-endpoint-id whip-edge \
    -whip-base-url https://127.0.0.1:28443 \
    -whip-ca "${DEMO}/tls/internal-ca.crt" \
    -source src-x1=rtsp://127.0.0.1:28554/synthetic-cam-1 \
    -source src-x2=rtsp://127.0.0.1:28554/synthetic-cam-2 \
    >"${DEMO}/logs/legacy-gateway.log" 2>&1 &
  echo $! > "${DEMO}/pids/legacy-gateway.pid"

  VIEWER_LISTEN_ADDR="127.0.0.1:18090" \
  PLATFORM_ADMIN_URL="http://127.0.0.1:18444" \
  PLATFORM_ADMIN_TOKEN="$ADMIN_TOKEN" \
  EDGE_WHEP_BASE_URL="https://127.0.0.1:28443" \
  EDGE_CA_FILE="${DEMO}/tls/internal-ca.crt" \
  "${DEMO}/gateway-viewer" >"${DEMO}/logs/gateway-viewer.log" 2>&1 &
  echo $! > "${DEMO}/pids/gateway-viewer.pid"

  echo "[6/6] Waiting for gateway WSS connection and starting both streams..."
  for idx in 1 2; do
    started=0
    for _ in $(seq 1 20); do
      code="$(curl -s -o /dev/null -w '%{http_code}' -X POST "${VIEWER_URL}api/streams/start" \
        -H 'Content-Type: application/json' \
        -H "Origin: http://127.0.0.1:18090" \
        -d "{\"gateway_id\":\"gw-xrepo-1\",\"child_id\":\"child-x${idx}\",\"profile_id\":\"main\",\"stream_id\":\"st-x${idx}\",\"ttl_seconds\":120}" || true)"
      if [[ "$code" == "202" ]]; then
        started=1
        break
      fi
      sleep 0.5
    done
    if [[ "$started" -ne 1 ]]; then
      echo "WARNING: stream child-x${idx} did not return 202 yet; check ${DEMO}/logs/"
    fi
  done

  echo ""
  echo "READY: Open ${VIEWER_URL} in Chrome and click Watch on both tiles."
  echo "Logs:  ${DEMO}/logs/"
  echo "Stop:  ${SCRIPT_DIR}/dev-demo.sh stop"
}

case "${1:-}" in
  start)  start_demo ;;
  stop)   stop_demo ;;
  status) status_demo ;;
  *)
    echo "Usage: $0 {start|stop|status}" >&2
    exit 2
    ;;
esac
