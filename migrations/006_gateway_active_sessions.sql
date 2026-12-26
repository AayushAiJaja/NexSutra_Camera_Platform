-- Phase 2a: Authoritative PostgreSQL gateway session & lease registry
-- Contract: docs/camera-platform/plans/NEX-LG-PHASE2-SECURITY-PROTOCOL-CONTRACT.md (§3.1)
-- Additive only: migrations/005_gateway_v1.sql and gateway_audit_events are untouched.
--
-- Deployment note (S05): Requires coordinated stop/drain/restart cutover so old
-- in-memory session pods (hashtext($1)) never run alongside PG-backed session pods
-- (hashtext('gw:' || gateway_id)).

CREATE TABLE IF NOT EXISTS gateway_active_sessions (
    gateway_id               TEXT PRIMARY KEY,
    session_id               TEXT NOT NULL,
    cert_fingerprint_sha256  TEXT NOT NULL CHECK (char_length(cert_fingerprint_sha256) = 64 AND cert_fingerprint_sha256 ~ '^[0-9a-f]{64}$'),
    auth_epoch               BIGINT NOT NULL DEFAULT 1 CHECK (auth_epoch >= 1),
    subprotocol              TEXT NOT NULL CHECK (subprotocol IN ('nexsutra.gateway.v1', 'nexsutra.gateway.v2')),
    lease_until              TIMESTAMPTZ NOT NULL,
    connected_at             TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- Additive reservation columns for safe 2-step WebSocket upgrade activation (S04).
ALTER TABLE gateway_connection_tokens
    ADD COLUMN IF NOT EXISTS reserved_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS reserved_by TEXT;
