# End-to-End User and System Journeys

Each acceptance case is a future verification contract, not a claim that the flow exists. Participants and message arrows define system sequence. Any operation without a current API is marked future. Tests must use trusted identities and actual media/device effects; mocks are appropriate only for unit/API boundaries.

## J-01 — ISP tenant created and configured

- **Participants:** NexSutra operator, Tenant API, identity/config store, audit.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as NexSutra operator
    participant P2 as Tenant API
    participant P3 as identity/config store
    participant P4 as audit
    P1->>P2: request tenant creation
    P2->>P3: validate and persist
    P2->>P4: audit decision
    P2->>P1: return tenant ID and version
  ```
- **States:** ABSENT → PENDING_REVIEW → ACTIVE or REJECTED; updates version configuration.
- **Security boundary:** platform admin role and tenant namespace; tenant ID cannot be self-asserted as authority.
- **Success:** unique tenant created, configuration validated and audit is queryable.
- **Failure:** duplicate domain, invalid configuration, store outage; no partial active tenant.
- **Observability:** create outcome, latency, validation reason, actor/tenant correlation without secret fields.
- **Acceptance:** CAM-19-TC-001/003; create two tenants and prove same domain/ID conflict handling and no cross-tenant lookup.

## J-02 — ODM camera manufactured and provisioned

- **Participants:** ODM manufacturing station/HSM, NexSutra provisioning authority, device secure element, registry.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as ODM manufacturing station/HSM
    participant P2 as NexSutra provisioning authority
    participant P3 as device secure element
    participant P4 as registry
    P1->>P2: submit model and batch
    P1->>P3: inject protected key
    P3->>P2: return public identity proof
    P2->>P4: register model and revocation state
    P2->>P1: release shipment record
  ```
- **States:** UNPROVISIONED → CREDENTIAL_ISSUED → REGISTERED → SHIPPED; invalid key → QUARANTINED.
- **Security boundary:** manufacturing role and HSM; raw private key is never exported or logged.
- **Success:** unique identity maps to exact SKU/firmware and can authenticate once deployed.
- **Failure:** duplicate identity, missing secure storage or injection mismatch quarantines unit.
- **Observability:** batch, SKU, identity reference, signer, result and audit; no key material.
- **Acceptance:** CAM-01-TC-001 and CAM-07-TC-001 on production-like hardware/fixture.

## J-03 — Camera shipped to subscriber

- **Participants:** fulfillment system, tenant inventory, subscriber order, camera package/QR.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as fulfillment system
    participant P2 as tenant inventory
    participant P3 as subscriber order
    participant P4 as camera package/QR
    P3->>P2: reserve unclaimed device for order
    P2->>P1: return one-time claim
    P1->>P4: pack claim reference only
    P1->>P3: record delivery
  ```
- **States:** AVAILABLE → RESERVED → SHIPPED → DELIVERED; return → AVAILABLE or QUARANTINED.
- **Security boundary:** shipment QR contains an unguessable one-time claim proof, not reusable device credential.
- **Success:** package resolves to one unclaimed device and authorized tenant/order context.
- **Failure:** stolen/duplicated/expired claim reference is invalidated and support flow is audited.
- **Observability:** order/device reference, claim generation/expiry and delivery event.
- **Acceptance:** CAM-02-TC-001 duplicate, expiry and wrong-order negative variants.

## J-04 — Subscriber installs camera and connects home Wi-Fi

- **Participants:** subscriber app, local bootstrap channel, camera, home AP.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as subscriber app
    participant P2 as local bootstrap channel
    participant P3 as camera
    participant P4 as home AP
    P1->>P2: scan claim and pair locally
    P2->>P3: send Wi-Fi credentials over protected channel
    P3->>P4: associate to access point
    P3->>P2: return non-secret result
  ```
- **States:** UNCLAIMED → PAIRING → WIFI_CONNECTING → ONLINE or WIFI_FAILED.
- **Security boundary:** app verifies device proximity/claim; Wi-Fi secrets are protected in transit and omitted from logs.
- **Success:** device connects and reports a current authenticated state.
- **Failure:** invalid Wi-Fi/network or pairing timeout leaves device recoverable without ownership transfer.
- **Observability:** coarse bootstrap state/reason only; do not collect SSID/password unless approved.
- **Acceptance:** CAM-02-TC-002 on each supported ODM bootstrap path.

