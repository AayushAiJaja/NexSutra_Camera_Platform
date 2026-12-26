package gateway

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// DefaultTokenReservationTTL bounds how long a pre-upgrade token reservation lasts (S04).
	DefaultTokenReservationTTL = 10 * time.Second

	// SessionFenceNotifyChannel is the PostgreSQL LISTEN/NOTIFY channel for cross-pod teardown.
	SessionFenceNotifyChannel = "gateway_session_fence"
)

// Canonical per-gateway advisory lock expression (Phase 2 Contract Rev 3, §2.2 Rank 0).
const sqlAdvisoryLockGateway = `SELECT pg_advisory_xact_lock(hashtext('gw:' || $1))`

func setBoundedTxTimeouts(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '2s'`); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '5s'`)
	return err
}

func decisionTimestamp(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	var ts time.Time
	err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&ts)
	return ts.UTC(), err
}

var _ SessionRegistry = (*PostgresStore)(nil)

// ReserveConnectionToken validates the credential and places a short-lived reservation
// on token_hash WITHOUT touching gateway_active_sessions (safe 2-step WS upgrade; S04).
func (s *PostgresStore) ReserveConnectionToken(ctx context.Context, tokenHash [32]byte, gatewayID, fingerprint string, credVer int64, reservedBy string, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = DefaultTokenReservationTTL
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return err
	}
	// Canonical lock order: Rank 0 -> Rank 1 -> Rank 2 (ORDER BY token_hash ASC).
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gatewayID); err != nil {
		return err
	}
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	var credState string
	var notBefore, notAfter time.Time
	err = tx.QueryRow(ctx, `
		SELECT state, not_before, not_after
		FROM gateway_credentials
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2 AND credential_version = $3
		ORDER BY credential_version ASC
		FOR UPDATE
	`, gatewayID, fingerprint, credVer).Scan(&credState, &notBefore, &notAfter)
	if err != nil || credState != "active" || ts.Before(notBefore) || !ts.Before(notAfter) {
		return ErrUnauthorized
	}

	tag, err := tx.Exec(ctx, `
		UPDATE gateway_connection_tokens
		SET reserved_at = $5, reserved_by = $6
		WHERE token_hash = $1
		  AND gateway_id = $2
		  AND cert_fingerprint_sha256 = $3
		  AND credential_version = $4
		  AND consumed_at IS NULL
		  AND expires_at > $5
		  AND (reserved_at IS NULL OR reserved_at <= $7)
	`, tokenHash[:], gatewayID, fingerprint, credVer, ts, reservedBy, ts.Add(-ttl))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrUnauthorized
	}
	return tx.Commit(ctx)
}

