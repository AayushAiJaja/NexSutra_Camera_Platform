# NexSutra Legacy Gateway — Reference Deployment Stack

> [!WARNING]
> **Synthetic / local reference only.** This stack is NOT production-qualified,
> pilot-ready, or physical-device-qualified. Never commit real certificates,
> private keys, secrets, or `.env` files to the repository.

## Architecture

```text
Legacy Gateway (mTLS) ─────────────────────────► camera-platform :8443
                                                   │  ▲
Browser / WHIP Client ──► gateway-edge-proxy       │  │ POST /internal/gateway/media/authorize
                          (TLS :18443->:8443)      │  │ (X-NexSutra-MediaMTX-Auth injected)
                          - rejects raw '?' (400)  │  │
                          - blocks /v3 & /internal │  │
                          - redacts Auth logs      │  │
                                 │                 │  │
                                 ▼                 ▼  │
                          [mediamtx pod network namespace]
                            mediamtx-sidecar (nginx)
                            - :8890  -> 127.0.0.1:8889 (WHIP/WHEP)
                            - :9443  -> 127.0.0.1:9997 (TLS Control API)
                            - :18080 -> camera-platform:8080 (/auth + header)
                            mediamtx v1.12.2 (authHTTPExclude: [])
                            - 127.0.0.1:9997 (Control API, loopback only)
                            - 127.0.0.1:8889 (WHIP/WHEP, loopback only)
                            - :8189/udp,tcp  (WebRTC ICE, bound 127.0.0.1)

gateway-postgres (postgres:16-alpine) ◄── camera-platform (migrations 001-005)
```

### Security Properties

| Control | How it is enforced |
|---|---|
| Zero callback secrets in URL | `mediamtx.gateway.compose.yml` uses `http://127.0.0.1:18080/internal/gateway/media/authorize`; `mediamtx-sidecar` injects `X-NexSutra-MediaMTX-Auth`. |
| Control API authenticated | `authHTTPExclude: []` (explicit empty list required in MediaMTX v1.12.2). |
| Non-loopback Control API TLS | `mediamtx-sidecar` terminates TLS on `:9443`; `camera-platform` verifies it via `SSL_CERT_FILE=/run/gateway-tls/internal-ca.crt`. |
| Raw `?` rejection before MediaMTX | `gateway-edge-proxy` returns `400` on `if ($request_uri ~ "\?")` (defense-in-depth copy also in `mediamtx-sidecar:8890`). |
| Redacted access logs | Server-scoped custom `log_format` omits `$http_authorization`, `$request_uri`, and `$args` (logs `$uri` only). |
| Isolated DB & control networks | `gateway-db` and `gateway-control` are `internal: true`; Postgres has no host port. |
| Startup deadlock avoided | `mediamtx-sidecar` healthcheck checks listener returns fail-closed `401|403` (not `200`, which would mask an `authHTTPExclude` regression); `startupGateHandler` already serves `/internal/gateway/media/authorize` during startup reconciliation. |

## Quick One-Command Dev Demo

To launch the complete synthetic local stack (PostgreSQL, MediaMTX v1.12.2, sidecar, TLS edge proxy, `camera-platform`, `legacy-gateway-e2e`, two synthetic `ffmpeg` RTSP cameras, and `gateway-viewer`):

```sh
./docs/camera-platform/gateway-reference-stack/dev-demo.sh start
# Open http://127.0.0.1:18090/ in Chrome and click Watch on both tiles.
./docs/camera-platform/gateway-reference-stack/dev-demo.sh status
./docs/camera-platform/gateway-reference-stack/dev-demo.sh stop
```

Set `LEGACY_GATEWAY_DIR` if `NexSutra_Legacy_Gateway` is not checked out at `../../NexSutra_Legacy_Camera/NexSutra_Legacy_Gateway`.

## Files

- [`dev-demo.sh`](dev-demo.sh)
- [`docker-compose.gateway.yml`](../../../docker-compose.gateway.yml)
- [`mediamtx.gateway.compose.yml`](../../../mediamtx.gateway.compose.yml) (preserves `mediamtx.gateway.yml` and `mediamtx.camera-only.yml` untouched)
- [`nginx-mediamtx-sidecar.conf.template`](nginx-mediamtx-sidecar.conf.template)
- [`nginx-edge-proxy.conf`](nginx-edge-proxy.conf)

## 1. Prerequisites

