package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore implements Store using PostgreSQL transactions so state changes
// and gateway_audit_events rows commit or roll back atomically.
type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) (*PostgresStore, error) {
	if pool == nil {
		return nil, errors.New("gateway PostgreSQL pool is required")
	}
	return &PostgresStore{pool: pool}, nil
}

func (s *PostgresStore) GetCredentialByFingerprint(ctx context.Context, fingerprint string) (CredentialRecord, error) {
	var rec CredentialRecord
	err := s.pool.QueryRow(ctx, `
		SELECT gateway_id, tenant_id, site_id, credential_version, cert_fingerprint_sha256,
		       serial_number, san_uri, state, not_before, not_after, revoked_at
		FROM gateway_credentials
		WHERE cert_fingerprint_sha256 = $1
	`, fingerprint).Scan(
		&rec.GatewayID, &rec.TenantID, &rec.SiteID, &rec.CredentialVersion, &rec.CertFingerprintSHA256,
		&rec.SerialNumber, &rec.SANURI, &rec.State, &rec.NotBefore, &rec.NotAfter, &rec.RevokedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return CredentialRecord{}, ErrNotFound
	}
	return rec, err
}

func (s *PostgresStore) IssueCredential(ctx context.Context, rec CredentialRecord, audit AuditEvent) (CredentialRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CredentialRecord{}, err
	}
	defer tx.Rollback(ctx)

	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return CredentialRecord{}, err
	}
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, rec.GatewayID); err != nil {
		return CredentialRecord{}, err
	}
	var maxVer int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(credential_version), 0) FROM gateway_credentials WHERE gateway_id = $1`, rec.GatewayID).Scan(&maxVer); err != nil {
		return CredentialRecord{}, err
	}
	if maxVer > 0 && audit.TenantID != "" {
		var existingTenant string
		if err := tx.QueryRow(ctx, `SELECT tenant_id FROM gateway_credentials WHERE gateway_id = $1 AND credential_version = $2`, rec.GatewayID, maxVer).Scan(&existingTenant); err != nil {
			return CredentialRecord{}, err
		}
		if existingTenant != audit.TenantID {
			return CredentialRecord{}, ErrNotFound
		}
	}
	rec.CredentialVersion = maxVer + 1
	rec.State = "active"
	rec.RevokedAt = nil
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_credentials (
			gateway_id, tenant_id, site_id, credential_version, cert_fingerprint_sha256,
			serial_number, san_uri, state, not_before, not_after
		) VALUES ($1,$2,$3,$4,$5,$6,$7,'active',$8,$9)
	`, rec.GatewayID, rec.TenantID, rec.SiteID, rec.CredentialVersion, rec.CertFingerprintSHA256,
		rec.SerialNumber, rec.SANURI, rec.NotBefore, rec.NotAfter); err != nil {
		if isUniqueViolation(err) {
			return CredentialRecord{}, ErrConflict
		}
		return CredentialRecord{}, err
	}
	audit.OldRevision = maxVer
	audit.NewRevision = rec.CredentialVersion
	if err := insertAudit(ctx, tx, audit); err != nil {
		return CredentialRecord{}, ErrAuditUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return CredentialRecord{}, err
	}
	return rec, nil
}

var _ RevokedFingerprintsRotator = (*PostgresStore)(nil)

func (s *PostgresStore) RotateCredential(ctx context.Context, gatewayID string, expectedVersion int64, next CredentialRecord, revokePrevious bool, audit AuditEvent) (CredentialRecord, error) {
	rec, _, err := s.RotateCredentialWithRevoked(ctx, gatewayID, expectedVersion, next, revokePrevious, audit)
	return rec, err
}

