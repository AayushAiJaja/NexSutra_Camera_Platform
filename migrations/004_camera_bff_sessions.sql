-- Persistent BFF session records. The browser's opaque session ID is stored
-- only as SHA-256; CSRF and OIDC logout tokens are authenticated ciphertext.
CREATE TABLE IF NOT EXISTS camera_bff_sessions (
    session_id_hash bytea PRIMARY KEY CHECK (octet_length(session_id_hash) = 32),
    principal_id text NOT NULL CHECK (principal_id <> ''),
    tenant_id text NOT NULL CHECK (tenant_id <> ''),
    subject text NOT NULL CHECK (subject <> ''),
    camera_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
    csrf_ciphertext bytea NOT NULL,
    id_token_ciphertext bytea NOT NULL,
    created_at timestamptz NOT NULL,
    last_seen_at timestamptz NOT NULL,
    absolute_expires_at timestamptz NOT NULL,
    CHECK (last_seen_at >= created_at),
    CHECK (absolute_expires_at > created_at)
);

CREATE INDEX IF NOT EXISTS camera_bff_sessions_expiry_idx
    ON camera_bff_sessions (absolute_expires_at, last_seen_at);

