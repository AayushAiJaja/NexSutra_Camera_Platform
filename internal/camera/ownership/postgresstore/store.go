// Package postgresstore persists camera claim proofs and ownership in
// PostgreSQL. It never reads or returns plaintext claim secrets.
package postgresstore

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"time"

	"isp_management_abstraction/internal/camera/ownership"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrCameraNotProvisioned = errors.New("camera device is not provisioned")
	ErrCameraNotEligible    = errors.New("camera device credential is revoked or expired")
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("camera ownership PostgreSQL pool is required")
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Provision(ctx context.Context, request ownership.Provisioning) error {
	if request.CameraID == "" || request.TenantID == "" || request.ActorID == "" || request.ReasonCode == "" || request.CorrelationID == "" {
		return errors.New("camera ownership provisioning tenant and metadata are required")
	}
	at := request.OccurredAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var deviceID string
	var credentialExpiresAt, credentialRevokedAt *time.Time
	err = tx.QueryRow(ctx, `SELECT device_id,expires_at,revoked_at FROM camera_device_credentials WHERE camera_id=$1 FOR UPDATE`, request.CameraID).Scan(&deviceID, &credentialExpiresAt, &credentialRevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrCameraNotProvisioned
	}
	if err != nil {
		return err
	}
	if credentialRevokedAt != nil || (credentialExpiresAt != nil && !credentialExpiresAt.After(at)) {
		return ErrCameraNotEligible
	}
	var state ownership.State
	err = tx.QueryRow(ctx, `SELECT state FROM camera_ownership WHERE camera_id=$1 FOR UPDATE`, request.CameraID).Scan(&state)
	action := "PROVISIONED"
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		_, err = tx.Exec(ctx, `INSERT INTO camera_ownership(camera_id,state,claim_secret_hash,eligible_tenant_id) VALUES($1,'ELIGIBLE',$2,$3)`, request.CameraID, request.ClaimSecretHash[:], request.TenantID)
		if err != nil {
			return translateConstraintError(err)
		}
	case err != nil:
		return err
	case state == ownership.StateClaimed:
		return ownership.ErrOwnershipConflict
	case state == ownership.StateEligible || state == ownership.StateRevoked:
		if state == ownership.StateRevoked {
			action = "REARMED"
		}
		_, err = tx.Exec(ctx, `UPDATE camera_ownership SET state='ELIGIBLE',claim_secret_hash=$2,eligible_tenant_id=$3,tenant_id=NULL,subscriber_id=NULL,claimed_at=NULL,revoked_at=NULL,updated_at=$4 WHERE camera_id=$1`, request.CameraID, request.ClaimSecretHash[:], request.TenantID, at)
		if err != nil {
			return translateConstraintError(err)
		}
	default:
		return errors.New("stored camera ownership state is invalid")
	}
	if err := insertEvent(ctx, tx, request.CameraID, action, request.ActorID, request.TenantID, "", request.ReasonCode, request.CorrelationID, at); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return translateConstraintError(err)
	}
	return nil
}

func (s *Store) Claim(ctx context.Context, cameraID string, secret []byte, tenantID, subscriberID, actorID, correlationID string) (ownership.Owner, error) {
	if len(secret) != 32 || cameraID == "" || tenantID == "" || subscriberID == "" || actorID == "" || correlationID == "" {
		return ownership.Owner{}, ownership.ErrClaimUnavailable
	}
	digest := sha256.Sum256(secret)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ownership.Owner{}, err
	}
	defer tx.Rollback(ctx)
	// Lock the device credential before the ownership row, matching Provision's
	// lock order. Revocation cannot race through a claim that observed an active
	// device credential; an already revoked or expired device is ineligible.
	var credentialExpiresAt, credentialRevokedAt *time.Time
	err = tx.QueryRow(ctx, `SELECT expires_at,revoked_at FROM camera_device_credentials WHERE camera_id=$1 FOR SHARE`, cameraID).Scan(&credentialExpiresAt, &credentialRevokedAt)
	if errors.Is(err, pgx.ErrNoRows) || credentialRevokedAt != nil || (credentialExpiresAt != nil && !credentialExpiresAt.After(time.Now().UTC())) {
		return ownership.Owner{}, ownership.ErrClaimUnavailable
	}
	if err != nil {
		return ownership.Owner{}, err
	}
	var state ownership.State
	var storedDigest []byte
	var eligibleTenantID *string
	err = tx.QueryRow(ctx, `SELECT state,claim_secret_hash,eligible_tenant_id FROM camera_ownership WHERE camera_id=$1 FOR UPDATE`, cameraID).Scan(&state, &storedDigest, &eligibleTenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ownership.Owner{}, ownership.ErrClaimUnavailable
	}
	if err != nil {
		return ownership.Owner{}, err
	}
	if state != ownership.StateEligible || eligibleTenantID == nil || *eligibleTenantID != tenantID || len(storedDigest) != len(digest) || subtle.ConstantTimeCompare(storedDigest, digest[:]) != 1 {
		return ownership.Owner{}, ownership.ErrClaimUnavailable
	}
	now := time.Now().UTC()
	var owner ownership.Owner
	err = tx.QueryRow(ctx, `UPDATE camera_ownership SET state='CLAIMED',claim_secret_hash=NULL,eligible_tenant_id=NULL,tenant_id=$2,subscriber_id=$3,claimed_at=$4,updated_at=$4 WHERE camera_id=$1 AND state='ELIGIBLE' AND eligible_tenant_id=$2 RETURNING camera_id,tenant_id,subscriber_id,claimed_at`, cameraID, tenantID, subscriberID, now).Scan(&owner.CameraID, &owner.TenantID, &owner.SubscriberID, &owner.ClaimedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ownership.Owner{}, ownership.ErrClaimUnavailable
		}
		return ownership.Owner{}, err
	}
	if err := insertEvent(ctx, tx, cameraID, "CLAIMED", actorID, tenantID, subscriberID, "SUBSCRIBER_CLAIM", correlationID, now); err != nil {
		return ownership.Owner{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ownership.Owner{}, err
	}
	return owner, nil
}