func (s *PostgresStore) RotateCredentialWithRevoked(ctx context.Context, gatewayID string, expectedVersion int64, next CredentialRecord, revokePrevious bool, audit AuditEvent) (CredentialRecord, []string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CredentialRecord{}, nil, err
	}
	defer tx.Rollback(ctx)

	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return CredentialRecord{}, nil, err
	}
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gatewayID); err != nil {
		return CredentialRecord{}, nil, err
	}
	var maxVer int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(credential_version), 0) FROM gateway_credentials WHERE gateway_id = $1`, gatewayID).Scan(&maxVer); err != nil {
		return CredentialRecord{}, nil, err
	}
	if maxVer == 0 {
		return CredentialRecord{}, nil, ErrNotFound
	}
	if maxVer != expectedVersion {
		return CredentialRecord{}, nil, ErrStaleRevision
	}
	var existingTenant, existingSite string
	if err := tx.QueryRow(ctx, `SELECT tenant_id, site_id FROM gateway_credentials WHERE gateway_id = $1 AND credential_version = $2`, gatewayID, maxVer).Scan(&existingTenant, &existingSite); err != nil {
		return CredentialRecord{}, nil, err
	}
	if audit.TenantID != "" && existingTenant != audit.TenantID {
		return CredentialRecord{}, nil, ErrNotFound
	}
	next.TenantID = existingTenant
	next.SiteID = existingSite
	audit.TenantID = existingTenant
	audit.SiteID = existingSite
	var revokedFPs []string
	if revokePrevious {
		// Rank 1: lock all active credentials for this gateway deterministically and capture revoked fingerprints (F04).
		rows, err := tx.Query(ctx, `
			SELECT cert_fingerprint_sha256
			FROM gateway_credentials
			WHERE gateway_id = $1 AND state = 'active'
			ORDER BY credential_version ASC
			FOR UPDATE
		`, gatewayID)
		if err != nil {
			return CredentialRecord{}, nil, err
		}
		for rows.Next() {
			var fp string
			if err := rows.Scan(&fp); err != nil {
				rows.Close()
				return CredentialRecord{}, nil, err
			}
			revokedFPs = append(revokedFPs, fp)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return CredentialRecord{}, nil, err
		}
		// Rank 2: lock tokens deterministically.
		if _, err := tx.Exec(ctx, `
			SELECT token_hash FROM gateway_connection_tokens
			WHERE gateway_id = $1 AND consumed_at IS NULL
			ORDER BY token_hash ASC
			FOR UPDATE
		`, gatewayID); err != nil {
			return CredentialRecord{}, nil, err
		}
		// Rank 3: lock active session if present.
		var activeFP string
		sessErr := tx.QueryRow(ctx, `SELECT cert_fingerprint_sha256 FROM gateway_active_sessions WHERE gateway_id = $1 FOR UPDATE`, gatewayID).Scan(&activeFP)
		if sessErr != nil && !errors.Is(sessErr, pgx.ErrNoRows) {
			return CredentialRecord{}, nil, sessErr
		}
		// Sample decision timestamp AFTER acquiring all locks (F05).
		ts, err := decisionTimestamp(ctx, tx)
		if err != nil {
			return CredentialRecord{}, nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE gateway_credentials SET state = 'revoked', revoked_at = $2, updated_at = $2 WHERE gateway_id = $1 AND state = 'active'`, gatewayID, ts); err != nil {
			return CredentialRecord{}, nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE gateway_connection_tokens SET consumed_at = $2, reserved_at = NULL, reserved_by = NULL WHERE gateway_id = $1 AND consumed_at IS NULL`, gatewayID, ts); err != nil {
			return CredentialRecord{}, nil, err
		}
		// Atomically fence session ONLY if its fingerprint is in revokedFPs (never newly issued cred; F03/F04).
		for _, rfp := range revokedFPs {
			if activeFP == rfp {
				var newEpoch int64
				if err := tx.QueryRow(ctx, `
					UPDATE gateway_active_sessions
					SET auth_epoch = auth_epoch + 1, lease_until = '-infinity', updated_at = $2
					WHERE gateway_id = $1
					RETURNING auth_epoch
				`, gatewayID, ts).Scan(&newEpoch); err != nil {
					return CredentialRecord{}, nil, err
				}
				if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, SessionFenceNotifyChannel, fmt.Sprintf("%s:%d", gatewayID, newEpoch)); err != nil {
					return CredentialRecord{}, nil, err
				}
				break
			}
		}
	}
	next.GatewayID = gatewayID
	next.CredentialVersion = maxVer + 1
	next.State = "active"
	next.RevokedAt = nil
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_credentials (
			gateway_id, tenant_id, site_id, credential_version, cert_fingerprint_sha256,
			serial_number, san_uri, state, not_before, not_after
		) VALUES ($1,$2,$3,$4,$5,$6,$7,'active',$8,$9)
	`, next.GatewayID, next.TenantID, next.SiteID, next.CredentialVersion, next.CertFingerprintSHA256,
		next.SerialNumber, next.SANURI, next.NotBefore, next.NotAfter); err != nil {
		if isUniqueViolation(err) {
			return CredentialRecord{}, nil, ErrConflict
		}
		return CredentialRecord{}, nil, err
	}
	audit.OldRevision = maxVer
	audit.NewRevision = next.CredentialVersion
	if err := insertAudit(ctx, tx, audit); err != nil {
		return CredentialRecord{}, nil, ErrAuditUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return CredentialRecord{}, nil, err
	}
	return next, revokedFPs, nil
}

