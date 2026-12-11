# CAM-MEDIA-AUTH-02D: subscriber media authorization

This note records the incremental MediaMTX authorization boundary implemented in the camera-only platform at MediaMTX `1.21.1`. Camera device enrollment and publisher identity remain independent of Authentik. The SIM-01 and CAM-EMU fixtures use development-only credentials and are not production ownership evidence.

## Current authorization and revocation sequence

```mermaid
sequenceDiagram
    autonumber
    actor Browser as Subscriber browser
    participant BFF as Camera platform BFF/API
    participant Policy as Camera authorization policy
    participant Grants as In-memory media grant service
    participant MTX as MediaMTX 1.21.1
    participant Publisher as Camera publisher

    Browser->>BFF: OIDC login and verified session cookie
    Browser->>BFF: POST media-session (camera/profile)
    BFF->>Policy: authorize principal + tenant + camera
    Policy-->>BFF: allow / deny
    BFF->>Grants: CreateAuthorized(principal, tenant, camera, profile)
    Grants-->>BFF: WHEP base URL + separate random bearer + expiry
    BFF-->>Browser: media_credential (no-store)
    Browser->>MTX: POST /path/whep + Authorization: Bearer
    MTX->>BFF: HTTP auth callback (read, webrtc, path, id, token)
    BFF->>Grants: validate hash, expiry, exact path/profile grant
    BFF->>Policy: recheck current principal/tenant/camera
    BFF-->>MTX: 200 allow or 401/403 deny
    MTX-->>Browser: SDP answer + viewer-specific WHEP Location
    Publisher->>MTX: WHIP/RTSP publish with separate publisher credentials

    alt explicit logout, ownership revocation, or media grant expiry
        Browser->>BFF: logout (or policy revocation event calls lifecycle seam)
        BFF->>Grants: revoke matching grant(s)
        Grants->>MTX: POST /v3/webrtcsessions/kick/{callback session id}
        MTX-->>Browser: active WebRTC session closes
        Grants-->>MTX: future callback for revoked bearer denied
    end
```

## Trust boundaries

- Subscriber identity and tenant are taken from the server-side BFF session. The submitted legacy `demo_subscriber_id` is checked for consistency and never grants access.
- The MediaMTX callback is mounted at `/internal/media/authorize` outside the BFF session route because MediaMTX is a service caller. It requires a constant-time checked shared secret in the callback query, then validates each action separately.
- Subscriber playback uses a random per-grant bearer. Only its SHA-256 digest is retained. It is bound to the principal, tenant, camera, profile, exact path, WebRTC protocol, and an expiry.
- Publisher and MediaMTX API requests use different Basic credentials. RTSP reads and non-WebRTC reads are denied by the subscriber grant validator. Alternate playback protocols are disabled in the camera-only MediaMTX configuration; RTSP remains enabled for authenticated publishing and diagnostics.
- Browser code sends the bearer in an Authorization header through the same-origin WHEP player. It is not embedded in the playback URL or browser storage. The WHEP resource is deleted on viewer stop; server-side revocation also kicks the session.

## Implementation boundaries

- `internal/camera/api/http.go`: BFF protected camera routes, reusable policy, MediaMTX external-auth callback, ownership revocation seam.
- `internal/camera/media/service.go`: grant minting, server-side validation, expiry timers, per-grant revocation and MediaMTX session kicks.
- `internal/camera/identity/http.go`: server-side session gate and logout callback. Local logout remains effective if the session kick API fails; a 503 reports pending active media termination.
- `mediamtx.camera-only.yml`: external auth for the pinned MediaMTX runtime.
- `simulators/mobile-client/whep-player.js`: per-viewer authenticated WHEP negotiation and cleanup.
- `scripts/test-mediamtx-auth-integration.sh`: isolated real MediaMTX integration harness.

## Limitations and remaining blockers

1. **Resolved by CAM-MEDIA-AUTH-02E:** because MediaMTX's session list does not expose grant identity, startup recovery enumerates and terminates every non-publishing WebRTC session on configured protected paths before opening subscriber API routes. This is fail-closed and disconnects authorized viewers on those paths during restart. See [02E recovery design](CAM-MEDIA-AUTH-02E.md) and its real MediaMTX integration evidence.
2. The configured authorization policy is static at startup. The `RevokeCameraAccess` lifecycle method revokes future grants and active sessions when called, but no ownership-change event source exists in this repository. Connect it only after the minimal ownership authorization contract is defined. Treat runtime ownership revocation as a P1 integration blocker.
3. BFF logout revokes all active grants for the verified principal and tenant. Secure mode limits media grants to no more than the BFF's 30-minute idle lifetime; grant-expiry timers terminate active playback even without a later API call. Distributed BFF/media state and cross-replica logout are not implemented.
4. The separate legacy `virtual-devices/mediamtx.yml` stack is not part of the protected camera-only Compose deployment and still contains anonymous development media permissions. It must not be used to serve protected NexSutra streams. Removing this legacy path requires a separate subscriber-flow migration because its current UI embeds MediaMTX directly.
5. MediaMTX callback traffic uses the private camera-media Compose network over HTTP. Production network isolation and secret management must preserve that boundary.

## SIM-01 runtime recovery record — 2026-10-21

The SIM-01 mounted MediaMTX file is read by MediaMTX directly; Compose does not interpolate placeholders inside that bind-mounted file. The callback address is therefore supplied by the supported `MTX_AUTHHTTPADDRESS` environment override, with the secret held in the ignored local `.env.sim01`. The effective configuration was verified against the live API after final recreation: `authMethod=http`, `authHTTPExclude=[]`, `authInternalUsers=[]`, API/WebRTC/RTSP enabled, RTMP/HLS/SRT disabled. The TCP listeners remain loopback-published. The healthcheck verifies only that the MediaMTX API listener accepts TCP connections; an authenticated API check caused a Compose dependency cycle because the callback is served by camera-platform.

The current secure SIM-01 camera platform requires a dedicated PostgreSQL store. Recovery added a separate camera-only database and named volume rather than reusing Authentik's database or volume. The new database has no ownership records; test-account assignments in `MEDIA_SESSION_MAPPINGS_JSON` remain fixtures and do not authorize secure routes. The Authentik configuration and credentials were left unchanged.

After final container recreation, anonymous path-list API, administrative kick, WHEP read, WHIP publish, and RTSP read/publish probes against an active configured path each returned HTTP 401. Authentik login initiation and OIDC discovery returned HTTP 201 and 200 respectively. The local ownership store has no authorized camera claims, so complete subscriber login, browser frame advancement, and cross-subscriber isolation remain unverified. Existing test-account credentials were not used. This runtime evidence does not establish production readiness.

No pilot or production readiness is implied by these changes.
