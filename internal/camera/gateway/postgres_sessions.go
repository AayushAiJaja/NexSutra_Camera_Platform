package gateway

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// DefaultTokenReservationTTL bounds how long a pre-upgrade token reservation lasts (S04/F06).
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

// scanLeaseTimestamptz converts PostgreSQL TIMESTAMPTZ (including '-infinity' tombstones)
// cleanly without pgx overflow/ambiguity (F07).
func scanLeaseTimestamptz(ts pgtype.Timestamptz) (time.Time, bool) {
	if !ts.Valid || ts.InfinityModifier == pgtype.NegativeInfinity {
		return time.Time{}, true
	}
	return ts.Time.UTC(), false
}

var _ SessionRegistry = (*PostgresStore)(nil)
var _ AuthoritativeSessionValidator = (*PostgresStore)(nil)

// ReserveConnectionToken locks Rank 0 -> 1 -> 2, samples post-lock clock_timestamp() (F05),
// validates the credential & token, and places a short-lived reservation WITHOUT touching
// gateway_active_sessions (safe 2-step WS upgrade; S04/F06).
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
	// Rank 0: per-gateway advisory lock.
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gatewayID); err != nil {
		return err
	}
	// Rank 1: credential row lock.
	var credState string
	var notBefore, notAfter time.Time
	err = tx.QueryRow(ctx, `
		SELECT state, not_before, not_after
		FROM gateway_credentials
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2 AND credential_version = $3
		ORDER BY credential_version ASC
		FOR UPDATE
	`, gatewayID, fingerprint, credVer).Scan(&credState, &notBefore, &notAfter)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnauthorized
	}
	if err != nil {
		return err
	}
	// Rank 2: connection token row lock (ordered by token_hash).
	var tokConsumed *time.Time
	var tokExpires time.Time
	var tokReservedAt *time.Time
	err = tx.QueryRow(ctx, `
		SELECT consumed_at, expires_at, reserved_at
		FROM gateway_connection_tokens
		WHERE token_hash = $1
		  AND gateway_id = $2
		  AND cert_fingerprint_sha256 = $3
		  AND credential_version = $4
		ORDER BY token_hash ASC
		FOR UPDATE
	`, tokenHash[:], gatewayID, fingerprint, credVer).Scan(&tokConsumed, &tokExpires, &tokReservedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnauthorized
	}
	if err != nil {
		return err
	}

	// Sample decision timestamp AFTER acquiring ALL required locks (F05).
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	if credState != "active" || ts.Before(notBefore) || !ts.Before(notAfter) {
		return ErrUnauthorized
	}
	if tokConsumed != nil || !ts.Before(tokExpires) {
		return ErrUnauthorized
	}
	if tokReservedAt != nil && tokReservedAt.After(ts.Add(-ttl)) {
		return ErrUnauthorized
	}

	if _, err := tx.Exec(ctx, `
		UPDATE gateway_connection_tokens
		SET reserved_at = $2, reserved_by = $3
		WHERE token_hash = $1
	`, tokenHash[:], ts, reservedBy); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReleaseConnectionTokenReservation clears a reservation within bounded timeouts if
