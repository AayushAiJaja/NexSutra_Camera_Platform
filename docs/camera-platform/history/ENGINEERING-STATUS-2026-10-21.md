# NexSutra Camera Platform Engineering Status

**Updated:** 2026-10-21
**Latest implementation milestone:** CAM-OWN-05A — Persistent Camera Ownership
and Secure Claiming
**Implementation commit:** `8c2d52a2abe402ab2e1df8872b12fb5087db241c`

This file summarizes repository evidence at the implementation commit. Git source,
tests, and the milestone design record remain authoritative. Passing scoped tests
does not establish pilot or production readiness.

## Milestone result

CAM-OWN-05A adds durable camera ownership and tenant assignment in PostgreSQL.
An authorized operator assigns the intended tenant when provisioning a unique
256-bit claim secret; only its hash is stored. An authenticated subscriber can
claim only when the verified BFF tenant matches that assignment. The proof is
consumed atomically with ownership and audit state. Wrong-tenant attempts do not
consume it. Secure-mode listing, detail, media-session creation, and commands use
persistent ownership. Ownership release removes access, revokes media grants,
and terminates active playback through the existing MediaMTX session seam.
Device credentials remain separate from subscriber claims.

## Decisions recorded

- **Tenant binding approved:** the secret is assigned to an intended tenant by
  trusted provisioning or an authorized operator. Subscriber-supplied tenant
  values are not accepted.
- **Recovery:** camera reset does not reset ownership. Reclaim after owner release
  needs a newly issued secret. No subscriber transfer or support override flow is
  implemented.
- **Persistence:** camera ownership, claim proof hash, and ownership audit events
  use the existing PostgreSQL credential pool and a transactional migration/store.
- **Deployment boundary:** the approved implementation uses the dedicated shared
  device-admin token in a single platform process. Multi-operator or multi-replica
  deployment requires a separate security review.

## Verification evidence

All results below were executed against the CAM-OWN-05A implementation before the
documentation-only status update:

- `go test ./...` — PASS.
- `go test -race ./internal/camera/ownership/... ./internal/camera/api ./internal/camera/connectivity/...` — PASS.
- `go test -count=1 -v ./internal/camera/ownership/postgresstore` against a
  dedicated disposable PostgreSQL 16 database — PASS. Covered atomic first
  claim, wrong-tenant denial without proof consumption, concurrent claim race,
  eligibility, revocation, and persistence across a fresh pool.
- `sh scripts/test-mediamtx-auth-integration.sh` — PASS using pinned MediaMTX
  1.21.1 in an isolated Docker network. A BFF-authenticated ownership release
  disconnected the active WHEP viewer, invalidated its old grant, and preserved
  an unrelated viewer.
- `git diff --check` — PASS.
- Independent security review — no remaining P0/P1 issue found in the reviewed
  tenant assignment, BFF identity, claim transaction, or release paths.

The BFF API tests use a test ownership store while PostgreSQL behavior is tested
separately. A combined BFF-to-PostgreSQL API test remains a verification
improvement.

## SIM-01 runtime recovery — 2026-10-21 (local, uncommitted)

Runtime recovery was performed from repository HEAD `d91a01175c0cc8d899ad5c11634789945b59d09c` with the existing dirty worktree preserved. No Git commit was created. The recovered services use:

- `sim01-camera-platform` image `sha256:5ac232a6e165c1d205512d0719492ad17e4d24b7ff850dc65963b5f0901b990d`, built from the current working source.
- `sim01-virtual-camera-lab` image `sha256:0bdd39d4a46191637851bd7cdf8ad6876a072c7b3b9783e676732851c30c017a`, rebuilt after finding the existing manager image did not use the current credential settings.
- MediaMTX `bluenviron/mediamtx:1.21.1-ffmpeg`, image `sha256:00ef3d1a243f3769ca36769b47df241a0c269c83a7735005b817505c49adb651`.

The runtime mismatch had two parts: the mounted MediaMTX configuration contained a literal Compose-style callback-secret placeholder, and the virtual-camera manager still used the inherited API/publisher credentials instead of SIM-01's isolated credentials. The overlay supplies `MTX_AUTHHTTPADDRESS` at container startup, sets `authHTTPExclude: []` and `authInternalUsers: []`, and aligns the platform and virtual-camera manager credentials. Its healthcheck tests only that the API TCP listener is accepting connections: an authenticated API healthcheck created a dependency cycle because the authorization callback is served by camera-platform. The secure device endpoint has a local TLS certificate; insecure device transport remains disabled. A separate camera-only PostgreSQL service and volume were added because the current secure platform requires persistent credential and ownership stores. Authentik's services, configuration, credentials, and PostgreSQL volume were left running and unchanged.

Runtime verification:

- Compose configuration validation — PASS; camera-platform, MediaMTX, camera PostgreSQL, virtual-camera-lab, and the existing camera WebRTC service reported healthy after final recreation.
- Effective MediaMTX API config — PASS: `authMethod=http`, no excluded actions, zero internal users, control API enabled, and callback configured.
- Anonymous path-list API, admin session-kick API, WHEP read, WHIP publish, RTSP read, and RTSP publish against an active camera path — each returned HTTP 401.
- OIDC login initiation — PASS: the BFF returned an Authentik authorization URL and a `__Host-camera-flow` cookie with Secure, HttpOnly, Path, and SameSite attributes; discovery returned HTTP 200. A no-cookie session with the expected browser Referer returned HTTP 401.
- Authenticated subscriber browser login, advancing video frames, and cross-subscriber playback isolation — BLOCKED. The local camera database has no ownership records. The Authentik account fixture exists, but the browser harness's `CAMEMU_OIDC_USERS_JSON` setting is absent and the accounts were not exercised. No static ownership was seeded and no account credentials were reset.
- The anonymous RTSP publish test first used an unknown path and returned 400; the final probe against an active configured camera path returned HTTP 401 and is the counted result.

