# NEX-LG-WP1C-WIRE-FIX-001 — Reproducible Instructions & Sanitized Evidence

**Branch:** `fix/nex-lg-wp1c-wire-envelope` (PR #18)  
**Platform base:** `feat/nex-lg-media-auth-001 @ 88e7aac`  
**Sibling binary:** `NexSutra_Legacy_Gateway @ 016530e` (`cmd/legacy-gateway`)  
**MediaMTX image:** `bluenviron/mediamtx:1.12.2` (`authHTTPExclude: []`, `webrtcAllowOrigin: '*'`, `webrtcAdditionalHosts: [127.0.0.1]`)  
**Browser:** Google Chrome `159.0.8154.113` (headless)  
**Go toolchain:** `go1.27.5 darwin/arm64`  
**Test media:** Synthetic `ffmpeg` `testsrc2` (`640x360`, 25 fps, H.264 Constrained Baseline `42c01f`) — zero real cameras, zero credentials, zero tokens.

---

## 1. Review Requirement Closure (`R01`–`R05`)

| ID | Status | Evidence / Detail |
|---|---|---|
| **R01** | **PASS** | `internal/camera/gateway/envelope_regression_test.go`: `TestEnvelopeAndBindingSnapshotRegression` (positive WP1-C v0.4 envelope + 7 negative cases: legacy `protocol`/`message_id`/`sent_at`, `version: 0`, `version: "1"`, non-UTC timestamp, missing timestamp) and `TestBindingSnapshotWireKeysAndPaging` (exact keys on `hello`, 2-page `binding_snapshot` with `local_source_id`, paging invariants `page`/`page_count`/`final`, and `heartbeat` → `heartbeat_ack`). |
| **R02** | **PARTIAL (Platform PASS / Sibling defect found)** | Real compiled `legacy-gateway` binary (`016530e`) achieved `enroll=1`, `connect=1`, `snapshot_applied=1` with zero reconnect loops on a single session (`sess_fd4bc2e7b5392c79ccf0bfd1`). **Honest sibling defect:** `NexSutra_Legacy_Gateway @ 016530e` defines `CloudClient.SendHeartbeat()` and parses `hello.heartbeat_interval_s` (`internal/cloud/client.go:235,325`), but neither `RunSession` nor `RunCloudLoop` starts a heartbeat ticker — so `heartbeat=0` was observed during the live run. Platform `heartbeat` → `heartbeat_ack` handling is verified deterministically in `TestBindingSnapshotWireKeysAndPaging`. |
| **R03** | **PASS** | `TestLegacyGatewayWSSAndMediaComponentIntegration`: confirmed `before_sessions=2` (publisher + reader) and active WSS session before revoke; after `RevokeGatewaySession`: `wss_removed=true`, `after_sessions=0`, `binary_exited=true`, `no_reenroll=true`, `replay_denied=400` (MediaMTX logged `authentication failed: server replied with code 401`), `sanitized_events=7` with zero token/query leaks. |
| **R04** | **PASS** | This document provides exact reproducible commands, pinned versions, and sanitized observed outputs. |
| **R05** | **PASS** | Test renamed to `TestLegacyGatewayWSSAndMediaComponentIntegration` with explicit doc comment clarifying that the media path is a **component integration test** (Pion WebRTC WHIP driver → live MediaMTX v1.12.2 → headless Chrome 159), **not** an E2E run of the `legacy-gateway` binary's RTSP→WHIP bridge. |

---

## 2. Reproducible Commands

### 2.1 Build `legacy-gateway` CLI binary
```sh
cd /path/to/NexSutra_Legacy_Gateway   # @ 016530e
go build -o /tmp/legacy-gateway ./cmd/legacy-gateway
```

### 2.2 Run isolated MediaMTX v1.12.2 + Go tests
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
docker run -d --name nex-lg-mtx-r02 \
  --add-host=host.docker.internal:host-gateway \
  -p 127.0.0.1:19997:9997 -p 127.0.0.1:18889:8889 \
  -p 127.0.0.1:8189:8189/udp -p 127.0.0.1:8189:8189/tcp \
  -v /tmp/nex-lg-mtx.yml:/mediamtx.yml:ro \
  bluenviron/mediamtx:1.12.2 /mediamtx.yml

LG_BINARY_PATH="/tmp/legacy-gateway" \
CHROME_BINARY_PATH="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
BROWSER_SR06_MEDIAMTX_API_URL="http://127.0.0.1:19997" \
BROWSER_SR06_MEDIAMTX_WEBRTC_URL="http://127.0.0.1:18889" \
BROWSER_SR06_AUTH_ADDR="0.0.0.0:19998" \
go test -race -count=1 -v ./internal/camera/gateway/...

docker rm -f nex-lg-mtx-r02
rm -f /tmp/nex-lg-mtx.yml
```

---

## 3. Sanitized Observed Results (`2026-12-25`)

| Check | Result | Notes |
|---|---|---|
| `TestEnvelopeAndBindingSnapshotRegression` | **PASS** (`0.00s`) | Positive + 7 negative subtests |
| `TestBindingSnapshotWireKeysAndPaging` | **PASS** (`0.04s`) | 2-page snapshot (`local_source_id` present) + `heartbeat` → `heartbeat_ack` |
| `TestLegacyGatewayWSSAndMediaComponentIntegration` | **PASS** (`4.14s`, `-race`) | `snapshot_applied=1`, `heartbeat=0` (sibling defect noted), `enroll=1`, `connect=1`, Chrome `640x360` `totalVideoFrames=14` `dropped=2`, revoke `before_sessions=2 after_sessions=0 wss_removed=true binary_exited=true no_reenroll=true replay_denied=400 sanitized_events=7` |
| `TestMediaAuthSpikeCasesAndRedaction` | **PASS** (`0.00s`) | — |
| `TestEdgeRawQueryRejectionAndFailedKickQuarantine` | **PASS** (`0.00s`) | — |
| `TestResidualFixes` | **PASS** (`0.00s`) | — |
| `TestStrictJSONDecoderRejectsMalformations` | **PASS** (`0.00s`) | 6 subtests |
| `TestCertSignerAcceptsP256AndEd25519RejectsRSA` | **PASS** (`0.08s`) | — |
| `TestEnrollmentMTLSAntiEnumerationAndWSSFencing` | **PASS** (`0.04s`) | — |
| `TestAdminBindingUniquenessIdempotencyAndAuditFailClosed` | **PASS** (`0.00s`) | — |
| MediaMTX v1.12.2 session termination & replay log | **PASS** | Publisher `fa310fd5` & reader `846ea39a` `closed: terminated`; replay `a37de62d` `closed: authentication failed: server replied with code 401` |
| `legacy-gateway` RTSP → WHIP bridge E2E | **NOT_RUN** | Out of scope for this component integration test |
| Production sidecar / mTLS callback auth | **NOT_RUN** | Isolated loopback test used `AllowUnauthenticatedCallback: true` |
| Sibling `legacy-gateway` heartbeat ticker (`016530e`) | **OPEN (Sibling Repo)** | `SendHeartbeat()` is never invoked by `RunSession`/`RunCloudLoop` in `016530e` |

This evidence is synthetic-only and does not claim pilot, physical-device, or production readiness.