## J-05 — Camera securely registers with NexSutra

- **Participants:** camera, DNS/TLS edge, credential authority, connectivity service, registry.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as camera
    participant P2 as DNS/TLS edge
    participant P3 as credential authority
    participant P4 as connectivity service
    participant P5 as registry
    P1->>P2: open outbound TLS and prove identity
    P2->>P3: validate credential and revocation
    P2->>P4: create connection generation
    P4->>P1: record authenticated heartbeat
  ```
- **States:** OFFLINE → AUTHENTICATING → CONNECTED; revoked → REJECTED.
- **Security boundary:** device identity is independent of IP address; TLS identity and credential scope are validated.
- **Success:** one active current-generation control session appears online.
- **Failure:** invalid cert, wrong mapping, replay or duplicate connection fails closed; no stale online state.
- **Observability:** authenticated device reference, generation, peer reason and timestamp; no token.
- **Acceptance:** CAM-01-TC-002, CAM-03-TC-001; replay and duplicate-session negative tests.

## J-06 — Subscriber claims camera ownership

- **Participants:** subscriber, subscriber IdP, claim service, registry/ownership store, camera.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as subscriber
    participant P2 as subscriber IdP
    participant P3 as claim service
    participant P4 as registry/ownership store
    participant P5 as camera
    P1->>P2: authenticate subscriber
    P2-->>P1: issue verified tenant-bound session
    P1->>P3: submit claim proof with authenticated session
    P3->>P4: verify device and trusted tenant
    P4->>P4: atomically bind one owner
    P4-->>P3: committed owner relation
    P3->>P5: notify device generation when required
    P3-->>P1: return outcome and audit reference
  ```
- **States:** UNCLAIMED → CLAIM_PENDING → OWNED; conflict → CLAIM_REJECTED.
- **Security boundary:** principal and tenant come from verified session; device claim is single-use and time-limited.
- **Success:** one owner; another claimant cannot concurrently claim it.
- **Failure:** wrong proof/expired/already-owned yields safe denial without revealing unrelated account data.
- **Observability:** claim correlation, decision, tenant and device reference.
- **Acceptance:** CAM-02-TC-001 and CAM-16-TC-001 with concurrent claims.

## J-07 — Camera establishes outbound cloud connectivity

- **Participants:** camera, public control edge, registry, heartbeat monitor.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as camera
    participant P2 as public control edge
    participant P3 as registry
    participant P4 as heartbeat monitor
    P1->>P2: resolve configured hostname
    P2->>P3: establish outbound TLS
    P3->>P4: authenticate and register current session
    P1->>P4: send heartbeat
    P4->>P3: update last-seen state
  ```
- **States:** CONNECTING → AUTHENTICATED → ONLINE; heartbeat timeout → OFFLINE.
- **Security boundary:** no inbound home port or anonymous device connection; certificate renewal must preserve identity.
- **Success:** independent public-WAN test confirms no inbound mapping and heartbeats current.
- **Failure:** DNS, TLS, auth or route failure is separately classified and reconnect remains bounded.
- **Observability:** connection reason, heartbeat age, TLS version and reconnect count.
- **Acceptance:** CAM-03-TC-001/002 on ordinary NAT and CGNAT environments.

## J-08 — Subscriber opens ISP-branded portal

- **Participants:** browser, tenant-domain TLS, portal, subscriber IdP, tenant config.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as browser
    participant P2 as tenant-domain TLS
    participant P3 as portal
    participant P4 as subscriber IdP
    participant P5 as tenant config
    P1->>P4: load tenant portal
    P4->>P2: begin login
    P2-->>P4: return authenticated session
    P4->>P5: load verified tenant branding
    P4->>P1: render scoped camera shell
  ```