Generated SIM-01 secrets and the internal device certificate remain in ignored local files. After the post-recovery config read caused a shell's unsupported `wget --password` option to echo an API password, both ignored MediaMTX API password entries were rotated and the affected SIM-01 containers recreated. No Authentik credential or Authentik database volume was changed. The local dashboard redesign remains deferred until trusted tenant allocation/claiming and real authenticated browser playback are verified.

## Limitations and next dependencies

- Tenant assignment relies on a trusted operator/fulfillment workflow. No ISP
  inventory, order, or customer system verifies the camera-to-tenant mapping.
- Claim-secret delivery is a protected, one-time device-admin response. Factory
  logistics and physical subscriber delivery are outside repository scope.
- Active-session revocation is single-process. Multi-replica coordination is not
  implemented.
- There is no ownership transfer UI, support override workflow, QR/mobile claim
  flow, Wi-Fi provisioning, firmware change, or ODM-specific integration.
- Physical ODM enrollment, recovery, device credential storage, and camera reset
  behavior remain unverified.
- No pilot or production readiness claim is made. The CAM-OWN-05A result closes
  only its scoped code and test work.

Next dependencies are fulfillment-backed tenant allocation and secret delivery,
physical ODM qualification, and a security review before expanding device-admin
authorization or process topology. See [CAM-OWN-05A](design-proposals/CAM-OWN-05A.md)
for the scoped design and verification record.

## CAM-SESSION-RELIABILITY-01 — single-subscriber session and playback

Implemented in the current worktree at HEAD `d91a01175c0cc8d899ad5c11634789945b59d09c`; no commit or deployment was made. Media grants now renew by rotating the bearer on the existing single WHEP reader, frontend `401` responses clear local authentication and playback, and secure BFF sessions persist in PostgreSQL with hashed opaque session IDs and encrypted CSRF/ID-token fields. Idle and absolute limits remain 30 minutes and 8 hours; media grants remain 15 minutes. Secure deployment now requires a stable 32-byte `CAMERA_BFF_SESSION_ENCRYPTION_KEY`.

Verification: `go test ./...` PASS; PostgreSQL 16 persistence/expiration/logout integration PASS; real Playwright-to-MediaMTX browser test PASS across two eight-second test lease boundaries with advancing 320×240 frames, same-reader continuity, old-bearer denial, selective logout, and publisher reconnect; frontend 401-versus-network-failure test PASS; independent security review found no P0 and its P2 broad-revocation issue was corrected and covered by a regression test. All runtime tests used disposable resources; shared SIM-01 was not restarted or modified.

Limitations: active media grants and session guards remain process-local. Existing startup reconciliation terminates protected MediaMTX readers after a camera-platform restart; BFF authentication persists, but uninterrupted active video across platform restart is not guaranteed. Multi-replica behavior, encryption-key rotation, live Authentik login during platform restart, and deployment activation of the new key remain unverified. See [CAM-SESSION-RELIABILITY-01](design-proposals/CAM-SESSION-RELIABILITY-01.md).

## CAM-LOGOUT-APP-01 — application-only subscriber logout

Implemented in the current worktree on top of HEAD `d91a01175c0cc8d899ad5c11634789945b59d09c` and deployed locally on 2026-10-22. Only the SIM-01 `camera-platform` container was rebuilt/recreated (`sim01-camera-platform-1`, image ID `sha256:5ab77e90e98206ce0727f7feaa35de70e4b009a11b830c930ef1163c188bb821`); Compose `--no-deps` left Authentik, both PostgreSQL services, MediaMTX, and camera publishers running. The authenticated BFF logout deletes the session, expires its cookie, revokes media grants bound to that exact session, and returns 204 without an Authentik end-session redirect. The dashboard stops local WebRTC playback, clears signed-in state, and stays on the NexSutra origin. A pending media termination is reported explicitly; an uncertain session-store deletion does not display a successful logout. Authentik SSO remains independent and active.

Verification: Go `go test ./internal/camera/identity/...` PASS in Go 1.25 container; focused frontend logout/login lifecycle and failure-state browser tests PASS (mock BFF/IdP); `git diff --check` PASS. Real Chrome showed the signed-out dashboard's Sign in with Authentik button, and one click received BFF login-initiation HTTP 201 and navigated to Authentik's default login flow. The served dashboard `app.js` returned HTTP 200 and its SHA-256 matched the worktree file (`a669c5d9f97e5c211e4f63ba83c8a151ee274c392f46ed93f6390c8cd2f56ca9`). Anonymous BFF session, valid-offer WHEP, valid-offer WHIP, and MediaMTX API probes each returned HTTP 401. Independent security review found no confirmed logout security defect in production wiring; exact-session media revocation remains process-local under the current single-instance design.

Limitations: no authenticated basnet1 browser session was available, so real login, live BFF logout HTTP 204, active playback termination, prior-session rejection, second login/refresh persistence, and three repeated real login/logout cycles remain BLOCKED. No credentials were submitted. The focused frontend tests use mocked BFF/IdP responses and do not establish live OIDC lifecycle acceptance. Authentik SSO behavior was not changed. A separate non-SIM-01 `techmind-media-dlink-relay` container was already restarting during final status inspection and was left untouched.
