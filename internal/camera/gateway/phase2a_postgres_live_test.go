package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"isp_management_abstraction/internal/repository/postgres"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testHexFP(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

// TestPhase2APostgresLiveIntegration exercises the real production migration runner
// (migrations 001–006 on a fresh schema AND 005->006 upgrade path), canonical lock order,
// post-lock clock_timestamp(), reservation expiry, atomic revoke/rotate session fencing,
// actual superseded-credential RevokeCredential(), '-infinity' tombstone decoding,
// concurrent binding mutation under advisory locks, and real PostgreSQL LISTEN/NOTIFY
// (F01-F07, IT13-IT16, IT18).
//
// Enable with: GATEWAY_TEST_POSTGRES_DSN="postgres://postgres:postgres@127.0.0.1:<port>/postgres?sslmode=disable"
func TestPhase2APostgresLiveIntegration(t *testing.T) {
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

	// IT18: Run the ACTUAL production migration runner (no hardcoded filenames, no silent skips).
	migDir := filepath.Join("..", "..", "..", "migrations")
	if err := postgres.Migrate(ctx, pool, migDir); err != nil {
		t.Fatalf("postgres.Migrate (fresh 001-006): %v", err)
	}

	// Verify upgrade path (001-005 -> 006) in an isolated schema.
	upgSchema := "p2a_upg_" + time.Now().UTC().Format("150405")
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+upgSchema); err != nil {
		t.Fatalf("create upgrade schema: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+upgSchema+" CASCADE")
	}()
	upgCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	upgCfg.ConnConfig.RuntimeParams["search_path"] = upgSchema
	upgPool, err := pgxpool.NewWithConfig(ctx, upgCfg)
	if err != nil {
		t.Fatalf("pgxpool upgrade: %v", err)
	}
	defer upgPool.Close()

	tmpMig := t.TempDir()
	entries, err := os.ReadDir(migDir)
	if err != nil {
		t.Fatalf("ReadDir migrations: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == "006_gateway_active_sessions.sql" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(migDir, e.Name()))
		if err != nil {
			t.Fatalf("read migration %s: %v", e.Name(), err)
		}
		if err := os.WriteFile(filepath.Join(tmpMig, e.Name()), raw, 0o600); err != nil {
			t.Fatalf("write temp migration %s: %v", e.Name(), err)
		}
	}
	if err := postgres.Migrate(ctx, upgPool, tmpMig); err != nil {
		t.Fatalf("upgrade baseline 001-005: %v", err)
	}
	// Now apply full migrations (006 on top of 005).
	if err := postgres.Migrate(ctx, upgPool, migDir); err != nil {
		t.Fatalf("upgrade apply 006: %v", err)
	}

	st, err := NewPostgresStore(pool)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}

	// Start real LISTEN/NOTIFY subscriber loop with reconnect callback (F01).
	notifyCh := make(chan struct {
		gw    string
		epoch int64
	}, 16)
	listenCtx, listenCancel := context.WithCancel(ctx)
	done := st.StartSessionFenceListenerWithReconnect(listenCtx, func(gw string, epoch int64) {
		notifyCh <- struct {
			gw    string
			epoch int64
		}{gw: gw, epoch: epoch}
	}, nil)
	defer func() {
		listenCancel()
		<-done
	}()
	time.Sleep(150 * time.Millisecond)

	now := time.Now().UTC()
	gwID := "gw-p2a-live-" + time.Now().UTC().Format("150405.000")
	fp1 := testHexFP(gwID + "-cred-1")
	fp2 := testHexFP(gwID + "-cred-2")
	fp3 := testHexFP(gwID + "-cred-3")

	// Issue cred-1.
	c1, err := st.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: fp1, SerialNumber: "0a1b2c3d",
		SANURI: ExpectedSANURI(gwID), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: fp1, Outcome: "succeeded", ReasonCode: "init",
	})
	if err != nil {
		t.Fatalf("IssueCredential c1: %v", err)
	}

	// Save token 1, reserve, activate -> epoch 1 + NOTIFY.
	tok1 := hashToken(gwID + "-token-1111111111111111111111111111")
	if err := st.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: tok1, GatewayID: gwID, CertFingerprintSHA256: fp1,
		CredentialVersion: c1.CredentialVersion, ExpiresAt: now.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("SaveConnectionToken tok1: %v", err)
	}
	if err := st.ReserveConnectionToken(ctx, tok1, gwID, fp1, c1.CredentialVersion, "sess-1", 10*time.Second); err != nil {
		t.Fatalf("ReserveConnectionToken tok1: %v", err)
	}
	s1, err := st.ActivateSession(ctx, tok1, ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-1", CertFingerprintSHA256: fp1, Subprotocol: Subprotocol,
	}, 30*time.Second)
	if err != nil || s1.AuthEpoch != 1 || s1.Tombstoned {
		t.Fatalf("ActivateSession s1: %+v err=%v", s1, err)
	}

	// Confirm real PG NOTIFY delivered for epoch 1.
	select {
	case n := <-notifyCh:
		if n.gw != gwID || n.epoch != 1 {
			t.Fatalf("unexpected notify: %+v", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for LISTEN/NOTIFY epoch 1")
	}

	// F06/IT16: Expired reservation (15 s old) MUST be rejected by ActivateSession.
	tokExp := hashToken(gwID + "-token-exp-111111111111111111111111")
	if err := st.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: tokExp, GatewayID: gwID, CertFingerprintSHA256: fp1,
		CredentialVersion: c1.CredentialVersion, ExpiresAt: now.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("SaveConnectionToken tokExp: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE gateway_connection_tokens SET reserved_at = clock_timestamp() - interval '15 seconds', reserved_by = 'sess-exp' WHERE token_hash = $1`, tokExp[:]); err != nil {
		t.Fatalf("age reservation: %v", err)
	}
	if _, err := st.ActivateSession(ctx, tokExp, ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-exp", CertFingerprintSHA256: fp1, Subprotocol: Subprotocol,
	}, 30*time.Second); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on expired reservation, got %v", err)
	}

	// F01: ExtendSessionLease succeeds on active session.
	ext, err := st.ExtendSessionLease(ctx, gwID, "sess-1", fp1, 45*time.Second)
	if err != nil || ext.Tombstoned || !ext.LeaseUntil.After(s1.LeaseUntil) {
		t.Fatalf("ExtendSessionLease failed: ext=%+v err=%v", ext, err)
	}

	// F03/F04: Atomic RotateCredentialWithRevoked (revokePrevious=true) revokes fp1 AND
	// returns exact revokedFPs=[fp1], tombstones sess-1 with '-infinity', and bumps auth_epoch -> 2.
	c2, revokedFPs, err := st.RotateCredentialWithRevoked(ctx, gwID, c1.CredentialVersion, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: fp2, SerialNumber: "0e2f3a4b",
		SANURI: ExpectedSANURI(gwID), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, true, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.rotated", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: fp2, Outcome: "succeeded", ReasonCode: "rotate",
	})
	if err != nil {
		t.Fatalf("RotateCredentialWithRevoked: %v", err)
	}
	if len(revokedFPs) != 1 || revokedFPs[0] != fp1 {
		t.Fatalf("expected revokedFPs=[%s], got %v", fp1, revokedFPs)
	}
	cur, err := st.GetActiveSession(ctx, gwID)
	if err != nil || !cur.Tombstoned || cur.AuthEpoch != 2 {
		t.Fatalf("expected tombstoned epoch=2 after atomic rotate, got %+v err=%v", cur, err)
	}

	// Heartbeat on tombstoned session MUST fail.
	if _, err := st.ExtendSessionLease(ctx, gwID, "sess-1", fp1, 30*time.Second); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized extending tombstoned session, got %v", err)
	}

	// IT07: Non-immediate rotation issues c3 leaving c2 active, session connects on c3,
	// then ACTUAL st.RevokeCredential(c2) MUST preserve healthy c3 session!
	c3, _, err := st.RotateCredentialWithRevoked(ctx, gwID, c2.CredentialVersion, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: fp3, SerialNumber: "0f3a4b5c",
		SANURI: ExpectedSANURI(gwID), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, false, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.rotated", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: fp3, Outcome: "succeeded", ReasonCode: "overlap",
	})
	if err != nil {
		t.Fatalf("non-immediate RotateCredential c3: %v", err)
	}
	tok3 := hashToken(gwID + "-token-3333333333333333333333333333")
	if err := st.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: tok3, GatewayID: gwID, CertFingerprintSHA256: fp3,
		CredentialVersion: c3.CredentialVersion, ExpiresAt: now.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("SaveConnectionToken tok3: %v", err)
	}
	if err := st.ReserveConnectionToken(ctx, tok3, gwID, fp3, c3.CredentialVersion, "sess-3", 10*time.Second); err != nil {
		t.Fatalf("reserve tok3: %v", err)
	}
	s3, err := st.ActivateSession(ctx, tok3, ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-3", CertFingerprintSHA256: fp3, Subprotocol: Subprotocol,
	}, 30*time.Second)
	if err != nil || s3.AuthEpoch != 3 || s3.Tombstoned {
		t.Fatalf("activate s3: expected epoch=3 active, got %+v err=%v", s3, err)
	}
	// ACTUALLY invoke RevokeCredential on superseded c2!
	if _, err := st.RevokeCredential(ctx, gwID, c2.CredentialVersion, fp2, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.revoked", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: fp2, Outcome: "succeeded", ReasonCode: "retire_old",
	}); err != nil {
		t.Fatalf("RevokeCredential superseded c2: %v", err)
	}
	cur, err = st.GetActiveSession(ctx, gwID)
	if err != nil || cur.Tombstoned || cur.SessionID != "sess-3" || cur.AuthEpoch != 3 {
		t.Fatalf("superseded RevokeCredential disturbed healthy sess-3: cur=%+v err=%v", cur, err)
	}

	// IT14: Transactional audit failure (invalid OccurredAt) MUST roll back RevokeCredential completely.
	if _, err := st.RevokeCredential(ctx, gwID, c3.CredentialVersion, fp3, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.revoked", OccurredAt: "not-a-timestamp",
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: fp3, Outcome: "succeeded", ReasonCode: "fail_audit",
	}); !errors.Is(err, ErrAuditUnavailable) {
		t.Fatalf("expected ErrAuditUnavailable on bad audit event, got %v", err)
	}
	stillActive, err := st.GetCredentialByFingerprint(ctx, fp3)
	if err != nil || stillActive.State != "active" {
		t.Fatalf("expected c3 to remain active after rolled-back audit failure, got %+v err=%v", stillActive, err)
	}
	cur, err = st.GetActiveSession(ctx, gwID)
	if err != nil || cur.Tombstoned || cur.AuthEpoch != 3 {
		t.Fatalf("expected sess-3 active after rolled-back audit failure, got %+v err=%v", cur, err)
	}

	// IT15 / P2-SEC-09: Post-lock clock_timestamp() rejects token that expires while waiting on Rank 0 lock.
	tokLock := hashToken(gwID + "-token-lock-11111111111111111111111")
	if err := st.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: tokLock, GatewayID: gwID, CertFingerprintSHA256: fp3,
		CredentialVersion: c3.CredentialVersion, ExpiresAt: time.Now().UTC().Add(300 * time.Millisecond),
	}); err != nil {
		t.Fatalf("SaveConnectionToken tokLock: %v", err)
	}
	holdTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("holdTx begin: %v", err)
	}
	if _, err := holdTx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		t.Fatalf("holdTx lock: %v", err)
	}
	resErrCh := make(chan error, 1)
	go func() {
		resErrCh <- st.ReserveConnectionToken(ctx, tokLock, gwID, fp3, c3.CredentialVersion, "sess-late", 10*time.Second)
	}()
	time.Sleep(450 * time.Millisecond)
	_ = holdTx.Rollback(ctx)
	if err := <-resErrCh; !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized from post-lock clock_timestamp(), got %v", err)
	}

	// F05: Canonical advisory-locked CreateBinding / UpdateBinding / RevokeBinding.
	bindID := newID("bind")
	childID := "cam-p2a-" + time.Now().UTC().Format("150405.000")
	b1, err := st.CreateBinding(ctx, BindingRecord{
		BindingID: bindID, GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		LocalSourceID: "src-1", ChildID: childID,
		Profiles:                []ProfileBinding{{LocalProfileID: "local-main", ProfileID: "main"}},
		OperatorConfirmationRef: "op-1",
	}, AuditEvent{
		EventID: newID("evt"), EventType: "binding.approved", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, ChildID: childID, BindingID: bindID, Outcome: "succeeded", ReasonCode: "op-1",
	})
	if err != nil || b1.BindingRevision != 1 {
		t.Fatalf("CreateBinding: %+v err=%v", b1, err)
	}
	// Concurrent UpdateBinding + ExtendSessionLease under Rank-0 lock must not deadlock.
	var wg sync.WaitGroup
	wg.Add(2)
	var updErr, extErr error
	go func() {
		defer wg.Done()
		_, updErr = st.UpdateBinding(ctx, bindID, 1, []ProfileBinding{{LocalProfileID: "local-main", ProfileID: "main"}}, "op-2", AuditEvent{
			EventID: newID("evt"), EventType: "binding.rebound", OccurredAt: FormatUTC(time.Now().UTC()),
			ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1", BindingID: bindID, Outcome: "succeeded", ReasonCode: "op-2",
		})
	}()
	go func() {
		defer wg.Done()
		_, extErr = st.ExtendSessionLease(ctx, gwID, "sess-3", fp3, 30*time.Second)
	}()
	wg.Wait()
	if updErr != nil || extErr != nil {
		t.Fatalf("concurrent binding update/extend failed: updErr=%v extErr=%v", updErr, extErr)
	}
	if _, err := st.RevokeBinding(ctx, bindID, 2, "cleanup", AuditEvent{
		EventID: newID("evt"), EventType: "binding.revoked", OccurredAt: FormatUTC(time.Now().UTC()),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1", BindingID: bindID, Outcome: "succeeded", ReasonCode: "cleanup",
	}); err != nil {
		t.Fatalf("RevokeBinding: %v", err)
	}
}