// websocket.Accept fails or activation aborts (S04/F05/F06).
func (s *PostgresStore) ReleaseConnectionTokenReservation(ctx context.Context, tokenHash [32]byte, reservedBy string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE gateway_connection_tokens
		SET reserved_at = NULL, reserved_by = NULL
		WHERE token_hash = $1 AND reserved_by = $2 AND consumed_at IS NULL
	`, tokenHash[:], reservedBy)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ActivateSession runs ONLY after websocket.Accept succeeds (S04). Locks Rank 0 -> 1 -> 2 -> 3,
// samples post-lock clock_timestamp() (F05), verifies reservation ownership AND expiry (F06),
// atomically consumes token, upserts gateway_active_sessions bumping monotonic auth_epoch,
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
	// Rank 0
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, rec.GatewayID); err != nil {
		return ActiveSessionRecord{}, err
	}
	// Rank 1
	var credState string
	var notBefore, notAfter time.Time
	err = tx.QueryRow(ctx, `
		SELECT state, not_before, not_after
		FROM gateway_credentials
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2
		ORDER BY credential_version ASC
		FOR UPDATE
	`, rec.GatewayID, rec.CertFingerprintSHA256).Scan(&credState, &notBefore, &notAfter)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	// Rank 2
	var tokConsumed *time.Time
	var tokExpires time.Time
	var tokReservedAt *time.Time
	var tokReservedBy *string
	err = tx.QueryRow(ctx, `
		SELECT consumed_at, expires_at, reserved_at, reserved_by
		FROM gateway_connection_tokens
		WHERE token_hash = $1
		  AND gateway_id = $2
		  AND cert_fingerprint_sha256 = $3
		ORDER BY token_hash ASC
		FOR UPDATE
	`, tokenHash[:], rec.GatewayID, rec.CertFingerprintSHA256).Scan(&tokConsumed, &tokExpires, &tokReservedAt, &tokReservedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	// Rank 3 (lock existing row if present)
	var prevEpoch int64
	err = tx.QueryRow(ctx, `
		SELECT auth_epoch FROM gateway_active_sessions WHERE gateway_id = $1 FOR UPDATE
	`, rec.GatewayID).Scan(&prevEpoch)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ActiveSessionRecord{}, err
	}

	// Sample decision timestamp AFTER acquiring ALL required locks (F05).
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	if credState != "active" || ts.Before(notBefore) || !ts.Before(notAfter) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	if tokConsumed != nil || !ts.Before(tokExpires) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	// Enforce reservation ownership AND lifetime (F06).
	if tokReservedBy == nil || *tokReservedBy != rec.SessionID || tokReservedAt == nil || !tokReservedAt.After(ts.Add(-DefaultTokenReservationTTL)) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}

	if _, err := tx.Exec(ctx, `
		UPDATE gateway_connection_tokens
		SET consumed_at = $2, reserved_at = NULL, reserved_by = NULL
		WHERE token_hash = $1
	`, tokenHash[:], ts); err != nil {
		return ActiveSessionRecord{}, err
	}

	subproto := rec.Subprotocol
	if subproto == "" {
		subproto = Subprotocol
	}
	leaseUntil := ts.Add(leaseTTL)
	var out ActiveSessionRecord
	var leaseTS pgtype.Timestamptz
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
		&out.Subprotocol, &leaseTS, &out.ConnectedAt, &out.UpdatedAt,
	)
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	out.LeaseUntil, out.Tombstoned = scanLeaseTimestamptz(leaseTS)

	payload := fmt.Sprintf("%s:%d", out.GatewayID, out.AuthEpoch)
	if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, SessionFenceNotifyChannel, payload); err != nil {
		return ActiveSessionRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ActiveSessionRecord{}, err
	}
	return out, nil
}

// ExtendSessionLease locks Rank 0 -> 1 -> 3, samples post-lock clock_timestamp() (F05),
// validates active credential validity window AND unexpired session lease (F01/F07).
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
	var credState string
	var notBefore, notAfter time.Time
	err = tx.QueryRow(ctx, `
		SELECT state, not_before, not_after
		FROM gateway_credentials
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2
		ORDER BY credential_version ASC
		FOR UPDATE
	`, gatewayID, fingerprint).Scan(&credState, &notBefore, &notAfter)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	var curSessionID, curFP string
	var curLease pgtype.Timestamptz
	err = tx.QueryRow(ctx, `
		SELECT session_id, cert_fingerprint_sha256, lease_until
		FROM gateway_active_sessions
		WHERE gateway_id = $1
		FOR UPDATE
	`, gatewayID).Scan(&curSessionID, &curFP, &curLease)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	if err != nil {
		return ActiveSessionRecord{}, err
	}

	// Sample decision timestamp AFTER acquiring ALL required locks (F05).
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	if credState != "active" || ts.Before(notBefore) || !ts.Before(notAfter) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	leaseTime, tombstoned := scanLeaseTimestamptz(curLease)
	if tombstoned || curSessionID != sessionID || curFP != fingerprint || !ts.Before(leaseTime) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}

	var out ActiveSessionRecord
	var outLease pgtype.Timestamptz
	err = tx.QueryRow(ctx, `
		UPDATE gateway_active_sessions
		SET lease_until = $2, updated_at = $3
		WHERE gateway_id = $1
		RETURNING gateway_id, session_id, cert_fingerprint_sha256, auth_epoch, subprotocol, lease_until, connected_at, updated_at
	`, gatewayID, ts.Add(leaseTTL), ts).Scan(
		&out.GatewayID, &out.SessionID, &out.CertFingerprintSHA256, &out.AuthEpoch,
		&out.Subprotocol, &outLease, &out.ConnectedAt, &out.UpdatedAt,
	)
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	out.LeaseUntil, out.Tombstoned = scanLeaseTimestamptz(outLease)
	if err := tx.Commit(ctx); err != nil {
		return ActiveSessionRecord{}, err
	}
	return out, nil
}

// ValidateSession locks Rank 0 -> 1 -> 3, samples post-lock clock_timestamp(),
// and validates BOTH credential validity (state, not_before, not_after) AND
// session authority (session_id, cert_fingerprint, auth_epoch, not tombstoned,
// unexpired lease) WITHOUT extending the session lease (F01).
func (s *PostgresStore) ValidateSession(ctx context.Context, gatewayID, sessionID, fingerprint string, authEpoch int64) (ActiveSessionRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	defer tx.Rollback(ctx)
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return ActiveSessionRecord{}, err
	}
	// Rank 0: per-gateway advisory lock.
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gatewayID); err != nil {
		return ActiveSessionRecord{}, err
	}
	// Rank 1: credential row lock.
	var credState string
	var notBefore, notAfter time.Time
	err = tx.QueryRow(ctx, `
		SELECT state, not_before, not_after
		FROM gateway_credentials
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2
		ORDER BY credential_version ASC
		FOR UPDATE
	`, gatewayID, fingerprint).Scan(&credState, &notBefore, &notAfter)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	// Rank 3: active session row lock.
	var out ActiveSessionRecord
	var curLease pgtype.Timestamptz
	err = tx.QueryRow(ctx, `
		SELECT gateway_id, session_id, cert_fingerprint_sha256, auth_epoch, subprotocol, lease_until, connected_at, updated_at
		FROM gateway_active_sessions
		WHERE gateway_id = $1
		FOR UPDATE
	`, gatewayID).Scan(
		&out.GatewayID, &out.SessionID, &out.CertFingerprintSHA256, &out.AuthEpoch,
		&out.Subprotocol, &curLease, &out.ConnectedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	// Sample authoritative decision timestamp AFTER acquiring ALL required locks (F01/F05).
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	if credState != "active" || ts.Before(notBefore) || !ts.Before(notAfter) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	out.LeaseUntil, out.Tombstoned = scanLeaseTimestamptz(curLease)
	if out.Tombstoned || out.SessionID != sessionID || out.AuthEpoch != authEpoch ||
		out.CertFingerprintSHA256 != fingerprint || !ts.Before(out.LeaseUntil) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	return out, nil
}

// GetActiveSession returns the authoritative session row for gatewayID (handling '-infinity'; F07).
func (s *PostgresStore) GetActiveSession(ctx context.Context, gatewayID string) (ActiveSessionRecord, error) {
	var out ActiveSessionRecord
	var leaseTS pgtype.Timestamptz
	err := s.pool.QueryRow(ctx, `
		SELECT gateway_id, session_id, cert_fingerprint_sha256, auth_epoch, subprotocol, lease_until, connected_at, updated_at
		FROM gateway_active_sessions
		WHERE gateway_id = $1
	`, gatewayID).Scan(
		&out.GatewayID, &out.SessionID, &out.CertFingerprintSHA256, &out.AuthEpoch,
		&out.Subprotocol, &leaseTS, &out.ConnectedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActiveSessionRecord{}, ErrNotFound
	}
	if err != nil {
		return ActiveSessionRecord{}, err
	}
	out.LeaseUntil, out.Tombstoned = scanLeaseTimestamptz(leaseTS)
	return out, nil
}

// FenceSession tombstones lease_until ONLY if session_id still matches (disconnect cleanup
// never clobbers a newer session; S04). Never deletes row (monotonic auth_epoch).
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
	var curSessionID string
	err = tx.QueryRow(ctx, `SELECT session_id FROM gateway_active_sessions WHERE gateway_id = $1 FOR UPDATE`, gatewayID).Scan(&curSessionID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && curSessionID != sessionID) {
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE gateway_active_sessions
		SET lease_until = '-infinity', updated_at = $2
		WHERE gateway_id = $1
	`, gatewayID, ts); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// FenceGatewayCredentialSession fences gateway_active_sessions ONLY when its active