func (s *PostgresStore) RevokeCredential(ctx context.Context, gatewayID string, expectedVersion int64, fingerprint string, audit AuditEvent) (CredentialRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CredentialRecord{}, err
	}
	defer tx.Rollback(ctx)

	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return CredentialRecord{}, err
	}
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gatewayID); err != nil {
		return CredentialRecord{}, err
	}

	var rec CredentialRecord
	err = tx.QueryRow(ctx, `
		SELECT gateway_id, tenant_id, site_id, credential_version, cert_fingerprint_sha256,
		       serial_number, san_uri, state, not_before, not_after, revoked_at
		FROM gateway_credentials
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2
		FOR UPDATE
	`, gatewayID, fingerprint).Scan(
		&rec.GatewayID, &rec.TenantID, &rec.SiteID, &rec.CredentialVersion, &rec.CertFingerprintSHA256,
		&rec.SerialNumber, &rec.SANURI, &rec.State, &rec.NotBefore, &rec.NotAfter, &rec.RevokedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return CredentialRecord{}, ErrNotFound
	}
	if err != nil {
		return CredentialRecord{}, err
	}
	if audit.TenantID != "" && rec.TenantID != audit.TenantID {
		return CredentialRecord{}, ErrNotFound
	}
	if rec.CredentialVersion != expectedVersion {
		return CredentialRecord{}, ErrStaleRevision
	}
	// Rank 2: lock tokens for this fingerprint deterministically.
	if _, err := tx.Exec(ctx, `
		SELECT token_hash FROM gateway_connection_tokens
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2 AND consumed_at IS NULL
		ORDER BY token_hash ASC
		FOR UPDATE
	`, gatewayID, fingerprint); err != nil {
		return CredentialRecord{}, err
	}
	// Rank 3: lock active session if present.
	var activeFP string
	sessErr := tx.QueryRow(ctx, `SELECT cert_fingerprint_sha256 FROM gateway_active_sessions WHERE gateway_id = $1 FOR UPDATE`, gatewayID).Scan(&activeFP)
	if sessErr != nil && !errors.Is(sessErr, pgx.ErrNoRows) {
		return CredentialRecord{}, sessErr
	}
	// Sample decision timestamp AFTER acquiring all locks (F05).
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return CredentialRecord{}, err
	}
	var revokedAt time.Time
	if err := tx.QueryRow(ctx, `
		UPDATE gateway_credentials SET state = 'revoked', revoked_at = $3, updated_at = $3
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2
		RETURNING revoked_at
	`, gatewayID, fingerprint, ts).Scan(&revokedAt); err != nil {
		return CredentialRecord{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_connection_tokens SET consumed_at = $3, reserved_at = NULL, reserved_by = NULL WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2 AND consumed_at IS NULL`, gatewayID, fingerprint, ts); err != nil {
		return CredentialRecord{}, err
	}
	// Atomically fence session ONLY if its fingerprint matches the revoked credential (F03).
	if sessErr == nil && activeFP == fingerprint {
		var newEpoch int64
		if err := tx.QueryRow(ctx, `
			UPDATE gateway_active_sessions
			SET auth_epoch = auth_epoch + 1, lease_until = '-infinity', updated_at = $2
			WHERE gateway_id = $1
			RETURNING auth_epoch
		`, gatewayID, ts).Scan(&newEpoch); err != nil {
			return CredentialRecord{}, err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, SessionFenceNotifyChannel, fmt.Sprintf("%s:%d", gatewayID, newEpoch)); err != nil {
			return CredentialRecord{}, err
		}
	}
	rec.State = "revoked"
	rec.RevokedAt = &revokedAt
	audit.TenantID = rec.TenantID
	audit.SiteID = rec.SiteID
	audit.GatewayID = rec.GatewayID
	audit.OldRevision = rec.CredentialVersion
	audit.NewRevision = rec.CredentialVersion
	if err := insertAudit(ctx, tx, audit); err != nil {
		return CredentialRecord{}, ErrAuditUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return CredentialRecord{}, err
	}
	return rec, nil
}

func (s *PostgresStore) SaveConnectionToken(ctx context.Context, tok ConnectionTokenRecord) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO gateway_connection_tokens (token_hash, gateway_id, cert_fingerprint_sha256, credential_version, expires_at)
		VALUES ($1,$2,$3,$4,$5)
	`, tok.TokenHash[:], tok.GatewayID, tok.CertFingerprintSHA256, tok.CredentialVersion, tok.ExpiresAt)
	return err
}