- Docker Engine + Docker Compose (`docker compose` or `docker-compose`)
- `openssl` (for local synthetic TLS/mTLS certificate generation)
- `curl` (for smoke checks)
- Optional (for browser E2E testing): Go `1.27+`, `ffmpeg`, Google Chrome

## 2. Generate Synthetic Certificates (Do Not Commit)

Create a temporary directory outside the repository:

```sh
export GATEWAY_TLS_HOST_DIR="$(mktemp -d /tmp/nexsutra-gw-tls.XXXXXX)"
cd "$GATEWAY_TLS_HOST_DIR"

# Synthetic internal CA and gateway client CA
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -nodes -keyout internal-ca.key -out internal-ca.crt -days 2 \
  -subj "/CN=NexSutra-Synthetic-CA"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -nodes -keyout gateway-client-ca.key -out gateway-client-ca.crt -days 2 \
  -subj "/CN=NexSutra-Synthetic-Gateway-Client-CA"

# Leaf certs for camera-platform, mediamtx-sidecar, and gateway-edge-proxy
for spec in \
  "platform-server:camera-platform:DNS:camera-platform,DNS:localhost,IP:127.0.0.1" \
  "mediamtx-sidecar:mediamtx:DNS:mediamtx,DNS:localhost,IP:127.0.0.1" \
  "edge-proxy:localhost:DNS:localhost,IP:127.0.0.1"; do
  name="${spec%%:*}"; rest="${spec#*:}"; cn="${rest%%:*}"; san="${rest#*:}"
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
    -nodes -keyout "${name}.key" -out "${name}.csr" -subj "/CN=${cn}"
  printf "subjectAltName=%s\n" "${san}" > "${name}.ext"
  openssl x509 -req -in "${name}.csr" -CA internal-ca.crt -CAkey internal-ca.key \
    -CAcreateserial -out "${name}.crt" -days 2 -extfile "${name}.ext"
  chmod 0644 "${name}.key"
done
cd -
```

## 3. Configure Synthetic Secrets & Environment Variables

