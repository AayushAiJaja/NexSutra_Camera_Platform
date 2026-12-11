CREATE TABLE IF NOT EXISTS camera_device_credentials (
    device_id text PRIMARY KEY,
    camera_id text NOT NULL UNIQUE,
    credential_hash bytea NOT NULL CHECK (octet_length(credential_hash) = 32),
    credential_version bigint NOT NULL CHECK (credential_version > 0),
    expires_at timestamptz,
    revoked_at timestamptz,
    allowed_commands jsonb NOT NULL CHECK (jsonb_typeof(allowed_commands) = 'array'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS camera_device_credentials_hash_unique_idx
    ON camera_device_credentials (credential_hash);

CREATE TABLE IF NOT EXISTS camera_device_credential_events (
    event_id bigserial PRIMARY KEY,
    actor_id text NOT NULL,
    device_id text NOT NULL REFERENCES camera_device_credentials(device_id) ON DELETE RESTRICT,
    action text NOT NULL CHECK (action IN ('ISSUED', 'ROTATED', 'REACTIVATED', 'REVOKED')),
    credential_version bigint NOT NULL CHECK (credential_version > 0),
    reason_code text NOT NULL,
    correlation_id text NOT NULL,
    occurred_at timestamptz NOT NULL
);

CREATE INDEX IF NOT EXISTS camera_device_credential_events_device_time_idx
    ON camera_device_credential_events (device_id, occurred_at DESC, event_id DESC);