- **States:** SIGNED_OUT → AUTHENTICATING → READY or AUTH_ERROR.
- **Security boundary:** tenant config is signed/authenticated and cannot select an arbitrary tenant; CSP/origin policy constrains player.
- **Success:** correct branding and tenant-scoped UI with no camera data before auth.
- **Failure:** expired session or tenant config outage displays safe recovery without stale cross-tenant content.
- **Observability:** client version, auth outcome and tenant reference; no tokens in URLs.
- **Acceptance:** CAM-17-TC-001, CAM-19-TC-003 on two independent tenant configs.

## J-09 — Subscriber requests live video

- **Participants:** browser, identity/API, ownership service, session coordinator, media plane, camera publisher.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as browser
    participant P2 as identity/API
    participant P3 as ownership service
    participant P4 as session coordinator
    participant P5 as media plane
    participant P6 as camera publisher
    P1->>P2: request camera and profile
    P2->>P3: authorize subject role and tenant
    P2->>P4: issue scoped grant
    P1->>P4: negotiate peer
    P4-->>P1: report decoded frame evidence
  ```
- **States:** IDLE → AUTHORIZING → NEGOTIATING → PLAYING or FAILED.
- **Security boundary:** authorization is enforced at both API and media read endpoint; path name alone is not permission.
- **Success:** actual video frames advance and selected connection/path is observable.
- **Failure:** denial, no publisher, codec/ICE error and timeout are distinguishable; no false LIVE state.
- **Observability:** request ID, grant ID hash, camera, setup latency, ICE class, decode delta; no SDP credentials.
- **Acceptance:** CAM-09-TC-001 plus direct-path negative checks in CAM-16-TC-002.

## J-10 — Camera media reaches authorized viewer

- **Participants:** camera/agent, authenticated ingest, MediaMTX, scoped reader, browser.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as camera/agent
    participant P2 as authenticated ingest
    participant P3 as MediaMTX
    participant P4 as scoped reader
    participant P5 as browser
    P1->>P2: publish with device grant
    P2->>P3: validate path
    P3->>P4: expose ready path
    P5->>P4: request media with viewer grant
    P4-->>P5: deliver media
    P5-->>P4: observe decode
  ```
- **States:** PUBLISHER_AUTH → PATH_READY → READER_AUTH → DECODING.
- **Security boundary:** separate publish/read policies; viewer grants cannot publish and device credentials cannot authorize subscriber read.
- **Success:** path readiness and browser decode both verified.
- **Failure:** stale path/no frames/mismatched profile rejects playback and identifies boundary.
- **Observability:** publisher and reader counts, codec/profile, frame/byte counters and grant decision.
- **Acceptance:** CAM-08-TC-001, CAM-09-TC-002 with unauthorized publish/read.

## J-11 — Second authorized viewer joins

- **Participants:** second subscriber/viewer, API, ownership policy, media plane, shared publisher.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as second subscriber/viewer
    participant P2 as API
    participant P3 as ownership policy
    participant P4 as media plane
    participant P5 as shared publisher
    P1->>P2: authenticate second viewer
    P2->>P3: authorize independently
    P2->>P4: create reader/grant
    P4-->>P1: deliver frames
  ```
- **States:** Viewer 1 PLAYING; Viewer 2 IDLE → PLAYING independently.
- **Security boundary:** viewer 2 independently authorized; no inherited first viewer credentials or peer state.
- **Success:** two reader sessions and independent progression.
- **Failure:** quota or authorization rejection leaves Viewer 1 intact.
- **Observability:** count readers separately from publisher; per-viewer session IDs and decode deltas.
- **Acceptance:** CAM-11-TC-001 at approved limit; repeat with N per test profile, no scale extrapolation.

## J-12 — Viewer disconnects without disrupting others

- **Participants:** viewer B, browser player, session coordinator, MediaMTX, viewers A/C.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as viewer B
    participant P2 as browser player
    participant P3 as session coordinator
    participant P4 as MediaMTX
    participant P5 as viewers A/C
    P1->>P3: stop viewer B session
    P3->>P4: close B reader only
    P4-->>P1: confirm B cleanup
    P4-->>P5: continue A/C frames
  ```
