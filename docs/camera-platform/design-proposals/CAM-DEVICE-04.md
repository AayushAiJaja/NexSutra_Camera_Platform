# CAM-DEVICE-04: Device Credential Lifecycle

## Credential state and protocol

The camera platform stores one current credential digest and monotonically increasing version
per device. Credentials are generated from 256 bits of cryptographic randomness and returned
once to the authorized operator. PostgreSQL stores only the SHA-256 digest, device/camera
binding, allowed commands, expiry, revocation state and version. Device enrollment remains
`POST /device/v1/enroll`; it still exchanges the enrollment secret for the existing short-lived,
single-use WSS connection token. Connection tickets are ephemeral and bound to the credential
version that created them.

```mermaid
sequenceDiagram
  participant O as Authorized operator
  participant A as Device admin API
  participant DB as PostgreSQL credential store
  participant S as Device WSS server
  participant D as Camera agent
  O->>A: Issue / rotate / revoke (operator authorization)
  A->>DB: Atomic credential state + audit event
  DB-->>A: Committed version
  A->>S: Invalidate tickets and close this device session
  A-->>O: One-time new secret (issue / rotate only)
  D->>S: HTTPS enrollment with current secret
  S->>DB: Read active credential, verify digest/version/expiry
  S-->>D: Short-lived one-use connection token
  D->>S: WSS connect with token
  S->>DB: Recheck version before registering session
  S-->>D: Authenticated WSS session
```

Rotation commits a new digest and version atomically, invalidates the old secret immediately,
invalidates outstanding tickets, and closes only that device's active WSS session. The current
camera agent has no in-band credential update protocol, so the operator must securely install
the one-time replacement in the device's supported configuration and restart/reconnect it.
There is no overlap period. Revocation is terminal for that device record. An explicitly
authorized replacement operation may reactivate it only with a new secret and higher version;
the revoked credential remains invalid. Zero expiry means the operator selected no expiry.

The lifecycle administration endpoints are mounted on the device listener and require their
own authorization. They do not use Authentik subscriber sessions, device credentials, or the
development lab operator token. Issue and rotation return a generated secret once; there is no
credential-read endpoint. Responses are marked `Cache-Control: no-store`, and secrets are never
logged. Durable audit rows contain actor, device, action, version, reason code, correlation ID
and time; they do not contain plaintext or credential digests.

The initial secure deployment authorizer uses one high-entropy `CAMERA_DEVICE_ADMIN_TOKEN`
as a single operator service identity. Lifecycle audit rows therefore identify that token
identity, not an individual human. Deployments that require per-operator attribution need a
trusted operator identity and role mapping before broader administration is enabled.
Secure mode also requires `CAMERA_DEVICE_ADMIN_ALLOWED_CIDRS`; authorization checks the direct
TCP peer address and does not trust forwarded-IP headers. Compose does not publish the device
listener to the host, and deployments must keep it on private control networks that admit only
device traffic and trusted operator automation.

## Persistence and deployment

`camera_device_credentials` and `camera_device_credential_events` are created by the append-only
PostgreSQL migration `002_camera_device_credentials.sql`. Secure mode requires `DATABASE_URL`
and fails startup if the database or migrations are unavailable. Development may continue to
use its isolated in-memory fixture provisioning when no database is configured; static JSON
provisioning is rejected in secure mode. Device auth remains independent of Authentik.
The durable lifecycle API is wired in the camera-only `camera-platform` deployment. The
combined ISP `cmd/server` Compose mode remains a development fixture path and does not expose
the persistent credential administration API in this increment.

Rotation/revocation state is durable across platform restarts. Active WSS sessions and enrollment
tickets are deliberately ephemeral. This deployment currently assumes one active camera
platform process for each credential store; cross-replica active session termination is not
implemented. Physical ODM secure storage, remote replacement delivery, manufacturing identity,
and firmware support remain outside this increment.
