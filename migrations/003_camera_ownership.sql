-- Claim proofs are one-time 256-bit secrets. Only SHA-256 digests are stored.
-- Ownership identity is exclusively the verified tenant/subscriber pair passed
-- to the claim operation by the authenticated application layer.
CREATE TABLE IF NOT EXISTS camera_ownership (
    camera_id text PRIMARY KEY REFERENCES camera_device_credentials(camera_id) ON DELETE RESTRICT,
    state text NOT NULL CHECK (state IN ('ELIGIBLE', 'CLAIMED', 'REVOKED')),
    claim_secret_hash bytea CHECK (claim_secret_hash IS NULL OR octet_length(claim_secret_hash) = 32),
    eligible_tenant_id text,
    tenant_id text,
    subscriber_id text,
    claimed_at timestamptz,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (
        (state = 'ELIGIBLE' AND claim_secret_hash IS NOT NULL AND eligible_tenant_id IS NOT NULL AND eligible_tenant_id <> '' AND tenant_id IS NULL AND subscriber_id IS NULL AND claimed_at IS NULL AND revoked_at IS NULL)
        OR
        (state = 'CLAIMED' AND claim_secret_hash IS NULL AND eligible_tenant_id IS NULL AND tenant_id IS NOT NULL AND tenant_id <> '' AND subscriber_id IS NOT NULL AND subscriber_id <> '' AND claimed_at IS NOT NULL AND revoked_at IS NULL)
        OR
        (state = 'REVOKED' AND claim_secret_hash IS NULL AND eligible_tenant_id IS NULL AND tenant_id IS NULL AND subscriber_id IS NULL AND claimed_at IS NULL AND revoked_at IS NOT NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS camera_ownership_claim_secret_hash_unique_idx
    ON camera_ownership (claim_secret_hash) WHERE claim_secret_hash IS NOT NULL;

CREATE INDEX IF NOT EXISTS camera_ownership_owner_idx
    ON camera_ownership (tenant_id, subscriber_id, camera_id) WHERE state = 'CLAIMED';

CREATE TABLE IF NOT EXISTS camera_ownership_events (
    event_id bigserial PRIMARY KEY,
    camera_id text NOT NULL REFERENCES camera_ownership(camera_id) ON DELETE RESTRICT,
    action text NOT NULL CHECK (action IN ('PROVISIONED', 'REARMED', 'CLAIMED', 'REVOKED')),
    actor_id text NOT NULL CHECK (actor_id <> ''),
    tenant_id text,
    subscriber_id text,
    reason_code text NOT NULL CHECK (reason_code <> ''),
    correlation_id text NOT NULL CHECK (correlation_id <> ''),
    occurred_at timestamptz NOT NULL,
    CHECK (subscriber_id IS NULL OR tenant_id IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS camera_ownership_events_camera_time_idx
    ON camera_ownership_events (camera_id, occurred_at DESC, event_id DESC);
