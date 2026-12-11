# End-to-End Architecture

## Logical components

```mermaid
flowchart LR
  ODM[Camera firmware / secure element] -->|outbound TLS control| EDGE[Device connectivity edge]
  ODM -->|authenticated media publish| INGEST[Media ingest]
  EDGE --> REG[Device registry and control plane]
  WEB[Browser / native app] --> IDP[Subscriber identity]
  IDP --> API[Camera API and authorization]
  API --> REG
  API --> SESS[Media session coordinator]
  SESS --> AUTH[Media grant authority]
  AUTH --> MTX[MediaMTX or approved media plane]
  INGEST --> MTX
  WEB -->|WHEP/WebRTC read with scoped grant| MTX
  API -. optional adapters .-> ISP[ISP IdP / OSS-BSS / CRM]
  API --> AUDIT[Audit and observability]
  REG --> DB[(Persistent registry / policy / audit)]
  SESS --> DB
```

The diagram is logical. It does not require one process per box. Keep the current Go modular-monolith boundary unless measured scale or blast-radius evidence justifies separate deployment. Media delivery is independently scalable because it has different bandwidth and session-resource behavior.

## Plane boundaries

| Plane | Owns | Must not own |
|---|---|---|
| Identity/trust | Device and user authentication, workload identity, revocation | Camera media bytes |
| Device control | Heartbeat, commands, desired/reported config, OTA coordination | Viewer signaling credentials |
| Camera registry | Canonical identity, tenant/owner relationships, capabilities, freshness | Vendor wire formats as product semantics |
| Session/signaling | Authorize session, select path, create grant, reconcile viewer lifecycle | Long-lived identity secret in URL |
| Media | Authenticated ingest, read enforcement, relay/fan-out, negotiated media | Ownership as anonymous path naming |
| ISP adapters | Optional tenant IdP, provisioning and billing events | Core camera availability dependency |
| Operations | Metrics, traces, audit, support diagnostics | Raw content or bearer secrets by default |

## Device-to-cloud path

1. Manufacturing provisions a unique device identity and trust anchor under CAM-01/CAM-07.
2. Claim bootstrap binds a one-time proof to a subscriber and tenant under CAM-02/CAM-16.
3. Camera initiates outbound TLS control; the service authenticates, heartbeats and exposes typed commands under CAM-03/CAM-05.
4. Device separately publishes an authenticated media stream or an approved device agent provides it under CAM-08. Control connectivity is not proof of publisher readiness.
5. The registry derives online state only from current authenticated observations, not process launch or stale data.

## Viewer/media path

1. Client authenticates with native NexSutra identity or optional ISP federation.
2. Camera API obtains trusted tenant, subject, role, ownership and camera policy server-side.
3. Session coordinator requests a per-session grant scoped to tenant, camera, profile, action, expiry, and session identifier.
4. Media plane validates that grant at the actual WHEP/read/publish boundary. Direct path access without the grant is denied.
5. Browser/mobile establishes WebRTC and reports connected state separately from decoded/rendered frames.
6. Disconnect, revocation, expiry or account suspension closes the specific reader and prevents reconnect. It does not stop a shared camera publisher while other authorized readers remain.

The repository currently uses MediaMTX iframe playback and an in-memory API grant that does not secure/revoke the direct path. The architecture above is a target contract, not implemented behavior.

## Transport assessment

- **WebRTC:** media transport with DTLS-SRTP and ICE; it does not define NexSutra's device identity, business authorization or application signaling.
- **WHIP:** standard HTTP-based WebRTC ingest (RFC 9725); useful when an ODM/agent implements it. It is not a device-management protocol.
- **WHEP:** HTTP-based WebRTC egress currently an IETF Internet-Draft; MediaMTX implements it, but NexSutra must pin/test the chosen implementation and not claim final standard status.
- **Pion:** Go WebRTC implementation in repo for camera/link/talkback experiments; use where Go ownership justifies it, not as a second media architecture without measured need.
- **MediaMTX:** existing server-mediated ingest/fan-out and WebRTC endpoint; current `user:any` lab configuration is not a production authorization design.
- **RTSP:** useful for existing/legacy cameras and VirtualCamera lab sources; not the primary new ODM cloud-control contract.
- **ONVIF:** optional legacy LAN gateway/interoperability adapter; current adapter is read-only, not branded-camera firmware integration.
- **HTTPS/WSS:** appropriate for outbound control/bootstrap and APIs. Control and media authorization still need separate identities/grants.
- **STUN/TURN:** ICE discovery/relay. TURN carries a peer connection when direct connectivity fails; it is not equivalent to MediaMTX fan-out. Public deployment needs expiring credentials, candidate-path telemetry and cost measurement.

## Data ownership

| Data | System of record (target) | Current evidence |
|---|---|---|
| Device identity/credential state | Device identity registry/HSM-backed credential authority | Static config + in-memory hashes/tickets |
| Ownership/share/tenant | Camera product persistence | Static demo mapping only |
| Camera/capabilities | Canonical device registry plus source provenance | Canonical types and ONVIF reads, no persistent camera registry proven |
| Desired/reported device config | Device twin | Heartbeat observation in memory; no full twin |
| Viewer session/grant | Session store + media enforcement authority | In-memory API record; path access independent |
| Video/audio recordings | Explicit tenant-scoped recording store | Not implemented |
| Audit/security events | Durable append-oriented audit | Partial logs/tests; camera audit service not evidenced |

## Optional legacy architecture

An optional customer LAN gateway can discover ONVIF/RTSP devices and publish outbound to NexSutra. The gateway has its own identity, camera credential vault, update lifecycle and per-camera authorization. It is a separately qualified product and must never be required for direct-connect ODM cameras.
