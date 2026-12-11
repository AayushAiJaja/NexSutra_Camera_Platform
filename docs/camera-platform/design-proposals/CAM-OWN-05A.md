# CAM-OWN-05A: Persistent ownership and tenant-bound claiming

**Implementation:** committed at `8c2d52a2abe402ab2e1df8872b12fb5087db241c`.
**Verification:** full Go suite, targeted race suite, isolated PostgreSQL ownership
integration, and isolated real MediaMTX ownership-release integration passed.
The broader platform is not declared pilot or production ready.

## Provisioning and claim flow

An authorized device administrator allocates a camera to an ISP tenant by
issuing `POST /device/admin/v1/devices/{deviceID}/claim-secret` with the
operator-assigned `tenant_id`. The endpoint is protected by the device admin
authorizer and secure transport. It generates a distinct 256-bit claim secret,
returns it once with `Cache-Control: no-store`, and persists only its digest,
the assigned tenant, and audit metadata. Device credential issuance and
authentication remain separate.

The camera platform accepts a subscriber claim only through the BFF-authenticated
camera API. The request contains the claim secret only; tenant and subscriber
identity come from the verified server-side session. PostgreSQL locks the device
credential and ownership row, checks that the credential is active, verifies
the tenant assignment and secret, then atomically consumes the proof and writes
ownership and the audit event. A wrong-tenant attempt returns the same generic
unavailable result as an invalid or spent proof and does not consume the proof.

## Recovery and release

Camera reset does not change ownership. The current owner can release ownership;
that transition removes the owner association, invalidates camera media grants,
and terminates active playback where MediaMTX permits. A released camera cannot
be claimed with its old proof. An authorized operator must allocate it to a
tenant and issue a fresh proof. Ownership transfer is therefore release followed
by separately authorized re-allocation and claim; no subscriber can change the
assigned tenant or transfer ownership directly.

The admin allocation endpoint currently accepts the tenant from an authorized
single-instance operator request. The caller must derive that assignment from a
trusted fulfillment or operator workflow. This repository does not yet integrate
an ISP inventory/order system that independently verifies that mapping. Shared
admin-token authorization and single-process revocation remain deployment
limitations.

## Approved decisions and verification evidence

- The owner approved binding each claim secret to an intended tenant assigned
  by trusted provisioning or authorized operator allocation. Subscriber input
  cannot set or override that tenant.
- A wrong-tenant claim returns the generic unavailable result and leaves the
  proof eligible. Claim and audit state commit atomically; only one concurrent
  claimant can succeed.
- Ownership release is distinct from camera/device reset. Re-claim requires a
  fresh operator-issued proof. No subscriber transfer operation is provided.
- Independent security review found no remaining P0/P1 issue in the reviewed
  scope. Shared-token administration, fulfillment mapping, and single-process
  session revocation remain limitations.

Executed verification:

- `go test ./...` — PASS.
- `go test -race ./internal/camera/ownership/... ./internal/camera/api ./internal/camera/connectivity/...` — PASS.
- `go test -count=1 -v ./internal/camera/ownership/postgresstore` against a
  dedicated disposable PostgreSQL 16 instance — PASS, including concurrent
  claim and fresh-pool restart cases.
- `sh scripts/test-mediamtx-auth-integration.sh` — PASS against the pinned
  MediaMTX 1.21.1 in an isolated test network. The test logs in through the
  BFF, releases ownership, observes the active WHEP reader terminate, rejects
  its old grant, and preserves an unrelated viewer.

The API BFF tests use a test ownership store; the PostgreSQL transaction tests
exercise the persistent layer separately. A single end-to-end BFF-to-PostgreSQL
API test remains a verification improvement.
