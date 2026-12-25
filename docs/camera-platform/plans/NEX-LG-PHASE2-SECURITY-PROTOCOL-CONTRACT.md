# Phase 2 Detailed Security & Protocol Contract (`NEX-LG-PHASE2-SEC-CONTRACT-001`)

> **Status:** Revision 2 — Independent Security Review: **`ACCEPT`** (Pending Human Owner Sign-Off to Lift Phase 2 Gate)
> **Parent Baseline:** [NEX-LG-EDGE-MOTION-CLOUD-AI-PLAN.md](NEX-LG-EDGE-MOTION-CLOUD-AI-PLAN.md) (`ca2f1cc60ec621d63ea3128a274907791e85aa01`, Revision 4, merged via PR #22)
> **Phase 2 Gate Status:** **BLOCKED** pending independent `security-reviewer` re-review acceptance and explicit human owner approval.
> **Scope:** Design specification only. Zero product code changes (`cmd/`, `internal/`, `migrations/` untouched).

---

## 1. Purpose & Non-Negotiable Invariants Satisfied

This contract provides the concrete, reviewable security and protocol mechanism required to
satisfy the two mandatory Phase 2 entry invariants established in Revision 4 (§7.3 and §8.2):

1. **Common Authoritative Serialization Invariant (`M03-B` / `R05`):** Eliminate the split-brain
   between the in-memory gateway session/lease registry (`internal/camera/gateway/server.go:64-104, 347-375`)
   and PostgreSQL authorization tables by establishing **PostgreSQL as the single common
   authoritative serialization domain** for session fencing, leases, credentials, bindings,
   `auth_epoch`, mandatory `mask_policy_version`, and snapshot availability.
2. **Authoritative `COMMITTED -> AVAILABLE` & Post-`AVAILABLE` Enqueue Invariant (`M04-B` / `R06`):**
   Guarantee that no snapshot is readable or eligible for inference before `AVAILABLE`, that
   all authorization/policy/expiry conditions (identical between TX1 and TX2) are rechecked
   atomically under the canonical lock order before transitioning `COMMITTED -> AVAILABLE`, and
   that inference work is enqueued **only after** `AVAILABLE` succeeds via a transactional outbox.

Native `/device/v1/*` sessions, `mediamtx.camera-only.yml`, `legacy_subscriber_portal/`, and
existing `WP1-C v0.4` (`nexsutra.gateway.v1`) gateways remain **completely unchanged**.

---

## 2. Common Authoritative Serialization Design

### 2.1 Root Cause in Current Baseline
In `internal/camera/gateway/server.go:64-104, 347-375`, `sessions` and `leaseUntil` are held
strictly in process memory under a Go `sync.Mutex`. PostgreSQL row locks (`SELECT ... FOR UPDATE`)
cannot serialize concurrent in-memory lease expirations, reconnects, or session replacements.

### 2.2 Selected Mechanism: Authoritative PostgreSQL Session Registry (`gateway_active_sessions`)
- Move authoritative session/lease ownership into PostgreSQL table `gateway_active_sessions`
  (one permanent row per `gateway_id` — **never deleted**, preventing monotonic `auth_epoch` reset).
- Process-memory maps in `server.go` become a **transport-socket routing cache only** — never an
  authorization source of truth.
- **Cross-pod socket teardown (`P2-1`):** On revocation or session replacement, PostgreSQL commits
  the fenced state and emits `NOTIFY gateway_session_fence, '<gateway_id>:<auth_epoch>'`. All pods
  subscribe via `LISTEN gateway_session_fence` and immediately drop matching local sockets with
  stale `auth_epoch`; bounded heartbeat/lease re-validation serves as a fail-safe backstop if a
  notification is missed.
- **Additive migration split (per Security Review Q1):** Split `gateway_active_sessions` into its
  own migration **`migrations/006_gateway_active_sessions.sql`** (Phase 2a, improving `WP1-C v0.4`
  multi-instance safety immediately with minimal blast radius), followed by
  **`migrations/007_gateway_events.sql`** (Phase 2b, analytics tables & outbox).

### 2.3 Deadlock-Free Canonical Lock Order (`P1-1`)
Aligned explicitly with existing `internal/camera/gateway/postgresstore.go` paths
(`IssueCredential:50`, `RotateCredential:100,124`, `ConsumeConnectionToken:185`,
`UpdateBinding:286`, `RevokeBinding:342`):

Every transaction mutating or verifying gateway authorization, credentials, sessions, bindings,
policies, tokens, grants, events, or outbox rows **must** acquire locks in this strict order:

| Rank | Lock / Table | Ordering Clause | Notes |
|---|---|---|---|
| **0** | `pg_advisory_xact_lock(hashtext('gw:' \|\| gateway_id))` | Per `gateway_id` | Single root serialization lock (Phase 2a must align `IssueCredential`/`RotateCredential` in `postgresstore.go:50,100` to this exact key expression) |
| **1** | `gateway_credentials` | `ORDER BY credential_version ASC` | Covers single-cert checks and `RotateCredential` bulk updates |
| **2** | `gateway_connection_tokens` | `ORDER BY token_hash ASC` | Atomic consume/revoke before WS upgrade (`005_gateway_v1.sql:33`) |
| **3** | `gateway_active_sessions` | `WHERE gateway_id = $1 FOR UPDATE` | Never deleted; monotonic `auth_epoch` |
| **4** | `gateway_bindings` | `ORDER BY binding_id ASC` | `UpdateBinding`/`RevokeBinding` look up `gateway_id` lock-free, acquire Ranks 0–4, then re-verify `binding_id`/`tenant_id`/`binding_revision` |
| **5** | `gateway_analytics_policies` | `ORDER BY binding_id ASC` | Scoped per `binding_id` (`P1-2`) |
| **6** | `gateway_motion_events` | `ORDER BY event_pk ASC` | Parent event row |
| **7** | `gateway_snapshot_upload_grants` | `ORDER BY grant_id ASC` | Single-use grant row(s) |
| **8** | `gateway_inference_outbox` | `ORDER BY outbox_id ASC` | Transactional inference enqueue/cancel |

*Multi-gateway operations (rare admin tasks):* Sort `gateway_id` ascending before acquiring Rank 0.

### 2.4 Session Lifecycle Transitions (`P1-3`, `P2-1`)
- **Connect / reconnect (`handleConnect` atomicity):** Execute `ConsumeConnectionToken` + active
  credential check + `gateway_active_sessions` upsert **atomically in one transaction** (replacing
  the separate check/consume sequence at `server.go:314-329`) **before** `websocket.Accept`:
  - Upsert `gateway_active_sessions` with new `session_id` (UUIDv4), `auth_epoch = gateway_active_sessions.auth_epoch + 1`
    (never reset to `1`), `lease_until = now() + lease_ttl`, `subprotocol` (`'nexsutra.gateway.v1'`
    or `'nexsutra.gateway.v2'`).
  - Revoke any superseded session's unexpired, unconsumed upload grants (`revoke_reason = 'STALE_SESSION'`).
- **Heartbeat:** Under Ranks 0, 1, 3, verify `session_id` matches AND `cert_fingerprint_sha256`
  matches an active credential AND `lease_until > now()`; only then extend `lease_until`.
  Otherwise close the WSS socket immediately.
- **Single-credential revoke (`P1-3`):** Under Ranks 0, 1, 3, 7, 8: mark the targeted credential
  `state = 'revoked'`. Fence `gateway_active_sessions` (increment `auth_epoch`, set
  `lease_until = '-infinity'`) **only if** `gateway_active_sessions.cert_fingerprint_sha256 = $revoked_fp`
  (preserving healthy rotated sessions, matching `server.go:863-866`). Revoke all unconsumed grants
  and cancel pending outbox rows bound to `$revoked_fp` regardless.
- **Gateway revoke:** Under Ranks 0–8, revoke all credentials, tombstone `gateway_active_sessions`
  (`auth_epoch = auth_epoch + 1`, `lease_until = '-infinity'` — **row never deleted**), revoke all
  unconsumed grants, cancel pending outbox entries, and emit `NOTIFY gateway_session_fence`.
- **Binding create / update / revoke / tenant change (`P1-2`):** Under Ranks 0, 4, 5, 6, 7, 8:
  increment `binding_revision`, disable/reset associated `gateway_analytics_policies` row
  (`analytics_enabled = false`, `mask_policy_version = mask_policy_version + 1`), revoke unconsumed
  child grants, and cancel pending child outbox entries.
- **Mandatory privacy policy update:** Under Ranks 0, 4, 5, 7, 8: increment `mask_policy_version`,
  revoke unconsumed child grants referencing older versions, and cancel pending outbox entries
  tagged with superseded `mask_policy_version`.

---

## 3. Database Schema Specifications

*Note: `migrations/005_gateway_v1.sql` and `gateway_audit_events` are **never modified**. Actual
baseline column names in `005_gateway_v1.sql:14,55` use **`state`** (not `status`).*

### 3.1 `migrations/006_gateway_active_sessions.sql` (Phase 2a)
```sql
-- Authoritative session & lease registry (single source of truth; NEVER deleted).
CREATE TABLE gateway_active_sessions (
    gateway_id               TEXT PRIMARY KEY,
    session_id               TEXT NOT NULL,
    cert_fingerprint_sha256  TEXT NOT NULL,
    auth_epoch               BIGINT NOT NULL DEFAULT 1 CHECK (auth_epoch >= 1),
    subprotocol              TEXT NOT NULL CHECK (subprotocol IN ('nexsutra.gateway.v1', 'nexsutra.gateway.v2')),
    lease_until              TIMESTAMPTZ NOT NULL,
    connected_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### 3.2 `migrations/007_gateway_events.sql` (Phase 2b)
```sql
-- Versioned analytics & mandatory privacy mask policy, scoped to binding_id (P1-2).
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
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Motion events (inference lifecycle state lives in gateway_inference_outbox; P2-6).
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
    expires_at           TIMESTAMPTZ NOT NULL,  -- server clock only
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (gateway_id, child_id, binding_revision, event_id)
);