- **States:** B PLAYING → STOPPING → STOPPED; A remains PLAYING; publisher remains READY.
- **Security boundary:** resource owner is session-scoped; no camera-wide stop command is invoked.
- **Success:** B peer/reader closes; A frame counter advances during observation interval.
- **Failure:** cleanup timeout is visible and retried only under idempotent policy; A is not stopped.
- **Observability:** before/after reader IDs/count, publisher PID/path, A frame deltas, cleanup result.
- **Acceptance:** CAM-11-TC-001; five repeated lifecycle cycles with all layer counts captured.

## J-13 — Subscriber initiates talkback

- **Participants:** subscriber app/microphone, talkback auth, session router, camera speaker.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as subscriber app/microphone
    participant P2 as talkback auth
    participant P3 as session router
    participant P4 as camera speaker
    P1->>P2: request microphone after gesture
    P2->>P3: authorize role and session
    P3->>P4: negotiate upstream audio
    P3-->>P4: route audio to speaker
    P1->>P3: release and close track
  ```
- **States:** IDLE → PERMISSION → AUTHORIZED → TALKING → RELEASED/FAILED.
- **Security boundary:** talkback permission is distinct from view permission; binding includes authenticated user, camera and active session.
- **Success:** audio heard/decoded at physical target and release stops it within approved bound.
- **Failure:** denied permission, unauthorized role, wrong camera, competing talker or disconnect sends no audio.
- **Observability:** authorized start/stop, duration, result and codec; never store raw audio without explicit policy.
- **Acceptance:** CAM-12-TC-002/003; synthetic lab proves transport only, hardware test proves speaker path.

## J-14 — Subscriber performs PTZ control

- **Participants:** subscriber, capability API, authorization policy, command service, camera, audit service.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as subscriber
    participant P2 as capability API
    participant P3 as authorization policy
    participant P4 as command service
    participant P5 as camera
    participant P6 as audit service
    P1->>P2: request PTZ action
    P2->>P3: authorize role capability and bounds
    P3->>P4: send typed command
    P5-->>P4: acknowledge device command
    P5-->>P4: report observed motion
    P4-->>P1: return observed result or UNKNOWN/FAILED
    P4->>P6: record actor target command and outcome
  ```
- **States:** REQUESTED → AUTHORIZED → SENT → ACKNOWLEDGED → VERIFIED or UNKNOWN/FAILED.
- **Security boundary:** camera ownership, PTZ capability and role are checked independently; command bounded against unsafe movement.
- **Success:** physical camera reports/makes expected movement; UI says verified only with evidence.
- **Failure:** unsupported, denied, timeout or movement unverified is reported without fabricated success.
- **Observability:** actor/target/command duration/ack/verification and device response.
- **Acceptance:** CAM-05-TC-001 and CAM-04-TC-001 on PTZ-capable hardware.

## J-15 — Camera loses Internet and reconnects

- **Participants:** camera, home router, control edge, registry, media publisher, viewer.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as camera
    participant P2 as home router
    participant P3 as control edge
    participant P4 as registry
    participant P5 as media publisher
    participant P6 as viewer
    P1->>P2: WAN interruption
    P3->>P4: heartbeat expires and mark offline
    P4-->>P6: show viewer error
    P1->>P2: WAN restored
    P2->>P3: reauthenticate device
    P3->>P5: reconcile publisher
    P6->>P5: request new session
    P5-->>P6: deliver decoded frames
  ```
- **States:** ONLINE → DEGRADED → OFFLINE → CONNECTING → ONLINE; media independently recovers.
- **Security boundary:** reconnect always reauthenticates; old session generation/grants do not silently revive.
- **Success:** measured offline detection and recovery, with viewer decode resuming.
- **Failure:** control restored but media not ready is shown as partial recovery.
- **Observability:** outage start/end, heartbeat, publisher/path and playback timeline.
- **Acceptance:** CAM-03-TC-002, CAM-28-TC-002 under fault injection and WAN.

## J-16 — Camera changes home network or public IP

- **Participants:** camera, DHCP/home AP, DNS/TLS edge, ICE/session coordinator, viewer.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as camera
    participant P2 as DHCP/home AP
    participant P3 as DNS/TLS edge
    participant P4 as ICE/session coordinator
    participant P5 as viewer
    P1->>P2: network changes and old flow fails
    P1->>P3: resolve endpoint on new network
    P3->>P4: authenticate and negotiate new ICE
    P4-->>P5: deliver authorized stream
  ```
