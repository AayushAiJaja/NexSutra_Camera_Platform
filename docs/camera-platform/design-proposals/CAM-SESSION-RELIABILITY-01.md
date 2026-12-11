# CAM-SESSION-RELIABILITY-01 — Single-subscriber session and playback reliability

**Status:** Implemented in the current worktree; not committed or deployed.  
**Scope:** Continuous protected playback renewal, browser authentication-expiry handling, and persistent BFF sessions for the existing single-instance camera platform.

## Decisions

1. Keep the 15-minute media-grant TTL. The browser renews before expiry through `POST /api/v1/media-sessions/{sessionId}/renew`; renewal revalidates the verified BFF session, current tenant-bound camera authorization, and the grant's camera/profile/session scope.
2. Rotate the unguessable media bearer on every renewal, retaining only its SHA-256 digest in the media service. Permit one WHEP reader per grant. Update the bearer inside the existing same-origin player iframe and keep its current WHEP resource and peer connection open. Do not create a second viewer during renewal.
3. Bind every secure media grant to the opaque BFF session ID. Logout revokes grants for that session only. A per-session in-process guard serializes logout against media creation and renewal; ownership removal continues to use the existing camera-wide revocation seam.
   Media-session metadata reads are also bound to that exact BFF session and omit the bearer. A same-subscriber second browser session cannot read another session's grant.
4. Treat explicit authorization denial as a reason to revoke the current session's grant. Treat an authorization dependency error as `503` without broadly revoking other BFF sessions. The normal ownership-removal flow remains responsible for revoking all viewers for that camera.
5. Centralize frontend `401` handling in the API helper. A confirmed `401` clears signed-in UI state and stops local players; transient network and `5xx` failures keep the session state and player while showing an unavailable status. A denied renewal closes playback before the current lease expires.
6. Persist BFF sessions in the existing camera PostgreSQL database. Store SHA-256 hashes of the random opaque session IDs, and AES-GCM ciphertext for CSRF and OIDC ID-token fields. Require a stable, externally supplied, base64-encoded 32-byte `CAMERA_BFF_SESSION_ENCRYPTION_KEY` in secure mode. Preserve the 30-minute idle timeout and 8-hour absolute lifetime.

## Runtime and security boundaries

```mermaid
sequenceDiagram
    participant UI as Dashboard
    participant BFF as Camera API / BFF
    participant DB as Camera PostgreSQL
    participant Media as Media grant service
    participant MTX as MediaMTX
    participant WHEP as Existing browser WHEP player

    UI->>BFF: POST media session (verified BFF cookie)
    BFF->>DB: Load active session; refresh idle activity
    BFF->>BFF: Check tenant, principal, and camera ownership
    BFF->>Media: Create grant bound to BFF session
    Media-->>UI: no-store session + short-lived bearer
    UI->>MTX: WHEP playback with bearer
    MTX->>BFF: HTTP auth callback (read/path/protocol/bearer)
    BFF->>Media: Validate grant; bind one MediaMTX reader ID
    loop Before each media lease expires
        UI->>BFF: POST /media-sessions/{id}/renew (same BFF cookie)
        BFF->>DB: Verify session and refresh idle activity
        BFF->>BFF: Recheck tenant, ownership, and camera authorization
        BFF->>Media: Rotate bearer; extend lease for same reader
        Media-->>UI: no-store replacement bearer + expiry
        UI->>WHEP: Same-origin RENEW message; keep existing peer connection
        WHEP-->>UI: RENEWED acknowledgment
    end
    UI->>BFF: POST logout (CSRF protected)
    BFF->>DB: Delete this BFF session
    BFF->>Media: Revoke only grants bound to this BFF session
    Media->>MTX: Kick associated active reader
```

The BFF session row persists across camera-platform restarts when PostgreSQL data and the encryption key are preserved. Media grants and their MediaMTX reader mappings remain process-local. On startup, the existing MediaMTX reconciliation gate removes sessions on protected paths whose grants cannot be recovered, so a platform restart can interrupt active video; the browser can start a new authorized grant after restoring its BFF session.

The encryption key is not a database credential and must be stored in deployment secret management. Losing or changing it makes persisted CSRF/ID-token fields undecryptable; reads fail closed. Key rotation requires an explicit session migration or invalidation procedure and is not implemented here. Multi-replica operation is not supported by the in-process media grant map or session guards.

## Verification evidence

Results from the current source tree:

- `go test ./...` in an isolated `golang:1.25` container — **PASS** (all Go packages).
- Camera API regression coverage verifies another BFF session for the same subscriber cannot read the grant and the owning session's metadata response is `no-store` and contains no bearer.
- `go test -p 1 ./internal/camera/identity/postgresstore -count=1 -v` against a disposable PostgreSQL 16 container — **PASS**. Verified session lookup after replacing the store instance, raw ID hash and encrypted protected fields, deletion visibility, idle expiration, and absolute expiration.
- `scripts/test-mediamtx-browser-integration.py` — **PASS** against isolated MediaMTX `1.21.1-ffmpeg` and Playwright/Chrome. Two browser viewers decoded 320×240 frames. Viewer A advanced from 13 to 17 decoded frames and then to 25 while crossing two eight-second test lease boundaries. The same MediaMTX reader ID remained active, each prior bearer was rejected with HTTP 401, logout terminated only viewer A while viewer B continued advancing, and viewer B resumed advancing after synthetic publisher restart. Production TTL remains 15 minutes.
- `python3 test_simulator.py "401 stops viewer"` — **PASS**. A protected API `401` cleared the signed-in state and removed the local player. A mocked transport failure preserved both the signed-in state and player.
- `node --check` for `app.js` and `whep-player.js` — **PASS**.
- Independent security review found no P0 subscriber/tenant authorization bypass. Its renewal-path P2 broad-revocation finding was corrected: policy-store errors now return one `503` without revoking viewers; explicit denial revokes only the current BFF-bound grant. The regression test verifies recovery after the authorization policy becomes available again.
- The independent session review identified an early timer callback edge if the wall clock moves backward. Expiry now reschedules against the stored deadline; `go test -race ./internal/camera/media` — **PASS**, including `TestEarlyGrantExpiryCallbackReschedulesTimer`.

These checks use isolated test resources and do not rebuild or restart the shared SIM-01 deployment. They do not establish live Authentik login during a container restart or multi-replica behavior.

## Suggested commit boundaries

1. **Playback lease renewal:** media grant rotation and expiry fencing, session-bound media API, player renewal messaging, and real MediaMTX browser renewal test.
2. **Frontend session expiry:** centralized `401` behavior, transient-error handling, and focused Playwright regression.
3. **Persistent BFF sessions:** PostgreSQL migration/store, encryption-key configuration, process wiring, idle/absolute expiration and logout tests, and deployment documentation.

Keep the shared SIM-01 image/runtime untouched until separately authorized deployment verification.
