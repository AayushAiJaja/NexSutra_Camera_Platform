# Phase 2 Detailed Security & Protocol Contract (`NEX-LG-PHASE2-SEC-CONTRACT-001`)

> **Status:** Revision 3 — Independent Security Review: **`ACCEPT`** (Pending Human Owner Sign-Off to Lift Phase 2 Gate)
> **Parent Baseline:** [NEX-LG-EDGE-MOTION-CLOUD-AI-PLAN.md](NEX-LG-EDGE-MOTION-CLOUD-AI-PLAN.md) (`ca2f1cc60ec621d63ea3128a274907791e85aa01`, Revision 4, merged via PR #22)
> **Phase 2 Gate Status:** **BLOCKED** pending independent `security-reviewer` acceptance of Revision 3 and explicit human owner approval.
> **Scope:** Design & wire-protocol specification only. Zero product code changes (`cmd/`, `internal/`, `migrations/` untouched).

---

## 1. Accepted Design Directions Preserved

- PostgreSQL authoritative session registry (`gateway_active_sessions`, permanent rows, monotonic `auth_epoch`).
- Canonical transaction lock ordering (root `pg_advisory_xact_lock` + deterministic `ORDER BY`).
- Two-phase TX1/TX2 upload acceptance with explicit visibility states (`STAGED -> COMMITTED -> AVAILABLE -> EXPIRED -> DELETED`).
- Transactional inference outbox (`gateway_inference_outbox`, `UNIQUE (event_pk)` inserted only after `AVAILABLE`).
- `binding_id`-scoped analytics & mandatory privacy policies (`gateway_analytics_policies`).
- Separate additive migrations: `006_gateway_active_sessions.sql` (Phase 2a) and `007_gateway_events.sql` (Phase 2b).
- Native `/device/v1/*`, `mediamtx.camera-only.yml`, `legacy_subscriber_portal/`, and `005_gateway_v1.sql` (`gateway_audit_events`) remain **completely unchanged**.

---

## 2. Common Authoritative Serialization & Time Linearization (`S03`, `S04`, `S05`)

### 2.1 Post-Lock `clock_timestamp()` Linearization Point (`S03`)
In PostgreSQL, `now()` returns the **transaction-start** timestamp. A transaction blocked waiting
on Rank 0 advisory or row locks can therefore evaluate authorization against a stale timestamp.

- **Mandatory rule:** Every credential, session lease, connection token, upload grant, and event
  expiry predicate **must** evaluate against a single authoritative timestamp sampled **after**
  acquiring the required canonical locks:
  ```sql
  SELECT clock_timestamp() AS decision_ts;
  ```
- **Bounded lock/query durations:** Every authorization transaction executes:
  ```sql
  SET LOCAL lock_timeout = '2s';
  SET LOCAL statement_timeout = '5s';
  ```
  Lock timeout or serialization failure fails closed (`503 SERVICE_UNAVAILABLE`, retryable by edge
  within event max age `60 s` — never bypassing checks).
- **TX1 → TX2 grant-expiry semantics:** Once TX1 atomically marks `grant.consumed_at = decision_ts`,
  grant expiry no longer applies to TX2. However, TX2 **must** recheck credential validity,
  active session & `lease_until > decision_ts`, active binding & `tenant_id`,
  `analytics_enabled = true`, `mask_policy_version`, unrevoked status, and
  **`event.expires_at > decision_ts`**.

### 2.2 Deadlock-Free Canonical Lock Order (`P1-1`, `S02`, `S05`)
Every transaction mutating or verifying gateway state acquires locks strictly in ascending rank:

| Rank | Lock / Table | Ordering Clause | Notes |
|---|---|---|---|
| **0** | `pg_advisory_xact_lock(hashtext('gw:' \|\| gateway_id))` | Per `gateway_id` | All `postgresstore.go` paths (`IssueCredential:50`, `RotateCredential:100`, etc.) **must** be updated to this exact expression |
| **1** | `gateway_credentials` | `ORDER BY credential_version ASC` | Single-cert and bulk rotation/revoke |
| **2** | `gateway_connection_tokens` | `ORDER BY token_hash ASC` | Actual PK in `005_gateway_v1.sql:33` |
| **3** | `gateway_active_sessions` | `WHERE gateway_id = $1 FOR UPDATE` | Never deleted; monotonic `auth_epoch` |
| **4** | `gateway_bindings` | `ORDER BY binding_id ASC` | `UpdateBinding`/`RevokeBinding` look up `gateway_id` lock-free, acquire Ranks 0–4, then re-verify |
| **5** | `gateway_analytics_policies` | `ORDER BY binding_id ASC` | Scoped per `binding_id` |
| **6** | `gateway_camera_entitlements` | `ORDER BY subscriber_id, binding_id ASC` | Individual subscriber access control (`S01`) |
| **7** | `gateway_motion_events` | `ORDER BY event_pk ASC` | Parent event row |
| **8** | `gateway_snapshot_upload_grants` | `ORDER BY grant_id ASC` | Single-use grant row(s) |
| **9** | `gateway_upload_attempts` | `ORDER BY attempt_id ASC` | Per-attempt immutable staging ownership (`S02`) |
| **10** | `gateway_inference_outbox` | `ORDER BY outbox_id ASC` | Post-`AVAILABLE` transactional outbox |

*Multi-gateway admin operations:* Sort `gateway_id` ascending before acquiring Rank 0.

### 2.3 Safe WebSocket Upgrade & Session Fencing (`S04`)
Fixes premature fencing by matching the safe ordering of `internal/camera/gateway/server.go:330-358`:

1. **Pre-validate & reserve (do NOT fence `prior`):**
   - Reject raw `?` query strings (`400`), browser `Origin` (`403`), missing/invalid bearer token (`401`),
     and unsupported subprotocol (`426 UNSUPPORTED_VERSION`).
   - Under Ranks 0, 1, 2 (using `clock_timestamp()` after lock): verify active credential and
     unconsumed/unexpired/unrevoked connection token, and mark token
     `reserved_at = decision_ts, reserved_by = $attempt_sess_id` (short `10 s` reservation TTL).
   - **Do NOT touch `gateway_active_sessions` yet.**
2. **Execute `websocket.Accept`:**
   - If upgrade fails: release the reservation (`reserved_at = NULL` only if `reserved_by = $attempt_sess_id`)
     in a cleanup TX. **Existing healthy session in `gateway_active_sessions` remains completely untouched.**
3. **Commit activation & fence prior (only after `websocket.Accept` succeeds):**
   - Under Ranks 0, 1, 2, 3, 8 (using `decision_ts := clock_timestamp()`): re-verify credential
     active and token still reserved by `$attempt_sess_id` and unexpired; set
     `consumed_at = decision_ts`; upsert `gateway_active_sessions` with new `session_id`,
     `auth_epoch = gateway_active_sessions.auth_epoch + 1`, `lease_until = decision_ts + lease_ttl`,
     `subprotocol`; revoke superseded session's unconsumed upload grants (`STALE_SESSION`); emit
     `NOTIFY gateway_session_fence, '<gateway_id>:<auth_epoch>'`.
   - If activation fails (e.g., concurrent revoke during upgrade): immediately close the new socket
     (`CloseCodeFenced`) and return.
4. **Disconnect cleanup:** Only update local cache / emit disconnect audit if
   `active_session.session_id == disconnected_session_id` (never clobber a newer session).
5. **Cross-pod teardown & missed notifications:** All pods `LISTEN gateway_session_fence` and drop
   matching local sockets with stale `auth_epoch`. Bounded heartbeat/lease re-validation against PG
   acts as a fail-safe backstop.
6. **PostgreSQL outage:** Fail closed (`503 SERVICE_UNAVAILABLE` on connect; deny heartbeats,
   uploads, and new grants when authoritative state cannot be read).
7. **Single-credential vs. gateway revoke:** Single-cert revoke marks the credential
   `state = 'revoked'` and fences `gateway_active_sessions` **only** when
   `cert_fingerprint_sha256 = $revoked_fp` (preserving healthy rotated sessions, matching
   `server.go:863-866`). Gateway revoke tombstones the row (`auth_epoch + 1`, `lease_until = '-infinity'`)
   — **never deletes it**.

### 2.4 Migration, Cutover, Media Grants & Rollback (`S05`)
- **Phase 2a (`006_gateway_active_sessions.sql`) cutover — coordinated stop/drain/restart (NOT rolling):**
  - Mixed-version pods mixing old in-memory sessions + `hashtext($1)` with new PG-backed sessions
    + `hashtext('gw:' || gateway_id)` are **explicitly forbidden**.
  - Sequence: (1) apply additive `006_gateway_active_sessions.sql` → (2) stop/drain old Platform
    instances → (3) deploy new Platform instances (all sharing `hashtext('gw:' || gateway_id)` and
    `token_hash` ordering) → (4) gateways reconnect automatically with jittered backoff and fresh
    connection tokens.
- **Phase 2b (`007_gateway_events.sql`):** Additive only; safe behind `CAMERA_ANALYTICS_ENABLED=false`
  feature flag before enabling `nexsutra.gateway.v2` advertisement.
- **Existing media grants boundary:** `WP1-C v0.4` MediaMTX WHIP/WHEP media grants remain governed
  by the existing Platform media-authority/control-client path (in-process + MediaMTX session kick);
  moving `gateway_active_sessions` to PostgreSQL fences **control-plane commands, heartbeats, and
  analytics grant issuance** without falsely claiming MediaMTX grant state moved into PostgreSQL.
- **Rollback:** Disable `CAMERA_ANALYTICS_ENABLED` (Phase 2b) or drain and revert Phase 2a binary
  (additive tables can stay dormant or be dropped in a drained maintenance window).

---

## 3. Database Schema Specifications

*`migrations/005_gateway_v1.sql` and `gateway_audit_events` are **never modified**. Baseline
column names in `005_gateway_v1.sql:14,55` use **`state`** (not `status`).*

### 3.1 `migrations/006_gateway_active_sessions.sql` (Phase 2a)
```sql
CREATE TABLE gateway_active_sessions (
    gateway_id               TEXT PRIMARY KEY,
    session_id               TEXT NOT NULL,
    cert_fingerprint_sha256  TEXT NOT NULL,
    auth_epoch               BIGINT NOT NULL DEFAULT 1 CHECK (auth_epoch >= 1),
    subprotocol              TEXT NOT NULL CHECK (subprotocol IN ('nexsutra.gateway.v1', 'nexsutra.gateway.v2')),
    lease_until              TIMESTAMPTZ NOT NULL,
    connected_at             TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- Additive reservation columns on gateway_connection_tokens (S04):
ALTER TABLE gateway_connection_tokens
    ADD COLUMN reserved_at TIMESTAMPTZ,
    ADD COLUMN reserved_by TEXT;
```

### 3.2 `migrations/007_gateway_events.sql` (Phase 2b)
```sql
CREATE TABLE gateway_analytics_policies (
    binding_id           TEXT PRIMARY KEY REFERENCES gateway_bindings(binding_id),
    gateway_id           TEXT NOT NULL,
    child_id             TEXT NOT NULL,
    tenant_id            TEXT NOT NULL,
    binding_revision     BIGINT NOT NULL,
    analytics_enabled    BOOLEAN NOT NULL DEFAULT false,
    mask_policy_version  BIGINT NOT NULL DEFAULT 1,
    mask_regions_json    JSONB NOT NULL DEFAULT '[]'::jsonb,
    exclusion_json       JSONB NOT NULL DEFAULT '[]'::jsonb,
    cooldown_seconds     INT NOT NULL DEFAULT 10 CHECK (cooldown_seconds >= 5 AND cooldown_seconds <= 300),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- Individual subscriber-to-camera entitlements (tenant != subscriber; S01).
CREATE TABLE gateway_camera_entitlements (
    subscriber_id  TEXT NOT NULL,
    binding_id     TEXT NOT NULL REFERENCES gateway_bindings(binding_id),
    tenant_id      TEXT NOT NULL,
    site_id        TEXT NOT NULL,
    child_id       TEXT NOT NULL,
    scope          TEXT NOT NULL CHECK (scope IN ('viewer','owner')),
    granted_at     TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    revoked_at     TIMESTAMPTZ,
    PRIMARY KEY (subscriber_id, binding_id)
);

CREATE TABLE gateway_motion_events (
    event_pk             BIGSERIAL PRIMARY KEY,
    gateway_id           TEXT NOT NULL,
    child_id             TEXT NOT NULL,
    binding_id           TEXT NOT NULL REFERENCES gateway_bindings(binding_id),
    tenant_id            TEXT NOT NULL,   -- derived from authoritative binding; NEVER from gateway
    site_id              TEXT NOT NULL,   -- derived from authoritative binding; NEVER from gateway
    binding_revision     BIGINT NOT NULL,
    event_id             TEXT NOT NULL,
    request_payload_hash TEXT NOT NULL,
    session_id           TEXT NOT NULL,
    auth_epoch           BIGINT NOT NULL,
    mask_policy_version  BIGINT NOT NULL,
    state                TEXT NOT NULL CHECK (state IN (
                             'METADATA_SENT','GRANT_ISSUED','UPLOAD_IN_PROGRESS',
                             'STAGED','COMMITTED','AVAILABLE',
                             'REJECTED','CANCELLED_REVOKED','EXPIRED','DELETED')),
    reason_code          TEXT,
    captured_at          TIMESTAMPTZ NOT NULL,
    expires_at           TIMESTAMPTZ NOT NULL,  -- server clock_timestamp() only
    created_at           TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (gateway_id, child_id, binding_revision, event_id)
);

CREATE TABLE gateway_snapshot_upload_grants (
    grant_id                 TEXT PRIMARY KEY,
    event_pk                 BIGINT NOT NULL REFERENCES gateway_motion_events(event_pk),
    gateway_id               TEXT NOT NULL,
    cert_fingerprint_sha256  TEXT NOT NULL,
    session_id               TEXT NOT NULL,
    auth_epoch               BIGINT NOT NULL,
    child_id                 TEXT NOT NULL,
    binding_id               TEXT NOT NULL REFERENCES gateway_bindings(binding_id),
    binding_revision         BIGINT NOT NULL,
    mask_policy_version      BIGINT NOT NULL,
    token_hash               BYTEA NOT NULL UNIQUE, -- SHA-256 bytes; raw bearer token never stored
    max_bytes                INT NOT NULL CHECK (max_bytes > 0 AND max_bytes <= 262144),
    expires_at               TIMESTAMPTZ NOT NULL,
    consumed_at              TIMESTAMPTZ,
    accepted_attempt_id      TEXT,                  -- correlates single winning attempt (S02)
    revoked_at               TIMESTAMPTZ,
    revoke_reason            TEXT,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- Per-attempt immutable staging ownership (prevents concurrent overwrite/delete; S02).
CREATE TABLE gateway_upload_attempts (
    attempt_id    TEXT PRIMARY KEY,
    event_pk      BIGINT NOT NULL REFERENCES gateway_motion_events(event_pk),
    grant_id      TEXT NOT NULL REFERENCES gateway_snapshot_upload_grants(grant_id),
    staging_key   TEXT NOT NULL UNIQUE, -- immutable: staging/<event_pk>/<attempt_id>.jpg
    sha256_hex    TEXT,
    byte_size     INT CHECK (byte_size IS NULL OR (byte_size > 0 AND byte_size <= 262144)),
    state         TEXT NOT NULL CHECK (state IN ('STAGING','ACCEPTED','REJECTED','ORPHANED','DELETED')),
    reason_code   TEXT,
    deleted_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE gateway_snapshot_objects (
    event_pk            BIGINT PRIMARY KEY REFERENCES gateway_motion_events(event_pk),
    accepted_attempt_id TEXT NOT NULL UNIQUE REFERENCES gateway_upload_attempts(attempt_id),
    final_key           TEXT,
    sha256_hex          TEXT NOT NULL,
    byte_size           INT NOT NULL CHECK (byte_size > 0 AND byte_size <= 262144),
    width               INT,
    height              INT,
    state               TEXT NOT NULL CHECK (state IN ('COMMITTED','AVAILABLE','EXPIRED','DELETED')),
    expires_at          TIMESTAMPTZ NOT NULL,  -- inherited from parent event
    deleted_at          TIMESTAMPTZ,           -- set ONLY after object-store delete is confirmed
    promoted_at         TIMESTAMPTZ,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE gateway_inference_outbox (
    outbox_id        BIGSERIAL PRIMARY KEY,
    event_pk         BIGINT NOT NULL UNIQUE REFERENCES gateway_motion_events(event_pk),
    tenant_id        TEXT NOT NULL,
    state            TEXT NOT NULL CHECK (state IN ('PENDING','DISPATCHED','COMPLETED','CANCELLED_REVOKED','FAILED','EXPIRED')),
    attempts         INT NOT NULL DEFAULT 0,
    expires_at       TIMESTAMPTZ NOT NULL,  -- inherited from parent event
    created_at       TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- Dedicated append-only analytics audit log (runtime role: INSERT, SELECT only).
CREATE TABLE gateway_analytics_audit_events (
    audit_id            BIGSERIAL PRIMARY KEY,
    event_type          TEXT NOT NULL CHECK (event_type IN (
                            'analytics.policy_updated',
                            'analytics.upload_grant_issued',
                            'analytics.snapshot_accepted',
                            'analytics.snapshot_denied',
                            'analytics.snapshot_deleted',
                            'analytics.inference_completed',
                            'analytics.inference_cancelled')),
    gateway_id          TEXT NOT NULL,
    child_id            TEXT,
    tenant_id           TEXT,
    actor_id            TEXT,
    event_pk            BIGINT,
    binding_revision    BIGINT,
    mask_policy_version BIGINT,
    reason_code         TEXT,
    byte_size           INT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
```

---

## 4. Two-Phase Upload Acceptance & Subscriber Authorization (`S01`, `S02`, `S03`)

### Step 1 — Pre-Check & Per-Attempt Staging (`S02`)
1. `POST /gateway/v1/events/snapshots` (mTLS + `Authorization: Bearer <upload_grant>`).
   Reject browser `Origin` (`403`), raw `?` query string (`400`), non-`image/jpeg` (`415`), and
   bodies exceeding `grant.max_bytes` (hard max `256 KiB`, `413`).
2. **Atomic attempt admission TX** (Ranks 0, 1, 7, 8, 9, `clock_timestamp()`):
   - Verify active credential, unconsumed/unrevoked/unexpired grant, `event.expires_at > decision_ts`.
   - Enforce `max_concurrent_attempts_per_event = 2` (else `429 QUOTA_EXCEEDED`). *(Orphan sweeper marks `STAGING` rows older than `60 s` as `ORPHANED` and deletes their `staging_key` so two crashed uploads cannot permanently exhaust the event slot.)*
   - Allocate unique `attempt_id` (UUIDv4) and immutable `staging_key = "staging/<event_pk>/<attempt_id>.jpg"`.
   - Insert `gateway_upload_attempts(state='STAGING')`.
3. Stream JPEG bytes to `staging_key` (never readable by subscribers or inference workers);
   validate JPEG SOI/EOI, dimensions, and compute `sha256_hex`.

### Step 2 — Serialized Commit (`STAGING -> COMMITTED`, `S02`, `S03`)
Inside **TX1** (Ranks 0, 1, 3, 4, 5, 7, 8, 9; `decision_ts := clock_timestamp()` after lock):
1. `gateway_credentials.state = 'active'` AND `cert_fingerprint_sha256` matches mTLS peer.
2. `gateway_active_sessions.session_id = grant.session_id` AND `auth_epoch = grant.auth_epoch` AND `lease_until > decision_ts`.
3. `gateway_bindings.state = 'active'` AND `binding_id = grant.binding_id` AND `binding_revision = grant.binding_revision` AND `tenant_id = event.tenant_id`.
4. `gateway_analytics_policies.analytics_enabled = true` AND `binding_id = grant.binding_id` AND `tenant_id = event.tenant_id` AND `binding_revision = grant.binding_revision` AND `mask_policy_version = grant.mask_policy_version`.
5. `grant.consumed_at IS NULL` AND `grant.revoked_at IS NULL` AND `grant.expires_at > decision_ts`.
6. `event.expires_at > decision_ts` AND `byte_size <= grant.max_bytes`.
- **Loser / failure:** Roll back TX1; in a **separate committed TX**, mark **only this attempt's**
  row `REJECTED`, append `analytics.snapshot_denied`, and delete **only this attempt's**
  `staging_key` (never touching any winner's object). Return `401`/`403`/`409`.
- **Winner:** Set `grant.consumed_at = decision_ts, accepted_attempt_id = $attempt_id`, mark attempt
  `ACCEPTED`, insert `gateway_snapshot_objects(state='COMMITTED', accepted_attempt_id=$attempt_id, sha256_hex=$sha)`,
  update `event.state = 'COMMITTED'`, commit TX1.

### Step 3 — Object Promotion (`staging_key -> final_key`)
Idempotent copy-then-delete outside DB locks from the winning attempt's `staging_key` to
`final/<event_pk>/<accepted_attempt_id>.jpg`. Object remains **strictly invisible** while DB state
is `COMMITTED`. Delete `staging_key` only after `final_key` write is verified.

### Step 4 — Authoritative Final Transition (`COMMITTED -> AVAILABLE` + Outbox, `S03`)
Inside **TX2** (Ranks 0, 1, 3, 4, 5, 7, 8, 9, 10; `decision_ts := clock_timestamp()` after lock):
- Recheck credential `state = 'active'` + fingerprint, session/epoch/`lease_until > decision_ts`,
  binding `state = 'active'` + `binding_revision` + `tenant_id`, policy `analytics_enabled = true`
  + `mask_policy_version`, unrevoked status, and **`event.expires_at > decision_ts`**.
- **Failure:** Update `event.state = 'CANCELLED_REVOKED'` (or `'EXPIRED'`), keep `deleted_at = NULL`
  until object delete succeeds, insert **zero** outbox rows, trigger bounded deletion of `final_key`
  and `staging_key`, return `409`/`403`.
- **Success:** Atomically set `snapshot.state = 'AVAILABLE', promoted_at = decision_ts`,
  `event.state = 'AVAILABLE'`, insert `gateway_inference_outbox(state='PENDING', expires_at=event.expires_at)`,
  and append `analytics.snapshot_accepted`. Commit TX2. Return `201 Created`.

### Step 5 — Subscriber-Scoped Reads & Historical Visibility (`S01`)
Every subscriber read executes **both** tenant isolation **and** subscriber entitlement checks
with zero direct object-store bypass:
```sql
SELECT s.event_pk, e.event_id, e.child_id, e.captured_at, s.expires_at
FROM gateway_snapshot_objects s
JOIN gateway_motion_events e ON e.event_pk = s.event_pk
JOIN gateway_camera_entitlements ent ON ent.binding_id = e.binding_id
WHERE s.state = 'AVAILABLE'
  AND e.state = 'AVAILABLE'
  AND s.expires_at > clock_timestamp()
  AND s.deleted_at IS NULL
  AND e.tenant_id = $actor_tenant
  AND ent.subscriber_id = $actor_subscriber
  AND ent.revoked_at IS NULL;
```
- **Operator/admin scope:** Separate narrowly scoped `tenant_admin` / `security_operator` RBAC
  route requiring explicit role + mandatory audit logging (`actor_id`, `reason_code`). Ordinary
  tenant membership **never** grants access to other subscribers' cameras.
- **Revocation / reassignment:** Revoking entitlement hides events immediately (`404`). Rebinding
  a child to a new `binding_id`/tenant hides prior binding history from the new owner.

---

## 5. Complete WP1-C v0.5 Wire & API Contract (`S06`)

### 5.1 Enrollment & Subprotocol Alignment
- `POST /gateway/v1/enroll` request adds optional `supported_versions: ["v1","v2"]` (omitted by
  v0.4 gateways → Platform treats as `["v1"]`). Response returns `selected_version` (`"v1"` or
  `"v2"` only when gateway requested it and `CAMERA_ANALYTICS_ENABLED=true`).
- `GET /gateway/v1/connect` negotiates `Sec-WebSocket-Protocol`: prefers `nexsutra.gateway.v2`
  over `nexsutra.gateway.v1`; rejects neither with `426 UNSUPPORTED_VERSION`.
- Strict envelope (max `64 KiB` text frame on WSS; reuse existing `MessageEnvelope` keys from `server.go:381-388`):
  `{ "version": "v2", "type": "<string>", "gateway_id": "<string>", "session_id": "<string>", "timestamp": "<rfc3339>", "payload": { ... } }`
  *(Strict v0.4 `hello` keys `heartbeat_interval_s`, `session_lease_s`, `max_children` remain untouched.)*

### 5.2 WSS Messages (`nexsutra.gateway.v2` only — after `hello`)

| Message `type` | Direction | Required `payload` Fields (types & bounds) | Optional / Notes |
|---|---|---|---|
| `child_motion_event` | Gateway → Cloud | `event_id` (UUID), `child_id` (1..64 chars), `binding_revision` (int64 ≥1), `mask_policy_version` (int64 ≥1), `captured_at` (RFC3339), `motion_score` (0.0..1.0), `snapshot_bytes` (1..262144), `snapshot_sha256` (64 hex), `width` (16..1920), `height` (16..1080) | `request_payload_hash` computed server-side; idempotency `(gateway_id, child_id, binding_revision, event_id)` |
| `child_motion_event_ack` | Cloud → Gateway | `event_id`, `status` (`"GRANT_ISSUED"` \| `"REJECTED"`), `expires_at` | If `GRANT_ISSUED`: `grant_id`, `upload_grant` (opaque ≥32 B, never logged), `upload_url` (`/gateway/v1/events/snapshots`), `max_bytes`. If `REJECTED`: `reason_code` |
| `event_status_request` | Gateway → Cloud | `event_id`, `child_id`, `binding_revision` | Used on ambiguous upload response; optional `request_replacement_grant` (bool) |
| `event_status_response` | Cloud → Gateway | `event_id`, `state`, `reason_code` (nullable) | Replacement grant returned **only** if prior grant `consumed_at IS NULL`, expired, event age `< 60 s`, and full auth recheck passes |
| `analytics_policy_update` | Cloud → Gateway | `child_id`, `binding_revision`, `analytics_enabled` (bool), `mask_policy_version` (int64 ≥1), `cooldown_seconds` (5..300), `mask_regions` (array of normalized `{x,y,w,h}` in `[0,1]`), `exclusion_regions` (same) | Setting `analytics_enabled: false` immediately stops edge motion gating for that child |
| `analytics_policy_ack` | Gateway → Cloud | `child_id`, `binding_revision`, `mask_policy_version`, `applied` (bool) | Optional `degraded_reason` (`"mask_policy_invalid"` \| `"idr_interval_degraded"` \| `"resource_suspended"`) |

### 5.3 HTTP API Endpoints

| Method & Path | Auth / Scope | Purpose & Error Mapping |
|---|---|---|
| `POST /gateway/v1/events/snapshots` | mTLS + `Bearer <upload_grant>` | Snapshot upload (`image/jpeg`, `<= 256 KiB`, no `Origin`, no `?`); returns `201`, `400`, `401`, `403`, `409`, `413`, `415`, `429`, `503` |
| `GET /gateway/admin/v1/bindings/{binding_id}/analytics-policy` | `tenant_admin` / `security_operator` | Fetch current versioned policy |
| `PUT /gateway/admin/v1/bindings/{binding_id}/analytics-policy` | `tenant_admin` / `security_operator` | Update policy (increments `mask_policy_version`, revokes stale grants, pushes `analytics_policy_update`) |
| `GET /api/v1/cameras/{child_id}/events` | Subscriber entitlement (`S01`) | List `AVAILABLE`, unexpired events (cursor pagination) |
| `GET /api/v1/cameras/{child_id}/events/{event_id}` | Subscriber entitlement (`S01`) | Event metadata + detections (if present); `404` on foreign/expired/revoked |
| `GET /api/v1/cameras/{child_id}/events/{event_id}/snapshot` | Subscriber entitlement (`S01`) | Stream JPEG via Platform (`Cache-Control: no-store`); `404` if not `AVAILABLE` or expired |

- **Closed error codes:** `ANALYTICS_DISABLED`, `STALE_SESSION`, `LEASE_EXPIRED`, `STALE_BINDING`,
  `QUOTA_EXCEEDED`, `GRANT_EXPIRED`, `GRANT_USED`, `GRANT_REVOKED`, `PAYLOAD_INVALID`,
  `IDEMPOTENCY_CONFLICT`, `TENANT_MISMATCH`, `MASK_POLICY_INVALID`, `MASK_POLICY_STALE`,
  `UNSUPPORTED_VERSION`, `FORBIDDEN`, `SERVICE_UNAVAILABLE`.
- **2×2 Compatibility Matrix:** Platform v0.4/v0.5 × Gateway v0.4/v0.5 — only `(v0.5, v0.5)` with
  `CAMERA_ANALYTICS_ENABLED=true` negotiates `nexsutra.gateway.v2`; all other combinations fall back
  cleanly to `nexsutra.gateway.v1` with zero analytics fields and `/device/v1/*` unchanged.

---

## 6. Security Risk Register Updates

| ID | Risk | Mitigation in Revision 3 |
|---|---|---|
| `P2-RSK-01` | Same-tenant cross-subscriber snapshot leak | `gateway_camera_entitlements` + mandatory subscriber check (`S01`) |
| `P2-RSK-02` | Concurrent staging overwrite / loser deletes winner | `gateway_upload_attempts` + immutable per-attempt `staging_key` (`S02`) |
| `P2-RSK-03` | Lock-wait causes stale `now()` expiry bypass | Post-lock `clock_timestamp()` + `lock_timeout='2s'` (`S03`) |
| `P2-RSK-04` | Failed WS upgrade kills healthy active session | Token reserve → `websocket.Accept` → activate & fence (`S04`) |
| `P2-RSK-05` | Mixed-version rolling deploy session split-brain | Coordinated stop/drain/restart cutover for `006` (`S05`) |

---

## 7. Required Verification Matrix (Phase 2 Exit Gate)

| ID | Scenario | Expected Result |
|---|---|---|
| `P2-SEC-01` | 2×2 `v1`/`v2` enrollment + subprotocol matrix + unknown | Strict v0.4 `hello` intact; `v2` preferred; unknown returns `426` |
| `P2-SEC-02` | Concurrent replay (`N=10` POSTs, same grant) | Exactly 1 `201`, unchanged winner bytes, 0 dup outbox rows, 0 orphan staging keys |
| `P2-SEC-03` | Barrier: revoke, disable `analytics_enabled`, fence, or policy bump between TX1 & TX2 | TX2 fails closed; `AVAILABLE` never reached; 0 outbox rows |
| `P2-SEC-04` | Single-cert revoke (superseded vs. active) | Superseded keeps live session; active fences & bumps monotonic `auth_epoch` |
| `P2-SEC-05` | Child rebind / tenant change | Old policy disabled & bumped; old history hidden from new owner |
| `P2-SEC-06` | Crash injection (Step 1, Step 3, TX2) | Zero pre-`AVAILABLE` reads; prefix + DB sweeper clean orphans |
| `P2-SEC-07` | Read-time expiry (`expires_at <= clock_timestamp()`) | `404` immediately before sweeper runs |
| `P2-SEC-08` | Same-tenant cross-subscriber read (`S01`) | `404` (no existence leak); admin route audited |
| `P2-SEC-09` | Lock-wait expiry test (`S03`): grant/lease expires while blocked on Rank 0 lock | Post-lock `clock_timestamp()` rejects expired auth |
| `P2-SEC-10` | Failed WS upgrade (`S04`) & simultaneous reconnect | Healthy `prior` session survives failed upgrade; older disconnect doesn't drop newer |
| `P2-SEC-11` | `Origin` header on upload | `403 FORBIDDEN` |
| `P2-SEC-12` | Multi-pod + deadlock stress (`RotateCredential` + `RevokeBinding` + TX1/TX2) | Serialized fencing holds; zero deadlocks |
| `P2-SEC-13` | Audit sanitization & failed-TX1 separate-TX commit | Denied audit persisted; zero bytes/tokens/URLs |
| `P2-SEC-14` | PG outage simulation (`S05`) | Connect returns `503`; uploads/heartbeats fail closed |
| `P2-SEC-15` | v0.5 schema conformance & malformed message fuzz (`S06`) | Unknown keys/out-of-bounds values rejected cleanly |
| `P2-SEC-16` | Historical visibility after entitlement revoke (`S01`) | Immediate `404` on events, details, and snapshots |

---

## 8. `S01`–`S06` Remediation Matrix (Proposed — Not Self-Closed)

| ID | Original Concern | Proposed Resolution | Revised Section | Evidence / Ref | Remaining Assumption | Proposed Disposition |
|---|---|---|---|---|---|---|
| **`S01`** | Tenant-only snapshot read check | Added `gateway_camera_entitlements`, mandatory subscriber filter, operator RBAC, revocation/rebind history rules | §3.2, §4 Step 5, §5.3, §7 | `P2-SEC-08`, `P2-SEC-16` | Upstream subscriber identity provider exists | `ADDRESSED` |
| **`S02`** | Concurrent staging collision/overwrite | Added `gateway_upload_attempts`, immutable per-attempt `staging_key`, winner-only cleanup, Rank 9 lock, attempt cap | §2.2, §3.2, §4 Steps 1–3, §7 | `P2-SEC-02`, `P2-SEC-06` | Storage supports immutable put | `ADDRESSED` |
| **`S03`** | Stale `now()` after lock wait | Mandated post-lock `clock_timestamp()`, `lock_timeout='2s'`, `statement_timeout='5s'`, TX1→TX2 expiry rules | §2.1, §4, §7 | `P2-SEC-09` | DB clock synchronized (NTP) | `ADDRESSED` |
| **`S04`** | Premature WS session fencing | Token reserve → `websocket.Accept` → activate & fence; `session_id`-guarded disconnect; PG fail-closed | §2.3, §3.1, §7 | `server.go:330-358`, `P2-SEC-10` | Token reservation TTL `10 s` | `ADDRESSED` |
| **`S05`** | Mixed-version deploy & media-grant scope | Stop/drain/restart cutover for `006`, aligned `hashtext('gw:' \|\| gateway_id)` & `token_hash`, explicit media-grant boundary, rollback | §2.2, §2.4, §7 | `005_gateway_v1.sql:33`, `P2-SEC-12`, `P2-SEC-14` | Planned brief maintenance cutover | `ADDRESSED` |
| **`S06`** | Incomplete v0.5 wire & API spec | Added enroll `supported_versions`/`selected_version`, strict envelope, 6 WSS message schemas, 6 HTTP endpoints, error codes, 2×2 matrix | §5.1–5.3, §7 | `P2-SEC-01`, `P2-SEC-15` | Policy UI out of Phase 2 scope | `ADDRESSED` |