- **States:** ONLINE → NETWORK_CHANGED → RECONNECTING → AUTHENTICATED → PLAYING.
- **Security boundary:** IP is not identity; reconnect does not trust old address or ICE credentials.
- **Success:** same device identity works on new address and a new media session is authorized.
- **Failure:** DNS/cert/address mismatch does not weaken TLS or authorization.
- **Observability:** address change class and selected ICE route without exposing home topology to unauthorized roles.
- **Acceptance:** CAM-03-TC-002 and CAM-10-TC-002 with changed NAT mapping and public IP.

## J-17 — Firmware update succeeds or safely fails

- **Participants:** release signer, OTA coordinator, camera bootloader, registry, operator.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as release signer
    participant P2 as OTA coordinator
    participant P3 as camera bootloader
    participant P4 as registry
    participant P5 as operator
    P1->>P2: publish signed manifest and cohort policy
    P2->>P3: notify authorized update and manifest reference
    P3->>P2: request image over authenticated outbound connection
    P2-->>P3: return signed image bytes and manifest
    P3->>P3: verify signature/compatibility, stage, install and reboot locally
    P3->>P4: report booted version and health evidence
    P4->>P2: reconcile device result and cohort state
    P2->>P5: report rollout status; pause or promote decision
  ```
- **States:** CURRENT → UPDATE_STAGED → VERIFYING → INSTALLING → HEALTH_CHECK → COMPLETE or ROLLBACK/RECOVERY.
- **Security boundary:** only authorized signer/version/device cohort; downgrade/rollback follows approved policy.
- **Success:** exact target version reports and required functions pass health verification.
- **Failure:** corrupt/unsigned artifact or boot failure blocks promotion and recovers where hardware supports.
- **Observability:** artifact digest/signature, cohort, progress, power/reconnect failure and result.
- **Acceptance:** CAM-06-TC-001/003 on hardware with interrupted power/network cases.

## J-18 — Subscriber shares camera access

- **Participants:** owner, share API, invitee identity, ownership store, audit.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as owner
    participant P2 as share API
    participant P3 as invitee identity
    participant P4 as ownership store
    participant P5 as audit
    P1->>P2: create role-scoped invitation
    P2->>P3: send recipient-bound invite
    P3-->>P2: accept as verified identity
    P2->>P4: persist share
    P2->>P5: audit scope
  ```
- **States:** DRAFT → PENDING_INVITEE → ACTIVE or EXPIRED/REJECTED.
- **Security boundary:** invitation is one-time, recipient-bound and cannot grant owner/admin scope by changing payload.
- **Success:** invitee can perform only granted actions.
- **Failure:** wrong account, expired invitation or unauthorized role returns safe denial.
- **Observability:** inviter, invitee reference, role, expiry and decision.
- **Acceptance:** CAM-16-TC-001/003 with role matrix.

## J-19 — Shared access is revoked during an active stream

- **Participants:** owner/admin, ownership service, media session service, media plane, invitee viewer.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as owner/admin
    participant P2 as ownership service
    participant P3 as media session service
    participant P4 as media plane
    participant P5 as invitee viewer
    P1->>P2: revoke share
    P2->>P3: advance auth generation and close reader
    P3->>P4: deny old grant and reconnect
    P2->>P5: audit measured revocation
  ```
- **States:** SHARE_ACTIVE/PLAYING → REVOKING → REVOKED/READER_CLOSED.
- **Security boundary:** revocation propagates to media plane; API denial alone is not acceptance.
- **Success:** active reader terminated within approved target; invitee cannot reconnect.
- **Failure:** delayed media close blocks gate and triggers operator alert; no silent TTL-only claim.
- **Observability:** request-to-reader-close latency, stale grant rejection and audit.
- **Acceptance:** CAM-16-TC-003; race revoke versus new session and direct-origin request.

## J-20 — ISP suspends subscriber service

- **Participants:** optional ISP BSS adapter, entitlement service, identity/session store, camera/media plane.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as optional ISP BSS adapter
    participant P2 as entitlement service
    participant P3 as identity/session store
    participant P4 as camera/media plane
    P1->>P2: send signed idempotent suspension
    P2->>P3: validate sequence and entitlement
    P3->>P4: block new/apply active session policy
    P2-->>P1: acknowledge source event
    P2->>P3: audit outcome
  ```
