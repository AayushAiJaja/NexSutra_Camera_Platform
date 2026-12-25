-- Gateway v1 (WP1-C v0.4) schema: additive only; does not modify native /device/v1/* tables.
-- Private keys are never transmitted to or stored by the Platform.
-- Connection tokens are stored only as SHA-256 digests.

CREATE TABLE IF NOT EXISTS gateway_credentials (
    gateway_id text NOT NULL,
    tenant_id text NOT NULL CHECK (tenant_id <> ''),
    site_id text NOT NULL CHECK (site_id <> ''),
    credential_version bigint NOT NULL CHECK (credential_version > 0),
    cert_fingerprint_sha256 text NOT NULL CHECK (char_length(cert_fingerprint_sha256) = 64 AND cert_fingerprint_sha256 ~ '^[0-9a-f]{64}$'),
    serial_number text NOT NULL CHECK (serial_number ~ '^[0-9a-fA-F]+$'),
    san_uri text NOT NULL CHECK (san_uri = 'urn:nexsutra:gateway:' || gateway_id),
    state text NOT NULL CHECK (state IN ('active', 'revoked')),
    not_before timestamptz NOT NULL,
    not_after timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (gateway_id, credential_version),
    CHECK (not_after > not_before),
    CHECK (
        (state = 'active' AND revoked_at IS NULL)
        OR
        (state = 'revoked' AND revoked_at IS NOT NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS gateway_credentials_fingerprint_unique_idx
    ON gateway_credentials (cert_fingerprint_sha256);

CREATE INDEX IF NOT EXISTS gateway_credentials_active_gateway_idx
    ON gateway_credentials (gateway_id, credential_version DESC) WHERE state = 'active';

CREATE TABLE IF NOT EXISTS gateway_connection_tokens (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    gateway_id text NOT NULL,
    cert_fingerprint_sha256 text NOT NULL CHECK (char_length(cert_fingerprint_sha256) = 64 AND cert_fingerprint_sha256 ~ '^[0-9a-f]{64}$'),
    credential_version bigint NOT NULL CHECK (credential_version > 0),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (gateway_id, credential_version) REFERENCES gateway_credentials(gateway_id, credential_version) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS gateway_connection_tokens_gateway_expiry_idx
    ON gateway_connection_tokens (gateway_id, expires_at) WHERE consumed_at IS NULL;

CREATE TABLE IF NOT EXISTS gateway_bindings (
    binding_id text PRIMARY KEY CHECK (binding_id <> ''),
    gateway_id text NOT NULL CHECK (gateway_id <> ''),
    tenant_id text NOT NULL CHECK (tenant_id <> ''),
    site_id text NOT NULL CHECK (site_id <> ''),
    local_source_id text NOT NULL CHECK (local_source_id <> ''),
    child_id text NOT NULL CHECK (child_id <> ''),
    binding_revision bigint NOT NULL CHECK (binding_revision > 0),
    state text NOT NULL CHECK (state IN ('active', 'revoked')),
    profiles jsonb NOT NULL CHECK (jsonb_typeof(profiles) = 'array' AND jsonb_array_length(profiles) >= 1 AND jsonb_array_length(profiles) <= 8),
    operator_confirmation_ref text NOT NULL CHECK (operator_confirmation_ref <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Enforce global cross-gateway 1:1 active child_id uniqueness.
CREATE UNIQUE INDEX IF NOT EXISTS gateway_bindings_active_child_unique_idx
    ON gateway_bindings (child_id) WHERE state = 'active';

CREATE INDEX IF NOT EXISTS gateway_bindings_gateway_active_idx
    ON gateway_bindings (gateway_id, child_id) WHERE state = 'active';

CREATE TABLE IF NOT EXISTS gateway_idempotency_keys (
    actor_id text NOT NULL,
    operation text NOT NULL,
    idempotency_key text NOT NULL,
    request_hash bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    status_code integer NOT NULL CHECK (status_code >= 100 AND status_code <= 599),
    response_body jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (actor_id, operation, idempotency_key)
);

-- Append-only transactional audit log matching gateway-admin-v1-audit.schema.json.
-- Strictly prohibits storing secrets, private keys, or bearer tokens.
CREATE TABLE IF NOT EXISTS gateway_audit_events (
    event_id text PRIMARY KEY CHECK (event_id <> ''),
    event_type text NOT NULL CHECK (event_type IN (
        'binding.proposed',
        'binding.approved',
        'binding.rebound',
        'binding.revoked',
        'gateway_credential.issued',
        'gateway_credential.rotated',
        'gateway_credential.revoked'
    )),
    occurred_at timestamptz NOT NULL,
    actor_id text NOT NULL CHECK (actor_id <> ''),
    actor_role text NOT NULL CHECK (actor_role IN (
        'platform_admin',
        'installer_operator',
        'security_authority',
        'system_reconciler'
    )),
    tenant_id text NOT NULL CHECK (tenant_id <> ''),
    site_id text NOT NULL CHECK (site_id <> ''),
    gateway_id text NOT NULL CHECK (gateway_id <> ''),
    child_id text,
    binding_id text,
    old_revision bigint NOT NULL CHECK (old_revision >= 0),
    new_revision bigint NOT NULL CHECK (new_revision >= 0),
    cert_fingerprint_sha256 text CHECK (cert_fingerprint_sha256 IS NULL OR (char_length(cert_fingerprint_sha256) = 64 AND cert_fingerprint_sha256 ~ '^[0-9a-f]{64}$')),
    outcome text NOT NULL CHECK (outcome IN ('succeeded', 'denied', 'failed')),
    reason_code text
);

CREATE INDEX IF NOT EXISTS gateway_audit_events_gateway_time_idx
    ON gateway_audit_events (gateway_id, occurred_at DESC);
