# CAM-MEDIA-AUTH-02E: restart-safe playback authorization

This increment closes the process-local MediaMTX session ownership gap from 02D by reconciling WebRTC sessions before the protected camera API becomes available. It uses the pinned MediaMTX 1.21.1 authenticated v3 API and does not add a state store or alter camera publishing credentials.

## Recovery and authorization sequence

```mermaid
sequenceDiagram
    autonumber
    participant Platform as Camera platform startup
    participant Grant as In-memory media grant service
    participant API as MediaMTX authenticated v3 API
    participant MTX as MediaMTX
    participant Browser as Subscriber browser
    participant BFF as Camera API / BFF

    Platform->>Grant: Build protected camera path set
    Platform->>BFF: Bind listener with callback-only startup gate
    Platform->>API: GET /v3/webrtcsessions/list (all pages)
    API-->>Platform: session id, path, state (no grant identity)
    Note over Platform,MTX: Association cannot be proven after restart
    loop Each protected path, each non-publish session
        Platform->>API: POST /v3/webrtcsessions/kick/{id}
        API->>MTX: Terminate selected WebRTC reader
    end
    Platform->>API: Re-list and verify protected readers are gone
    API-->>Platform: No protected non-publish sessions
    Note over Platform,BFF: Subscriber API remains 503 until reconciliation succeeds
    Browser->>BFF: Authenticated request for camera/profile grant
    BFF->>Grant: Authorize current session; mint short-lived random bearer
    BFF-->>Browser: Bearer + WHEP endpoint
    Browser->>MTX: POST protected-path WHEP with bearer
    MTX->>BFF: External auth callback (read/webrtc/path/id/token)
    BFF->>Grant: Validate scope, expiry, revocation; associate live session id
    BFF-->>MTX: Allow or deny
    MTX-->>Browser: WHEP answer / active viewer
    BFF->>Grant: Logout or ownership revocation
    Grant->>API: Kick only session IDs recorded for affected grant(s)
    API->>MTX: Terminate selected viewer(s)
```

## Recovery policy

The MediaMTX session-list API returns a session ID, path, and state, but no bearer, principal, tenant, or NexSutra grant ID. Therefore a restart cannot safely distinguish a valid old viewer from an expired or revoked one. On startup, the platform enumerates all pages and terminates every non-publishing WebRTC session on its configured protected camera paths. Publishing sessions and sessions on unrelated paths are preserved. It lists again and starts serving only after no protected reader remains. Any API, pagination, malformed-record, kick, or verification failure aborts startup (fail closed).

The platform starts with empty in-memory grants after restart. Old bearer credentials consequently remain invalid even if a caller retries them. A new grant is required. During a controlled platform restart this policy disconnects all viewers on protected paths, including viewers whose grant might otherwise still be within its TTL; it does not disturb unrelated MediaMTX paths or camera publishers.

## Runtime boundaries

- The platform binds its HTTP listener before reconciliation so MediaMTX can authenticate the v3 API callback. During recovery, only `/internal/media/authorize` is served; subscriber API and readiness routes return 503. Reconciliation failure shuts down the listener. The protected API gate opens only after verified recovery. Development fixtures remain a separate API identity path and do not authorize secure routes.
- Subscriber authorization continues through the server-side BFF principal/tenant policy and short-lived per-grant bearer. The bearer is stored server-side only as a digest and scoped to a camera, profile, path, and WebRTC read.
- Camera publishing uses independent publisher credentials and is identified as `publish` in the MediaMTX list API. Reconciliation leaves those sessions intact.
- Runtime logout/ownership revocation uses the session IDs observed on successful MediaMTX authorization and kicks only those viewer sessions. Restart recovery is intentionally broader because the list API has no grant association.
- The isolated browser test uses the repository's WHEP player and a real Chrome/Chromium browser against a uniquely named, isolated MediaMTX container and network. It does not start or restart the shared lab.

## Remaining limitations

1. Restart recovery is path-scoped and disconnects all viewers on protected paths. Selective preservation across restart would require MediaMTX to expose reliable grant/session association or a durable NexSutra grant/session mapping; neither is introduced here.
2. Grants, revocation state, and active session mappings remain process-local. Multi-replica coordination, cross-replica logout, and platform restart survival for grants are not implemented.
3. Ownership policy is still the configured in-memory authorization contract. No durable ownership schema or ownership-change event source is added; callers must invoke the existing revocation seam when a supported ownership change occurs.
4. The separate legacy development MediaMTX stack is outside the secure camera-only deployment. It must not carry protected streams.
5. Callback/API secret provisioning and private-network isolation remain deployment responsibilities.

This implementation and its tests do not establish pilot or production readiness.