- **States:** ACTIVE → SUSPENSION_PENDING → SUSPENDED; reinstate requires authoritative event.
- **Security boundary:** source event authenticates issuer and tenant; out-of-order older event cannot reactivate account.
- **Success:** camera policy matches approved suspension semantics and account remains recoverable.
- **Failure:** adapter outage queues/reconciles safely; no lost or duplicate billing transition.
- **Observability:** source event ID, version/ordering, apply result and active session count.
- **Acceptance:** CAM-20-TC-001/002 and CAM-15-TC-002.

## J-21 — Camera transfers to another subscriber

- **Participants:** current owner, new owner, support/policy, ownership registry, device.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as current owner
    participant P2 as new owner
    participant P3 as support/policy
    participant P4 as ownership registry
    participant P5 as device
    P1->>P3: request authorized transfer
    P3->>P4: revoke old grants/readers
    P3->>P5: verify new claim
    P3->>P4: commit owner atomically
    P4-->>P1: notify and audit
  ```
- **States:** OWNED → TRANSFER_PENDING → TRANSFERRED; failed verification leaves old owner unchanged.
- **Security boundary:** no interval allows both owners unless policy explicitly allows staged handoff; previous owner tokens revoked.
- **Success:** new owner sees device and prior owner cannot read/control it.
- **Failure:** device offline can leave transfer pending; do not assert completed until credential/ownership state is reconciled.
- **Observability:** actor, before/after tenant/owner references, grant/session cleanup and device generation.
- **Acceptance:** CAM-02-TC-003/CAM-16-TC-003 with active reader and offline device cases.

## J-22 — Camera factory reset and secure re-enrollment

- **Participants:** subscriber/operator, device control, secure reset, identity authority, claim flow.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as subscriber/operator
    participant P2 as device control
    participant P3 as secure reset
    participant P4 as identity authority
    participant P5 as claim flow
    P1->>P2: authorize reset
    P2->>P3: clear secrets and revoke old credential
    P3->>P4: boot unclaimed with new claim proof
    P4->>P5: enroll credential generation
    P4-->>P1: return status
  ```
- **States:** OWNED → RESETTING → REVOKED/UNCLAIMED → CLAIMABLE.
- **Security boundary:** reset cannot preserve/reveal prior Wi-Fi or user credentials; old cert/session is revoked.
- **Success:** device reclaims only through fresh proof and receives new credential generation.
- **Failure:** interrupted reset is recoverable and never leaves old owner silently active.
- **Observability:** reset initiator, device generation and terminal state; no prior secrets.
- **Acceptance:** CAM-01-TC-003 and CAM-02-TC-003 including stolen old claim replay.

## J-23 — ISP support investigates offline camera

- **Participants:** ISP support operator, admin API, registry, diagnostics, device edge, audit.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as ISP support operator
    participant P2 as admin API
    participant P3 as registry
    participant P4 as diagnostics
    participant P5 as device edge
    participant P6 as audit
    P1->>P2: authenticate role and purpose
    P2->>P3: fetch scoped last-seen
    P3->>P4: run bounded probe
    P4-->>P3: return probe evidence
    P2->>P6: audit access
    P2-->>P1: present result and limits
  ```
- **States:** ONLINE/STALE/OFFLINE/UNKNOWN derived from timestamped evidence.
- **Security boundary:** least-privilege support, tenant scope, PII minimization and break-glass approval for access.
- **Success:** support sees useful evidence without direct subscriber password/media access.
- **Failure:** probe failure remains distinct from device offline; no dangerous automatic reboot.
- **Observability:** operator case, diagnostic provenance and source freshness.
- **Acceptance:** CAM-21-TC-001, CAM-25-TC-003 with unauthorized support role.

## J-24 — Platform service restarts during active sessions

- **Participants:** camera, API/session service, persistence, MediaMTX, viewers, orchestrator.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as camera
    participant P2 as API/session service
    participant P3 as persistence
    participant P4 as MediaMTX
    participant P5 as viewers
    participant P6 as orchestrator
    P1->>P2: restart service/readiness false
    P2->>P3: reload persisted grants
    P3->>P4: reconcile media readers
    P2->>P5: request reconnect or fail closed
    P5->>P4: reauthorize session
    P2-->>P1: report ready or degraded
  ```