func (s *PostgresStore) ConsumeConnectionToken(ctx context.Context, tokenHash [32]byte, gatewayID, fingerprint string, credentialVersion int64, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE gateway_connection_tokens
		SET consumed_at = $5
		WHERE token_hash = $1
		  AND gateway_id = $2
		  AND cert_fingerprint_sha256 = $3
		  AND credential_version = $4
		  AND consumed_at IS NULL
		  AND expires_at > $5
	`, tokenHash[:], gatewayID, fingerprint, credentialVersion, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrUnauthorized
	}
	return nil
}

func (s *PostgresStore) CreateBinding(ctx context.Context, rec BindingRecord, audit AuditEvent) (BindingRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BindingRecord{}, err
	}
	defer tx.Rollback(ctx)
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return BindingRecord{}, err
	}
	// Rank 0: per-gateway advisory lock (F05).
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, rec.GatewayID); err != nil {
		return BindingRecord{}, err
	}
	if audit.TenantID != "" {
		var existingTenant string
		err := tx.QueryRow(ctx, `SELECT tenant_id FROM gateway_credentials WHERE gateway_id = $1 ORDER BY credential_version DESC LIMIT 1`, rec.GatewayID).Scan(&existingTenant)
		if err == nil && existingTenant != audit.TenantID {
			return BindingRecord{}, ErrNotFound
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return BindingRecord{}, err
		}
	}
	profilesJSON, err := json.Marshal(rec.Profiles)
	if err != nil {
		return BindingRecord{}, err
	}
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return BindingRecord{}, err
	}
	rec.BindingRevision = 1
	rec.State = "active"
	if err := tx.QueryRow(ctx, `
		INSERT INTO gateway_bindings (
			binding_id, gateway_id, tenant_id, site_id, local_source_id, child_id,
			binding_revision, state, profiles, operator_confirmation_ref, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,1,'active',$7,$8,$9)
		RETURNING updated_at
	`, rec.BindingID, rec.GatewayID, rec.TenantID, rec.SiteID, rec.LocalSourceID, rec.ChildID,
		profilesJSON, rec.OperatorConfirmationRef, ts).Scan(&rec.UpdatedAt); err != nil {
		if isUniqueViolation(err) {
			return BindingRecord{}, ErrDuplicateBinding
		}
		return BindingRecord{}, err
	}
	audit.OldRevision = 0
	audit.NewRevision = 1
	if err := insertAudit(ctx, tx, audit); err != nil {
		return BindingRecord{}, ErrAuditUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return BindingRecord{}, err
	}
	return rec, nil
}

func (s *PostgresStore) UpdateBinding(ctx context.Context, bindingID string, expectedRevision int64, profiles []ProfileBinding, confirmRef string, audit AuditEvent) (BindingRecord, error) {
	// Resolve immutable gateway_id safely before starting canonical lock transaction (F05).
	var gatewayID string
	err := s.pool.QueryRow(ctx, `SELECT gateway_id FROM gateway_bindings WHERE binding_id = $1`, bindingID).Scan(&gatewayID)
	if errors.Is(err, pgx.ErrNoRows) {
		return BindingRecord{}, ErrNotFound
	}
	if err != nil {
		return BindingRecord{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BindingRecord{}, err
	}
	defer tx.Rollback(ctx)
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return BindingRecord{}, err
	}
	// Rank 0: per-gateway advisory lock (F05).
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gatewayID); err != nil {
		return BindingRecord{}, err
	}
	var rec BindingRecord
	var profilesRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT binding_id, gateway_id, tenant_id, site_id, local_source_id, child_id,
		       binding_revision, state, profiles, operator_confirmation_ref, updated_at
		FROM gateway_bindings WHERE binding_id = $1 AND gateway_id = $2 FOR UPDATE
	`, bindingID, gatewayID).Scan(&rec.BindingID, &rec.GatewayID, &rec.TenantID, &rec.SiteID, &rec.LocalSourceID, &rec.ChildID,
		&rec.BindingRevision, &rec.State, &profilesRaw, &rec.OperatorConfirmationRef, &rec.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return BindingRecord{}, ErrNotFound
	}
	if err != nil {
		return BindingRecord{}, err
	}
	if audit.TenantID != "" && rec.TenantID != audit.TenantID {
		return BindingRecord{}, ErrNotFound
	}
	if rec.State != "active" {
		return BindingRecord{}, ErrConflict
	}
	if rec.BindingRevision != expectedRevision {
		return BindingRecord{}, ErrStaleRevision
	}
	profilesJSON, err := json.Marshal(profiles)
	if err != nil {
		return BindingRecord{}, err
	}
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return BindingRecord{}, err
	}
	oldRev := rec.BindingRevision
	rec.BindingRevision = oldRev + 1
	rec.Profiles = profiles
	rec.OperatorConfirmationRef = confirmRef
	if err := tx.QueryRow(ctx, `
		UPDATE gateway_bindings
		SET binding_revision = $2, profiles = $3, operator_confirmation_ref = $4, updated_at = $5
		WHERE binding_id = $1
		RETURNING updated_at
	`, bindingID, rec.BindingRevision, profilesJSON, confirmRef, ts).Scan(&rec.UpdatedAt); err != nil {
		return BindingRecord{}, err
	}
	audit.TenantID = rec.TenantID
	audit.SiteID = rec.SiteID
	audit.GatewayID = rec.GatewayID
	audit.ChildID = rec.ChildID
	audit.OldRevision = oldRev
	audit.NewRevision = rec.BindingRevision
	if err := insertAudit(ctx, tx, audit); err != nil {
		return BindingRecord{}, ErrAuditUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return BindingRecord{}, err
	}
	return rec, nil
}

