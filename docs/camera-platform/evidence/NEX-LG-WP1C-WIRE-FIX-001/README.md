# NEX-LG-WP1C-WIRE-FIX-001 — Reproducible Instructions & Sanitized Evidence

**Platform branch / PR:** `fix/nex-lg-wp1c-wire-envelope` (PR #18)
**Sibling branch / commit:** `NexSutra_Legacy_Gateway` `fix/wp3-heartbeat-lifecycle @ e4eab4e672d4c17fc5e50fcaaf9d756649623677` (base: `016530e`)
**MediaMTX image:** `bluenviron/mediamtx:1.12.2` (`authHTTPExclude: []`, `webrtcAllowOrigin: '*'`, `webrtcAdditionalHosts: [127.0.0.1]`)
**Browser:** Google Chrome `159.0.8154.113` (headless)
**Go toolchain:** `go1.27.5 darwin/arm64`
**Test media:** Synthetic `ffmpeg` `testsrc2` (`640x360`, 25 fps, H.264 Constrained Baseline `42c01f`) — zero real cameras, zero credentials, zero tokens.

---

## 1. Review Requirement Closure (`R01`–`R05`)

| ID | Status | Evidence / Detail |
|---|---|---|
| **R01** | **PASS** | `internal/camera/gateway/envelope_regression_test.go`: `TestEnvelopeAndBindingSnapshotRegression` (positive WP1-C v0.4 envelope + 7 negative cases) and `TestBindingSnapshotWireKeysAndPaging` (exact keys on `hello`, 2-page `binding_snapshot` with `local_source_id`, paging invariants, and `heartbeat` → `heartbeat_ack`). |
| **R02** | **PASS** | Fixed in `NexSutra_Legacy_Gateway` `fix/wp3-heartbeat-lifecycle @ e4eab4e672d4c17fc5e50fcaaf9d756649623677`: `RunSession` now starts a single session-scoped heartbeat worker using `hello.heartbeat_interval_s` with strictly monotonic `heartbeatSeq` and deferred `hbCancel()` + `hbWG.Wait()` cleanup. Live test built from exact SHA `e4eab4e672d4c17fc5e50fcaaf9d756649623677` passed: **`elapsed=3.535s > 3s` lease, `enroll=1`, `connect=1`, `snapshot_applied=1`, `heartbeat=3`, `heartbeat_ack=3`** on a single session (`sess_9e33f27e4328b9379ce4a3c4`). Sibling unit test `TestRunSessionPeriodicHeartbeatsExtendLeaseAndStopCleanly` passed with `-race` and goroutine-count check. |
| **R03** | **PASS** | `TestLegacyGatewayWSSAndMediaComponentIntegration`: confirmed `before_sessions=2` (publisher + reader) and active WSS session before revoke; after `RevokeGatewaySession`: `wss_removed=true`, `after_sessions=0`, `binary_exited=true`, `no_reenroll=true`, `replay_denied=400`, **and** explicit correlated `MediaAuthAuthority` `SanitizedAuthEvent` (`action=publish`, `path=gw/gw-bin-01/child/child-bin-1/main`, `allowed=false`, `reason=grant_revoked`). `sanitized_events=7` with zero token/query leaks. |
| **R04** | **PASS** | Exact commit SHAs, reproducible commands, and sanitized observed outputs recorded below. |
| **R05** | **PASS** | `TestLegacyGatewayWSSAndMediaComponentIntegration` explicitly documents that the media path is a **component integration test** (Pion WebRTC WHIP driver → live MediaMTX v1.12.2 → headless Chrome 159), **not** an E2E test of the `legacy-gateway` binary's RTSP→WHIP bridge. |

---

## 2. Reproducible Commands

### 2.1 Build & test `NexSutra_Legacy_Gateway` (`fix/wp3-heartbeat-lifecycle @ e4eab4e672d4c17fc5e50fcaaf9d756649623677`)
```sh
cd /path/to/NexSutra_Legacy_Gateway   # @ e4eab4e672d4c17fc5e50fcaaf9d756649623677
go test -race -count=1 ./...
go vet ./...
git diff --check
go build -o /tmp/legacy-gateway ./cmd/legacy-gateway
```

### 2.2 Run isolated MediaMTX v1.12.2 + Platform tests
Write `/tmp/nex-lg-mtx.yml`:
```yaml
logLevel: info
api: yes
apiAddress: :9997
authMethod: http
authHTTPAddress: http://host.docker.internal:19998/internal/gateway/media/authorize
authHTTPExclude: []
rtsp: no
rtmp: no
hls: no
srt: no
webrtc: yes
webrtcAddress: :8889
webrtcLocalUDPAddress: :8189
webrtcLocalTCPAddress: :8189
webrtcAllowOrigin: '*'
webrtcIPsFromInterfaces: no
webrtcAdditionalHosts: [127.0.0.1]
webrtcICEServers2: []
paths:
  "~^gw/[A-Za-z0-9._-]+/child/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$":
    source: publisher
```

Start MediaMTX, run the suite, and clean up:
```sh
docker run -d --name nex-lg-mtx-r02v2 \
  --add-host=host.docker.internal:host-gateway \
  -p 127.0.0.1:19997:9997 -p 127.0.0.1:18889:8889 \
  -p 127.0.0.1:8189:8189/udp -p 127.0.0.1:8189:8189/tcp \
  -v /tmp/nex-lg-mtx.yml:/mediamtx.yml:ro \
  bluenviron/mediamtx:1.12.2 /mediamtx.yml

# Bind the unauthenticated test-only callback listener to loopback (Docker Desktop)
# or the isolated Docker bridge IP on Linux — NEVER 0.0.0.0.
LG_BINARY_PATH="/tmp/legacy-gateway" \
CHROME_BINARY_PATH="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
BROWSER_SR06_MEDIAMTX_API_URL="http://127.0.0.1:19997" \
BROWSER_SR06_MEDIAMTX_WEBRTC_URL="http://127.0.0.1:18889" \
BROWSER_SR06_AUTH_ADDR="127.0.0.1:19998" \
go test -race -count=1 -v ./internal/camera/gateway/...

docker rm -f nex-lg-mtx-r02v2
rm -f /tmp/nex-lg-mtx.yml
```

---

## 3. Sanitized Observed Results (`2026-12-25`)

| Repository / Check | Result | Notes |
|---|---|---|
| `NexSutra_Legacy_Gateway` (`e4eab4e`) `go test -race -count=1 ./...` | **PASS** | All 10 packages pass including `TestRunSessionPeriodicHeartbeatsExtendLeaseAndStopCleanly` (`seq=1,2,3`, lease extended past 2s, `GatewayRevoked`, no goroutine leak) |
| `NexSutra_Legacy_Gateway` `go vet ./...` & `git diff --check` | **PASS** | — |
| Platform `TestEnvelopeAndBindingSnapshotRegression` | **PASS** (`0.00s`) | Positive + 7 negative subtests |
| Platform `TestBindingSnapshotWireKeysAndPaging` | **PASS** (`0.04s`) | 2-page snapshot (`local_source_id` present) + `heartbeat` → `heartbeat_ack` |
| Platform `TestLegacyGatewayWSSAndMediaComponentIntegration` | **PASS** (`7.59s`, `-race`) | `elapsed=3.535s > 3s`, `enroll=1`, `connect=1`, `snapshot_applied=1`, `heartbeat=3`, `heartbeat_ack=3`, Chrome `640x360` `totalVideoFrames=14` `dropped=2`, revoke `before_sessions=2 after_sessions=0 wss_removed=true binary_exited=true no_reenroll=true replay_denied=400 reason=grant_revoked sanitized_events=7` |
| MediaMTX v1.12.2 session logs | **PASS** | Publisher `e280a256` & reader `e1516c48` `closed: terminated`; replay `91a64db1` `closed: authentication failed: server replied with code 401` |
| `legacy-gateway` RTSP → WHIP bridge E2E | **NOT_RUN** | Out of scope for this component integration test |
| Production sidecar / mTLS callback auth | **NOT_RUN** | Isolated loopback test used `AllowUnauthenticatedCallback: true` |

This evidence is synthetic-only and does not claim production, physical-device, or pilot qualification.
