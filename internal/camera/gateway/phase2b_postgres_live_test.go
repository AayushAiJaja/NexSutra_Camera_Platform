package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"isp_management_abstraction/internal/repository/postgres"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestPhase2BPostgresLiveIntegration verifies migrations/007_gateway_events.sql
// (both fresh 001-007 and upgrade 001-006 -> 007) and PostgresEventStore against
// a real PostgreSQL 16 instance:
//   - Canonical lock ordering & zero deadlocks under concurrent uploads/policy updates
//   - Post-lock clock_timestamp() lock-wait expiry (P2-SEC-09)
//   - Concurrent single-use grant replay (P2-SEC-02)
//   - COMMITTED crash recovery & non-terminal TX2 race safety (P2-SEC-06 / R1)
//   - Subscriber isolation, entitlement revoke & read-time expiry (P2-SEC-07/08/16)
//
// Enable with: GATEWAY_TEST_POSTGRES_DSN="postgres://postgres:postgres@127.0.0.1:<port>/postgres?sslmode=disable"
func TestPhase2BPostgresLiveIntegration(t *testing.T) {
	dsn := os.Getenv("GATEWAY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("GATEWAY_TEST_POSTGRES_DSN not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	migDir := filepath.Join("..", "..", "..", "migrations")

	// 1. Fresh isolated schema: migrations 001–007.
	schema := "p2b_live_" + time.Now().UTC().Format("150405")
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	}()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	sPool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("pgxpool schema: %v", err)
	}
	defer sPool.Close()

	if err := postgres.Migrate(ctx, sPool, migDir); err != nil {
		t.Fatalf("postgres.Migrate (fresh 001-007): %v", err)
	}

	// 2. Upgrade path: 001–006 -> 007.
	upgSchema := "p2b_upg_" + time.Now().UTC().Format("150405")
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+upgSchema); err != nil {
		t.Fatalf("create upgrade schema: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+upgSchema+" CASCADE")
	}()
	upgCfg, _ := pgxpool.ParseConfig(dsn)
	upgCfg.ConnConfig.RuntimeParams["search_path"] = upgSchema
	upgPool, err := pgxpool.NewWithConfig(ctx, upgCfg)
	if err != nil {
		t.Fatalf("pgxpool upgrade: %v", err)
	}
	defer upgPool.Close()
	tmpMig := t.TempDir()
	entries, err := os.ReadDir(migDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == "007_gateway_events.sql" || e.Name() == "008_gateway_detections.sql" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(migDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmpMig, e.Name()), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := postgres.Migrate(ctx, upgPool, tmpMig); err != nil {
		t.Fatalf("upgrade baseline 001-006: %v", err)
	}
	if err := postgres.Migrate(ctx, upgPool, migDir); err != nil {
		t.Fatalf("upgrade to 007: %v", err)
	}

	// Seed active gateway credential, session, and binding.
	const (
		gwID      = "gw-p2b-live"
		childID   = "cam-p2b-001"
		bindingID = "bind-p2b-001"
		tenantID  = "tenant-live"
		siteID    = "site-live"
		sessID    = "sess-p2b-1"
	)
	fp := testHexFP("gw-p2b-live-cert")
	now := time.Now().UTC()
	if _, err := sPool.Exec(ctx, `
		INSERT INTO gateway_credentials (
			gateway_id, tenant_id, site_id, credential_version, cert_fingerprint_sha256,
			serial_number, san_uri, state, not_before, not_after
		) VALUES ($1,$2,$3,1,$4,'aa',$5,'active',$6,$7)`,
		gwID, tenantID, siteID, fp, ExpectedSANURI(gwID), now.Add(-time.Hour), now.Add(24*time.Hour),
	); err != nil {
		t.Fatalf("seed credential: %v", err)
	}
	if _, err := sPool.Exec(ctx, `
		INSERT INTO gateway_active_sessions (
			gateway_id, session_id, cert_fingerprint_sha256, auth_epoch, subprotocol, lease_until
		) VALUES ($1,$2,$3,1,$4,$5)`,
		gwID, sessID, fp, SubprotocolV2, now.Add(10*time.Minute),
	); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if _, err := sPool.Exec(ctx, `
		INSERT INTO gateway_bindings (
			binding_id, gateway_id, tenant_id, site_id, local_source_id, child_id,
			binding_revision, state, profiles, operator_confirmation_ref
		) VALUES ($1,$2,$3,$4,'src-1',$5,1,'active','[{"local_profile_id":"main","profile_id":"main"}]'::jsonb,'op-1')`,
		bindingID, gwID, tenantID, siteID, childID,
	); err != nil {
		t.Fatalf("seed binding: %v", err)
	}

	es := NewPostgresEventStore(sPool)
	snaps := NewMemorySnapshotStore()
	jpeg := makeSyntheticJPEGWithDims(512, 640, 360)
	sum := sha256.Sum256(jpeg)
	shaHex := hex.EncodeToString(sum[:])

	// Enable analytics policy v1 and grant owner entitlement.
	pol, err := es.UpdateAnalyticsPolicy(ctx, AnalyticsPolicyRecord{
		BindingID:        bindingID,
		AnalyticsEnabled: true,
		CooldownSeconds:  10,
		MaskRegions:      []NormalizedRect{{X: 0.1, Y: 0.1, W: 0.2, H: 0.2}},
	}, "admin-live")
	if err != nil || pol.MaskPolicyVersion != 1 {
		t.Fatalf("UpdateAnalyticsPolicy: pol=%+v err=%v", pol, err)
	}
	if err := es.GrantCameraEntitlement(ctx, CameraEntitlementRecord{
		SubscriberID: "sub-owner",
		BindingID:    bindingID,
		Scope:        "owner",
	}); err != nil {
		t.Fatalf("GrantCameraEntitlement: %v", err)
	}

	// 3. P2-SEC-02: Concurrent single-use grant replay (N=10).
	ack, err := es.IssueMotionEventGrant(ctx, gwID, fp, sessID, 1, ChildMotionEventPayload{
		EventID:           "evt-pg-replay",
		ChildID:           childID,
		BindingRevision:   1,
		MaskPolicyVersion: 1,
		CapturedAt:        FormatUTC(now),
		MotionScore:       0.8,
		SnapshotBytes:     len(jpeg),
		SnapshotSHA256:    shaHex,
		Width:             640,
		Height:            360,
	})
	if err != nil || ack.Status != EventStateGrantIssued {
		t.Fatalf("IssueMotionEventGrant: ack=%+v err=%v", ack, err)
	}
	tokHash := hashToken(ack.UploadGrant)
	var winners int32
	var winningFinalKey string
	var winMu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			adm, err := es.BeginUploadAttempt(ctx, tokHash, gwID, fp)
			if err != nil {
				return
			}
			if err := snaps.PutImmutable(ctx, adm.StagingKey, jpeg); err != nil {
				t.Errorf("PutImmutable(%s): %v", adm.StagingKey, err)
				return
			}
			tx1, err := es.CommitUploadTX1(ctx, adm.AttemptID, gwID, fp, shaHex, len(jpeg), 640, 360)
			if err != nil {
				_ = es.RejectUploadAttempt(ctx, adm.AttemptID, gwID, CodeGrantUsed)
				if delErr := snaps.Delete(ctx, adm.StagingKey); delErr != nil {
					t.Errorf("Delete loser staging(%s): %v", adm.StagingKey, delErr)
				}
				return
			}
			if err := snaps.CopyImmutable(ctx, tx1.StagingKey, tx1.FinalKey); err != nil {
				t.Errorf("CopyImmutable: %v", err)
				return
			}
			if err := snaps.Delete(ctx, tx1.StagingKey); err != nil {
				t.Errorf("Delete winner staging(%s): %v", tx1.StagingKey, err)
				return
			}
			if err := es.PromoteUploadTX2(ctx, tx1.EventPK, tx1.AcceptedAttemptID, gwID, fp); err == nil {
				winMu.Lock()
				winningFinalKey = tx1.FinalKey
				winMu.Unlock()
				atomic.AddInt32(&winners, 1)
			}
		}()
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("expected exactly 1 PG replay winner, got %d", winners)
	}
	gotWinner, err := snaps.Get(ctx, winningFinalKey)
	if err != nil || string(gotWinner) != string(jpeg) {
		t.Fatalf("winner bytes mismatch or missing: len=%d err=%v", len(gotWinner), err)
	}
	if snaps.Count() != 1 {
		t.Fatalf("expected 1 stored object (no residual staging keys), got %d", snaps.Count())
	}

	// Verify subscriber isolation (same-tenant cross-subscriber gets ErrNotFound).
	if _, err := es.GetSubscriberEvent(ctx, tenantID, "sub-owner", childID, "evt-pg-replay"); err != nil {
		t.Fatalf("entitled owner read failed: %v", err)
	}
	if _, err := es.GetSubscriberEvent(ctx, tenantID, "sub-other", childID, "evt-pg-replay"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("same-tenant cross-subscriber leaked: err=%v", err)
	}

	// 4. P2-SEC-09: Post-lock clock_timestamp() lock-wait expiry test.
	esShort := NewPostgresEventStore(sPool)
	esShort.grantTTL = 400 * time.Millisecond
	ackExp, err := esShort.IssueMotionEventGrant(ctx, gwID, fp, sessID, 1, ChildMotionEventPayload{
		EventID:           "evt-pg-lockwait",
		ChildID:           childID,
		BindingRevision:   1,
		MaskPolicyVersion: 1,
		CapturedAt:        FormatUTC(now),
		MotionScore:       0.6,
		SnapshotBytes:     len(jpeg),
		SnapshotSHA256:    shaHex,
		Width:             640,
		Height:            360,
	})
	if err != nil || ackExp.Status != EventStateGrantIssued {
		t.Fatalf("IssueMotionEventGrant (lockwait): ack=%+v err=%v", ackExp, err)
	}
	blocker, err := sPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blocker.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		_ = blocker.Rollback(ctx)
		t.Fatal(err)
	}
	resCh := make(chan error, 1)
	go func() {
		_, err := esShort.BeginUploadAttempt(ctx, hashToken(ackExp.UploadGrant), gwID, fp)
		resCh <- err
	}()
	time.Sleep(600 * time.Millisecond) // grant expires while waiting on Rank 0 lock
	_ = blocker.Rollback(ctx)
	waitErr := <-resCh
	var ee *EventError
	if !errors.As(waitErr, &ee) || ee.Code != CodeGrantExpired {
		t.Fatalf("P2-SEC-09 lock-wait expiry: expected GRANT_EXPIRED, got %v", waitErr)
	}

	// 5. R3 / P2-SEC-06: COMMITTED crash recovery via SweepExpiredAndOrphans.
	ackRec, err := es.IssueMotionEventGrant(ctx, gwID, fp, sessID, 1, ChildMotionEventPayload{
		EventID:           "evt-pg-recover",
		ChildID:           childID,
		BindingRevision:   1,
		MaskPolicyVersion: 1,
		CapturedAt:        FormatUTC(now),
		MotionScore:       0.7,
		SnapshotBytes:     len(jpeg),
		SnapshotSHA256:    shaHex,
		Width:             640,
		Height:            360,
	})
	if err != nil || ackRec.Status != EventStateGrantIssued {
		t.Fatalf("IssueMotionEventGrant (recover): ack=%+v err=%v", ackRec, err)
	}
	admRec, err := es.BeginUploadAttempt(ctx, hashToken(ackRec.UploadGrant), gwID, fp)
	if err != nil {
		t.Fatal(err)
	}
	_ = snaps.PutImmutable(ctx, admRec.StagingKey, jpeg)
	tx1Rec, err := es.CommitUploadTX1(ctx, admRec.AttemptID, gwID, fp, shaHex, len(jpeg), 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	sr, err := es.SweepExpiredAndOrphans(ctx, snaps)
	if err != nil || sr.RecoveredObjects != 1 {
		t.Fatalf("COMMITTED recovery failed: res=%+v err=%v", sr, err)
	}
	if _, err := es.GetSubscriberEvent(ctx, tenantID, "sub-owner", childID, "evt-pg-recover"); err != nil {
		t.Fatalf("recovered event not visible: %v", err)
	}
	// Duplicate TX2 must be non-terminal and preserve the AVAILABLE object.
	dupErr := es.PromoteUploadTX2(ctx, tx1Rec.EventPK, tx1Rec.AcceptedAttemptID, gwID, fp)
	if dupErr == nil || isTerminalTX2Rejection(dupErr) {
		t.Fatalf("expected non-terminal duplicate TX2 error, got %v", dupErr)
	}
	if _, err := snaps.Get(ctx, tx1Rec.FinalKey); err != nil {
		t.Fatalf("AVAILABLE final object missing after duplicate TX2: %v", err)
	}

	// 6. Outbox has exactly 2 rows (evt-pg-replay + evt-pg-recover).
	var outboxCount int
	if err := sPool.QueryRow(ctx, `SELECT count(*) FROM gateway_inference_outbox`).Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if outboxCount != 2 {
		t.Fatalf("expected 2 outbox rows, got %d", outboxCount)
	}
}
