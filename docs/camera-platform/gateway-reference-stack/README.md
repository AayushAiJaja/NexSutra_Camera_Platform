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
| Redacted access logs | Custom `log_format` omits `$http_authorization`, `$request_uri`, and `$args` (logs `$uri` only). |
| Isolated DB & control networks | `gateway-db` and `gateway-control` are `internal: true`; Postgres has no host port. |
| Startup deadlock avoided | `mediamtx` healthcheck checks listener returns fail-closed `401|403` (not `200`, which would mask an `authHTTPExclude` regression); `startupGateHandler` already serves `/internal/gateway/media/authorize` during startup reconciliation. |

## Files

- [`docker-compose.gateway.yml`](../../../docker-compose.gateway.yml)
- [`mediamtx.gateway.compose.yml`](../../../mediamtx.gateway.compose.yml) (preserves `mediamtx.gateway.yml` and `mediamtx.camera-only.yml` untouched)
- [`nginx-mediamtx-sidecar.conf.template`](nginx-mediamtx-sidecar.conf.template)
- [`nginx-edge-proxy.conf`](nginx-edge-proxy.conf)

## Required Environment Variables (Supply Externally — Do Not Commit)

- `GATEWAY_POSTGRES_PASSWORD` (non-empty; URL-safe characters recommended since it is interpolated into `DATABASE_URL`)
- `CAMERA_GATEWAY_MEDIAMTX_API_USER` / `CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD`
- `CAMERA_GATEWAY_MEDIA_AUTH_SECRET` (**>= 32 bytes**, hex or base64url alphabet only — no `"`, `\`, `$`, or newlines, since `envsubst` interpolates it inside nginx double quotes; shared by `camera-platform` and `mediamtx-sidecar`)
- `CAMERA_DEVICE_OPERATOR_TOKEN` (**>= 32 bytes**, required by `camera-platform` when `APP_ENV=development`)
- `GATEWAY_TLS_HOST_DIR` — directory containing synthetic/local test TLS files:
  - `internal-ca.crt`
  - `gateway-client-ca.crt`
  - `platform-server.crt` / `platform-server.key`
  - `mediamtx-sidecar.crt` / `mediamtx-sidecar.key` (SAN: `DNS:mediamtx`)
  - `edge-proxy.crt` / `edge-proxy.key` (SAN: `DNS:localhost,IP:127.0.0.1`)

## Smoke Checks (When Running Locally)

1. Raw `?` query string rejected before MediaMTX:
   ```sh
   curl -sk -o /dev/null -w "%{http_code}\n" "https://127.0.0.1:18443/gw/gw-1/child/c-1/main/whip?token=forbidden"
   # Expected: 400
   curl -sk -o /dev/null -w "%{http_code}\n" "https://127.0.0.1:18443/gw/gw-1/child/c-1/main/whip?"
   # Expected: 400
   ```
2. Control API and internal auth callback blocked at the edge:
   ```sh
   curl -sk -o /dev/null -w "%{http_code}\n" "https://127.0.0.1:18443/v3/paths/list"
   # Expected: 403
   curl -sk -o /dev/null -w "%{http_code}\n" "https://127.0.0.1:18443/internal/gateway/media/authorize"
   # Expected: 403
   ```
3. Unauthenticated `POST /internal/gateway/media/authorize` returns `401`/`403` (missing `X-NexSutra-MediaMTX-Auth`).

## Known Limitations (Before Any Production Use)

- `gateway-postgres` uses `sslmode=disable` on the internal Docker network; use `sslmode=verify-full` outside local reference deployments.
- `mediamtx-sidecar` internal forward to `camera-platform:8080` uses plain HTTP over `gateway-control`; terminate mTLS/HTTPS in production.
- `mediamtx-sidecar` shares `mediamtx`'s network namespace (attached to both `gateway-control` and `gateway-media`), so `:9443` and `:8890` bind all interfaces inside that namespace; isolate control/media planes or enforce strict client/peer auth in production.
- `mediamtx-sidecar:9443` sets `ssl_verify_client off` because `HTTPControlClient` authenticates with Basic auth over verified HTTPS; add client-cert support in `HTTPControlClient` to tighten to `ssl_verify_client on`.
- nginx `error_log` is not overridden and may include raw request lines (including query strings) on upstream or rewrite errors; treat `error_log` as sensitive in log pipelines.
- `SSL_CERT_FILE` overrides the root CA bundle process-wide for `camera-platform`; when enabling external OIDC in production, bundle public roots or wire a scoped CA pool into `HTTPControlClient`.
- `APP_ENV` defaults to `development` in the reference Compose file; `APP_ENV=production` requires OIDC and BFF encryption key configuration.