Export required variables in your shell (never commit a `.env` file). Use hex or base64url characters only for `CAMERA_GATEWAY_MEDIA_AUTH_SECRET` (no `"`, `\`, `$`, or newlines) and URL-safe characters for `GATEWAY_POSTGRES_PASSWORD`:

```sh
export GATEWAY_POSTGRES_PASSWORD="$(openssl rand -hex 24)"
export CAMERA_GATEWAY_MEDIAMTX_API_USER="mtx-api-local"
export CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD="$(openssl rand -hex 24)"
export CAMERA_GATEWAY_MEDIA_AUTH_SECRET="$(openssl rand -hex 32)"
export CAMERA_DEVICE_OPERATOR_TOKEN="$(openssl rand -hex 32)"
```

Optional admin API variables (required to call `/gateway/admin/v1/*` endpoints):
- `CAMERA_GATEWAY_SIGNER_CA_CERT_FILE` / `CAMERA_GATEWAY_SIGNER_CA_KEY_FILE`
- `CAMERA_GATEWAY_ADMIN_TOKEN`
- `CAMERA_GATEWAY_ADMIN_ALLOWED_CIDRS`
- `CAMERA_GATEWAY_ADMIN_TENANT_ID`

## 4. Start the Stack

```sh
docker-compose -p nex-lg-ref -f docker-compose.gateway.yml up -d --build
docker ps --filter name=nex-lg-ref
```

Expected: `gateway-postgres`, `mediamtx-sidecar`, and `camera-platform` all report `(healthy)`. `camera-platform` automatically applies migrations `001`–`005` (including `005_gateway_v1.sql`).

## 5. Smoke Checks

1. Verify `005_gateway_v1.sql` tables exist in PostgreSQL:
   ```sh
   docker exec nex-lg-ref-gateway-postgres-1 psql -U nexsutra -d nexsutra_camera -Atc \
     "SELECT tablename FROM pg_tables WHERE schemaname='public' AND tablename LIKE 'gateway_%' ORDER BY tablename;"
   ```
   Expected: `gateway_audit_events`, `gateway_bindings`, `gateway_connection_tokens`, `gateway_credentials`, `gateway_idempotency_keys`.

2. Raw `?` query string rejected before MediaMTX:
   ```sh
   curl -sk -o /dev/null -w "%{http_code}\n" "https://127.0.0.1:18443/gw/gw-1/child/c-1/main/whip?token=forbidden"
   # Expected: 400
   curl -sk -o /dev/null -w "%{http_code}\n" "https://127.0.0.1:18443/gw/gw-1/child/c-1/main/whip?"
   # Expected: 400
   ```

3. Control API and internal auth callback blocked at the edge:
   ```sh
   curl -sk -o /dev/null -w "%{http_code}\n" "https://127.0.0.1:18443/v3/paths/list"
   # Expected: 403
   curl -sk -o /dev/null -w "%{http_code}\n" "https://127.0.0.1:18443/internal/gateway/media/authorize"
   # Expected: 403
   ```

4. Unauthenticated internal callback and MediaMTX Control API denied:
   ```sh
   docker exec nex-lg-ref-mediamtx-sidecar-1 wget -q -S -O /dev/null \
     http://camera-platform:8080/readyz 2>&1 | grep -m1 'HTTP/'
   # Expected: HTTP/1.1 200 OK
   docker exec nex-lg-ref-mediamtx-sidecar-1 wget -q -S -O /dev/null \
     --post-data='{"action":"read","path":"gw/gw-1/child/c-1/main"}' \
     --header='Content-Type: application/json' \
     http://camera-platform:8080/internal/gateway/media/authorize 2>&1 | grep -m1 'HTTP/'
   # Expected: HTTP/1.1 401 Unauthorized
   ```

## 6. Gateway Enrollment, Binding & Browser Viewing

`camera-platform` exposes mTLS gateway and admin endpoints on `:8443`:
- `POST /gateway/admin/v1/gateways/{gateway_id}/credentials/issue`
- `POST /gateway/admin/v1/bindings`
- `POST /gateway/v1/enroll` (mTLS client cert required)
- `GET /gateway/v1/connect` (mTLS WSS with `nexsutra.gateway.v1` subprotocol)

> [!NOTE]
> `camera-platform` does not yet expose an external HTTP admin route for
> triggering `start_stream` or issuing WHEP reader grants; those are invoked
> in-process via `gateway.Server` / `gateway.MediaAuthAuthority`.

For browser WHEP viewing against an active path `gw/<gateway_id>/child/<child_id>/<profile_id>`:
- Point the WebRTC client to `https://127.0.0.1:18443/gw/<gateway_id>/child/<child_id>/<profile_id>/whep`.
- Send `Authorization: Bearer <read_grant_token>` as a header (never in the URL query string).
- For automated **unmocked cross-repository E2E** (real PostgreSQL 16 + real `gateway.Server` + real `gateway.MediaAuthAuthority` requiring `X-NexSutra-MediaMTX-Auth` + PR #19 `nginx-mediamtx-sidecar` & TLS `nginx-edge-proxy` + `bluenviron/mediamtx:1.12.2` + compiled `legacy-gateway-e2e` binary + dual simultaneous Chrome WHEP decode + real Admin API revoke & Postgres audit verification):

1. Build the test-only `legacy-gateway-e2e` harness binary in `NexSutra_Legacy_Gateway` (never built without `-tags e2e`):
   ```sh
   cd /path/to/NexSutra_Legacy_Gateway
   go build -tags e2e -o /tmp/legacy-gateway-e2e ./cmd/legacy-gateway-e2e
   ```
2. Start `postgres:16-alpine` (`127.0.0.1:15432`), `bluenviron/mediamtx:1.12.2` (`authHTTPExclude: []`, `rtsp: true` on `127.0.0.1:18554`, `webrtc: true`, `api: true`), `nginx-mediamtx-sidecar` (exposing TLS `:19443` and injecting `X-NexSutra-MediaMTX-Auth`), and `nginx-edge-proxy` (exposing TLS `:28443`).
3. Run `TestCrossRepoFullStackE2E` in `NexSutra_Camera_Platform`:
   ```sh
   XREPO_DATABASE_URL="postgres://nexsutra:<pw>@127.0.0.1:15432/nexsutra_camera?sslmode=disable" \
   XREPO_LG_E2E_BINARY="/tmp/legacy-gateway-e2e" \
   CHROME_BINARY_PATH="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
   XREPO_RTSP_BASE_URL="rtsp://127.0.0.1:18554" \
   XREPO_EDGE_HTTPS_URL="https://127.0.0.1:28443" \
   XREPO_EDGE_CA_FILE="/tmp/nex-xrepo-tls/internal-ca.crt" \
   XREPO_EDGE_CERT_FILE="/tmp/nex-xrepo-tls/edge-proxy.crt" \
   XREPO_MEDIAMTX_API_URL="https://127.0.0.1:19443" \
   XREPO_AUTH_ADDR="127.0.0.1:19998" \
   XREPO_MEDIA_AUTH_SECRET="<>=32-byte-hex-secret>" \
   XREPO_MEDIAMTX_API_USER="<api-user>" \
   XREPO_MEDIAMTX_API_PASS="<api-pass>" \
   go test -race -count=1 -timeout 90s -v -run TestCrossRepoFullStackE2E ./internal/camera/gateway/...
   ```

For standalone 60s sustained changing-frame / disconnect-recovery / active-revocation testing inside `NexSutra_Legacy_Gateway` (synthetic WSS control server), run `TestRTSPSustainedAndConcurrentChromeE2E`:

```sh
E2E_RTSP_BASE_URL="rtsp://127.0.0.1:18554" \
E2E_MEDIAMTX_WEBRTC_URL="http://127.0.0.1:18889" \
E2E_MEDIAMTX_API_URL="http://127.0.0.1:19997" \
E2E_AUTH_ADDR="127.0.0.1:19998" \
CHROME_BINARY_PATH="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
go test -race -count=1 -timeout 150s -v -run TestRTSPSustainedAndConcurrentChromeE2E ./cmd/legacy-gateway
```

Note: `TestLegacyGatewayWSSAndMediaComponentIntegration` in `NexSutra_Camera_Platform/internal/camera/gateway/browser_sr06_test.go` is retained separately as a mocked-media-driver / real-binary control-plane regression test. MediaMTX v1.12.2 maps upstream `/auth` HTTP `401` rejections to WHIP HTTP `400`, so revocation verification must always assert the correlated `reason=grant_revoked` event alongside the HTTP denial.

## 7. Troubleshooting

- **`camera-platform` exits with `insecure camera device transport`**: ensure `CAMERA_DEVICE_ALLOW_INSECURE=true` (default in this reference Compose file for `APP_ENV=development`).
- **`camera-platform` exits with `operator token`**: ensure `CAMERA_DEVICE_OPERATOR_TOKEN` is >= 32 bytes.
- **`mediamtx-sidecar` fails to start**: verify `GATEWAY_TLS_HOST_DIR` contains `mediamtx-sidecar.{crt,key}` and that `CAMERA_GATEWAY_MEDIA_AUTH_SECRET` contains no `"`, `\`, `$`, or newlines.
- **Inspect logs**: `docker logs nex-lg-ref-camera-platform-1`, `docker logs nex-lg-ref-mediamtx-sidecar-1`, `docker logs nex-lg-ref-gateway-edge-proxy-1`.

## 8. Cleanup

```sh
docker-compose -p nex-lg-ref -f docker-compose.gateway.yml down -v
rm -rf "$GATEWAY_TLS_HOST_DIR"
```

## Known Limitations (Before Any Production Use)

- `gateway-postgres` uses `sslmode=disable` on the internal Docker network; use `sslmode=verify-full` outside local reference deployments.
- `mediamtx-sidecar` internal forward to `camera-platform:8080` uses plain HTTP over `gateway-control`; terminate mTLS/HTTPS in production.
- `mediamtx-sidecar` shares `mediamtx`'s network namespace (attached to both `gateway-control` and `gateway-media`), so `:9443` and `:8890` bind all interfaces inside that namespace; isolate control/media planes or enforce strict client/peer auth in production.
- `mediamtx-sidecar:9443` sets `ssl_verify_client off` because `HTTPControlClient` authenticates with Basic auth over verified HTTPS; add client-cert support in `HTTPControlClient` to tighten to `ssl_verify_client on`.
- nginx `error_log` is not overridden and may include raw request lines (including query strings) on upstream or rewrite errors; treat `error_log` as sensitive in log pipelines.
- `SSL_CERT_FILE` overrides the root CA bundle process-wide for `camera-platform`; when enabling external OIDC in production, bundle public roots or wire a scoped CA pool into `HTTPControlClient`.
- `APP_ENV` defaults to `development` in the reference Compose file; `APP_ENV=production` requires OIDC and BFF encryption key configuration.
- `camera-platform` keeps its ports on internal-only networks (`gateway-db` and `gateway-control`); attach a dedicated TLS ingress network only if external mTLS gateway access from outside Docker is needed.
