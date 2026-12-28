-- Phase 2b: Edge Motion Events, Analytics Policies, Upload Grants, Attempts,
-- Snapshot Objects, Transactional Inference Outbox, and Append-Only Audit Log.
-- Contract: docs/camera-platform/plans/NEX-LG-PHASE2-SECURITY-PROTOCOL-CONTRACT.md (§3.2)
--
-- Additive only: migrations/005_gateway_v1.sql and migrations/006_gateway_active_sessions.sql
-- are NEVER modified. Native /device/v1/* tables remain untouched.

CREATE TABLE IF NOT EXISTS gateway_analytics_policies (
    binding_id           TEXT PRIMARY KEY REFERENCES gateway_bindings(binding_id),
    gateway_id           TEXT NOT NULL CHECK (gateway_id <> ''),
    child_id             TEXT NOT NULL CHECK (child_id <> ''),
    tenant_id            TEXT NOT NULL CHECK (tenant_id <> ''),
    binding_revision     BIGINT NOT NULL CHECK (binding_revision >= 1),
    analytics_enabled    BOOLEAN NOT NULL DEFAULT false,
    mask_policy_version  BIGINT NOT NULL DEFAULT 1 CHECK (mask_policy_version >= 1),
    mask_regions_json    JSONB NOT NULL DEFAULT '[]'::jsonb,
    exclusion_json       JSONB NOT NULL DEFAULT '[]'::jsonb,
    cooldown_seconds     INT NOT NULL DEFAULT 10 CHECK (cooldown_seconds >= 5 AND cooldown_seconds <= 300),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- Individual subscriber-to-camera entitlements (tenant != subscriber; S01).
CREATE TABLE IF NOT EXISTS gateway_camera_entitlements (
    subscriber_id  TEXT NOT NULL CHECK (subscriber_id <> ''),
    binding_id     TEXT NOT NULL REFERENCES gateway_bindings(binding_id),
    tenant_id      TEXT NOT NULL CHECK (tenant_id <> ''),
    site_id        TEXT NOT NULL CHECK (site_id <> ''),
    child_id       TEXT NOT NULL CHECK (child_id <> ''),
    scope          TEXT NOT NULL CHECK (scope IN ('viewer', 'owner')),
    granted_at     TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    revoked_at     TIMESTAMPTZ,
    PRIMARY KEY (subscriber_id, binding_id)
);

CREATE INDEX IF NOT EXISTS gateway_camera_entitlements_active_child_idx
    ON gateway_camera_entitlements (tenant_id, subscriber_id, child_id)
    WHERE revoked_at IS NULL;

CREATE TABLE IF NOT EXISTS gateway_motion_events (
    event_pk             BIGSERIAL PRIMARY KEY,
    gateway_id           TEXT NOT NULL CHECK (gateway_id <> ''),
    child_id             TEXT NOT NULL CHECK (child_id <> ''),
    binding_id           TEXT NOT NULL REFERENCES gateway_bindings(binding_id),
    tenant_id            TEXT NOT NULL CHECK (tenant_id <> ''), -- derived from authoritative binding; NEVER from gateway
    site_id              TEXT NOT NULL CHECK (site_id <> ''),   -- derived from authoritative binding; NEVER from gateway
    binding_revision     BIGINT NOT NULL CHECK (binding_revision >= 1),
    event_id             TEXT NOT NULL CHECK (event_id <> ''),
    request_payload_hash TEXT NOT NULL CHECK (char_length(request_payload_hash) = 64 AND request_payload_hash ~ '^[0-9a-f]{64}$'),
    session_id           TEXT NOT NULL CHECK (session_id <> ''),
    auth_epoch           BIGINT NOT NULL CHECK (auth_epoch >= 1),
    mask_policy_version  BIGINT NOT NULL CHECK (mask_policy_version >= 1),
    motion_score         DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (motion_score >= 0 AND motion_score <= 1),
    width                INT CHECK (width IS NULL OR (width >= 16 AND width <= 1920)),
    height               INT CHECK (height IS NULL OR (height >= 16 AND height <= 1080)),
    state                TEXT NOT NULL CHECK (state IN (
                             'METADATA_SENT', 'GRANT_ISSUED', 'UPLOAD_IN_PROGRESS',
                             'STAGED', 'COMMITTED', 'AVAILABLE',
                             'REJECTED', 'CANCELLED_REVOKED', 'EXPIRED', 'DELETED')),
    reason_code          TEXT,
    captured_at          TIMESTAMPTZ NOT NULL,
    expires_at           TIMESTAMPTZ NOT NULL, -- server clock_timestamp() only
    created_at           TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (gateway_id, child_id, binding_revision, event_id)
);

CREATE INDEX IF NOT EXISTS gateway_motion_events_binding_state_idx
    ON gateway_motion_events (binding_id, state, expires_at);

CREATE INDEX IF NOT EXISTS gateway_motion_events_event_id_idx
    ON gateway_motion_events (child_id, event_id)
    WHERE state = 'AVAILABLE';

CREATE TABLE IF NOT EXISTS gateway_snapshot_upload_grants (
    grant_id                 TEXT PRIMARY KEY CHECK (grant_id <> ''),
    event_pk                 BIGINT NOT NULL REFERENCES gateway_motion_events(event_pk),
    gateway_id               TEXT NOT NULL CHECK (gateway_id <> ''),
    cert_fingerprint_sha256  TEXT NOT NULL CHECK (char_length(cert_fingerprint_sha256) = 64 AND cert_fingerprint_sha256 ~ '^[0-9a-f]{64}$'),
    session_id               TEXT NOT NULL CHECK (session_id <> ''),
    auth_epoch               BIGINT NOT NULL CHECK (auth_epoch >= 1),
    child_id                 TEXT NOT NULL CHECK (child_id <> ''),
    binding_id               TEXT NOT NULL REFERENCES gateway_bindings(binding_id),
    binding_revision         BIGINT NOT NULL CHECK (binding_revision >= 1),
    mask_policy_version      BIGINT NOT NULL CHECK (mask_policy_version >= 1),
    token_hash               BYTEA NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32), -- SHA-256 bytes; raw bearer token never stored
    max_bytes                INT NOT NULL CHECK (max_bytes > 0 AND max_bytes <= 262144),
    expires_at               TIMESTAMPTZ NOT NULL,
    consumed_at              TIMESTAMPTZ,
    accepted_attempt_id      TEXT, -- correlates single winning attempt (S02)
    revoked_at               TIMESTAMPTZ,
    revoke_reason            TEXT,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS gateway_snapshot_upload_grants_active_gw_idx
    ON gateway_snapshot_upload_grants (gateway_id, session_id)
    WHERE consumed_at IS NULL AND revoked_at IS NULL;

CREATE INDEX IF NOT EXISTS gateway_snapshot_upload_grants_event_idx
    ON gateway_snapshot_upload_grants (event_pk);

-- Per-attempt immutable staging ownership (prevents concurrent overwrite/delete; S02).
CREATE TABLE IF NOT EXISTS gateway_upload_attempts (
    attempt_id    TEXT PRIMARY KEY CHECK (attempt_id <> ''),
    event_pk      BIGINT NOT NULL REFERENCES gateway_motion_events(event_pk),
    grant_id      TEXT NOT NULL REFERENCES gateway_snapshot_upload_grants(grant_id),
    staging_key   TEXT NOT NULL UNIQUE CHECK (staging_key <> ''), -- immutable: staging/<event_pk>/<attempt_id>.jpg
    sha256_hex    TEXT CHECK (sha256_hex IS NULL OR (char_length(sha256_hex) = 64 AND sha256_hex ~ '^[0-9a-f]{64}$')),
    byte_size     INT CHECK (byte_size IS NULL OR (byte_size > 0 AND byte_size <= 262144)),
    state         TEXT NOT NULL CHECK (state IN ('STAGING', 'ACCEPTED', 'REJECTED', 'ORPHANED', 'DELETED')),
    reason_code   TEXT,
    deleted_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS gateway_upload_attempts_staging_sweep_idx
    ON gateway_upload_attempts (state, created_at)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS gateway_snapshot_objects (
    event_pk            BIGINT PRIMARY KEY REFERENCES gateway_motion_events(event_pk),
    accepted_attempt_id TEXT NOT NULL UNIQUE REFERENCES gateway_upload_attempts(attempt_id),
    final_key           TEXT,
    sha256_hex          TEXT NOT NULL CHECK (char_length(sha256_hex) = 64 AND sha256_hex ~ '^[0-9a-f]{64}$'),
    byte_size           INT NOT NULL CHECK (byte_size > 0 AND byte_size <= 262144),
    width               INT CHECK (width IS NULL OR (width >= 16 AND width <= 1920)),
    height              INT CHECK (height IS NULL OR (height >= 16 AND height <= 1080)),
    state               TEXT NOT NULL CHECK (state IN ('COMMITTED', 'AVAILABLE', 'EXPIRED', 'DELETED')),
    expires_at          TIMESTAMPTZ NOT NULL, -- inherited from parent event
    deleted_at          TIMESTAMPTZ,          -- set ONLY after object-store delete is confirmed
    promoted_at         TIMESTAMPTZ,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS gateway_snapshot_objects_sweep_idx
    ON gateway_snapshot_objects (state, expires_at)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS gateway_inference_outbox (
    outbox_id        BIGSERIAL PRIMARY KEY,
    event_pk         BIGINT NOT NULL UNIQUE REFERENCES gateway_motion_events(event_pk),
    tenant_id        TEXT NOT NULL CHECK (tenant_id <> ''),
    state            TEXT NOT NULL CHECK (state IN ('PENDING', 'DISPATCHED', 'COMPLETED', 'CANCELLED_REVOKED', 'FAILED', 'EXPIRED')),
    attempts         INT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    expires_at       TIMESTAMPTZ NOT NULL, -- inherited from parent event
    created_at       TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS gateway_inference_outbox_pending_idx
    ON gateway_inference_outbox (state, created_at)
    WHERE state = 'PENDING';

-- Dedicated append-only analytics audit log (runtime role: INSERT, SELECT only).
-- Strictly stores IDs, hashes, sizes, outcome, and reason codes — NEVER raw images,
-- JPEG bytes, credentials, bearer tokens, or query strings.
CREATE TABLE IF NOT EXISTS gateway_analytics_audit_events (
    audit_id            BIGSERIAL PRIMARY KEY,
    event_type          TEXT NOT NULL CHECK (event_type IN (
                            'analytics.policy_updated',
                            'analytics.upload_grant_issued',
                            'analytics.snapshot_accepted',
                            'analytics.snapshot_denied',
                            'analytics.snapshot_deleted',
                            'analytics.inference_completed',
                            'analytics.inference_cancelled')),
    gateway_id          TEXT NOT NULL CHECK (gateway_id <> ''),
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

CREATE INDEX IF NOT EXISTS gateway_analytics_audit_events_gw_time_idx
    ON gateway_analytics_audit_events (gateway_id, created_at DESC);
