# CAM-CTRL-03: Unified Camera Command Routing

## Implemented boundary

The authenticated subscriber command endpoint remains the only subscriber-facing control API:
`POST /api/v1/demo-subscribers/{subscriberId}/cameras/{cameraId}/commands`.
The API resolves the principal from the server-side BFF session, requires the path subscriber to
match that principal, checks the camera authorization policy, then dispatches through the
transport-neutral `cameraapi.ControlService` (`catalog.ControlService`). Subscriber identity and
device credentials are not passed to the control adapter.

`cmd/camera-platform` composes the router from configured sources. Explicit camera device
provisions route to `connectivity.Server`, which uses its independent authenticated device WSS
session. In development only, configured virtual-camera lab IDs route to the lab adapter. The
existing signaling control client remains the fallback for legacy configured virtual cameras.
An explicit WSS route wins over a lab route for the same camera; an offline device returns an
unavailable error and never falls through to another source.

```mermaid
flowchart LR
  BFF[Authentik BFF session] --> API[Subscriber camera API]
  API --> Policy[Principal + tenant camera policy]
  Policy --> Router[ControlRouter]
  Router -->|explicit provision| WSS[Authenticated device WSS]
  Router -->|development lab ID| Lab[Virtual camera lab adapter]
  Router -->|legacy fallback| Signal[Existing signaling control client]
  WSS --> Device[Camera device agent]
```

The command `request_id` is preserved end to end. When omitted, the API creates a random
correlation ID. WSS command deadlines, acknowledgments, cancellation, duplicate handling, and
offline behavior remain owned by `connectivity.Server`. API errors distinguish timeout (504),
client cancellation (408), and unavailable routing/device state (503).

## Scope and limitations

This change does not add QR claiming, persistent ownership, a new device protocol, or a second
public control endpoint. Device enrollment credentials authenticate only to the device listener;
they do not authenticate subscriber API calls. Subscriber authorization continues to depend on
the configured camera authorization policy and verified BFF session.

The signaling fallback remains a compatibility path for existing virtual cameras. Camera source
selection is currently configuration based; this increment does not introduce a persistent
source registry or production ownership schema. Development lab routes are not installed in
secure mode.
