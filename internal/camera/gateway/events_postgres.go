package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresEventStore implements EventStore against migrations/007_gateway_events.sql
// following the canonical lock ordering (Ranks 0–10) and post-lock clock_timestamp()
// linearization defined in NEX-LG-PHASE2-SECURITY-PROTOCOL-CONTRACT.md §2.
type PostgresEventStore struct {
	pool                   *pgxpool.Pool
	grantTTL               time.Duration
	retentionTTL           time.Duration
	maxInferenceAttempts   int
}

var _ EventStore = (*PostgresEventStore)(nil)

func NewPostgresEventStore(pool *pgxpool.Pool) *PostgresEventStore {
	return &PostgresEventStore{
		pool:                 pool,
		grantTTL:             DefaultUploadGrantTTL,
		retentionTTL:         DefaultEventRetentionTTL,
		maxInferenceAttempts: defaultMaxInferenceAttempts,
	}
}

func (s *PostgresEventStore) GetAnalyticsPolicy(ctx context.Context, bindingID string) (AnalyticsPolicyRecord, error) {
	var p AnalyticsPolicyRecord
	var maskRaw, exclRaw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT binding_id, gateway_id, child_id, tenant_id, binding_revision,
		       analytics_enabled, mask_policy_version, mask_regions_json, exclusion_json,
		       cooldown_seconds, updated_at
		FROM gateway_analytics_policies
		WHERE binding_id = $1`, bindingID).Scan(
		&p.BindingID, &p.GatewayID, &p.ChildID, &p.TenantID, &p.BindingRevision,
		&p.AnalyticsEnabled, &p.MaskPolicyVersion, &maskRaw, &exclRaw,
		&p.CooldownSeconds, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AnalyticsPolicyRecord{}, ErrNotFound
		}
		return AnalyticsPolicyRecord{}, err
	}
	_ = json.Unmarshal(maskRaw, &p.MaskRegions)
	_ = json.Unmarshal(exclRaw, &p.ExclusionRegions)
	return p, nil
}

// lockCredAndSession acquires Ranks 1 & 3 FOR UPDATE and returns the locked values
// WITHOUT sampling time yet (caller samples decisionTS after ALL row locks are held; R2/S03).
type lockedCredSession struct {
	credFound  bool
	credState  string
	notBefore  time.Time
	notAfter   time.Time
	sessFound  bool
	sessID     string
	sessFP     string
	sessEpoch  int64
	leaseUntil time.Time
	tombstoned bool
}

func lockCredAndSessionTx(ctx context.Context, tx pgx.Tx, gwID, fp string) (lockedCredSession, error) {
	var l lockedCredSession
	// Rank 1: gateway_credentials ORDER BY credential_version ASC
	err := tx.QueryRow(ctx, `
		SELECT state, not_before, not_after
		FROM gateway_credentials
		WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2
		ORDER BY credential_version ASC
		LIMIT 1 FOR UPDATE`, gwID, fp).Scan(&l.credState, &l.notBefore, &l.notAfter)
	if err == nil {
		l.credFound = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return l, err
	}
	// Rank 3: gateway_active_sessions
	var leasePG pgtype.Timestamptz
	err = tx.QueryRow(ctx, `
		SELECT session_id, cert_fingerprint_sha256, auth_epoch, lease_until
		FROM gateway_active_sessions
		WHERE gateway_id = $1 FOR UPDATE`, gwID).Scan(&l.sessID, &l.sessFP, &l.sessEpoch, &leasePG)
	if err == nil {
		l.sessFound = true
		l.leaseUntil, l.tombstoned = scanLeaseTimestamptz(leasePG)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return l, err
	}
	return l, nil
}

func (l lockedCredSession) verify(fp, sessionID string, authEpoch int64, decisionTS time.Time) error {
	if !l.credFound || l.credState != "active" || decisionTS.Before(l.notBefore) || !decisionTS.Before(l.notAfter) {
		return newEventErr(http.StatusUnauthorized, CodeGrantRevoked)
	}
	if !l.sessFound || l.tombstoned || l.sessID != sessionID || l.sessEpoch != authEpoch || l.sessFP != fp {
		return newEventErr(http.StatusConflict, CodeStaleSession)
	}
	if !decisionTS.Before(l.leaseUntil) {
		return newEventErr(http.StatusConflict, CodeLeaseExpired)
	}
	return nil
}

// lockBindingAndPolicy acquires Ranks 4 & 5 FOR UPDATE.
func lockBindingAndPolicyTx(ctx context.Context, tx pgx.Tx, bindingID, gwID string) (bState, bTenant, bSite, bChild string, bRev int64, bOK bool, pEnabled bool, pTenant string, pRev, pMaskVer int64, pOK bool, err error) {
	// Rank 4: gateway_bindings ORDER BY binding_id ASC
	err = tx.QueryRow(ctx, `
		SELECT state, tenant_id, site_id, child_id, binding_revision
		FROM gateway_bindings
		WHERE binding_id = $1 AND gateway_id = $2
		ORDER BY binding_id ASC FOR UPDATE`, bindingID, gwID).Scan(&bState, &bTenant, &bSite, &bChild, &bRev)
	if err == nil {
		bOK = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return
	}
	// Rank 5: gateway_analytics_policies ORDER BY binding_id ASC
	err = tx.QueryRow(ctx, `
		SELECT analytics_enabled, tenant_id, binding_revision, mask_policy_version
		FROM gateway_analytics_policies
		WHERE binding_id = $1
		ORDER BY binding_id ASC FOR UPDATE`, bindingID).Scan(&pEnabled, &pTenant, &pRev, &pMaskVer)
	if err == nil {
		pOK = true
	} else if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return
}

func nonNilRects(in []NormalizedRect) []NormalizedRect {
	if in == nil {
		return []NormalizedRect{}
	}
	return in
}

func (s *PostgresEventStore) UpdateAnalyticsPolicy(ctx context.Context, req AnalyticsPolicyRecord, actorID string) (AnalyticsPolicyRecord, error) {
	if req.CooldownSeconds == 0 {
		req.CooldownSeconds = 10
	}
	if req.CooldownSeconds < 5 || req.CooldownSeconds > 300 {
		return AnalyticsPolicyRecord{}, newEventErr(http.StatusBadRequest, CodePayloadInvalid)
	}
	for _, r := range req.MaskRegions {
		if !r.Valid() {
			return AnalyticsPolicyRecord{}, newEventErr(http.StatusBadRequest, CodeMaskPolicyInvalid)
		}
	}
	for _, r := range req.ExclusionRegions {
		if !r.Valid() {
			return AnalyticsPolicyRecord{}, newEventErr(http.StatusBadRequest, CodeMaskPolicyInvalid)
		}
	}
	var gwID string
	if err := s.pool.QueryRow(ctx, `SELECT gateway_id FROM gateway_bindings WHERE binding_id = $1`, req.BindingID).Scan(&gwID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AnalyticsPolicyRecord{}, ErrNotFound
		}
		return AnalyticsPolicyRecord{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AnalyticsPolicyRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return AnalyticsPolicyRecord{}, err
	}
	// Rank 0
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		return AnalyticsPolicyRecord{}, err
	}
	// Rank 4
	var childID, tenantID, state string
	var bindingRev int64
	if err := tx.QueryRow(ctx, `
		SELECT child_id, tenant_id, binding_revision, state
		FROM gateway_bindings
		WHERE binding_id = $1 AND gateway_id = $2
		ORDER BY binding_id ASC
		FOR UPDATE`, req.BindingID, gwID).Scan(&childID, &tenantID, &bindingRev, &state); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AnalyticsPolicyRecord{}, ErrNotFound
		}
		return AnalyticsPolicyRecord{}, err
	}
	if state != "active" {
		return AnalyticsPolicyRecord{}, ErrNotFound
	}
	// Rank 5: Lock existing policy row if present.
	var existingVer int64
	_ = tx.QueryRow(ctx, `SELECT mask_policy_version FROM gateway_analytics_policies WHERE binding_id = $1 ORDER BY binding_id ASC FOR UPDATE`, req.BindingID).Scan(&existingVer)
	// Rank 8: Lock active unconsumed grants in ascending grant_id order.
	rows, err := tx.Query(ctx, `
		SELECT grant_id FROM gateway_snapshot_upload_grants
		WHERE binding_id = $1 AND consumed_at IS NULL AND revoked_at IS NULL
		ORDER BY grant_id ASC
		FOR UPDATE`, req.BindingID)
	if err != nil {
		return AnalyticsPolicyRecord{}, err
	}
	var grantIDs []string
	for rows.Next() {
		var gid string
		if err := rows.Scan(&gid); err != nil {
			rows.Close()
			return AnalyticsPolicyRecord{}, err
		}
		grantIDs = append(grantIDs, gid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return AnalyticsPolicyRecord{}, err
	}
	rows.Close()

	// Sample decisionTS ONLY AFTER all canonical locks are held (R2/S03).
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return AnalyticsPolicyRecord{}, err
	}

	maskJSON, _ := json.Marshal(nonNilRects(req.MaskRegions))
	exclJSON, _ := json.Marshal(nonNilRects(req.ExclusionRegions))
	var out AnalyticsPolicyRecord
	var outMask, outExcl []byte
	err = tx.QueryRow(ctx, `
		INSERT INTO gateway_analytics_policies (
			binding_id, gateway_id, child_id, tenant_id, binding_revision,
			analytics_enabled, mask_policy_version, mask_regions_json, exclusion_json,
			cooldown_seconds, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, 1, $7::jsonb, $8::jsonb, $9, $10)
		ON CONFLICT (binding_id) DO UPDATE SET
			gateway_id = EXCLUDED.gateway_id,
			child_id = EXCLUDED.child_id,
			tenant_id = EXCLUDED.tenant_id,
			binding_revision = EXCLUDED.binding_revision,
			analytics_enabled = EXCLUDED.analytics_enabled,
			mask_policy_version = gateway_analytics_policies.mask_policy_version + 1,
			mask_regions_json = EXCLUDED.mask_regions_json,
			exclusion_json = EXCLUDED.exclusion_json,
			cooldown_seconds = EXCLUDED.cooldown_seconds,
			updated_at = EXCLUDED.updated_at
		RETURNING binding_id, gateway_id, child_id, tenant_id, binding_revision,
		          analytics_enabled, mask_policy_version, mask_regions_json, exclusion_json,
		          cooldown_seconds, updated_at`,
		req.BindingID, gwID, childID, tenantID, bindingRev,
		req.AnalyticsEnabled, string(maskJSON), string(exclJSON),
		req.CooldownSeconds, decisionTS,
	).Scan(
		&out.BindingID, &out.GatewayID, &out.ChildID, &out.TenantID, &out.BindingRevision,
		&out.AnalyticsEnabled, &out.MaskPolicyVersion, &outMask, &outExcl,
		&out.CooldownSeconds, &out.UpdatedAt,
	)
	if err != nil {
		return AnalyticsPolicyRecord{}, err
	}
	_ = json.Unmarshal(outMask, &out.MaskRegions)
	_ = json.Unmarshal(outExcl, &out.ExclusionRegions)

	if len(grantIDs) > 0 {
		revokeReason := CodeMaskPolicyStale
		if !out.AnalyticsEnabled {
			revokeReason = CodeAnalyticsDisabled
		}
		if _, err := tx.Exec(ctx, `
			UPDATE gateway_snapshot_upload_grants
			SET revoked_at = $1, revoke_reason = $2
			WHERE grant_id = ANY($3)`, decisionTS, revokeReason, grantIDs); err != nil {
			return AnalyticsPolicyRecord{}, err
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_analytics_audit_events (
			event_type, gateway_id, child_id, tenant_id, actor_id,
			binding_revision, mask_policy_version, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		AuditAnalyticsPolicyUpdated, gwID, childID, tenantID, actorID,
		bindingRev, out.MaskPolicyVersion, decisionTS,
	); err != nil {
		return AnalyticsPolicyRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AnalyticsPolicyRecord{}, err
	}
	return out, nil
}

func (s *PostgresEventStore) GrantCameraEntitlement(ctx context.Context, ent CameraEntitlementRecord) error {
	if ent.Scope == "" {
		ent.Scope = "viewer"
	}
	var gwID string
	if err := s.pool.QueryRow(ctx, `SELECT gateway_id FROM gateway_bindings WHERE binding_id = $1`, ent.BindingID).Scan(&gwID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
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
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		return err
	}
	var tenantID, siteID, childID, state string
	if err := tx.QueryRow(ctx, `
		SELECT tenant_id, site_id, child_id, state
		FROM gateway_bindings WHERE binding_id = $1 AND gateway_id = $2
		ORDER BY binding_id ASC FOR UPDATE`, ent.BindingID, gwID).Scan(&tenantID, &siteID, &childID, &state); err != nil || state != "active" {
		return ErrNotFound
	}
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO gateway_camera_entitlements (
			subscriber_id, binding_id, tenant_id, site_id, child_id, scope, granted_at, revoked_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, NULL)
		ON CONFLICT (subscriber_id, binding_id) DO UPDATE SET
			tenant_id = EXCLUDED.tenant_id,
			site_id = EXCLUDED.site_id,
			child_id = EXCLUDED.child_id,
			scope = EXCLUDED.scope,
			granted_at = EXCLUDED.granted_at,
			revoked_at = NULL`,
		ent.SubscriberID, ent.BindingID, tenantID, siteID, childID, ent.Scope, decisionTS,
	)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresEventStore) RevokeCameraEntitlement(ctx context.Context, subscriberID, bindingID string) error {
	var gwID string
	if err := s.pool.QueryRow(ctx, `SELECT gateway_id FROM gateway_bindings WHERE binding_id = $1`, bindingID).Scan(&gwID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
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
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		return err
	}
	var dummy string
	if err := tx.QueryRow(ctx, `SELECT subscriber_id FROM gateway_camera_entitlements WHERE subscriber_id = $1 AND binding_id = $2 ORDER BY subscriber_id, binding_id ASC FOR UPDATE`, subscriberID, bindingID).Scan(&dummy); err != nil {
		return ErrNotFound
	}
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE gateway_camera_entitlements
		SET revoked_at = $1
		WHERE subscriber_id = $2 AND binding_id = $3 AND revoked_at IS NULL`,
		decisionTS, subscriberID, bindingID,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

func (s *PostgresEventStore) IssueMotionEventGrant(ctx context.Context, gwID, fp, sessionID string, authEpoch int64, req ChildMotionEventPayload) (ChildMotionEventAckPayload, error) {
	capturedAt, err := req.Validate()
	if err != nil {
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: CodePayloadInvalid}, nil
	}
	// Lock-free lookup of immutable binding_id to lock strictly in canonical rank order.
	var bindingID string
	_ = s.pool.QueryRow(ctx, `SELECT binding_id FROM gateway_bindings WHERE gateway_id = $1 AND child_id = $2 AND state = 'active' LIMIT 1`, gwID, req.ChildID).Scan(&bindingID)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	// Rank 0
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	// Ranks 1 & 3
	cs, err := lockCredAndSessionTx(ctx, tx, gwID, fp)
	if err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	// Ranks 4 & 5
	var bState, bTenant, bSite, bChild, pTenant string
	var bRev, pRev, pMaskVer int64
	var bOK, pEnabled, pOK bool
	if bindingID != "" {
		bState, bTenant, bSite, bChild, bRev, bOK, pEnabled, pTenant, pRev, pMaskVer, pOK, err = lockBindingAndPolicyTx(ctx, tx, bindingID, gwID)
		if err != nil {
			return ChildMotionEventAckPayload{}, err
		}
	}
	// Rank 7: Lock existing event row if present.
	var existingHash, existingState string
	var existingExp time.Time
	evErr := tx.QueryRow(ctx, `
		SELECT request_payload_hash, state, expires_at
		FROM gateway_motion_events
		WHERE gateway_id = $1 AND child_id = $2 AND binding_revision = $3 AND event_id = $4
		ORDER BY event_pk ASC FOR UPDATE`, gwID, req.ChildID, req.BindingRevision, req.EventID).Scan(&existingHash, &existingState, &existingExp)
	if evErr != nil && !errors.Is(evErr, pgx.ErrNoRows) {
		return ChildMotionEventAckPayload{}, evErr
	}

	// Sample decisionTS ONLY AFTER all canonical locks are held (R2/S03).
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	if err := cs.verify(fp, sessionID, authEpoch, decisionTS); err != nil {
		var ee *EventError
		errors.As(err, &ee)
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: ee.Code}, nil
	}
	if !bOK || bState != "active" || bChild != req.ChildID || bRev != req.BindingRevision {
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: CodeStaleBinding}, nil
	}
	if !pOK || !pEnabled || pTenant != bTenant || pRev != bRev {
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: CodeAnalyticsDisabled}, nil
	}
	if pMaskVer != req.MaskPolicyVersion {
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: CodeMaskPolicyStale}, nil
	}
	payloadHash := req.RequestPayloadHash()
	if evErr == nil {
		if existingHash != payloadHash {
			return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: CodeIdempotencyConflict}, nil
		}
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: existingState, ExpiresAt: FormatUTC(existingExp)}, nil
	}

	eventExpires := decisionTS.Add(s.retentionTTL)
	var eventPK int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO gateway_motion_events (
			gateway_id, child_id, binding_id, tenant_id, site_id, binding_revision,
			event_id, request_payload_hash, session_id, auth_epoch, mask_policy_version,
			motion_score, width, height, state, captured_at, expires_at, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$18)
		RETURNING event_pk`,
		gwID, req.ChildID, bindingID, bTenant, bSite, bRev,
		req.EventID, payloadHash, sessionID, authEpoch, pMaskVer,
		req.MotionScore, req.Width, req.Height, EventStateGrantIssued, capturedAt, eventExpires, decisionTS,
	).Scan(&eventPK); err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	grantTok, tokHash, err := generateUploadGrantToken()
	if err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	grantID := newID("gr")
	grantExpires := decisionTS.Add(s.grantTTL)
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_snapshot_upload_grants (
			grant_id, event_pk, gateway_id, cert_fingerprint_sha256, session_id, auth_epoch,
			child_id, binding_id, binding_revision, mask_policy_version,
			token_hash, max_bytes, expires_at, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		grantID, eventPK, gwID, fp, sessionID, authEpoch,
		req.ChildID, bindingID, bRev, pMaskVer,
		tokHash[:], req.SnapshotBytes, grantExpires, decisionTS,
	); err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_analytics_audit_events (
			event_type, gateway_id, child_id, tenant_id, event_pk,
			binding_revision, mask_policy_version, byte_size, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		AuditAnalyticsUploadGrantIssued, gwID, req.ChildID, bTenant, eventPK,
		bRev, pMaskVer, req.SnapshotBytes, decisionTS,
	); err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	return ChildMotionEventAckPayload{
		EventID:     req.EventID,
		Status:      EventStateGrantIssued,
		ExpiresAt:   FormatUTC(grantExpires),
		GrantID:     grantID,
		UploadGrant: grantTok,
		UploadURL:   SnapshotUploadRoute,
		MaxBytes:    req.SnapshotBytes,
	}, nil
}