-- Distinct single-use, fully bound upload grants.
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
    token_sha256             TEXT NOT NULL UNIQUE, -- raw bearer token never stored
    max_bytes                INT NOT NULL CHECK (max_bytes > 0 AND max_bytes <= 262144),
    expires_at               TIMESTAMPTZ NOT NULL,
    consumed_at              TIMESTAMPTZ,
    revoked_at               TIMESTAMPTZ,
    revoke_reason            TEXT,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Snapshot object lifecycle metadata (strict visibility gate: state = 'AVAILABLE').
CREATE TABLE gateway_snapshot_objects (
    event_pk         BIGINT PRIMARY KEY REFERENCES gateway_motion_events(event_pk),
    staging_key      TEXT NOT NULL,
    final_key        TEXT,
    sha256_hex       TEXT,
    byte_size        INT CHECK (byte_size IS NULL OR (byte_size > 0 AND byte_size <= 262144)),
    width            INT,
    height           INT,
    state            TEXT NOT NULL CHECK (state IN ('STAGED','COMMITTED','AVAILABLE','EXPIRED','DELETED')),
    expires_at       TIMESTAMPTZ NOT NULL,  -- copied from parent event; never extended
    deleted_at       TIMESTAMPTZ,           -- set ONLY after object-store deletion is confirmed (P2-3)
    promoted_at      TIMESTAMPTZ,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Transactional outbox: row inserted ONLY inside the COMMITTED -> AVAILABLE transaction.
CREATE TABLE gateway_inference_outbox (
    outbox_id        BIGSERIAL PRIMARY KEY,
    event_pk         BIGINT NOT NULL UNIQUE REFERENCES gateway_motion_events(event_pk),
    tenant_id        TEXT NOT NULL,
    state            TEXT NOT NULL CHECK (state IN ('PENDING','DISPATCHED','COMPLETED','CANCELLED_REVOKED','FAILED','EXPIRED')),
    attempts         INT NOT NULL DEFAULT 0,
    expires_at       TIMESTAMPTZ NOT NULL,  -- inherited from parent event
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Dedicated append-only analytics audit log (005 gateway_audit_events untouched).
-- Runtime DB role granted INSERT, SELECT only (REVOKE UPDATE, DELETE; INFO-1).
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
    event_pk            BIGINT,
    binding_revision    BIGINT,
    mask_policy_version BIGINT,
    reason_code         TEXT,
    byte_size           INT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

*Sanitization rule:* `gateway_analytics_audit_events` never stores raw JPEG bytes, bearer tokens,
query strings, client certificates, or RTSP URLs. *(Structured detections table schema is deferred
to Phase 3 and must inherit parent `event_pk` and `expires_at`.)*

---

## 4. Two-Phase Upload Acceptance & Transactional Outbox Sequence

### Step 1 — Pre-Check & Staging (`P1-5`, `P2-4`)
1. Gateway sends `POST /gateway/v1/events/snapshots` with mTLS client certificate and
   `Authorization: Bearer <upload_grant>` header (no query-string secrets).
2. Reject any browser `Origin` header (`403 FORBIDDEN`, matching `server.go:209,299`), reject any
   raw `?` query string (`400`), enforce `Content-Type: image/jpeg`, and enforce streaming body cap
   (`<= grant.max_bytes`, hard max `256 KiB`).
3. **Fast read-only pre-check (`P1-5`):** Before writing any bytes to object storage, look up
   the grant by `token_sha256` and confirm active mTLS credential match, unconsumed, unrevoked,
   unexpired, and `Content-Length <= grant.max_bytes` (mitigating temporary storage DoS).
4. Record `gateway_snapshot_objects(state='STAGED', staging_key=...)` **before** uploading bytes
   to the private `staging_key` (**never** readable by subscriber APIs or inference workers).
   Validate JPEG SOI/EOI markers + dimensions + `sha256`.

### Step 2 — Serialized Commit (`STAGED -> COMMITTED`, `P2-2`, `P2-3`)
Execute inside PostgreSQL **TX1** using canonical lock order (Ranks 0–7):
1. `gateway_credentials.state = 'active'` AND `cert_fingerprint_sha256` matches mTLS peer.
2. `gateway_active_sessions.session_id = grant.session_id` AND `auth_epoch = grant.auth_epoch` AND `lease_until > now()`.
3. `gateway_bindings.state = 'active'` AND `binding_id = grant.binding_id` AND `binding_revision = grant.binding_revision` AND `tenant_id = event.tenant_id`.
4. `gateway_analytics_policies.analytics_enabled = true` AND `binding_id = grant.binding_id` AND `tenant_id = event.tenant_id` AND `binding_revision = grant.binding_revision` AND `mask_policy_version = grant.mask_policy_version`.
5. `grant.consumed_at IS NULL` AND `grant.revoked_at IS NULL` AND `grant.expires_at > now()`.
6. `event.expires_at > now()` AND `byte_size <= grant.max_bytes`.
- On **any** failure: roll back TX1, then append `analytics.snapshot_denied` in a **separate
  committed transaction** (`P2-3`), delete `staging_key` (enqueue bounded async retry on store
  error), and return `401`/`403`/`409`.
- On **all** pass: set `grant.consumed_at = now()`, update `gateway_snapshot_objects(state='COMMITTED')`,
  update `event.state = 'COMMITTED'`, commit TX1.

### Step 3 — Object Promotion (`staging_key -> final_key`, `P2-4`)
Use idempotent **copy-then-delete** from `staging_key` to `final_key` (outside DB locks so object
I/O does not hold row locks). The object remains **strictly invisible** because DB state is
`COMMITTED`, not `AVAILABLE`. Delete `staging_key` only after `final_key` write is verified.

### Step 4 — Authoritative Final Transition (`COMMITTED -> AVAILABLE` + Outbox, `P1-4`, `P2-3`)
Execute inside PostgreSQL **TX2** using canonical lock order (Ranks 0–8):
- **Recheck the exact same authorization & policy predicates as TX1 (`P1-4`):**
  1. `gateway_credentials.state = 'active'` AND `cert_fingerprint_sha256` matches event/grant.
  2. `gateway_active_sessions.session_id = grant.session_id` AND `auth_epoch = grant.auth_epoch` AND `lease_until > now()`.
  3. `gateway_bindings.state = 'active'` AND `binding_id = grant.binding_id` AND `binding_revision = grant.binding_revision` AND `tenant_id = event.tenant_id`.
  4. `gateway_analytics_policies.analytics_enabled = true` AND `binding_id = grant.binding_id` AND `tenant_id = event.tenant_id` AND `binding_revision = grant.binding_revision` AND `mask_policy_version = grant.mask_policy_version`.
  5. Grant & event unrevoked (credential, gateway, child).
  6. Snapshot not expired (`event.expires_at > now()`).
- **If ANY check fails:** update `event.state = 'CANCELLED_REVOKED'` (or `'EXPIRED'`), keep
  `gateway_snapshot_objects.deleted_at = NULL` until `final_key` deletion is confirmed (`P2-3`),
  do **NOT** insert into `gateway_inference_outbox`, commit TX2, trigger bounded deletion of
  `final_key`/`staging_key`, and return `409` / `403` with exact reason code.
- **If ALL checks pass:** atomically update `snapshot.state = 'AVAILABLE', promoted_at = now()`,
  `event.state = 'AVAILABLE'`, **insert `gateway_inference_outbox(state='PENDING', expires_at=event.expires_at)`**,
  and append `analytics.snapshot_accepted`. Commit TX2. Return `201 Created`.

### Step 5 — Read-Time & Inference Commit Guards (`P2-6`)
- Every subscriber read executes:
  `WHERE s.state = 'AVAILABLE' AND e.state = 'AVAILABLE' AND s.expires_at > now() AND s.deleted_at IS NULL AND e.tenant_id = $actor_tenant`.
- Inference worker checks authorization + `expires_at > now()` before calling the model, and
  rechecks under Ranks 0, 1, 3, 4, 5, 6, 8 before committing detections. If revoked/expired mid-job,
  discard detections and mark outbox `CANCELLED_REVOKED` / `EXPIRED`.

### Crash Recovery & Orphan Sweeper (`P1-5`)
- **Object-store prefix sweep:** Delete unreferenced objects under `staging_prefix/` older than
  `10 min` even if no DB row exists (covers crashes between Step 1 write and DB update).
- **`STAGED` DB rows `> 10 min`:** Delete `staging_key`, mark `DELETED` (`deleted_at = now()`
  only after delete succeeds).
- **`COMMITTED` rows after crash:** Check if `final_key` exists (idempotent copy-then-delete if
  missing), then retry Step 4 **with the full 6-condition recheck**; if any condition fails,
  delete `final_key`/`staging_key` and mark `DELETED`.
- **`AVAILABLE` past `expires_at`:** Invisible immediately at read time; sweeper deletes object
  and sets `deleted_at = now()` upon confirmed deletion.

---

## 5. WP1-C v0.5 Capability Negotiation & Wire Contract (`P2-5`)

- **Negotiation:** `Sec-WebSocket-Protocol` on `GET /gateway/v1/connect`:
  - Server prefers **`nexsutra.gateway.v2`** over **`nexsutra.gateway.v1`** when both are offered.
  - If only `nexsutra.gateway.v1` is offered: strict v0.4 `hello` keys (`heartbeat_interval_s`,
    `session_lease_s`, `max_children`), zero analytics fields/messages.
  - If neither is offered: reject with **`426 UNSUPPORTED_VERSION`** (matching `server.go:321-323`).
- **Closed error codes:** `ANALYTICS_DISABLED`, `STALE_SESSION`, `LEASE_EXPIRED`, `STALE_BINDING`,
  `QUOTA_EXCEEDED`, `GRANT_EXPIRED`, `GRANT_USED`, `GRANT_REVOKED`, `PAYLOAD_INVALID`,
  `IDEMPOTENCY_CONFLICT`, `TENANT_MISMATCH`, `MASK_POLICY_INVALID`, `MASK_POLICY_STALE`.
- **Idempotency:** Scoped to `(gateway_id, child_id, binding_revision, event_id)`. Duplicate with
  matching `request_payload_hash` returns current status; conflicting hash returns `409 IDEMPOTENCY_CONFLICT`.
- **Replacement grant rule:** Allowed only when prior grant has `consumed_at IS NULL`, `expires_at <= now()`,
  event age `< 60 s`, and full authorization recheck passes; atomically marks prior grant revoked.

---

## 6. Required Verification Tests (Phase 2 Exit Gate)

| ID | Scenario | Expected Result |
|---|---|---|
| `P2-SEC-01` | 2×2 `v1`/`v2` subprotocol matrix + unknown subprotocol | Strict v0.4 `hello` intact; `v2` preferred; unknown returns `426` |
| `P2-SEC-02` | Concurrent upload replay (`N=10` POSTs, same grant) | Exactly 1 `201`; 9 fail `GRANT_USED` |
| `P2-SEC-03` | Deterministic barrier: revoke, disable `analytics_enabled`, fence, or policy-bump between TX1 and TX2 | TX2 fails closed; `AVAILABLE` never reached; 0 outbox rows |
| `P2-SEC-04` | Single-cert revoke on superseded vs. active cert | Superseded revoke keeps live session; active revoke fences & increments `auth_epoch` monotonically |
| `P2-SEC-05` | Child rebind / tenant reassignment | Old `gateway_analytics_policies` disabled & bumped; zero cross-tenant policy carryover |
| `P2-SEC-06` | Crash injection between Step 1, Step 3, and TX2 | Zero pre-`AVAILABLE` reads; prefix & DB sweeper clean orphans |
| `P2-SEC-07` | Read-time expiry (`expires_at <= now()`, pre-sweeper) & cross-tenant read | `404` returned immediately |
| `P2-SEC-08` | Browser `Origin` header on snapshot upload | Rejected `403 FORBIDDEN` |
| `P2-SEC-09` | Multi-pod concurrency + deadlock stress (`RotateCredential` + `RevokeBinding` + TX1/TX2) | Serialized fencing holds; zero deadlocks |
| `P2-SEC-10` | Audit sanitization & failed-TX1 audit persistence | Denied audit row committed separately; zero bytes/tokens/URLs |