func (s *PostgresStore) RevokeBinding(ctx context.Context, bindingID string, expectedRevision int64, reason string, audit AuditEvent) (BindingRecord, error) {
	// Resolve immutable gateway_id safely before starting canonical lock transaction (F05).
	var gatewayID string
	err := s.pool.QueryRow(ctx, `SELECT gateway_id FROM gateway_bindings WHERE binding_id = $1`, bindingID).Scan(&gatewayID)
	if errors.Is(err, pgx.ErrNoRows) {
		return BindingRecord{}, ErrNotFound
	}
	if err != nil {
		return BindingRecord{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BindingRecord{}, err
	}
	defer tx.Rollback(ctx)
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return BindingRecord{}, err
	}
	// Rank 0: per-gateway advisory lock (F05).
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gatewayID); err != nil {
		return BindingRecord{}, err
	}
	var rec BindingRecord
	var profilesRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT binding_id, gateway_id, tenant_id, site_id, local_source_id, child_id,
		       binding_revision, state, profiles, operator_confirmation_ref, updated_at
		FROM gateway_bindings WHERE binding_id = $1 AND gateway_id = $2 FOR UPDATE
	`, bindingID, gatewayID).Scan(&rec.BindingID, &rec.GatewayID, &rec.TenantID, &rec.SiteID, &rec.LocalSourceID, &rec.ChildID,
		&rec.BindingRevision, &rec.State, &profilesRaw, &rec.OperatorConfirmationRef, &rec.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return BindingRecord{}, ErrNotFound
	}
	if err != nil {
		return BindingRecord{}, err
	}
	if audit.TenantID != "" && rec.TenantID != audit.TenantID {
		return BindingRecord{}, ErrNotFound
	}
	if rec.BindingRevision != expectedRevision {
		return BindingRecord{}, ErrStaleRevision
	}
	ts, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return BindingRecord{}, err
	}
	_ = json.Unmarshal(profilesRaw, &rec.Profiles)
	oldRev := rec.BindingRevision
	rec.BindingRevision = oldRev + 1
	rec.State = "revoked"
	if err := tx.QueryRow(ctx, `
		UPDATE gateway_bindings
		SET binding_revision = $2, state = 'revoked', updated_at = $3
		WHERE binding_id = $1
		RETURNING updated_at
	`, bindingID, rec.BindingRevision, ts).Scan(&rec.UpdatedAt); err != nil {
		return BindingRecord{}, err
	}
	audit.TenantID = rec.TenantID
	audit.SiteID = rec.SiteID
	audit.GatewayID = rec.GatewayID
	audit.ChildID = rec.ChildID
	audit.OldRevision = oldRev
	audit.NewRevision = rec.BindingRevision
	audit.ReasonCode = reason
	if err := insertAudit(ctx, tx, audit); err != nil {
		return BindingRecord{}, ErrAuditUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return BindingRecord{}, err
	}
	return rec, nil
}

func (s *PostgresStore) ListActiveBindings(ctx context.Context, gatewayID string) ([]BindingRecord, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT binding_id, gateway_id, tenant_id, site_id, local_source_id, child_id,
		       binding_revision, state, profiles, operator_confirmation_ref, updated_at
		FROM gateway_bindings
		WHERE gateway_id = $1 AND state = 'active'
		ORDER BY child_id
	`, gatewayID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BindingRecord
	for rows.Next() {
		var rec BindingRecord
		var profilesRaw []byte
		if err := rows.Scan(&rec.BindingID, &rec.GatewayID, &rec.TenantID, &rec.SiteID, &rec.LocalSourceID, &rec.ChildID,
			&rec.BindingRevision, &rec.State, &profilesRaw, &rec.OperatorConfirmationRef, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(profilesRaw, &rec.Profiles); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetIdempotency(ctx context.Context, actorID, operation, key string) (IdempotencyRecord, bool, error) {
	var rec IdempotencyRecord
	var hash []byte
	err := s.pool.QueryRow(ctx, `
		SELECT actor_id, operation, idempotency_key, request_hash, status_code, response_body, expires_at
		FROM gateway_idempotency_keys
		WHERE actor_id = $1 AND operation = $2 AND idempotency_key = $3 AND expires_at > now()
	`, actorID, operation, key).Scan(&rec.ActorID, &rec.Operation, &rec.Key, &hash, &rec.StatusCode, &rec.ResponseBody, &rec.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return IdempotencyRecord{}, false, nil
	}
	if err != nil {
		return IdempotencyRecord{}, false, err
	}
	copy(rec.RequestHash[:], hash)
	return rec, true, nil
}

func (s *PostgresStore) PutIdempotency(ctx context.Context, rec IdempotencyRecord) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO gateway_idempotency_keys (actor_id, operation, idempotency_key, request_hash, status_code, response_body, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (actor_id, operation, idempotency_key) DO NOTHING
	`, rec.ActorID, rec.Operation, rec.Key, rec.RequestHash[:], rec.StatusCode, rec.ResponseBody, rec.ExpiresAt)
	return err
}

func insertAudit(ctx context.Context, tx pgx.Tx, ev AuditEvent) error {
	t, err := time.Parse(time.RFC3339Nano, ev.OccurredAt)
	if err != nil {
		return err
	}
	var childID, bindingID, fp, reason *string
	if ev.ChildID != "" {
		childID = &ev.ChildID
	}
	if ev.BindingID != "" {
		bindingID = &ev.BindingID
	}
	if ev.CertFingerprintSHA256 != "" {
		fp = &ev.CertFingerprintSHA256
	}
	if ev.ReasonCode != "" {
		reason = &ev.ReasonCode
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO gateway_audit_events (
			event_id, event_type, occurred_at, actor_id, actor_role, tenant_id, site_id,
			gateway_id, child_id, binding_id, old_revision, new_revision,
			cert_fingerprint_sha256, outcome, reason_code
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
	`, ev.EventID, ev.EventType, t, ev.ActorID, ev.ActorRole, ev.TenantID, ev.SiteID,
		ev.GatewayID, childID, bindingID, ev.OldRevision, ev.NewRevision,
		fp, ev.Outcome, reason)
	return err
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