func (s *PostgresEventStore) GetEventStatus(ctx context.Context, gwID, fp, sessionID string, authEpoch int64, req EventStatusRequestPayload) (EventStatusResponsePayload, error) {
	if !req.Validate() {
		return EventStatusResponsePayload{EventID: req.EventID, State: EventStateRejected, ReasonCode: CodePayloadInvalid}, nil
	}
	// Lock-free lookup of immutable event_pk & binding_id for canonical rank ordering.
	var lookupEventPK int64
	var lookupBindingID string
	_ = s.pool.QueryRow(ctx, `
		SELECT event_pk, binding_id FROM gateway_motion_events
		WHERE gateway_id = $1 AND child_id = $2 AND binding_revision = $3 AND event_id = $4`,
		gwID, req.ChildID, req.BindingRevision, req.EventID).Scan(&lookupEventPK, &lookupBindingID)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return EventStatusResponsePayload{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return EventStatusResponsePayload{}, err
	}
	// Rank 0
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		return EventStatusResponsePayload{}, err
	}
	// Ranks 1 & 3
	cs, err := lockCredAndSessionTx(ctx, tx, gwID, fp)
	if err != nil {
		return EventStatusResponsePayload{}, err
	}
	// Ranks 4 & 5
	var bState, bTenant string
	var bRev, pRev, pMaskVer int64
	var bOK, pEnabled, pOK bool
	if lookupBindingID != "" {
		bState, bTenant, _, _, bRev, bOK, pEnabled, _, pRev, pMaskVer, pOK, err = lockBindingAndPolicyTx(ctx, tx, lookupBindingID, gwID)
		if err != nil {
			return EventStatusResponsePayload{}, err
		}
	}
	// Rank 7: Lock event
	var eventPK, maskVer int64
	var bindingID, state string
	var reason pgtype.Text
	var createdAt time.Time
	evErr := tx.QueryRow(ctx, `
		SELECT event_pk, binding_id, mask_policy_version, state, reason_code, created_at
		FROM gateway_motion_events
		WHERE event_pk = $1
		ORDER BY event_pk ASC FOR UPDATE`, lookupEventPK).Scan(&eventPK, &bindingID, &maskVer, &state, &reason, &createdAt)
	if evErr != nil && !errors.Is(evErr, pgx.ErrNoRows) {
		return EventStatusResponsePayload{}, evErr
	}
	// Rank 8: Lock all grants for this event in ascending grant_id order
	type lockedGrantInfo struct {
		id        string
		consumed  bool
		unrevoked bool
		expiresAt time.Time
	}
	var lockedGrants []lockedGrantInfo
	if evErr == nil {
		rows, err := tx.Query(ctx, `
			SELECT grant_id, consumed_at IS NOT NULL, revoked_at IS NULL, expires_at
			FROM gateway_snapshot_upload_grants
			WHERE event_pk = $1
			ORDER BY grant_id ASC FOR UPDATE`, eventPK)
		if err != nil {
			return EventStatusResponsePayload{}, err
		}
		for rows.Next() {
			var g lockedGrantInfo
			if err := rows.Scan(&g.id, &g.consumed, &g.unrevoked, &g.expiresAt); err != nil {
				rows.Close()
				return EventStatusResponsePayload{}, err
			}
			lockedGrants = append(lockedGrants, g)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return EventStatusResponsePayload{}, err
		}
		rows.Close()
	}

	// Sample decisionTS ONLY AFTER all canonical locks are held (R2/S03).
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return EventStatusResponsePayload{}, err
	}
	if err := cs.verify(fp, sessionID, authEpoch, decisionTS); err != nil {
		var ee *EventError
		errors.As(err, &ee)
		return EventStatusResponsePayload{EventID: req.EventID, State: EventStateRejected, ReasonCode: ee.Code}, nil
	}
	if evErr != nil {
		return EventStatusResponsePayload{}, ErrNotFound
	}
	resp := EventStatusResponsePayload{EventID: req.EventID, State: state, ReasonCode: reason.String}
	if state != EventStateGrantIssued {
		return resp, nil
	}
	// Recheck current binding, policy, mask version, and event age even when not replacing.
	if !bOK || bState != "active" || bRev != req.BindingRevision {
		resp.ReasonCode = CodeStaleBinding
		return resp, nil
	}
	if !pOK || !pEnabled || pRev != bRev {
		resp.ReasonCode = CodeAnalyticsDisabled
		return resp, nil
	}
	if pMaskVer != maskVer {
		resp.ReasonCode = CodeMaskPolicyStale
		return resp, nil
	}
	if decisionTS.Sub(createdAt) >= MaxEventAge {
		resp.ReasonCode = CodeGrantExpired
		return resp, nil
	}

	consumedCount := 0
	var validGrantID string
	var validGrantExp time.Time
	var unrevokedExpiredIDs []string
	for _, g := range lockedGrants {
		if g.consumed {
			consumedCount++
			continue
		}
		if g.unrevoked {
			if decisionTS.Before(g.expiresAt) {
				validGrantID = g.id
				validGrantExp = g.expiresAt
			} else {
				unrevokedExpiredIDs = append(unrevokedExpiredIDs, g.id)
			}
		}
	}
	if consumedCount > 0 {
		resp.ReasonCode = CodeGrantUsed
		return resp, nil
	}
	// GR01 / GR02: If a valid unconsumed grant still exists, return its metadata for reuse
	// and NEVER revoke or replace it prematurely.
	if validGrantID != "" {
		resp.GrantID = validGrantID
		resp.ExpiresAt = FormatUTC(validGrantExp)
		return resp, nil
	}
	// F02: Do not classify missing or all-revoked grants as ordinary expiration,
	// and never mint a replacement grant without an eligible expired predecessor.
	if len(unrevokedExpiredIDs) == 0 {
		resp.ReasonCode = CodeGrantRevoked
		return resp, nil
	}
	// Eligible expired unconsumed grant exists; report expired unless caller requested replacement.
	if !req.RequestReplacementGrant {
		resp.ReasonCode = CodeGrantExpired
		return resp, nil
	}
	if len(unrevokedExpiredIDs) > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE gateway_snapshot_upload_grants
			SET revoked_at = $1, revoke_reason = $2
			WHERE grant_id = ANY($3)`, decisionTS, CodeGrantExpired, unrevokedExpiredIDs); err != nil {
			return EventStatusResponsePayload{}, err
		}
	}
	grantTok, tokHash, err := generateUploadGrantToken()
	if err != nil {
		return EventStatusResponsePayload{}, err
	}
	grantID := newID("gr")
	grantExpires := decisionTS.Add(s.grantTTL)
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_snapshot_upload_grants (
			grant_id, event_pk, gateway_id, cert_fingerprint_sha256, session_id, auth_epoch,
			child_id, binding_id, binding_revision, mask_policy_version,
			token_hash, max_bytes, expires_at, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		grantID, eventPK, gwID, fp, sessionID, authEpoch,
		req.ChildID, bindingID, req.BindingRevision, maskVer,
		tokHash[:], MaxSnapshotBytes, grantExpires, decisionTS,
	); err != nil {
		return EventStatusResponsePayload{}, err
	}
	_ = bTenant
	if err := tx.Commit(ctx); err != nil {
		return EventStatusResponsePayload{}, err
	}
	resp.GrantID = grantID
	resp.UploadGrant = grantTok
	resp.UploadURL = SnapshotUploadRoute
	resp.MaxBytes = MaxSnapshotBytes
	resp.ExpiresAt = FormatUTC(grantExpires)
	return resp, nil
}

func (s *PostgresEventStore) BeginUploadAttempt(ctx context.Context, tokenHash [32]byte, gwID, fp string) (UploadAdmission, error) {
	// Lock-free lookup of immutable grant/event keys so Ranks 0 -> 1 -> 3 -> 7 -> 8 -> 9 are held in order (R1).
	var lookupGrantID string
	var lookupEventPK int64
	var lookupGW, lookupFP string
	if err := s.pool.QueryRow(ctx, `
		SELECT grant_id, event_pk, gateway_id, cert_fingerprint_sha256
		FROM gateway_snapshot_upload_grants WHERE token_hash = $1`, tokenHash[:]).Scan(&lookupGrantID, &lookupEventPK, &lookupGW, &lookupFP); err != nil || lookupGW != gwID || lookupFP != fp {
		return UploadAdmission{}, newEventErr(http.StatusUnauthorized, CodeGrantRevoked)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return UploadAdmission{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return UploadAdmission{}, err
	}
	// Rank 0
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		return UploadAdmission{}, err
	}
	// Ranks 1 & 3
	cs, err := lockCredAndSessionTx(ctx, tx, gwID, fp)
	if err != nil {
		return UploadAdmission{}, err
	}
	// Rank 7: Event
	var eventExp time.Time
	evErr := tx.QueryRow(ctx, `SELECT expires_at FROM gateway_motion_events WHERE event_pk = $1 ORDER BY event_pk ASC FOR UPDATE`, lookupEventPK).Scan(&eventExp)
	if evErr != nil && !errors.Is(evErr, pgx.ErrNoRows) {
		return UploadAdmission{}, evErr
	}
	// Rank 8: Grant
	var gGW, gFP, sessID string
	var authEpoch int64
	var maxBytes int
	var grantExp time.Time
	var consumedAt, revokedAt pgtype.Timestamptz
	gErr := tx.QueryRow(ctx, `
		SELECT gateway_id, cert_fingerprint_sha256, session_id, auth_epoch,
		       max_bytes, expires_at, consumed_at, revoked_at
		FROM gateway_snapshot_upload_grants
		WHERE grant_id = $1 ORDER BY grant_id ASC FOR UPDATE`, lookupGrantID).Scan(
		&gGW, &gFP, &sessID, &authEpoch,
		&maxBytes, &grantExp, &consumedAt, &revokedAt,
	)
	if gErr != nil {
		return UploadAdmission{}, newEventErr(http.StatusUnauthorized, CodeGrantRevoked)
	}
	// Rank 9: Active staging attempts
	rows, err := tx.Query(ctx, `
		SELECT attempt_id FROM gateway_upload_attempts
		WHERE event_pk = $1 AND state = 'STAGING'
		ORDER BY attempt_id ASC FOR UPDATE`, lookupEventPK)
	if err != nil {
		return UploadAdmission{}, err
	}
	activeCount := 0
	for rows.Next() {
		activeCount++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return UploadAdmission{}, err
	}
	rows.Close()

	// Sample decisionTS ONLY AFTER all canonical locks are held (R2/S03).
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return UploadAdmission{}, err
	}
	if gGW != gwID || gFP != fp {
		return UploadAdmission{}, newEventErr(http.StatusUnauthorized, CodeGrantRevoked)
	}
	if consumedAt.Valid {
		return UploadAdmission{}, newEventErr(http.StatusConflict, CodeGrantUsed)
	}
	if revokedAt.Valid {
		return UploadAdmission{}, newEventErr(http.StatusForbidden, CodeGrantRevoked)
	}
	if !decisionTS.Before(grantExp) {
		return UploadAdmission{}, newEventErr(http.StatusUnauthorized, CodeGrantExpired)
	}
	if err := cs.verify(fp, sessID, authEpoch, decisionTS); err != nil {
		return UploadAdmission{}, err
	}
	if evErr != nil || !decisionTS.Before(eventExp) {
		return UploadAdmission{}, newEventErr(http.StatusConflict, CodeGrantExpired)
	}
	if activeCount >= MaxConcurrentUploadAttempts {
		return UploadAdmission{}, newEventErr(http.StatusTooManyRequests, CodeQuotaExceeded)
	}
	attemptID := newID("att")
	stagingKey := StagingObjectKey(lookupEventPK, attemptID)
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_upload_attempts (attempt_id, event_pk, grant_id, staging_key, state, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'STAGING', $5, $5)`,
		attemptID, lookupEventPK, lookupGrantID, stagingKey, decisionTS); err != nil {
		return UploadAdmission{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return UploadAdmission{}, err
	}
	return UploadAdmission{
		AttemptID:  attemptID,
		EventPK:    lookupEventPK,
		GrantID:    lookupGrantID,
		GatewayID:  gwID,
		StagingKey: stagingKey,
		MaxBytes:   maxBytes,
	}, nil
}