- **States:** READY → RESTARTING → RECOVERING → READY or DEGRADED.
- **Security boundary:** recovered state must not turn expired/revoked grants active; in-memory-only state loss is explicitly detected.
- **Success:** sessions either recover under policy or fail closed with clear reconnect; no orphaned reader/publisher.
- **Failure:** partial database/media outage reports per-plane health and does not advertise false readiness.
- **Observability:** restart generation, restored/rejected sessions, cleanup counts, recovery time.
- **Acceptance:** CAM-24-TC-003/CAM-28-TC-003 with process restart and stale grants.

## J-25 — Media infrastructure experiences partial failure

- **Participants:** browser, API, MediaMTX signaling/listener/API, publisher, health monitor.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as browser
    participant P2 as API
    participant P3 as MediaMTX signaling/listener/API
    participant P4 as publisher
    participant P5 as health monitor
    P1->>P2: inject one dependency fault
    P2->>P3: classify boundary
    P3->>P5: publish plane health
    P5-->>P1: show affected playback error
    P1->>P2: restore dependency
    P2-->>P1: verify unrelated sessions and new playback
  ```
- **States:** API_READY + MEDIA_DEGRADED; then MEDIA_RECOVERING → MEDIA_READY.
- **Security boundary:** failed media health never opens anonymous read; control API cannot mint unusable grants as successful playback.
- **Success:** unrelated control/inventory remains available and viewer error identifies media boundary.
- **Failure:** stale path or API/listener disagreement is surfaced and triggers bounded alert.
- **Observability:** separate API, MediaMTX API, WebRTC, publisher and decoded-frame signals.
- **Acceptance:** CAM-23-TC-003/CAM-25-TC-001 with separate fault injection for API vs media listener.

## J-26 — Tenant reaches concurrency or bandwidth quota

- **Participants:** tenant clients, quota service, session coordinator, usage meter, media plane.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as tenant clients
    participant P2 as quota service
    participant P3 as session coordinator
    participant P4 as usage meter
    participant P5 as media plane
    P1->>P2: request admission
    P2->>P3: atomically check tenant quota
    P3->>P4: allocate or reject
    P4->>P5: record usage result
    P4-->>P1: return outcome
  ```
- **States:** REQUESTED → ADMITTED/REJECTED; active sessions remain stable on denial.
- **Security boundary:** quota scope is trusted tenant and cannot be raised by request payload.
- **Success:** configured capacity C admits C eligible sessions and rejects C+1 deterministically.
- **Failure:** quota store outage uses fail-closed or explicit bounded local policy, never unbounded admission.
- **Observability:** resource dimension, limit, usage and rejection; bounded-cardinality dimensions.
- **Acceptance:** CAM-11-TC-002/CAM-30-TC-002 with concurrent C+1 requests and existing stream frame checks.

## J-27 — Subscriber deletes camera/account and applicable data