func (s *Store) Get(ctx context.Context, cameraID string) (ownership.Record, bool, error) {
	var record ownership.Record
	var tenantID, subscriberID *string
	var claimedAt, revokedAt *time.Time
	err := s.pool.QueryRow(ctx, `SELECT camera_id,state,tenant_id,subscriber_id,claimed_at,revoked_at,created_at,updated_at FROM camera_ownership WHERE camera_id=$1`, cameraID).Scan(&record.CameraID, &record.State, &tenantID, &subscriberID, &claimedAt, &revokedAt, &record.CreatedAt, &record.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ownership.Record{}, false, nil
	}
	if err != nil {
		return ownership.Record{}, false, err
	}
	if tenantID != nil && subscriberID != nil && claimedAt != nil {
		record.Owner = &ownership.Owner{CameraID: record.CameraID, TenantID: *tenantID, SubscriberID: *subscriberID, ClaimedAt: *claimedAt}
	}
	if revokedAt != nil {
		value := *revokedAt
		record.RevokedAt = &value
	}
	return record, true, nil
}

func (s *Store) ListOwned(ctx context.Context, tenantID, subscriberID string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT camera_id FROM camera_ownership WHERE state='CLAIMED' AND tenant_id=$1 AND subscriber_id=$2 ORDER BY camera_id`, tenantID, subscriberID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cameraIDs []string
	for rows.Next() {
		var cameraID string
		if err := rows.Scan(&cameraID); err != nil {
			return nil, err
		}
		cameraIDs = append(cameraIDs, cameraID)
	}
	return cameraIDs, rows.Err()
}

func (s *Store) AllowsCamera(ctx context.Context, tenantID, subscriberID, cameraID string) (bool, error) {
	var allowed bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM camera_ownership WHERE camera_id=$1 AND state='CLAIMED' AND tenant_id=$2 AND subscriber_id=$3)`, cameraID, tenantID, subscriberID).Scan(&allowed)
	return allowed, err
}

func (s *Store) Revoke(ctx context.Context, cameraID, tenantID, subscriberID, actorID, reasonCode, correlationID string) error {
	if cameraID == "" || tenantID == "" || subscriberID == "" || actorID == "" || reasonCode == "" || correlationID == "" {
		return ownership.ErrNotOwned
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	now := time.Now().UTC()
	tag, err := tx.Exec(ctx, `UPDATE camera_ownership SET state='REVOKED',claim_secret_hash=NULL,tenant_id=NULL,subscriber_id=NULL,claimed_at=NULL,revoked_at=$4,updated_at=$4 WHERE camera_id=$1 AND state='CLAIMED' AND tenant_id=$2 AND subscriber_id=$3`, cameraID, tenantID, subscriberID, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ownership.ErrNotOwned
	}
	if err := insertEvent(ctx, tx, cameraID, "REVOKED", actorID, tenantID, subscriberID, reasonCode, correlationID, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func insertEvent(ctx context.Context, tx pgx.Tx, cameraID, action, actorID, tenantID, subscriberID, reasonCode, correlationID string, occurredAt time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO camera_ownership_events(camera_id,action,actor_id,tenant_id,subscriber_id,reason_code,correlation_id,occurred_at) VALUES($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6,$7,$8)`, cameraID, action, actorID, tenantID, subscriberID, reasonCode, correlationID, occurredAt)
	return err
}

func translateConstraintError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return ownership.ErrOwnershipConflict
		case "23503":
			return ErrCameraNotProvisioned
		}
	}
	return err
}

// Keep compile-time confirmation that the persistent implementation satisfies
// the transport-independent ownership contract.
var _ ownership.Store = (*Store)(nil)