func (s *PostgresEventStore) CommitUploadTX1(ctx context.Context, attemptID, gwID, fp, sha256Hex string, byteSize, reqWidth, reqHeight int) (CommitTX1Result, error) {
	// Lock-free lookup of immutable keys so Ranks 0 -> 1 -> 3 -> 4 -> 5 -> 7 -> 8 -> 9 are held in order (R1).
	var lookupEventPK int64
	var lookupGrantID, lookupBindingID string
	if err := s.pool.QueryRow(ctx, `
		SELECT a.event_pk, a.grant_id, g.binding_id
		FROM gateway_upload_attempts a
		JOIN gateway_snapshot_upload_grants g ON g.grant_id = a.grant_id
		WHERE a.attempt_id = $1`, attemptID).Scan(&lookupEventPK, &lookupGrantID, &lookupBindingID); err != nil {
		return CommitTX1Result{}, newEventErr(http.StatusConflict, CodeGrantUsed)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CommitTX1Result{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return CommitTX1Result{}, err
	}
	// Rank 0
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		return CommitTX1Result{}, err
	}
	// Ranks 1 & 3
	cs, err := lockCredAndSessionTx(ctx, tx, gwID, fp)
	if err != nil {
		return CommitTX1Result{}, err
	}
	// Ranks 4 & 5
	bState, bTenant, _, _, bRev, bOK, pEnabled, pTenant, pRev, pMaskVer, pOK, err := lockBindingAndPolicyTx(ctx, tx, lookupBindingID, gwID)
	if err != nil {
		return CommitTX1Result{}, err
	}
	// Rank 7: Event
	var evTenant string
	var evExp time.Time
	var width, height pgtype.Int4
	evErr := tx.QueryRow(ctx, `
		SELECT tenant_id, expires_at, width, height
		FROM gateway_motion_events WHERE event_pk = $1 ORDER BY event_pk ASC FOR UPDATE`, lookupEventPK).Scan(&evTenant, &evExp, &width, &height)
	if evErr != nil && !errors.Is(evErr, pgx.ErrNoRows) {
		return CommitTX1Result{}, evErr
	}
	// Rank 8: Grant
	var gGW, gFP, sessID string
	var authEpoch, bindingRev, maskVer int64
	var maxBytes int
	var grantExp time.Time
	var consumedAt, revokedAt pgtype.Timestamptz
	gErr := tx.QueryRow(ctx, `
		SELECT gateway_id, cert_fingerprint_sha256, session_id, auth_epoch,
		       binding_revision, mask_policy_version, max_bytes,
		       expires_at, consumed_at, revoked_at
		FROM gateway_snapshot_upload_grants WHERE grant_id = $1 ORDER BY grant_id ASC FOR UPDATE`, lookupGrantID).Scan(
		&gGW, &gFP, &sessID, &authEpoch,
		&bindingRev, &maskVer, &maxBytes,
		&grantExp, &consumedAt, &revokedAt,
	)
	// Rank 9: Attempt
	var stagingKey, attState string
	attErr := tx.QueryRow(ctx, `
		SELECT staging_key, state
		FROM gateway_upload_attempts WHERE attempt_id = $1 ORDER BY attempt_id ASC FOR UPDATE`, attemptID).Scan(&stagingKey, &attState)

	// Sample decisionTS ONLY AFTER all canonical locks are held (R2/S03).
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return CommitTX1Result{}, err
	}
	if attErr != nil || attState != "STAGING" {
		return CommitTX1Result{}, newEventErr(http.StatusConflict, CodeGrantUsed)
	}
	if gErr != nil || gGW != gwID || gFP != fp {
		return CommitTX1Result{}, newEventErr(http.StatusUnauthorized, CodeGrantRevoked)
	}
	if consumedAt.Valid {
		return CommitTX1Result{}, newEventErr(http.StatusConflict, CodeGrantUsed)
	}
	if revokedAt.Valid {
		return CommitTX1Result{}, newEventErr(http.StatusForbidden, CodeGrantRevoked)
	}
	if !decisionTS.Before(grantExp) {
		return CommitTX1Result{}, newEventErr(http.StatusUnauthorized, CodeGrantExpired)
	}
	if byteSize <= 0 || byteSize > maxBytes {
		return CommitTX1Result{}, newEventErr(http.StatusRequestEntityTooLarge, CodePayloadInvalid)
	}
	if err := cs.verify(fp, sessID, authEpoch, decisionTS); err != nil {
		return CommitTX1Result{}, err
	}
	if evErr != nil || !decisionTS.Before(evExp) {
		return CommitTX1Result{}, newEventErr(http.StatusConflict, CodeGrantExpired)
	}
	if !width.Valid || !height.Valid || int(width.Int32) != reqWidth || int(height.Int32) != reqHeight {
		return CommitTX1Result{}, newEventErr(http.StatusBadRequest, CodePayloadInvalid)
	}
	if !bOK || bState != "active" || bRev != bindingRev || bTenant != evTenant {
		return CommitTX1Result{}, newEventErr(http.StatusConflict, CodeStaleBinding)
	}
	if !pOK || !pEnabled || pTenant != evTenant || pRev != bindingRev {
		return CommitTX1Result{}, newEventErr(http.StatusForbidden, CodeAnalyticsDisabled)
	}
	if pMaskVer != maskVer {
		return CommitTX1Result{}, newEventErr(http.StatusConflict, CodeMaskPolicyStale)
	}

	finalKey := FinalObjectKey(lookupEventPK, attemptID)
	if _, err := tx.Exec(ctx, `UPDATE gateway_snapshot_upload_grants SET consumed_at = $1, accepted_attempt_id = $2 WHERE grant_id = $3`, decisionTS, attemptID, lookupGrantID); err != nil {
		return CommitTX1Result{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_upload_attempts SET state = 'ACCEPTED', sha256_hex = $1, byte_size = $2, updated_at = $3 WHERE attempt_id = $4`, sha256Hex, byteSize, decisionTS, attemptID); err != nil {
		return CommitTX1Result{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_snapshot_objects (
			event_pk, accepted_attempt_id, final_key, sha256_hex, byte_size, width, height, state, expires_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,'COMMITTED',$8,$9)`,
		lookupEventPK, attemptID, finalKey, sha256Hex, byteSize, width, height, evExp, decisionTS); err != nil {
		return CommitTX1Result{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_motion_events SET state = 'COMMITTED', updated_at = $1 WHERE event_pk = $2`, decisionTS, lookupEventPK); err != nil {
		return CommitTX1Result{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CommitTX1Result{}, err
	}
	return CommitTX1Result{
		EventPK:           lookupEventPK,
		AcceptedAttemptID: attemptID,
		FinalKey:          finalKey,
		StagingKey:        stagingKey,
		ByteSize:          byteSize,
		ExpiresAt:         evExp,
	}, nil
}

func (s *PostgresEventStore) RejectUploadAttempt(ctx context.Context, attemptID, gwID, reasonCode string) error {
	var lookupEventPK int64
	_ = s.pool.QueryRow(ctx, `SELECT event_pk FROM gateway_upload_attempts WHERE attempt_id = $1`, attemptID).Scan(&lookupEventPK)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setBoundedTxTimeouts(ctx, tx); err != nil {
		return err
	}
	// Rank 0
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		return err
	}
	// Rank 7: Event metadata (read-only lock before Rank 9)
	var childID, tenantID string
	var bindingRev, maskVer int64
	evErr := tx.QueryRow(ctx, `SELECT child_id, tenant_id, binding_revision, mask_policy_version FROM gateway_motion_events WHERE event_pk = $1 ORDER BY event_pk ASC FOR UPDATE`, lookupEventPK).Scan(&childID, &tenantID, &bindingRev, &maskVer)
	// Rank 9: Attempt
	var curState string
	if err := tx.QueryRow(ctx, `SELECT state FROM gateway_upload_attempts WHERE attempt_id = $1 ORDER BY attempt_id ASC FOR UPDATE`, attemptID).Scan(&curState); err != nil || curState == "ACCEPTED" {
		return nil
	}
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_upload_attempts SET state = 'REJECTED', reason_code = $1, updated_at = $2 WHERE attempt_id = $3`, reasonCode, decisionTS, attemptID); err != nil {
		return err
	}
	if evErr == nil {
		_, _ = tx.Exec(ctx, `
			INSERT INTO gateway_analytics_audit_events (
				event_type, gateway_id, child_id, tenant_id, event_pk,
				binding_revision, mask_policy_version, reason_code, created_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			AuditAnalyticsSnapshotDenied, gwID, childID, tenantID, lookupEventPK,
			bindingRev, maskVer, reasonCode, decisionTS,
		)
	}
	return tx.Commit(ctx)
}

func (s *PostgresEventStore) PromoteUploadTX2(ctx context.Context, eventPK int64, attemptID, gwID, fp string) error {
	// Lock-free lookup of immutable binding_id so Ranks 0 -> 1 -> 3 -> 4 -> 5 -> 7 -> 10 are held in order (R1).
	var lookupBindingID string
	if err := s.pool.QueryRow(ctx, `SELECT binding_id FROM gateway_motion_events WHERE event_pk = $1`, eventPK).Scan(&lookupBindingID); err != nil {
		return newEventErr(http.StatusConflict, CodeGrantUsed)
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
	if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		return err
	}
	// Ranks 1 & 3
	cs, err := lockCredAndSessionTx(ctx, tx, gwID, fp)
	if err != nil {
		return err
	}
	// Ranks 4 & 5
	bState, bTenant, _, _, bRev, bOK, pEnabled, pTenant, pRev, pMaskVer, pOK, err := lockBindingAndPolicyTx(ctx, tx, lookupBindingID, gwID)
	if err != nil {
		return err
	}
	// Rank 7: Event & Snapshot
	var childID, tenantID, sessID, snapState, snapAttempt string
	var bindingRev, maskVer, authEpoch int64
	var evExp time.Time
	var byteSize int
	evErr := tx.QueryRow(ctx, `
		SELECT e.child_id, e.tenant_id, e.session_id, e.binding_revision,
		       e.mask_policy_version, e.auth_epoch, e.expires_at,
		       s.state, s.accepted_attempt_id, s.byte_size
		FROM gateway_motion_events e
		JOIN gateway_snapshot_objects s ON s.event_pk = e.event_pk
		WHERE e.event_pk = $1
		ORDER BY e.event_pk ASC FOR UPDATE`, eventPK).Scan(
		&childID, &tenantID, &sessID, &bindingRev,
		&maskVer, &authEpoch, &evExp,
		&snapState, &snapAttempt, &byteSize,
	)
	if evErr != nil || snapAttempt != attemptID || snapState != EventStateCommitted {
		return newEventErr(http.StatusConflict, CodeGrantUsed)
	}

	// Sample decisionTS ONLY AFTER all canonical locks are held (R2/S03).
	decisionTS, err := decisionTimestamp(ctx, tx)
	if err != nil {
		return err
	}
	var checkErr error
	if !decisionTS.Before(evExp) {
		checkErr = newEventErr(http.StatusConflict, CodeGrantExpired)
	} else if err := cs.verify(fp, sessID, authEpoch, decisionTS); err != nil {
		checkErr = err
	} else if !bOK || bState != "active" || bRev != bindingRev || bTenant != tenantID {
		checkErr = newEventErr(http.StatusConflict, CodeStaleBinding)
	} else if !pOK || !pEnabled || pTenant != tenantID || pRev != bindingRev {
		checkErr = newEventErr(http.StatusForbidden, CodeAnalyticsDisabled)
	} else if pMaskVer != maskVer {
		checkErr = newEventErr(http.StatusConflict, CodeMaskPolicyStale)
	}

	if checkErr != nil {
		evState := EventStateCancelledRevoked
		if !decisionTS.Before(evExp) {
			evState = EventStateExpired
		}
		reason := CodeServiceUnavailable
		var ee *EventError
		if errors.As(checkErr, &ee) {
			reason = ee.Code
		}
		_, _ = tx.Exec(ctx, `UPDATE gateway_motion_events SET state = $1, reason_code = $2, updated_at = $3 WHERE event_pk = $4`, evState, reason, decisionTS, eventPK)
		_, _ = tx.Exec(ctx, `UPDATE gateway_snapshot_objects SET state = 'EXPIRED', updated_at = $1 WHERE event_pk = $2`, decisionTS, eventPK)
		_, _ = tx.Exec(ctx, `
			INSERT INTO gateway_analytics_audit_events (
				event_type, gateway_id, child_id, tenant_id, event_pk,
				binding_revision, mask_policy_version, reason_code, created_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			AuditAnalyticsSnapshotDenied, gwID, childID, tenantID, eventPK,
			bindingRev, maskVer, reason, decisionTS,
		)
		if err := tx.Commit(ctx); err != nil {
			// Ambiguous commit: do NOT claim terminal rejection.
			return err
		}
		return newTerminalEventErr(checkErr)
	}

	// Success: COMMITTED -> AVAILABLE + transactional inference outbox (Rank 10).
	if _, err := tx.Exec(ctx, `UPDATE gateway_snapshot_objects SET state = 'AVAILABLE', promoted_at = $1, updated_at = $1 WHERE event_pk = $2`, decisionTS, eventPK); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE gateway_motion_events SET state = 'AVAILABLE', updated_at = $1 WHERE event_pk = $2`, decisionTS, eventPK); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_inference_outbox (event_pk, tenant_id, state, expires_at, created_at, updated_at)
		VALUES ($1, $2, 'PENDING', $3, $4, $4)
		ON CONFLICT (event_pk) DO NOTHING`, eventPK, tenantID, evExp, decisionTS); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO gateway_analytics_audit_events (
			event_type, gateway_id, child_id, tenant_id, event_pk,
			binding_revision, mask_policy_version, byte_size, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		AuditAnalyticsSnapshotAccepted, gwID, childID, tenantID, eventPK,
		bindingRev, maskVer, byteSize, decisionTS,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresEventStore) ListSubscriberEvents(ctx context.Context, tenantID, subscriberID, childID string, limit int) ([]SubscriberEventView, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	// R2 / P2-SEC-16: Evaluate entitlement and event rows in a single PostgreSQL
	// statement snapshot so concurrent revocation cannot return 200 empty list.
	rows, err := s.pool.Query(ctx, `
		WITH auth AS (
			SELECT 1 AS ok
			FROM gateway_camera_entitlements ent
			JOIN gateway_bindings b ON b.binding_id = ent.binding_id
			WHERE ent.tenant_id = $1
			  AND ent.subscriber_id = $2
			  AND ent.revoked_at IS NULL
			  AND b.child_id = $3
			  AND b.state = 'active'
			LIMIT 1
		)
		SELECT
			ev.event_pk, ev.event_id, ev.child_id, ev.motion_score,
			ev.width, ev.height, ev.captured_at, ev.expires_at
		FROM auth
		LEFT JOIN LATERAL (
			SELECT s.event_pk, e.event_id, e.child_id, e.motion_score,
			       COALESCE(s.width,0) AS width, COALESCE(s.height,0) AS height,
			       e.captured_at, s.expires_at
			FROM gateway_snapshot_objects s
			JOIN gateway_motion_events e ON e.event_pk = s.event_pk
			JOIN gateway_camera_entitlements ent ON ent.binding_id = e.binding_id
			WHERE s.state = 'AVAILABLE'
			  AND e.state = 'AVAILABLE'
			  AND s.expires_at > clock_timestamp()
			  AND s.deleted_at IS NULL
			  AND e.tenant_id = $1
			  AND ent.subscriber_id = $2
			  AND ent.revoked_at IS NULL
			  AND e.child_id = $3
			ORDER BY e.captured_at DESC
			LIMIT $4
		) ev ON true`, tenantID, subscriberID, childID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sawAuth := false
	var out []SubscriberEventView
	for rows.Next() {
		sawAuth = true
		var (
			eventPK    pgtype.Int8
			eventID    pgtype.Text
			evChildID  pgtype.Text
			motion     pgtype.Float8
			width      pgtype.Int4
			height     pgtype.Int4
			capturedAt pgtype.Timestamptz
			expiresAt  pgtype.Timestamptz
		)
		if err := rows.Scan(&eventPK, &eventID, &evChildID, &motion, &width, &height, &capturedAt, &expiresAt); err != nil {
			return nil, err
		}
		if eventPK.Valid {
			out = append(out, SubscriberEventView{
				EventPK:     eventPK.Int64,
				EventID:     eventID.String,
				ChildID:     evChildID.String,
				MotionScore: motion.Float64,
				Width:       int(width.Int32),
				Height:      int(height.Int32),
				CapturedAt:  capturedAt.Time,
				ExpiresAt:   expiresAt.Time,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !sawAuth {
		return nil, ErrNotFound
	}
	return out, nil
}

func (s *PostgresEventStore) GetSubscriberEvent(ctx context.Context, tenantID, subscriberID, childID, eventID string) (SubscriberEventView, error) {
	// F03 + R03: Authorize entitlement/tenant/availability/expiry, pick a single newest
	// matching parent event (unique key includes gateway_id and binding_revision), and
	// load only that parent's detections in one query.
	rows, err := s.pool.Query(ctx, `
		WITH target AS (
			SELECT s.event_pk, e.event_id, e.child_id, e.motion_score,
			       COALESCE(s.width,0) AS width, COALESCE(s.height,0) AS height,
			       e.captured_at, s.expires_at
			FROM gateway_snapshot_objects s
			JOIN gateway_motion_events e ON e.event_pk = s.event_pk
			JOIN gateway_camera_entitlements ent ON ent.binding_id = e.binding_id
			WHERE s.state = 'AVAILABLE'
			  AND e.state = 'AVAILABLE'
			  AND s.expires_at > clock_timestamp()
			  AND s.deleted_at IS NULL
			  AND e.tenant_id = $1
			  AND ent.subscriber_id = $2
			  AND ent.revoked_at IS NULL
			  AND e.child_id = $3
			  AND e.event_id = $4
			ORDER BY e.binding_revision DESC, e.captured_at DESC, e.event_pk DESC
			LIMIT 1
		)
		SELECT t.event_pk, t.event_id, t.child_id, t.motion_score,
		       t.width, t.height, t.captured_at, t.expires_at,
		       d.label, d.confidence, d.bbox_x, d.bbox_y, d.bbox_w, d.bbox_h,
		       d.reference_width, d.reference_height, d.coordinate_space, d.expires_at
		FROM target t
		LEFT JOIN gateway_inference_outbox o ON o.event_pk = t.event_pk
		LEFT JOIN gateway_event_detections d
		       ON d.event_pk = t.event_pk
		      AND d.expires_at > clock_timestamp()
		      AND (o.state IS NULL OR o.state NOT IN ('CANCELLED_REVOKED', 'EXPIRED'))
		ORDER BY d.detection_id ASC`, tenantID, subscriberID, childID, eventID)
	if err != nil {
		return SubscriberEventView{}, err
	}
	defer rows.Close()

	var v SubscriberEventView
	found := false
	for rows.Next() {
		var label, coordSpace pgtype.Text
		var conf, bx, by, bw, bh pgtype.Float8
		var refW, refH pgtype.Int4
		var detExp pgtype.Timestamptz
		if err := rows.Scan(
			&v.EventPK, &v.EventID, &v.ChildID, &v.MotionScore,
			&v.Width, &v.Height, &v.CapturedAt, &v.ExpiresAt,
			&label, &conf, &bx, &by, &bw, &bh,
			&refW, &refH, &coordSpace, &detExp,
		); err != nil {
			return SubscriberEventView{}, err
		}
		found = true
		if label.Valid {
			v.Detections = append(v.Detections, Detection{
				Label:           label.String,
				Confidence:      conf.Float64,
				BBox:            NormalizedRect{X: bx.Float64, Y: by.Float64, W: bw.Float64, H: bh.Float64},
				ReferenceWidth:  int(refW.Int32),
				ReferenceHeight: int(refH.Int32),
				CoordinateSpace: coordSpace.String,
				ExpiresAt:       detExp.Time,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return SubscriberEventView{}, err
	}
	if !found {
		return SubscriberEventView{}, ErrNotFound
	}
	return v, nil
}

func (s *PostgresEventStore) GetSubscriberSnapshotKey(ctx context.Context, tenantID, subscriberID, childID, eventID string) (string, error) {
	// R03: Match GetSubscriberEvent deterministic newest-eligible parent selection so
	// metadata, detections, and snapshot image always resolve to the same event.
	var key string
	err := s.pool.QueryRow(ctx, `
		SELECT s.final_key
		FROM gateway_snapshot_objects s
		JOIN gateway_motion_events e ON e.event_pk = s.event_pk
		JOIN gateway_camera_entitlements ent ON ent.binding_id = e.binding_id
		WHERE s.state = 'AVAILABLE'
		  AND e.state = 'AVAILABLE'
		  AND s.expires_at > clock_timestamp()
		  AND s.deleted_at IS NULL
		  AND s.final_key IS NOT NULL
		  AND e.tenant_id = $1
		  AND ent.subscriber_id = $2
		  AND ent.revoked_at IS NULL
		  AND e.child_id = $3
		  AND e.event_id = $4
		ORDER BY e.binding_revision DESC, e.captured_at DESC, e.event_pk DESC
		LIMIT 1`, tenantID, subscriberID, childID, eventID).Scan(&key)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	return key, nil
}

func (s *PostgresEventStore) SweepExpiredAndOrphans(ctx context.Context, store EventSnapshotStore) (SweepResult, error) {
	var res SweepResult
	// 1. Orphaned STAGING attempts (> 60s).
	rows, err := s.pool.Query(ctx, `
		UPDATE gateway_upload_attempts
		SET state = 'ORPHANED', updated_at = clock_timestamp()
		WHERE state = 'STAGING' AND created_at <= clock_timestamp() - interval '60 seconds'
		RETURNING attempt_id, staging_key`)
	if err != nil {
		return res, err
	}
	var orphans []struct{ id, key string }
	for rows.Next() {
		var o struct{ id, key string }
		if err := rows.Scan(&o.id, &o.key); err == nil {
			orphans = append(orphans, o)
		}
	}
	rows.Close()
	for _, o := range orphans {
		if err := store.Delete(ctx, o.key); err == nil {
			_, _ = s.pool.Exec(ctx, `UPDATE gateway_upload_attempts SET state = 'DELETED', deleted_at = clock_timestamp(), updated_at = clock_timestamp() WHERE attempt_id = $1`, o.id)
			res.OrphanedAttempts++
		}
	}

	// 2. R3 crash recovery: non-expired COMMITTED snapshot rows.
	cRows, err := s.pool.Query(ctx, `
		SELECT s.event_pk, s.accepted_attempt_id, a.staging_key, COALESCE(s.final_key,''),
		       e.gateway_id, g.cert_fingerprint_sha256
		FROM gateway_snapshot_objects s
		JOIN gateway_upload_attempts a ON a.attempt_id = s.accepted_attempt_id
		JOIN gateway_snapshot_upload_grants g ON g.grant_id = a.grant_id
		JOIN gateway_motion_events e ON e.event_pk = s.event_pk
		WHERE s.state = 'COMMITTED' AND s.deleted_at IS NULL AND s.expires_at > clock_timestamp()
		LIMIT 100`)
	if err != nil {
		return res, err
	}
	var committed []struct {
		pk         int64
		attemptID  string
		stagingKey string
		finalKey   string
		gwID       string
		fp         string
	}
	for cRows.Next() {
		var c struct {
			pk         int64
			attemptID  string
			stagingKey string
			finalKey   string
			gwID       string
			fp         string
		}
		if err := cRows.Scan(&c.pk, &c.attemptID, &c.stagingKey, &c.finalKey, &c.gwID, &c.fp); err == nil {
			committed = append(committed, c)
		}
	}
	cRows.Close()
	for _, c := range committed {
		if c.stagingKey != "" && c.finalKey != "" {
			if _, err := store.Get(ctx, c.finalKey); err != nil {
				if err := store.CopyImmutable(ctx, c.stagingKey, c.finalKey); err != nil {
					continue
				}
			}
		}
		if err := s.PromoteUploadTX2(ctx, c.pk, c.attemptID, c.gwID, c.fp); err != nil {
			// Delete owned keys ONLY after a confirmed terminal state transition.
			// Preserve objects on transient errors or competing promotion races (R1).
			if isTerminalTX2Rejection(err) {
				if c.finalKey != "" {
					_ = store.Delete(ctx, c.finalKey)
				}
				if c.stagingKey != "" {
					_ = store.Delete(ctx, c.stagingKey)
				}
			}
			continue
		}
		if c.stagingKey != "" {
			_ = store.Delete(ctx, c.stagingKey)
		}
		res.RecoveredObjects++
	}

	// 3. Expired snapshot objects (deleted_at set ONLY after object-store delete succeeds).
	sRows, err := s.pool.Query(ctx, `
		SELECT s.event_pk, COALESCE(s.final_key,''), e.gateway_id, e.child_id, e.tenant_id
		FROM gateway_snapshot_objects s
		JOIN gateway_motion_events e ON e.event_pk = s.event_pk
		WHERE s.deleted_at IS NULL AND (s.expires_at <= clock_timestamp() OR s.state = 'EXPIRED')
		LIMIT 100`)
	if err != nil {
		return res, err
	}
	var expired []struct {
		pk       int64
		key      string
		gwID     string
		childID  string
		tenantID string
	}
	for sRows.Next() {
		var x struct {
			pk       int64
			key      string
			gwID     string
			childID  string
			tenantID string
		}
		if err := sRows.Scan(&x.pk, &x.key, &x.gwID, &x.childID, &x.tenantID); err == nil {
			expired = append(expired, x)
		}
	}
	sRows.Close()
	for _, x := range expired {
		if x.key != "" {
			if err := store.Delete(ctx, x.key); err != nil {
				continue
			}
		}
		// F01 + R01: Acquire Rank 0 and lock parent event + snapshot rows BEFORE deleting
		// detections so concurrent CompleteInferenceJob cannot insert surviving detections
		// after the DELETE runs under READ COMMITTED.
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return res, err
		}
		if err := setBoundedTxTimeouts(ctx, tx); err != nil {
			_ = tx.Rollback(ctx)
			return res, err
		}
		// Rank 0: per-gateway advisory lock (matches CompleteInferenceJob).
		if _, err := tx.Exec(ctx, sqlAdvisoryLockGateway, x.gwID); err != nil {
			_ = tx.Rollback(ctx)
			return res, err
		}
		// Rank 7: lock parent event and snapshot rows before deleting child detections.
		var lockedPK int64
		if err := tx.QueryRow(ctx, `
			SELECT e.event_pk
			FROM gateway_motion_events e
			JOIN gateway_snapshot_objects s ON s.event_pk = e.event_pk
			WHERE e.event_pk = $1
			ORDER BY e.event_pk ASC FOR UPDATE`, x.pk).Scan(&lockedPK); err != nil {
			_ = tx.Rollback(ctx)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return res, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM gateway_event_detections WHERE event_pk = $1`, x.pk); err != nil {
			_ = tx.Rollback(ctx)
			return res, err
		}
		if _, err := tx.Exec(ctx, `UPDATE gateway_snapshot_objects SET state = 'DELETED', deleted_at = clock_timestamp(), updated_at = clock_timestamp() WHERE event_pk = $1`, x.pk); err != nil {
			_ = tx.Rollback(ctx)
			return res, err
		}
		if _, err := tx.Exec(ctx, `UPDATE gateway_motion_events SET state = 'DELETED', updated_at = clock_timestamp() WHERE event_pk = $1`, x.pk); err != nil {
			_ = tx.Rollback(ctx)
			return res, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO gateway_analytics_audit_events (event_type, gateway_id, child_id, tenant_id, event_pk, created_at) VALUES ($1,$2,$3,$4,$5,clock_timestamp())`,
			AuditAnalyticsSnapshotDeleted, x.gwID, x.childID, x.tenantID, x.pk); err != nil {
			_ = tx.Rollback(ctx)
			return res, err
		}
		if err := tx.Commit(ctx); err != nil {
			return res, err
		}
		res.DeletedObjects++
	}
	return res, nil
}
