# Physical D-Link DCS-8350LH Demo Launcher

Repeatable operator launcher for the isolated physical D-Link DCS-8350LH lab:
Mac Compose stack (`dlink-postgres`, `dlink-mediamtx`, `dlink-mediamtx-sidecar`, `dlink-camera-platform`, `dlink-edge-proxy`, `dlink-adm-proxy`) + Raspberry Pi `legacy-gateway-arm64` + loopback-only `cmd/gateway-viewer`.

> **Scope**: Operator viewer only (`127.0.0.1:28090`). Subscriber Web UI login/authorization is a separate milestone and is **NOT** validated by this launcher.

## One-Time Setup

```sh
chmod +x labs/dlink-physical-lab/demo.sh
./labs/dlink-physical-lab/demo.sh setup
```

`setup`:
- Auto-detects `MAC_LAN_IP` from the route to the Pi (`PI_SSH`, default `rbasnet@192.168.100.59`).
- Discovers any active lab run (`/tmp/nex-dlink-active-run-id` and `/tmp/nex-dlink-active-tls-dir`), reuses its exact Compose project name (`DLINK_PROJECT`), secrets, and certificates, and copies the TLS bundle into the persistent private directory `~/.config/nexsutra/dlink-lab-tls/` (`0700` dir, `0600` keys).
- Writes private config to `~/.config/nexsutra/dlink-demo.env` (mode `0600`, outside Git).
- Generates new random secrets **only** when initializing a brand-new lab. Never silently replaces an existing CA, gateway cert, or secrets.
- Validates certificate files, expiry, SANs (`MAC_LAN_IP`, `dlink-camera-platform`, `dlink-mediamtx`), and trust chain against `internal-ca.crt`.

## Daily Commands

```sh
./labs/dlink-physical-lab/demo.sh start
./labs/dlink-physical-lab/demo.sh status
./labs/dlink-physical-lab/demo.sh stop
```

Open **`http://127.0.0.1:28090/`** and use:
- `gateway_id`: `gw-dlink-1`
- `child_id`: `child-dlink-1`
- `profile_id`: `main`
- `stream_id`: `st-dlink-1`

Click **Add Camera Tile** → **Start** → **Watch**.

`status` reports readiness separately for **Backend** (`/readyz`), **Pi gateway** (SSH-verified PID), **Stream publication** (never inferred from viewer HTTP 200), and **Operator viewer** (`127.0.0.1:28090`).

## Where Private State & Logs Live (Never Committed)

| Item | Path | Mode |
|---|---|---|
| Private env config | `~/.config/nexsutra/dlink-demo.env` | `0600` |
| Persistent TLS bundle | `~/.config/nexsutra/dlink-lab-tls/` | `0700` (keys `0600`) |
| Viewer binary, PID & log | `~/.local/state/nexsutra/<DLINK_PROJECT>/` | `0700` |
| Pi gateway PID & log | `<PI_LAB_DIR>/run/demo-launcher/` | `0700` |

## Recovery After Mac or Pi Restart

1. **After Mac restart**: Re-run `./labs/dlink-physical-lab/demo.sh start`. Persistent config, TLS bundle, and Docker volumes are reused automatically. If `MAC_LAN_IP` changed (DHCP), update `MAC_LAN_IP` in `~/.config/nexsutra/dlink-demo.env` and re-issue `platform-server.crt` / `edge-proxy.crt` with the new IP SAN (keep `internal-ca.crt` unchanged).
2. **After Pi or gateway restart**: Re-run `./labs/dlink-physical-lab/demo.sh start` (starts `legacy-gateway-arm64`), then reload the camera PIN into the gateway's in-memory `CredentialVault` via restricted Unix IPC (`start_local_source`, never persisted to disk). Make sure `"start_local_source"` is included in `authorized_operators[].operations` in `<PI_LAB_DIR>/policy/endpoint-policy.json`:

   ```sh
   ./labs/dlink-physical-lab/demo.sh load-pin
   ```

   *(Optional overrides: `PI_LOCAL_SOURCE_ID=src-dlink-1` and `CAMERA_USERNAME=admin`.)*

   With `NexSutra_Legacy_Gateway` commit `1e3b5ab` (or newer) deployed on the Pi, this returns `{"ok":true}`. Then click **Start** → **Watch** in `gateway-viewer`.

