package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"isp_management_abstraction/internal/repository/postgres"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestPhase3PostgresInferenceLiveIntegration verifies migrations/008_gateway_detections.sql
// and PostgresEventStore's InferenceOutboxStore implementation against live PostgreSQL 16:
//   - ClaimPendingInference (FOR UPDATE SKIP LOCKED, monotonic ClaimGen)
//   - Stale-claim lease recovery & superseded worker fencing (ErrStaleClaim)
//   - InferenceWorker end-to-end with durable detections inheriting exact parent expires_at
//   - Mid-flight policy bump discards detections & writes analytics.inference_cancelled
//
// Enable with: GATEWAY_TEST_POSTGRES_DSN="postgres://postgres:postgres@127.0.0.1:<port>/postgres?sslmode=disable"
func TestPhase3PostgresInferenceLiveIntegration(t *testing.T) {
	dsn := os.Getenv("GATEWAY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("GATEWAY_TEST_POSTGRES_DSN not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	schema := "p3_live_" + time.Now().UTC().Format("150405")
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	}()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	sPool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer sPool.Close()

	migDir := filepath.Join("..", "..", "..", "migrations")
	if err := postgres.Migrate(ctx, sPool, migDir); err != nil {
		t.Fatalf("postgres.Migrate (001-008): %v", err)
	}

	const (
		gwID      = "gw-p3-live"
		childID   = "cam-p3-001"
		bindingID = "bind-p3-001"
		tenantID  = "tenant-p3"
		siteID    = "site-p3"
		sessID    = "sess-p3-1"
	)
	fp := testHexFP("gw-p3-live-cert")
	now := time.Now().UTC()
	if _, err := sPool.Exec(ctx, `
		INSERT INTO gateway_credentials (
			gateway_id, tenant_id, site_id, credential_version, cert_fingerprint_sha256,
			serial_number, san_uri, state, not_before, not_after
		) VALUES ($1,$2,$3,1,$4,'bb',$5,'active',$6,$7)`,
		gwID, tenantID, siteID, fp, ExpectedSANURI(gwID), now.Add(-time.Hour), now.Add(24*time.Hour),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := sPool.Exec(ctx, `
		INSERT INTO gateway_active_sessions (
			gateway_id, session_id, cert_fingerprint_sha256, auth_epoch, subprotocol, lease_until
		) VALUES ($1,$2,$3,1,$4,$5)`,
		gwID, sessID, fp, SubprotocolV2, now.Add(10*time.Minute),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := sPool.Exec(ctx, `
		INSERT INTO gateway_bindings (
			binding_id, gateway_id, tenant_id, site_id, local_source_id, child_id,
			binding_revision, state, profiles, operator_confirmation_ref
		) VALUES ($1,$2,$3,$4,'src-1',$5,1,'active','[{"local_profile_id":"main","profile_id":"main"}]'::jsonb,'op-1')`,
		bindingID, gwID, tenantID, siteID, childID,
	); err != nil {
		t.Fatal(err)
	}

	es := NewPostgresEventStore(sPool)
	snaps := NewMemorySnapshotStore()
	jpeg := makeSyntheticJPEGWithDims(512, 640, 360)
	sum := sha256.Sum256(jpeg)
	shaHex := hex.EncodeToString(sum[:])

	if _, err := es.UpdateAnalyticsPolicy(ctx, AnalyticsPolicyRecord{
		BindingID:        bindingID,
		AnalyticsEnabled: true,
		CooldownSeconds:  10,
	}, "admin-p3"); err != nil {
		t.Fatal(err)
	}
	if err := es.GrantCameraEntitlement(ctx, CameraEntitlementRecord{
		SubscriberID: "sub-p3",
		BindingID:    bindingID,
		Scope:        "owner",
	}); err != nil {
		t.Fatal(err)
	}

	uploadEvent := func(eventID string) int64 {
		t.Helper()
		ack, err := es.IssueMotionEventGrant(ctx, gwID, fp, sessID, 1, ChildMotionEventPayload{
			EventID:           eventID,
			ChildID:           childID,
			BindingRevision:   1,
			MaskPolicyVersion: 1,
			CapturedAt:        FormatUTC(now),
			MotionScore:       0.85,
			SnapshotBytes:     len(jpeg),
			SnapshotSHA256:    shaHex,
			Width:             640,
			Height:            360,
		})
		if err != nil || ack.Status != EventStateGrantIssued {
			t.Fatalf("IssueMotionEventGrant(%s): ack=%+v err=%v", eventID, ack, err)
		}
		adm, err := es.BeginUploadAttempt(ctx, hashToken(ack.UploadGrant), gwID, fp)
		if err != nil {
			t.Fatal(err)
		}
		if err := snaps.PutImmutable(ctx, adm.StagingKey, jpeg); err != nil {
			t.Fatal(err)
		}
		tx1, err := es.CommitUploadTX1(ctx, adm.AttemptID, gwID, fp, shaHex, len(jpeg), 640, 360)
		if err != nil {
			t.Fatal(err)
		}
		if err := snaps.CopyImmutable(ctx, tx1.StagingKey, tx1.FinalKey); err != nil {
			t.Fatal(err)
		}
		if err := snaps.Delete(ctx, tx1.StagingKey); err != nil {
			t.Fatal(err)
		}
		if err := es.PromoteUploadTX2(ctx, tx1.EventPK, tx1.AcceptedAttemptID, gwID, fp); err != nil {
			t.Fatal(err)
		}
		return tx1.EventPK
	}

	// 1. Stale claim + reclaim + superseded ClaimGen fencing + durable detections.
	evPK1 := uploadEvent("evt-p3-pg-1")
	staleJobs, err := es.ClaimPendingInference(ctx, 1, 3)
	if err != nil || len(staleJobs) != 1 || staleJobs[0].ClaimGen != 1 {
		t.Fatalf("expected 1 claimed job gen=1, got %+v err=%v", staleJobs, err)
	}
	// Backdate updated_at past claim lease to simulate crashed worker.
	if _, err := sPool.Exec(ctx, `UPDATE gateway_inference_outbox SET updated_at = clock_timestamp() - interval '60 seconds' WHERE event_pk = $1`, evPK1); err != nil {
		t.Fatal(err)
	}
	worker, err := NewInferenceWorker(InferenceWorkerConfig{
		Store:     es,
		Snapshots: snaps,
		Backend:   &SyntheticInferenceBackend{},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := worker.ProcessOnce(ctx)
	if err != nil || res.Claimed != 1 || res.Completed != 1 {
		t.Fatalf("reclaim + complete failed: res=%+v err=%v", res, err)
	}
	// Superseded worker (ClaimGen=1) MUST be rejected with ErrStaleClaim.
	if err := es.CompleteInferenceJob(ctx, evPK1, 1, nil); !errors.Is(err, ErrStaleClaim) {
		t.Fatalf("expected ErrStaleClaim on old ClaimGen=1, got %v", err)
	}
	if err := es.FailInferenceJob(ctx, evPK1, 1, 3); !errors.Is(err, ErrStaleClaim) {
		t.Fatalf("expected ErrStaleClaim on old FailInferenceJob, got %v", err)
	}
	// Durable detections are populated on GetSubscriberEvent itself (R1) and match exact parent expires_at.
	evView, err := es.GetSubscriberEvent(ctx, tenantID, "sub-p3", childID, "evt-p3-pg-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(evView.Detections) != 1 {
		t.Fatalf("GetSubscriberEvent Detections: got %d want 1 (%+v)", len(evView.Detections), evView.Detections)
	}
	if !evView.Detections[0].ExpiresAt.Equal(evView.ExpiresAt) {
		t.Fatalf("GetSubscriberEvent detection expires_at mismatch: got %v want %v", evView.Detections[0].ExpiresAt, evView.ExpiresAt)
	}
	dets, err := es.GetEventDetections(ctx, tenantID, "sub-p3", childID, "evt-p3-pg-1")
	if err != nil || len(dets) != 1 {
		t.Fatalf("GetEventDetections: dets=%+v err=%v", dets, err)
	}
	if !dets[0].ExpiresAt.Equal(evView.ExpiresAt) {
		t.Fatalf("detection expires_at mismatch: got %v want %v", dets[0].ExpiresAt, evView.ExpiresAt)
	}

	// 2. Mid-flight policy bump discards detections & writes analytics.inference_cancelled.
	evPK2 := uploadEvent("evt-p3-pg-2")
	cancelWorker, err := NewInferenceWorker(InferenceWorkerConfig{
		Store:     es,
		Snapshots: snaps,
		Backend: &SyntheticInferenceBackend{
			OnDetect: func(ctx context.Context, _ []byte, w, h int) ([]Detection, error) {
				if _, pErr := es.UpdateAnalyticsPolicy(ctx, AnalyticsPolicyRecord{
					BindingID:        bindingID,
					AnalyticsEnabled: false,
					CooldownSeconds:  10,
				}, "admin-p3"); pErr != nil {
					return nil, pErr
				}
				return []Detection{{
					Label: "person", Confidence: 0.9,
					BBox:           NormalizedRect{X: 0.1, Y: 0.1, W: 0.2, H: 0.2},
					ReferenceWidth: w, ReferenceHeight: h, CoordinateSpace: CoordinateSpaceRedactedSnapshot,
				}}, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	res2, err := cancelWorker.ProcessOnce(ctx)
	if err != nil || res2.Cancelled != 1 {
		t.Fatalf("expected cancelled=1 on mid-flight disable, got res=%+v err=%v", res2, err)
	}
	var obState string
	if err := sPool.QueryRow(ctx, `SELECT state FROM gateway_inference_outbox WHERE event_pk = $1`, evPK2).Scan(&obState); err != nil || obState != "CANCELLED_REVOKED" {
		t.Fatalf("expected CANCELLED_REVOKED, got %q err=%v", obState, err)
	}
	var detCount int
	if err := sPool.QueryRow(ctx, `SELECT count(*) FROM gateway_event_detections WHERE event_pk = $1`, evPK2).Scan(&detCount); err != nil || detCount != 0 {
		t.Fatalf("expected 0 detections for cancelled event, got %d err=%v", detCount, err)
	}

	// Explicit audit persistence assertions for completed + cancelled inference.
	var completedAudits, cancelledAudits int
	if err := sPool.QueryRow(ctx, `SELECT count(*) FROM gateway_analytics_audit_events WHERE event_type = $1 AND event_pk = $2`, AuditAnalyticsInferenceCompleted, evPK1).Scan(&completedAudits); err != nil || completedAudits != 1 {
		t.Fatalf("expected 1 analytics.inference_completed audit for evPK1, got %d err=%v", completedAudits, err)
	}
	if err := sPool.QueryRow(ctx, `SELECT count(*) FROM gateway_analytics_audit_events WHERE event_type = $1 AND event_pk = $2`, AuditAnalyticsInferenceCancelled, evPK2).Scan(&cancelledAudits); err != nil || cancelledAudits != 1 {
		t.Fatalf("expected 1 analytics.inference_cancelled audit for evPK2, got %d err=%v", cancelledAudits, err)
	}

	// F03: GetEventDetections delegates to GetSubscriberEvent; revoked entitlement returns ErrNotFound.
	if err := es.RevokeCameraEntitlement(ctx, "sub-p3", bindingID); err != nil {
		t.Fatal(err)
	}
	if _, err := es.GetEventDetections(ctx, tenantID, "sub-p3", childID, "evt-p3-pg-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after entitlement revoke, got %v", err)
	}
	if err := es.GrantCameraEntitlement(ctx, CameraEntitlementRecord{SubscriberID: "sub-p3", BindingID: bindingID, Scope: "owner"}); err != nil {
		t.Fatal(err)
	}

	// F01: Expired detections are physically deleted by SweepExpiredAndOrphans (and audit persisted).
	if _, err := sPool.Exec(ctx, `UPDATE gateway_snapshot_objects SET expires_at = clock_timestamp() - interval '1 minute' WHERE event_pk = $1`, evPK1); err != nil {
		t.Fatal(err)
	}
	sr, err := es.SweepExpiredAndOrphans(ctx, snaps)
	if err != nil || sr.DeletedObjects != 1 {
		t.Fatalf("SweepExpiredAndOrphans: res=%+v err=%v", sr, err)
	}
	var postSweepDetCount int
	if err := sPool.QueryRow(ctx, `SELECT count(*) FROM gateway_event_detections WHERE event_pk = $1`, evPK1).Scan(&postSweepDetCount); err != nil || postSweepDetCount != 0 {
		t.Fatalf("F01: expected 0 detections after sweep, got %d err=%v", postSweepDetCount, err)
	}
	var deletedAudits int
	if err := sPool.QueryRow(ctx, `SELECT count(*) FROM gateway_analytics_audit_events WHERE event_type = $1 AND event_pk = $2`, AuditAnalyticsSnapshotDeleted, evPK1).Scan(&deletedAudits); err != nil || deletedAudits != 1 {
		t.Fatalf("expected 1 analytics.snapshot_deleted audit for evPK1, got %d err=%v", deletedAudits, err)
	}

	// Re-enable analytics for F04 + F02 + R2 delete-rollback tests.
	if _, err := es.UpdateAnalyticsPolicy(ctx, AnalyticsPolicyRecord{
		BindingID:        bindingID,
		AnalyticsEnabled: true,
		CooldownSeconds:  10,
	}, "admin-p3"); err != nil {
		t.Fatal(err)
	}
	uploadEventV3 := func(eventID string) int64 {
		t.Helper()
		ack, err := es.IssueMotionEventGrant(ctx, gwID, fp, sessID, 1, ChildMotionEventPayload{
			EventID: eventID, ChildID: childID, BindingRevision: 1, MaskPolicyVersion: 3,
			CapturedAt: FormatUTC(now), MotionScore: 0.9, SnapshotBytes: len(jpeg),
			SnapshotSHA256: shaHex, Width: 640, Height: 360,
		})
		if err != nil || ack.Status != EventStateGrantIssued {
			t.Fatalf("IssueMotionEventGrant(%s): ack=%+v err=%v", eventID, ack, err)
		}
		adm, err := es.BeginUploadAttempt(ctx, hashToken(ack.UploadGrant), gwID, fp)
		if err != nil {
			t.Fatal(err)
		}
		if err := snaps.PutImmutable(ctx, adm.StagingKey, jpeg); err != nil {
			t.Fatal(err)
		}
		tx1, err := es.CommitUploadTX1(ctx, adm.AttemptID, gwID, fp, shaHex, len(jpeg), 640, 360)
		if err != nil {
			t.Fatal(err)
		}
		if err := snaps.CopyImmutable(ctx, tx1.StagingKey, tx1.FinalKey); err != nil {
			t.Fatal(err)
		}
		if err := snaps.Delete(ctx, tx1.StagingKey); err != nil {
			t.Fatal(err)
		}
		if err := es.PromoteUploadTX2(ctx, tx1.EventPK, tx1.AcceptedAttemptID, gwID, fp); err != nil {
			t.Fatal(err)
		}
		return tx1.EventPK
	}

	// F04 + active-dispatched ClaimGen fencing: repeated worker crashes exhaust maxAttempts -> FAILED.
	evPK3 := uploadEventV3("evt-p3-pg-crashloop")
	for attempt := 1; attempt <= 3; attempt++ {
		claimed, err := es.ClaimPendingInference(ctx, 1, 3)
		if err != nil || len(claimed) != 1 || claimed[0].Attempts != attempt {
			t.Fatalf("crash attempt %d: got %+v err=%v", attempt, claimed, err)
		}
		if attempt == 2 {
			// Verify ClaimGen=1 is fenced while ClaimGen=2 is still actively DISPATCHED.
			if err := es.CompleteInferenceJob(ctx, evPK3, 1, nil); !errors.Is(err, ErrStaleClaim) {
				t.Fatalf("expected ErrStaleClaim while ClaimGen=2 is DISPATCHED, got %v", err)
			}
		}
		if _, err := sPool.Exec(ctx, `UPDATE gateway_inference_outbox SET updated_at = clock_timestamp() - interval '60 seconds' WHERE event_pk = $1`, evPK3); err != nil {
			t.Fatal(err)
		}
	}
	none, err := es.ClaimPendingInference(ctx, 1, 3)
	if err != nil || len(none) != 0 {
		t.Fatalf("F04: expected 0 jobs after maxAttempts crashes, got %+v err=%v", none, err)
	}
	if err := sPool.QueryRow(ctx, `SELECT state FROM gateway_inference_outbox WHERE event_pk = $1`, evPK3).Scan(&obState); err != nil || obState != "FAILED" {
		t.Fatalf("F04: expected FAILED after maxAttempts crashes, got %q err=%v", obState, err)
	}

	// F02: lock_timeout in CompleteInferenceJob propagates raw PG error (NOT ErrStaleClaim).
	evPK4 := uploadEventV3("evt-p3-pg-lockerr")
	claimed4, err := es.ClaimPendingInference(ctx, 1, 3)
	if err != nil || len(claimed4) != 1 {
		t.Fatalf("claim evPK4: got %+v err=%v", claimed4, err)
	}
	blocker, err := sPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blocker.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		_ = blocker.Rollback(ctx)
		t.Fatal(err)
	}
	lockErr := es.CompleteInferenceJob(ctx, evPK4, claimed4[0].ClaimGen, nil)
	_ = blocker.Rollback(ctx)
	if lockErr == nil || errors.Is(lockErr, ErrStaleClaim) {
		t.Fatalf("F02: expected non-ErrStaleClaim PG lock timeout error, got %v", lockErr)
	}

	// R2 follow-up: failing detection delete rolls back CancelInferenceJob cleanly.
	if _, err := sPool.Exec(ctx, `
		CREATE OR REPLACE FUNCTION deny_det_delete() RETURNS trigger AS $$
		BEGIN RAISE EXCEPTION 'injected delete failure'; END;
		$$ LANGUAGE plpgsql;
		CREATE TRIGGER trg_deny_det_delete BEFORE DELETE ON gateway_event_detections
		FOR EACH ROW EXECUTE FUNCTION deny_det_delete();`); err != nil {
		t.Fatal(err)
	}
	if _, err := sPool.Exec(ctx, `
		INSERT INTO gateway_event_detections (
			event_pk, label, confidence, bbox_x, bbox_y, bbox_w, bbox_h,
			reference_width, reference_height, coordinate_space, expires_at
		) VALUES ($1,'person',0.9,0.1,0.1,0.2,0.2,640,360,'redacted_snapshot',clock_timestamp() + interval '1 hour')`, evPK4); err != nil {
		t.Fatal(err)
	}
	cancelErr := es.CancelInferenceJob(ctx, evPK4, claimed4[0].ClaimGen, CodeAnalyticsDisabled)
	if cancelErr == nil {
		t.Fatal("expected CancelInferenceJob to fail when detection delete trigger raises")
	}
	if err := sPool.QueryRow(ctx, `SELECT state FROM gateway_inference_outbox WHERE event_pk = $1`, evPK4).Scan(&obState); err != nil || obState != "DISPATCHED" {
		t.Fatalf("expected outbox rolled back to DISPATCHED after delete failure, got %q err=%v", obState, err)
	}
	_, _ = sPool.Exec(ctx, `DROP TRIGGER trg_deny_det_delete ON gateway_event_detections; DROP FUNCTION deny_det_delete();`)

	// R04: Non-default maxAttempts=2 and maxAttempts=5 work identically in PostgreSQL.
	for _, maxAtt := range []int{2, 5} {
		evID := "evt-p3-pg-maxatt-" + string(rune('0'+maxAtt))
		evPK := uploadEventV3(evID)
		for a := 1; a <= maxAtt; a++ {
			claimed, err := es.ClaimPendingInference(ctx, 1, maxAtt)
			if err != nil || len(claimed) != 1 || claimed[0].Attempts != a {
				t.Fatalf("PG maxAttempts=%d attempt %d: got %+v err=%v", maxAtt, a, claimed, err)
			}
			if _, err := sPool.Exec(ctx, `UPDATE gateway_inference_outbox SET updated_at = clock_timestamp() - interval '60 seconds' WHERE event_pk = $1`, evPK); err != nil {
				t.Fatal(err)
			}
		}
		if none, err := es.ClaimPendingInference(ctx, 1, maxAtt); err != nil || len(none) != 0 {
			t.Fatalf("PG maxAttempts=%d: expected 0 jobs after exhaustion, got %+v err=%v", maxAtt, none, err)
		}
		if err := sPool.QueryRow(ctx, `SELECT state FROM gateway_inference_outbox WHERE event_pk = $1`, evPK).Scan(&obState); err != nil || obState != "FAILED" {
			t.Fatalf("PG maxAttempts=%d: expected FAILED, got %q err=%v", maxAtt, obState, err)
		}
	}

	// R03: Two authorized historical events sharing (tenant, subscriber, child, event_id)
	// across binding_revision=1 and 2 must NOT mix metadata and detections.
	var dupPK1, dupPK2 int64
	if err := sPool.QueryRow(ctx, `
		INSERT INTO gateway_motion_events (
			gateway_id, child_id, binding_id, tenant_id, site_id, binding_revision,
			event_id, request_payload_hash, session_id, auth_epoch, mask_policy_version,
			motion_score, width, height, state, captured_at, expires_at
		) VALUES ($1,$2,$3,$4,$5,1,'evt-shared-id',$6,$7,1,3,0.1,640,360,'AVAILABLE',clock_timestamp(),clock_timestamp()+interval '1 hour')
		RETURNING event_pk`, gwID, childID, bindingID, tenantID, siteID, shaHex, sessID).Scan(&dupPK1); err != nil {
		t.Fatal(err)
	}
	if err := sPool.QueryRow(ctx, `
		INSERT INTO gateway_motion_events (
			gateway_id, child_id, binding_id, tenant_id, site_id, binding_revision,
			event_id, request_payload_hash, session_id, auth_epoch, mask_policy_version,
			motion_score, width, height, state, captured_at, expires_at
		) VALUES ($1,$2,$3,$4,$5,2,'evt-shared-id',$6,$7,1,3,0.9,640,360,'AVAILABLE',clock_timestamp(),clock_timestamp()+interval '1 hour')
		RETURNING event_pk`, gwID, childID, bindingID, tenantID, siteID, shaHex, sessID).Scan(&dupPK2); err != nil {
		t.Fatal(err)
	}
	for _, pk := range []struct {
		id  int64
		lbl string
	}{{dupPK1, "vehicle"}, {dupPK2, "person"}} {
		if _, err := sPool.Exec(ctx, `
			INSERT INTO gateway_upload_attempts (attempt_id, event_pk, grant_id, staging_key, state)
			SELECT 'att-'||($1::bigint)::text, $1::bigint, grant_id, 'staging/'||($1::bigint)::text||'.jpg', 'ACCEPTED'
			FROM gateway_snapshot_upload_grants LIMIT 1`, pk.id); err != nil {
			t.Fatal(err)
		}
		if _, err := sPool.Exec(ctx, `
			INSERT INTO gateway_snapshot_objects (event_pk, accepted_attempt_id, final_key, sha256_hex, byte_size, width, height, state, expires_at)
			VALUES ($1::bigint, 'att-'||($1::bigint)::text, 'final/'||($1::bigint)::text||'.jpg', $2, 100, 640, 360, 'AVAILABLE', clock_timestamp()+interval '1 hour')`, pk.id, shaHex); err != nil {
			t.Fatal(err)
		}
		if _, err := sPool.Exec(ctx, `
			INSERT INTO gateway_event_detections (event_pk, label, confidence, bbox_x, bbox_y, bbox_w, bbox_h, reference_width, reference_height, coordinate_space, expires_at)
			VALUES ($1, $2, 0.9, 0.1, 0.1, 0.2, 0.2, 640, 360, 'redacted_snapshot', clock_timestamp()+interval '1 hour')`, pk.id, pk.lbl); err != nil {
			t.Fatal(err)
		}
	}
	singleView, err := es.GetSubscriberEvent(ctx, tenantID, "sub-p3", childID, "evt-shared-id")
	if err != nil {
		t.Fatal(err)
	}
	if singleView.EventPK != dupPK2 || len(singleView.Detections) != 1 || singleView.Detections[0].Label != "person" {
		t.Fatalf("R03: expected strictly newest event (pk=%d, label=person), got %+v", dupPK2, singleView)
	}
	snapKey, err := es.GetSubscriberSnapshotKey(ctx, tenantID, "sub-p3", childID, "evt-shared-id")
	if err != nil || snapKey != "final/"+singleView.EventID && snapKey == "" {
		t.Fatalf("R03: GetSubscriberSnapshotKey error=%v key=%q", err, snapKey)
	}
	wantKeyRow := ""
	if err := sPool.QueryRow(ctx, `SELECT final_key FROM gateway_snapshot_objects WHERE event_pk = $1`, dupPK2).Scan(&wantKeyRow); err != nil {
		t.Fatal(err)
	}
	if snapKey != wantKeyRow {
		t.Fatalf("R03: snapshot key %q does not match newest event pk=%d key %q", snapKey, dupPK2, wantKeyRow)
	}

	// R01: Two-connection PG 16 test: uncommitted detection insert holding Rank 0/7
	// while SweepExpiredAndOrphans runs must leave ZERO surviving detections once both finish.
	evPKR01 := uploadEventV3("evt-p3-pg-r01")
	if _, err := sPool.Exec(ctx, `UPDATE gateway_snapshot_objects SET expires_at = clock_timestamp() - interval '1 minute' WHERE event_pk = $1`, evPKR01); err != nil {
		t.Fatal(err)
	}
	compTx, err := sPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := compTx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		_ = compTx.Rollback(ctx)
		t.Fatal(err)
	}
	var lpk int64
	if err := compTx.QueryRow(ctx, `SELECT event_pk FROM gateway_motion_events WHERE event_pk = $1 FOR UPDATE`, evPKR01).Scan(&lpk); err != nil {
		_ = compTx.Rollback(ctx)
		t.Fatal(err)
	}
	if _, err := compTx.Exec(ctx, `
		INSERT INTO gateway_event_detections (event_pk, label, confidence, bbox_x, bbox_y, bbox_w, bbox_h, reference_width, reference_height, coordinate_space, expires_at)
		VALUES ($1, 'package', 0.88, 0.2, 0.2, 0.2, 0.2, 640, 360, 'redacted_snapshot', clock_timestamp()+interval '1 hour')`, evPKR01); err != nil {
		_ = compTx.Rollback(ctx)
		t.Fatal(err)
	}
	sweepErrCh := make(chan error, 1)
	go func() {
		_, err := es.SweepExpiredAndOrphans(ctx, snaps)
		sweepErrCh <- err
	}()
	time.Sleep(150 * time.Millisecond) // sweeper blocks on Rank 0/7
	if err := compTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-sweepErrCh; err != nil {
		t.Fatalf("R01 sweeper error: %v", err)
	}
	var r01Count int
	if err := sPool.QueryRow(ctx, `SELECT count(*) FROM gateway_event_detections WHERE event_pk = $1`, evPKR01).Scan(&r01Count); err != nil || r01Count != 0 {
		t.Fatalf("R01: expected 0 surviving detections after concurrent commit+sweep, got %d err=%v", r01Count, err)
	}

	// GR01 / GR02 / GR03: Valid unconsumed grant is NEVER replaced prematurely;
	// expired unconsumed grant IS replaced when requested within event max age.
	ackGR, err := es.IssueMotionEventGrant(ctx, gwID, fp, sessID, 1, ChildMotionEventPayload{
		EventID: "evt-pg-gr01", ChildID: childID, BindingRevision: 1, MaskPolicyVersion: 3,
		CapturedAt: FormatUTC(now), MotionScore: 0.7, SnapshotBytes: len(jpeg),
		SnapshotSHA256: shaHex, Width: 640, Height: 360,
	})
	if err != nil || ackGR.Status != EventStateGrantIssued {
		t.Fatalf("GR01 issue grant: ack=%+v err=%v", ackGR, err)
	}
	stValid, err := es.GetEventStatus(ctx, gwID, fp, sessID, 1, EventStatusRequestPayload{
		EventID: "evt-pg-gr01", ChildID: childID, BindingRevision: 1, RequestReplacementGrant: true,
	})
	if err != nil || stValid.State != EventStateGrantIssued || stValid.ReasonCode != "" || stValid.UploadGrant != "" || stValid.GrantID != ackGR.GrantID || stValid.ExpiresAt == "" {
		t.Fatalf("GR02 expected no premature replacement (same grant_id=%s, empty upload_grant), got %+v err=%v", ackGR.GrantID, stValid, err)
	}
	// Expire the grant while event remains within 60s max age.
	if _, err := sPool.Exec(ctx, `UPDATE gateway_snapshot_upload_grants SET expires_at = clock_timestamp() - interval '1 second' WHERE grant_id = $1`, ackGR.GrantID); err != nil {
		t.Fatal(err)
	}
	stExp, err := es.GetEventStatus(ctx, gwID, fp, sessID, 1, EventStatusRequestPayload{
		EventID: "evt-pg-gr01", ChildID: childID, BindingRevision: 1, RequestReplacementGrant: false,
	})
	if err != nil || stExp.State != EventStateGrantIssued || stExp.ReasonCode != CodeGrantExpired || stExp.UploadGrant != "" {
		t.Fatalf("GR03 expected GRANT_EXPIRED when not requesting replacement, got %+v err=%v", stExp, err)
	}
	stRep, err := es.GetEventStatus(ctx, gwID, fp, sessID, 1, EventStatusRequestPayload{
		EventID: "evt-pg-gr01", ChildID: childID, BindingRevision: 1, RequestReplacementGrant: true,
	})
	if err != nil || stRep.State != EventStateGrantIssued || stRep.UploadGrant == "" || stRep.GrantID == ackGR.GrantID {
		t.Fatalf("GR03 expected fresh replacement grant after expiry, got %+v err=%v", stRep, err)
	}

	// F02: All grants revoked -> must return GRANT_REVOKED and NEVER mint a replacement.
	if _, err := sPool.Exec(ctx, `
		UPDATE gateway_snapshot_upload_grants SET revoked_at = clock_timestamp(), revoke_reason = 'GRANT_REVOKED'
		WHERE grant_id = $1`, stRep.GrantID); err != nil {
		t.Fatal(err)
	}
	for _, wantRep := range []bool{false, true} {
		stAllRev, err := es.GetEventStatus(ctx, gwID, fp, sessID, 1, EventStatusRequestPayload{
			EventID: "evt-pg-gr01", ChildID: childID, BindingRevision: 1, RequestReplacementGrant: wantRep,
		})
		if err != nil || stAllRev.ReasonCode != CodeGrantRevoked || stAllRev.UploadGrant != "" {
			t.Fatalf("F02 all-revoked (replace=%v): expected GRANT_REVOKED with no grant, got %+v err=%v", wantRep, stAllRev, err)
		}
	}

	// F02: GRANT_ISSUED event with zero grant records -> must return GRANT_REVOKED and NEVER mint a replacement.
	if _, err := sPool.Exec(ctx, `
		DELETE FROM gateway_snapshot_upload_grants WHERE grant_id IN ($1, $2)`, ackGR.GrantID, stRep.GrantID); err != nil {
		t.Fatal(err)
	}
	for _, wantRep := range []bool{false, true} {
		stNoGrant, err := es.GetEventStatus(ctx, gwID, fp, sessID, 1, EventStatusRequestPayload{
			EventID: "evt-pg-gr01", ChildID: childID, BindingRevision: 1, RequestReplacementGrant: wantRep,
		})
		if err != nil || stNoGrant.ReasonCode != CodeGrantRevoked || stNoGrant.UploadGrant != "" {
			t.Fatalf("F02 zero-grants (replace=%v): expected GRANT_REVOKED with no grant, got %+v err=%v", wantRep, stNoGrant, err)
		}
	}

	// R2: Live PG 16 single-statement ListSubscriberEvents distinguishes authorized-empty (nil err, len 0)
	// from missing/revoked entitlement (ErrNotFound -> opaque 404).
	if _, err := es.ListSubscriberEvents(ctx, tenantID, "sub-no-ent-r2", childID, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("R2 unentitled PG list: expected ErrNotFound, got %v", err)
	}
	if _, err := sPool.Exec(ctx, `
		INSERT INTO gateway_camera_entitlements (subscriber_id, binding_id, tenant_id, site_id, child_id, scope)
		VALUES ('sub-empty-r2', $1, $2, $3, $4, 'viewer')`, bindingID, tenantID, siteID, childID); err != nil {
		t.Fatal(err)
	}
	if _, err := sPool.Exec(ctx, `
		UPDATE gateway_snapshot_objects SET state = 'DELETED', deleted_at = clock_timestamp()
		WHERE event_pk IN (SELECT event_pk FROM gateway_motion_events WHERE binding_id = $1)`, bindingID); err != nil {
		t.Fatal(err)
	}
	emptyList, err := es.ListSubscriberEvents(ctx, tenantID, "sub-empty-r2", childID, 10)
	if err != nil || len(emptyList) != 0 {
		t.Fatalf("R2 authorized-empty PG list: expected 0 events nil err, got %d err=%v", len(emptyList), err)
	}
}
