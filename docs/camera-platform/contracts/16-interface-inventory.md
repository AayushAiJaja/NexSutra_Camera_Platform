# Interface Inventory and Compatibility Rules

The machine-readable inventory is `interfaces.json`; the selected pilot request/response/message schemas are `pilot-interface-schemas.json`, referenced from the inventory. It distinguishes `EXISTING_LAB_API`, `EXISTING_DEMO_ONLY`, `EXISTING_PROTOTYPE`, `STANDARD_FOR_INGEST`, `ACTIVE_IETF_DRAFT_AT_2026_10_12`, and `PROPOSED`. “Existing” describes source code, not production authorization or SLA. Camera-only `cmd/camera-platform` wires `internal/cameraapi`; combined ISP `cmd/server` wires `internal/api`. Both declare similar camera route paths. Confirm the selected process/composition when binding a client; the paths do not represent one shared handler instance.

## Existing camera API evidence

Camera routes are declared in `internal/cameraapi/http.go` (camera-only process) and `internal/api/http.go` (combined ISP process):

| Method / path | Behavior | Current security limitation |
|---|---|---|
| `GET /healthz`, `/readyz` | Liveness/readiness response | Readiness handler is shallow; does not prove camera or media readiness. |
| `GET /api/v1/cameras[?limit&cursor]` | Inventory | No subscriber authentication contract in this handler. |
| `GET /api/v1/cameras/{cameraId}` | Camera detail | Canonical ID validation is not authorization. |
| `GET /api/v1/cameras/{cameraId}/profiles` | Profiles | Metadata only; not proof of stream. |
| `GET /api/v1/cameras/{cameraId}/capabilities` | Capability support/limitation | Capability does not grant authority or imply working control. |
| `GET /api/v1/demo-subscribers/{subscriberId}/cameras` | Explicit configured demo assignment | Path ID is caller supplied, not authenticated identity. |
| `POST /api/v1/cameras/{cameraId}/media-sessions` | Creates in-memory grant and returns direct MediaMTX URL | Body contains `demo_subscriber_id`; expiry does not enforce MediaMTX read access. |
| `GET /api/v1/media-sessions/{sessionId}` | Reads in-memory grant | No production session owner identity or media reader revocation. |
| `GET /api/v1/demo-subscribers/{subscriberId}/cameras/{cameraId}/runtime` | Runtime read | Static demo allowlist only. |
| `POST /api/v1/demo-subscribers/{subscriberId}/cameras/{cameraId}/commands` | `get_status`, `get_capabilities`, `start_stream`, `stop_stream`, `ping` | Demo allowlist only; `stop_stream` controls publisher/camera lifecycle, not one viewer. |

The current MediaMTX configuration is a loopback lab arrangement with `user:any` permissions. Never copy it into a public/pilot deployment. CORS is browser-origin policy, not principal authentication. Current media session status `ISSUED` does not establish that a peer connected or video decoded.

Device enrollment/control and camera WebRTC signaling are separate prototypes: IF-015A/B map to `internal/cameraconnectivity`; IF-015C maps to `internal/cameralink`. Their tokens, state stores, protocol messages and owners are not interchangeable.

## Target API conventions

- Base path `/api/v1`; production HTTPS only. OpenAPI 3.x and JSON Schema are implementation artifacts owned by CAM-29 after this contract set is approved.
- Subscriber/admin principal and tenant context are injected from verified authentication; body/path IDs identify the requested resource but confer no permission.
- Device APIs use device-bound authentication distinct from user/API bearer tokens.
- Mutations accept an idempotency key and expire time; target/tenant are verified before side effects. Destructive operations never blind-retry.
- Errors use the envelope in `interfaces.json`: stable code, safe message, opaque correlation ID, retryable flag. Do not leak resource existence across tenants.
- Pagination is bounded and cursor-based. Limits and rate quotas are published per endpoint.
- Media grants are short lived, camera/profile/action/session/tenant/subject-bound, and enforced by the media plane. No long-lived bearer secret in an ordinary URL or logs.
- Active revoke closes established reader/control/talkback state; a future session delete route is not sufficient unless it drives actual media teardown.

## Selected pilot interface contracts

`interfaces.json` remains canonical for IDs, routes/protocols, existing-versus-proposed status, and base requirement links. Newly added logical interfaces IF-026–IF-033 are proposed only. `pilot-interface-schemas.json` defines the selected 17 schema profiles and examples; the pilot selection, state owners, transition effects, acceptance stimuli and thresholds are detailed in [22-pilot-contract-completion.md](22-pilot-contract-completion.md). The schemas are not evidence of deployed handlers. Existing IF-015A/B behavior is described from source and separated from the proposed target error envelope.

## Device control message contract

The existing WebSocket protocol is version 1 and caps JSON envelopes at 16 KiB. Existing message kinds are heartbeat, heartbeat acknowledgement, command, command acknowledgement, and command result. Device/camera identifiers are syntax-validated, commands are allowlisted per provisioning record, and request IDs are used. This is a prototype protocol with static config and in-memory credential/ticket/replay state. Any production continuation must define durable key/cert issuance, rotation/revocation latency, command expiry/idempotency/reconciliation, sequence/generation fencing, and protocol compatibility.

## Media protocol roles

- RTSP remains a lab/legacy ingest option, not the product device identity or viewer authorization boundary.
- WHIP is a standardized ingest protocol (RFC 9725); it carries media session establishment and its resource lifecycle, not NexSutra subscriber/account semantics.
- WHEP is an IETF draft at the evidence date; pin implementation behavior and treat compatibility as a product dependency.
- WebRTC media uses ICE/DTLS-SRTP. NexSutra owns signaling policy, grant issuance, camera ownership and session lifecycle.
- TURN relays peer media when policy/network requires; MediaMTX does server-mediated ingest/fan-out. The two are not interchangeable.