## Troubleshooting

- **Missing config**: Run `./labs/dlink-physical-lab/demo.sh setup`.
- **Missing or expired TLS dir**: Restore `~/.config/nexsutra/dlink-lab-tls/`. Do not silently regenerate `internal-ca.crt` without also reprovisioning `gw.crt` and `internal-ca.crt` on the Pi.
- **Missing `CAMERA_GATEWAY_ADMIN_TOKEN` or other secrets**: Restore the original values from the existing lab deployment (or run `setup` when `/tmp/nex-dlink-active-tls-dir` still exists).
- **Subnet collision (`172.30.10.0/24`)**: Another Docker network already owns `172.30.10.0/24` (typically an earlier `nex-dlink-*` deployment). Set `DLINK_PROJECT` in `~/.config/nexsutra/dlink-demo.env` to that existing project's name so `demo.sh` manages it instead of colliding. Never run `docker network prune`.
- **Duplicate Pi gateway process**: `demo.sh start` checks for existing `legacy-gateway-arm64` PIDs and refuses to spawn a duplicate. Inspect `ps -ef | grep legacy-gateway` on the Pi before restarting.
- **SSH host key error**: `demo.sh` enforces `StrictHostKeyChecking=yes` and `BatchMode=yes`. Verify the Pi's host key in `~/.ssh/known_hosts` and ensure SSH key/agent auth works.
- **Viewer shows `WHEP HTTP 404`**: Ensure you clicked **Start** first and that the Pi has loaded camera credentials via Unix IPC. Streams expire after the `120s` publish grant TTL by design; click **Start** → **Watch** again to issue a fresh grant.

## Optional: Authentik OIDC Subscriber Login View (`/subscriber`)

To test authenticated subscriber login (`dlink-sub-owner` allowed vs. `dlink-sub-denied` rejected with `403`) without modifying the default operator demo:

1. Generate the private OIDC config once (mode `0600`, outside Git):
   ```sh
   ./labs/dlink-physical-lab/demo.sh oidc-setup
   ```
2. Start the stack with the isolated Authentik overlay:
   ```sh
   DLINK_OIDC=1 ./labs/dlink-physical-lab/demo.sh start
   ```
3. Set passwords for `dlink-sub-owner` and `dlink-sub-denied` inside Authentik (`http://127.0.0.1:29000/`).
4. Provision a persistent camera ownership record for `dlink-sub-owner` in secure mode (leaving `dlink-sub-denied` without ownership so it is rejected with `403`).
   - Run the subscriber listener isolated from operator admin credentials:
     ```sh
     VIEWER_MODE=subscriber VIEWER_LISTEN_ADDR=127.0.0.1:28091 \
     PLATFORM_BFF_URL=http://127.0.0.1:28080 \
     EDGE_WHEP_BASE_URL=https://192.168.100.56:28443 \
     EDGE_CA_FILE=~/.config/nexsutra/dlink-lab-tls/internal-ca.crt \
     go run ./cmd/gateway-viewer
     ```
5. Open **`http://127.0.0.1:28091/subscriber`** and sign in with Authentik (`dlink-sub-owner` allowed vs. `dlink-sub-denied` rejected with `403`).

## Files Included in This Lab

- `demo.sh` — `setup`, `start`, `status`, `stop` launcher
- `demo.env.example` — template for `~/.config/nexsutra/dlink-demo.env`
- `test_demo.sh` — offline automated tests for config/cert/idempotency/overlap checks
- `docker-compose.dlink-lab.yml` — isolated Compose stack (fixed `172.30.10.0/24` / `172.30.10.10` internal control network)
- `adm-proxy.dlink-lab.conf` — loopback mTLS proxy for `cmd/gateway-viewer`
- `mediamtx.dlink-lab.yml` — MediaMTX v1.12.2 config (`authHTTPExclude: []`, ICE `:18189`)
- `nginx-edge-proxy.dlink-lab.conf` — TLS edge proxy (rejects raw `?`, blocks `/v3/` and `/internal/`, redacts Auth logs)
- `endpoint-policy.dlink-lab.example.json` — fail-closed policy template scoped to `192.168.100.31/32:554`
