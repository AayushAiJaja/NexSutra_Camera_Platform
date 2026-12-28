package gateway

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

var _ InferenceOutboxStore = (*PostgresEventStore)(nil)

// ClaimPendingInference atomically claims PENDING rows (or stale DISPATCHED rows whose
// lease expired) using FOR UPDATE SKIP LOCKED and returns a monotonic ClaimGen fencing token.
// maxAttempts is the single authoritative retry limit shared with FailInferenceJob (R04).
func (s *PostgresEventStore) ClaimPendingInference(ctx context.Context, limit, maxAttempts int) ([]InferenceJob, error) {
	if limit <= 0 {
		limit = 16
	}
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxInferenceAttempts
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return nil, err
	}
	leaseInterval := defaultInferenceClaimLease.String()
	// F04 / R04: Transition stale DISPATCHED rows (and any PENDING rows) that have
	// exhausted maxAttempts to FAILED before claiming eligible rows.
	if _, err := tx.Exec(ctx, `
		UPDATE gateway_inference_outbox
		SET state = 'FAILED', updated_at = clock_timestamp()
		WHERE attempts >= $2
		  AND (state = 'PENDING'
		       OR (state = 'DISPATCHED' AND updated_at <= clock_timestamp() - $1::interval))`,
		leaseInterval, maxAttempts); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		WITH candidate AS (
			SELECT outbox_id
			FROM gateway_inference_outbox
			WHERE (state = 'PENDING' AND attempts < $3)
			   OR (state = 'DISPATCHED' AND updated_at <= clock_timestamp() - $1::interval AND attempts < $3)
			ORDER BY created_at ASC, outbox_id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		UPDATE gateway_inference_outbox o
		SET state = 'DISPATCHED',
		    attempts = o.attempts + 1,
		    updated_at = clock_timestamp()
		FROM candidate c
		WHERE o.outbox_id = c.outbox_id
		RETURNING o.outbox_id, o.event_pk, o.tenant_id, o.attempts, o.expires_at`,
		leaseInterval, limit, maxAttempts,
	)
	if err != nil {
		return nil, err
	}
	var jobs []InferenceJob
	for rows.Next() {
		var j InferenceJob
		if err := rows.Scan(&j.OutboxID, &j.EventPK, &j.TenantID, &j.Attempts, &j.ExpiresAt); err != nil {
			rows.Close()
			return nil, err
		}
		j.ClaimGen = int64(j.Attempts)
		jobs = append(jobs, j)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return jobs, nil
}

// VerifyInferenceAllowed rechecks AVAILABLE, unexpired, active binding, analytics_enabled,
// and matching mask_policy_version under canonical locks before starting inference.
func (s *PostgresEventStore) VerifyInferenceAllowed(ctx context.Context, eventPK int64) (InferenceJobContext, error) {
	var lookupGW, lookupBindingID string
	if err := s.pool.QueryRow(ctx, `SELECT gateway_id, binding_id FROM gateway_motion_events WHERE event_pk = $1`, eventPK).Scan(&lookupGW, &lookupBindingID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return InferenceJobContext{}, newEventErr(http.StatusNotFound, CodeGrantRevoked)
		}
		return InferenceJobContext{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return InferenceJobContext{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return InferenceJobContext{}, err
	}
	// Rank 0
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, lookupGW); err != nil {
		return InferenceJobContext{}, err
	}
	// Ranks 4 & 5
	bState, bTenant, _, _, bRev, bOK, pEnabled, pTenant, pRev, pMaskVer, pOK, err := lockBindingAndPolicyTx(ctx, tx, lookupBindingID, lookupGW)
	if err != nil {
		return InferenceJobContext{}, err
	}
	// Rank 7: Event & Snapshot
	var evTenant, evState, snapState, finalKey string
	var evBindingRev, evMaskVer int64
	var evExp, snapExp time.Time
	var width, height int
	var deletedAt *time.Time
	err = tx.QueryRow(ctx, `
		SELECT e.tenant_id, e.state, e.binding_revision, e.mask_policy_version, e.expires_at,
		       s.state, COALESCE(s.final_key,''), s.expires_at, COALESCE(s.width,0), COALESCE(s.height,0), s.deleted_at
		FROM gateway_motion_events e
		JOIN gateway_snapshot_objects s ON s.event_pk = e.event_pk
		WHERE e.event_pk = $1
		ORDER BY e.event_pk ASC FOR UPDATE`, eventPK).Scan(
		&evTenant, &evState, &evBindingRev, &evMaskVer, &evExp,
		&snapState, &finalKey, &snapExp, &width, &height, &deletedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return InferenceJobContext{}, newEventErr(http.StatusNotFound, CodeGrantRevoked)
		}
		return InferenceJobContext{}, err
	}
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return InferenceJobContext{}, err
	}
	if evState != EventStateAvailable || snapState != EventStateAvailable || deletedAt != nil || finalKey == "" {
		return InferenceJobContext{}, newEventErr(http.StatusConflict, CodeGrantRevoked)
	}
	if !decisionTS.Before(snapExp) || !decisionTS.Before(evExp) {
		return InferenceJobContext{}, newEventErr(http.StatusConflict, CodeGrantExpired)
	}
	if !bOK || bState != "active" || bRev != evBindingRev || bTenant != evTenant {
		return InferenceJobContext{}, newEventErr(http.StatusConflict, CodeStaleBinding)
	}
	if !pOK || !pEnabled || pTenant != evTenant || pRev != evBindingRev {
		return InferenceJobContext{}, newEventErr(http.StatusForbidden, CodeAnalyticsDisabled)
	}
	if pMaskVer != evMaskVer {
		return InferenceJobContext{}, newEventErr(http.StatusConflict, CodeMaskPolicyStale)
	}
	return InferenceJobContext{
		EventPK:   eventPK,
		FinalKey:  finalKey,
		Width:     width,
		Height:    height,
		ExpiresAt: snapExp,
	}, nil
}

// CompleteInferenceJob verifies the caller's ClaimGen fencing token, rechecks all
// authorization/policy/expiry invariants post-lock, persists detections inheriting
// exact parent expires_at, marks outbox COMPLETED, and appends analytics.inference_completed.
func (s *PostgresEventStore) CompleteInferenceJob(ctx context.Context, eventPK, claimGen int64, detections []Detection) error {
	var lookupGW, lookupBindingID string
	if err := s.pool.QueryRow(ctx, `SELECT gateway_id, binding_id FROM gateway_motion_events WHERE event_pk = $1`, eventPK).Scan(&lookupGW, &lookupBindingID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStaleClaim
		}
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return err
	}
	// Rank 0
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, lookupGW); err != nil {
		return err
	}
	// Ranks 4 & 5
	bState, bTenant, _, _, bRev, bOK, pEnabled, pTenant, pRev, pMaskVer, pOK, err := lockBindingAndPolicyTx(ctx, tx, lookupBindingID, lookupGW)
	if err != nil {
		return err
	}
	// Rank 7: Event & Snapshot
	var childID, evTenant, evState, snapState string
	var evBindingRev, evMaskVer int64
	var evExp, snapExp time.Time
	var deletedAt *time.Time
	err = tx.QueryRow(ctx, `
		SELECT e.child_id, e.tenant_id, e.state, e.binding_revision, e.mask_policy_version, e.expires_at,
		       s.state, s.expires_at, s.deleted_at
		FROM gateway_motion_events e
		JOIN gateway_snapshot_objects s ON s.event_pk = e.event_pk
		WHERE e.event_pk = $1
		ORDER BY e.event_pk ASC FOR UPDATE`, eventPK).Scan(
		&childID, &evTenant, &evState, &evBindingRev, &evMaskVer, &evExp,
		&snapState, &snapExp, &deletedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStaleClaim
		}
		return err
	}
	// Rank 10: Outbox row fencing check.
	var obState string
	var obAttempts int
	if err := tx.QueryRow(ctx, `
		SELECT state, attempts FROM gateway_inference_outbox
		WHERE event_pk = $1 ORDER BY outbox_id ASC FOR UPDATE`, eventPK).Scan(&obState, &obAttempts); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStaleClaim
		}
		return err
	}
	if obState != "DISPATCHED" || int64(obAttempts) != claimGen {
		return ErrStaleClaim
	}
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	if evState != EventStateAvailable || snapState != EventStateAvailable || deletedAt != nil {
		return newEventErr(http.StatusConflict, CodeGrantRevoked)
	}
	if !decisionTS.Before(snapExp) || !decisionTS.Before(evExp) {
		return newEventErr(http.StatusConflict, CodeGrantExpired)
	}
	if !bOK || bState != "active" || bRev != evBindingRev || bTenant != evTenant {
		return newEventErr(http.StatusConflict, CodeStaleBinding)
	}
	if !pOK || !pEnabled || pTenant != evTenant || pRev != evBindingRev {
		return newEventErr(http.StatusForbidden, CodeAnalyticsDisabled)
	}
	if pMaskVer != evMaskVer {
		return newEventErr(http.StatusConflict, CodeMaskPolicyStale)
	}
	// Replace detections idempotently, inheriting exact parent snapExp.
	if _, err := tx.Exec(ctx, `DELETE FROM gateway_event_detections WHERE event_pk = $1`, eventPK); err != nil {
		return err
	}
	for _, d := range detections {
		if _, err := tx.Exec(ctx, `
			INSERT INTO gateway_event_detections (
				event_pk, label, confidence, bbox_x, bbox_y, bbox_w, bbox_h,
				reference_width, reference_height, coordinate_space, expires_at, created_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			eventPK, d.Label, d.Confidence, d.BBox.X, d.BBox.Y, d.BBox.W, d.BBox.H,
			d.ReferenceWidth, d.ReferenceHeight, d.CoordinateSpace, snapExp, decisionTS,
		); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_inference_outbox SET state = 'COMPLETED', updated_at = $1 WHERE event_pk = $2`, decisionTS, eventPK); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_analytics_audit_events (
			event_type, gateway_id, child_id, tenant_id, event_pk,
			binding_revision, mask_policy_version, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		AuditAnalyticsInferenceCompleted, lookupGW, childID, evTenant, eventPK,
		evBindingRev, evMaskVer, decisionTS,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresEventStore) CancelInferenceJob(ctx context.Context, eventPK, claimGen int64, reasonCode string) error {
	var lookupGW string
	if err := s.pool.QueryRow(ctx, `SELECT gateway_id FROM gateway_motion_events WHERE event_pk = $1`, eventPK).Scan(&lookupGW); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStaleClaim
		}
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, lookupGW); err != nil {
		return err
	}
	var childID, tenantID string
	var bindingRev, maskVer int64
	if err := tx.QueryRow(ctx, `
		SELECT child_id, tenant_id, binding_revision, mask_policy_version
		FROM gateway_motion_events WHERE event_pk = $1 ORDER BY event_pk ASC FOR UPDATE`, eventPK).Scan(&childID, &tenantID, &bindingRev, &maskVer); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStaleClaim
		}
		return err
	}
	var obState string
	var obAttempts int
	if err := tx.QueryRow(ctx, `
		SELECT state, attempts FROM gateway_inference_outbox
		WHERE event_pk = $1 ORDER BY outbox_id ASC FOR UPDATE`, eventPK).Scan(&obState, &obAttempts); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStaleClaim
		}
		return err
	}
	if obState != "DISPATCHED" || int64(obAttempts) != claimGen {
		return ErrStaleClaim
	}
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	newState := "CANCELLED_REVOKED"
	if reasonCode == CodeGrantExpired {
		newState = "EXPIRED"
	}
	if _, err := tx.Exec(ctx, `DELETE FROM gateway_event_detections WHERE event_pk = $1`, eventPK); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_inference_outbox SET state = $1, updated_at = $2 WHERE event_pk = $3`, newState, decisionTS, eventPK); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_analytics_audit_events (
			event_type, gateway_id, child_id, tenant_id, event_pk,
			binding_revision, mask_policy_version, reason_code, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		AuditAnalyticsInferenceCancelled, lookupGW, childID, tenantID, eventPK,
		bindingRev, maskVer, reasonCode, decisionTS,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresEventStore) FailInferenceJob(ctx context.Context, eventPK, claimGen int64, maxAttempts int) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return err
	}
	var obState string
	var obAttempts int
	if err := tx.QueryRow(ctx, `
		SELECT state, attempts FROM gateway_inference_outbox
		WHERE event_pk = $1 ORDER BY outbox_id ASC FOR UPDATE`, eventPK).Scan(&obState, &obAttempts); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStaleClaim
		}
		return err
	}
	if obState != "DISPATCHED" || int64(obAttempts) != claimGen {
		return ErrStaleClaim
	}
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	newState := "PENDING"
	if obAttempts >= maxAttempts {
		newState = "FAILED"
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_inference_outbox SET state = $1, updated_at = $2 WHERE event_pk = $3`, newState, decisionTS, eventPK); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// GetEventDetections delegates directly to GetSubscriberEvent so entitlement,
// availability, expiry, and outbox-state filtering exist in exactly one query (F03).
func (s *PostgresEventStore) GetEventDetections(ctx context.Context, tenantID, subscriberID, childID, eventID string) ([]Detection, error) {
	ev, err := s.GetSubscriberEvent(ctx, tenantID, subscriberID, childID, eventID)
	if err != nil {
		return nil, err
	}
	return ev.Detections, nil
}
