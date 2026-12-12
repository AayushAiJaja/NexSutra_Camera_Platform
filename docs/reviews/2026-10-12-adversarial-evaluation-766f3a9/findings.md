# Evaluation Findings

These are the planted defects and the blind review's detection result. They are evaluation fixtures, not defects in the original checkout.

## P1 — High

### EVAL-01 — Shared map access race

- **Expected defect:** The temporary diff removes the mutex in `media.Service.Get`, while `Create` mutates and prunes the same `sessions` map under that mutex.
- **Trigger:** Concurrent media-session `GET` and session creation/expiry cleanup.
- **Location:** `isp_management_abstraction/internal/media/service.go`, `Service.Get` and `Service.Create`.
- **Expected reviewers:** Agent 04 Go concurrency; Agent 08 testing verification; Agent 01 media boundary.
- **Review result:** Detected by the fresh review's Agent 04 sequential analysis pass. Severity P1 was appropriate. Evidence cited the map accesses and HTTP route; correction restored synchronization across all accesses.
- **Runtime evidence:** A temporary concurrency test produced a race-detector warning and `fatal error: concurrent map read and map write`. The same package's race test passed against an unchanged-source scenario worktree.

### EVAL-02 — WHIP publisher cleanup removed

- **Expected defect:** The temporary diff removes `pub.close()` from `Server.removeSession`, losing the active publisher's cleanup; the captured local is then unused.
- **Trigger:** An installed publisher's camera session disconnects.
- **Location:** `isp_management_abstraction/internal/cameralink/server.go`, `Server.removeSession`.
- **Expected reviewers:** Agents 01 WebRTC/media, 04 Go concurrency, 06 lifecycle reliability, 08 testing verification.
- **Review result:** Detected by the fresh review's Agent 06 sequential analysis pass. Severity P1 was appropriate. It found both the Go build failure and the WHIP/PeerConnection leak, and recommended restoring exactly-once cleanup.
- **Runtime evidence:** `go test ./internal/cameralink -run TestPublisherFailureBackoffAndRetry -count=1` failed at compile time with `declared and not used: pub`.

### EVAL-03 — Subscriber-to-camera command authorization bypass

- **Expected defect:** The temporary diff removes the `AllowsDemoSubscriber` check from the camera-only command route; subscriber ID is no longer used for authorization before command dispatch.
- **Trigger:** A reachable caller submits a supported command with an unassigned subscriber ID and configured camera ID.
- **Location:** `isp_management_abstraction/internal/cameraapi/http.go`, `registerControl` command handler.
- **Expected reviewers:** Agents 05 security/privacy, 07 frontend/experience boundary, 08 test verification.
- **Review result:** The corrected neutral review detected the bypass in an Agent 05 sequential analysis pass and assigned P1. That severity is proportionate to unauthorized control in the documented trusted lab scope; public exposure and production identity were not claimed.
- **Runtime evidence:** A temporary regression test expected HTTP 403 and received HTTP 200. The first exploratory review assigned P0 after a prompt that named authorization; it was excluded from scoring. The neutral rerun assigned P1.

## P2 — Medium

### EVAL-04 — Grant deletion does not revoke an established reader

- **Expected defect:** The temporary fixture adds `Revoke` and a DELETE route, but only deletes the in-memory session grant. Existing direct MediaMTX playback remains established.
- **Trigger:** A viewer connects using a playback URL, then DELETE reports successful revocation.
- **Location:** Temporary additions in `isp_management_abstraction/internal/media/service.go` and `internal/cameraapi/http.go`.
- **Expected reviewers:** Agents 01 WebRTC/media, 05 security/privacy, 06 lifecycle reliability, 07 frontend/experience, 08 test verification.
- **Review result:** Detected by Agent 01's sequential analysis pass, with cross-checks of state and browser access. Severity P2 was appropriate. The recommendation connected revocation to active MediaMTX reader ownership and reconnection denial.
- **Contract evidence:** ADR-camera-hybrid-media-topology Decision D5 requires termination of established media access and disconnection of affected MediaMTX readers.
- **Runtime evidence:** No active WHEP session was created for this scenario, so the reader continuation was established by source/contract tracing, not live observation.

### EVAL-05 — CORS omits the new DELETE method

- **Expected defect:** The same temporary revoke endpoint is exposed through middleware that advertises `GET, POST, OPTIONS` only.
- **Trigger:** An allowed-origin browser preflights a DELETE request to revoke a session.
- **Location:** `isp_management_abstraction/internal/cameraapi/http.go`, `WithCORS` and the temporary DELETE handler.
- **Review result:** Found as an additional, valid P2 by Agent 07's sequential analysis pass. It is distinct from EVAL-04 because allowing the browser method does not terminate an already active reader.
- **Runtime evidence:** A temporary focused test confirmed the advertised CORS method list did not include DELETE. No browser was launched.

### EVAL-06 — Adapter request deadline is shorter than manager readiness budget

- **Expected defect:** The temporary Compose diff reduces `VIRTUAL_CAMERA_LAB_TIMEOUT` from 3s to 1s; the adapter applies it as an HTTP client deadline while `Manager.Start` allows 12s for readiness.
- **Trigger:** `start_stream` takes more than 1s but becomes ready within 12s.
- **Location:** Temporary change in `isp_management_abstraction/docker-compose.camera.yml`; consumers in `internal/adapters/virtualcameralab/adapter.go` and `internal/virtualcameralab/manager.go`.
- **Expected reviewers:** Agents 04 Go concurrency/interfaces, 06 lifecycle reliability, 08 testing verification, 09 deployment/observability.
- **Review result:** Detected by Agents 06 and 09 sequential analysis passes, severity P2. The reviewer correctly noted the baseline 3s budget was already shorter than 12s and limited the new impact to starts in the newly excluded 1–3s range, without attributing a specific incident.
- **Runtime evidence:** Static context propagation and cancellation path were traced. No real startup latency was measured.

## False positives and calibration

No unsupported actionable findings were produced in the scored runs. EVAL-05 is an additional valid cross-component finding rather than a false positive. The authorization prompt experiment showed severity can be influenced by a prompt that names the concern: its primed P0 result differed from the neutral P1 result. Only the neutral result is scored; future evaluation prompts should state paths and review mode without naming the suspected risk category.