// ReleaseConnectionTokenReservation clears a reservation if websocket.Accept fails (S04).
func (s *PostgresStore) ReleaseConnectionTokenReservation(ctx context.Context, tokenHash [32]byte, reservedBy string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE gateway_connection_tokens
		SET reserved_at = NULL, reserved_by = NULL
		WHERE token_hash = $1 AND reserved_by = $2 AND consumed_at IS NULL
	`, tokenHash[:], reservedBy)
	return err
}

// ActivateSession runs ONLY after websocket.Accept succeeds (S04). Atomically consumes
// the reserved token, upserts gateway_active_sessions bumping monotonic auth_epoch,
// and emits NOTIFY gateway_session_fence.
func (s *PostgresStore) ActivateSession(ctx context.Context, tokenHash [32]byte, rec ActiveSessionRecord, leaseTTL time.Duration) (ActiveSessionRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	defer tx.Rollback(ctx)
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return ActiveSessionRecord{}, err
	}
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, rec.GatewayID); err != nil {
		return ActiveSessionRecord{}, err
	}
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return ActiveSessionRecord{}, err
	}

	// Rank 1: verify active credential.
	var credState string
	var notBefore, notAfter time.Time
	err = tx.QueryRow(ctx, `
		SELECT state, not_before, not_after
		FROM gateway_credentials
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2
		ORDER BY credential_version ASC
		FOR UPDATE
	`, rec.GatewayID, rec.CertFingerprintSHA256).Scan(&credState, &notBefore, &notAfter)
	if err != nil || credState != "active" || ts.Before(notBefore) || !ts.Before(notAfter) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}

	// Rank 2: consume reserved token atomically.
	tag, err := tx.Exec(ctx, `
		UPDATE gateway_connection_tokens
		SET consumed_at = $4, reserved_at = NULL, reserved_by = NULL
		WHERE token_hash = $1
		  AND gateway_id = $2
		  AND cert_fingerprint_sha256 = $3
		  AND consumed_at IS NULL
		  AND expires_at > $4
		  AND reserved_by = $5
	`, tokenHash[:], rec.GatewayID, rec.CertFingerprintSHA256, ts, rec.SessionID)
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	if tag.RowsAffected() != 1 {
		return ActiveSessionRecord{}, ErrUnauthorized
	}

	// Rank 3: permanent row upsert — auth_epoch increments monotonically, NEVER resets to 1.
	subproto := rec.Subprotocol
	if subproto == "" {
		subproto = Subprotocol
	}
	leaseUntil := ts.Add(leaseTTL)
	var out ActiveSessionRecord
	err = tx.QueryRow(ctx, `
		INSERT INTO gateway_active_sessions (
			gateway_id, session_id, cert_fingerprint_sha256, auth_epoch, subprotocol,
			lease_until, connected_at, updated_at
		) VALUES ($1,$2,$3,1,$4,$5,$6,$6)
		ON CONFLICT (gateway_id) DO UPDATE SET
			session_id = EXCLUDED.session_id,
			cert_fingerprint_sha256 = EXCLUDED.cert_fingerprint_sha256,
			auth_epoch = gateway_active_sessions.auth_epoch + 1,
			subprotocol = EXCLUDED.subprotocol,
			lease_until = EXCLUDED.lease_until,
			connected_at = EXCLUDED.connected_at,
			updated_at = EXCLUDED.updated_at
		RETURNING gateway_id, session_id, cert_fingerprint_sha256, auth_epoch, subprotocol, lease_until, connected_at, updated_at
	`, rec.GatewayID, rec.SessionID, rec.CertFingerprintSHA256, subproto, leaseUntil, ts).Scan(
		&out.GatewayID, &out.SessionID, &out.CertFingerprintSHA256, &out.AuthEpoch,
		&out.Subprotocol, &out.LeaseUntil, &out.ConnectedAt, &out.UpdatedAt,
	)
	if err != nil {
		return ActiveSessionRecord{}, err
	}

	payload := fmt.Sprintf("%s:%d", out.GatewayID, out.AuthEpoch)
	if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, SessionFenceNotifyChannel, payload); err != nil {
		return ActiveSessionRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ActiveSessionRecord{}, err
	}
	return out, nil
}

// ExtendSessionLease extends lease_until only if session_id matches, credential is active,
// and the current lease has not expired as of post-lock clock_timestamp() (S03).
func (s *PostgresStore) ExtendSessionLease(ctx context.Context, gatewayID, sessionID, fingerprint string, leaseTTL time.Duration) (ActiveSessionRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	defer tx.Rollback(ctx)
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return ActiveSessionRecord{}, err
	}
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gatewayID); err != nil {
		return ActiveSessionRecord{}, err
	}
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	var credState string
	var notBefore, notAfter time.Time
	err = tx.QueryRow(ctx, `
		SELECT state, not_before, not_after FROM gateway_credentials
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2
		ORDER BY credential_version ASC
		FOR UPDATE
	`, gatewayID, fingerprint).Scan(&credState, &notBefore, &notAfter)
	if err != nil || credState != "active" || ts.Before(notBefore) || !ts.Before(notAfter) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}

	var out ActiveSessionRecord
	err = tx.QueryRow(ctx, `
		UPDATE gateway_active_sessions
		SET lease_until = $4, updated_at = $5
		WHERE gateway_id = $1
		  AND session_id = $2
		  AND cert_fingerprint_sha256 = $3
		  AND lease_until > $5
		RETURNING gateway_id, session_id, cert_fingerprint_sha256, auth_epoch, subprotocol, lease_until, connected_at, updated_at
	`, gatewayID, sessionID, fingerprint, ts.Add(leaseTTL), ts).Scan(
		&out.GatewayID, &out.SessionID, &out.CertFingerprintSHA256, &out.AuthEpoch,
		&out.Subprotocol, &out.LeaseUntil, &out.ConnectedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ActiveSessionRecord{}, err
	}
	return out, nil
}

// GetActiveSession returns the authoritative session row for gatewayID.
func (s *PostgresStore) GetActiveSession(ctx context.Context, gatewayID string) (ActiveSessionRecord, error) {
	var out ActiveSessionRecord
	err := s.pool.QueryRow(ctx, `
		SELECT gateway_id, session_id, cert_fingerprint_sha256, auth_epoch, subprotocol, lease_until, connected_at, updated_at
		FROM gateway_active_sessions
		WHERE gateway_id = $1
	`, gatewayID).Scan(
		&out.GatewayID, &out.SessionID, &out.CertFingerprintSHA256, &out.AuthEpoch,
		&out.Subprotocol, &out.LeaseUntil, &out.ConnectedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActiveSessionRecord{}, ErrNotFound
	}
	return out, err
}

// FenceSession tombstones lease_until ONLY if session_id still matches (disconnect cleanup
// never clobbers a newer session; S04). Never deletes the row (monotonic auth_epoch; P1-3).
func (s *PostgresStore) FenceSession(ctx context.Context, gatewayID, sessionID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gatewayID); err != nil {
		return err
	}
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE gateway_active_sessions
		SET lease_until = '-infinity', updated_at = $3
		WHERE gateway_id = $1 AND session_id = $2
	`, gatewayID, sessionID, ts)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// FenceGatewayCredentialSession fences gateway_active_sessions ONLY when its active
// cert_fingerprint_sha256 matches revokedFingerprint (preserves healthy rotated sessions; P1-3).
func (s *PostgresStore) FenceGatewayCredentialSession(ctx context.Context, gatewayID, revokedFingerprint string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gatewayID); err != nil {
		return err
	}
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	var newEpoch int64
	err = tx.QueryRow(ctx, `
		UPDATE gateway_active_sessions
		SET auth_epoch = auth_epoch + 1, lease_until = '-infinity', updated_at = $3
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2
		RETURNING auth_epoch
	`, gatewayID, revokedFingerprint, ts).Scan(&newEpoch)
	if errors.Is(err, pgx.ErrNoRows) {
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, SessionFenceNotifyChannel, fmt.Sprintf("%s:%d", gatewayID, newEpoch)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