- **Participants:** authenticated subscriber, ownership service, device, media/session store, recording/event store, privacy workflow.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as authenticated subscriber
    participant P2 as ownership service
    participant P3 as device
    participant P4 as media/session store
    participant P5 as recording/event store
    participant P6 as privacy workflow
    P1->>P2: verify owner and suspend access
    P2->>P3: close grants and sessions
    P2->>P4: apply per-class retention
    P2->>P6: record hold/deletion evidence
    P2-->>P1: return completion or pending
  ```
- **States:** ACTIVE → DELETION_PENDING → ACCESS_REVOKED → DELETED or LEGAL_HOLD/PENDING_BACKUP_EXPIRY.
- **Security boundary:** requester verified; legal hold and backups are governed and disclosed; no other household data removed unintentionally.
- **Success:** access revoked immediately; data disposition evidence aligns with published policy.
- **Failure:** downstream deletion failure remains pending and visible; no false complete response.
- **Observability:** per-data-class request/result, retention basis and audit; no content payload.
- **Acceptance:** CAM-36-TC-003/CAM-13-TC-003 with backup/replica lifecycle.

## J-28 — ISP migrates pilot to production deployment

- **Participants:** NexSutra release engineering, TechMind operations/security, secret manager, cloud/network, data stores.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as NexSutra release engineering
    participant P2 as TechMind operations/security
    participant P3 as secret manager
    participant P4 as cloud/network
    participant P5 as data stores
    P1->>P2: approve gate evidence
    P2->>P3: provision production secrets and network
    P3->>P4: deploy/migrate with health checks
    P4->>P5: validate security and recovery
    P4-->>P1: cut over or rollback
  ```
- **States:** LAB → STAGING → PILOT_CANDIDATE → PRODUCTION_PILOT; failed gate returns to prior environment.
- **Security boundary:** no lab keys/demo IDs/anonymous media config promoted; production firewall and TLS reviewed.
- **Success:** clean deployment, validated backup/restore, auth/media negative tests, operator sign-off and measured cutover.
- **Failure:** rollback preserves data and closes unsafe endpoints; no unapproved public route.
- **Observability:** release/image digest, config fingerprint, migration and rollout health.
- **Acceptance:** CAM-27-TC-001/003 and Gate 2 checklist.

## J-29 — Another ISP deploys without TechMind-specific dependencies

- **Participants:** new ISP admin, white-label package, tenant config, native identity, camera platform, optional ISP adapters.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as new ISP admin
    participant P2 as white-label package
    participant P3 as tenant config
    participant P4 as native identity
    participant P5 as camera platform
    participant P6 as optional ISP adapters
    P1->>P2: install artifacts
    P2->>P3: configure new tenant
    P3->>P6: configure optional adapters
    P6->>P5: run clean-room tests
    P5-->>P1: activate with evidence
  ```
- **States:** UNCONFIGURED → CONFIGURED → VALIDATED → ACTIVE.
- **Security boundary:** no TechMind IDs/URLs/secrets in build; tenant-scoped data and admin role verified.
- **Success:** deploy and core camera flow work without TechMind services or code fork.
- **Failure:** unavailable optional ISP adapter leaves standalone mode operable and reports integration state.
- **Observability:** artifact version, extension/config versions and acceptance evidence.
- **Acceptance:** CAM-34-TC-003 clean-room second-ISP test; compare generated SBOM/config; cross-tenant negative suite.

## J-30 — Optional legacy ONVIF/RTSP gateway is deployed

- **Participants:** ISP installer, gateway, local cameras, gateway identity, outbound media plane, registry.
- **Sequence:**
  ```mermaid
  sequenceDiagram
    participant P1 as ISP installer
    participant P2 as gateway
    participant P3 as local cameras
    participant P4 as gateway identity
    participant P5 as outbound media plane
    participant P6 as registry
    P1->>P2: provision gateway identity
    P2->>P3: discover local camera
    P3->>P4: approve supported capability
    P4->>P5: store credentials protected
    P5->>P6: publish scoped outbound stream and provenance
  ```
- **States:** GATEWAY_UNCLAIMED → ENROLLED → DISCOVERING → APPROVED → STREAMING or UNSUPPORTED.
- **Security boundary:** gateway is optional and isolated; local camera passwords remain in protected vault; LAN device is not directly public.
- **Success:** approved camera is reachable through secure outbound path with exact capability limitations.
- **Failure:** unsupported/profile/credential issue is visible; no implicit claim of ONVIF conformance or PTZ support.
- **Observability:** gateway health, source identity, mapping and local stream state without raw credentials.
- **Acceptance:** CAM-04-TC-001/CAM-08-TC-001 on a qualified legacy camera matrix; separately pass gateway hardening review.