// cert_fingerprint_sha256 matches revokedFingerprint.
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
	var curFP string
	err = tx.QueryRow(ctx, `SELECT cert_fingerprint_sha256 FROM gateway_active_sessions WHERE gateway_id = $1 FOR UPDATE`, gatewayID).Scan(&curFP)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && curFP != revokedFingerprint) {
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	var newEpoch int64
	if err := tx.QueryRow(ctx, `
		UPDATE gateway_active_sessions
		SET auth_epoch = auth_epoch + 1, lease_until = '-infinity', updated_at = $2
		WHERE gateway_id = $1
		RETURNING auth_epoch
	`, gatewayID, ts).Scan(&newEpoch); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, SessionFenceNotifyChannel, fmt.Sprintf("%s:%d", gatewayID, newEpoch)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// StartSessionFenceListener subscribes to PostgreSQL LISTEN gateway_session_fence
// and invokes onFence(gatewayID, authEpoch) on every cross-pod fence notification (F01).
// Automatically reconnects with bounded backoff until ctx is cancelled.
func (s *PostgresStore) StartSessionFenceListener(ctx context.Context, onFence func(gatewayID string, authEpoch int64)) {
	_ = s.StartSessionFenceListenerWithReconnect(ctx, onFence, nil)
}

// StartSessionFenceListenerWithReconnect subscribes to LISTEN gateway_session_fence,
// invokes onFence for every fence notification, invokes onReconnect after establishing
// (or re-establishing) the subscription so callers can reconcile missed notifications,
// and closes the returned channel once the listener has released its connection and exited (F01).
func (s *PostgresStore) StartSessionFenceListenerWithReconnect(ctx context.Context, onFence func(gatewayID string, authEpoch int64), onReconnect func()) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		waitBackoff := func(backoff time.Duration) (time.Duration, bool) {
			timer := time.NewTimer(backoff)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return backoff, false
			case <-timer.C:
				if backoff < 2*time.Second {
					backoff *= 2
					if backoff > 2*time.Second {
						backoff = 2 * time.Second
					}
				}
				return backoff, true
			}
		}
		backoff := 100 * time.Millisecond
		for {
			if ctx.Err() != nil {
				return
			}
			conn, err := s.pool.Acquire(ctx)
			if err != nil {
				var ok bool
				if backoff, ok = waitBackoff(backoff); !ok {
					return
				}
				continue
			}
			_, err = conn.Exec(ctx, `LISTEN `+SessionFenceNotifyChannel)
			if err != nil {
				conn.Release()
				var ok bool
				if backoff, ok = waitBackoff(backoff); !ok {
					return
				}
				continue
			}
			backoff = 100 * time.Millisecond
			if onReconnect != nil {
				onReconnect()
			}
			for {
				n, err := conn.Conn().WaitForNotification(ctx)
				if err != nil {
					break
				}
				if gwID, epoch, ok := parseFencePayload(n.Payload); ok && onFence != nil {
					onFence(gwID, epoch)
				}
			}
			unlistenCtx, unlistenCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = conn.Exec(unlistenCtx, `UNLISTEN `+SessionFenceNotifyChannel)
			unlistenCancel()
			conn.Release()
			if ctx.Err() != nil {
				return
			}
			var ok bool
			if backoff, ok = waitBackoff(backoff); !ok {
				return
			}
		}
	}()
	return done
}

func parseFencePayload(payload string) (string, int64, bool) {
	idx := strings.LastIndexByte(payload, ':')
	if idx <= 0 || idx >= len(payload)-1 {
		return "", 0, false
	}
	epoch, err := strconv.ParseInt(payload[idx+1:], 10, 64)
	if err != nil || epoch < 1 {
		return "", 0, false
	}
	return payload[:idx], epoch, true
}
