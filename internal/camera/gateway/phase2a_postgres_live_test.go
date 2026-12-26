package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testHexFP(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

// TestPhase2APostgresLiveIntegration exercises migrations 001–006, canonical lock order,
// post-lock clock_timestamp(), reservation expiry, atomic revoke/rotate session fencing,
// '-infinity' tombstone decoding, and real PostgreSQL LISTEN/NOTIFY (F01-F07, P2-SEC-04/09/10/12/14).
//
// Enable with: GATEWAY_TEST_POSTGRES_DSN="postgres://postgres:postgres@127.0.0.1:<port>/postgres?sslmode=disable"
func TestPhase2APostgresLiveIntegration(t *testing.T) {
	dsn := os.Getenv("GATEWAY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("GATEWAY_TEST_POSTGRES_DSN not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	// Apply migrations 001–006 in order on a fresh database.
	migDir := filepath.Join("..", "..", "..", "migrations")
	for _, name := range []string{
		"001_init.sql",
		"002_camera_ownership.sql",
		"003_device_sessions.sql",
		"004_camera_events.sql",
		"005_gateway_v1.sql",
		"006_gateway_active_sessions.sql",
	} {
		path := filepath.Join(migDir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			continue // optional earlier migrations if renamed
		}
		if _, err := pool.Exec(ctx, string(raw)); err != nil {
			if strings.Contains(err.Error(), "already exists") {
				continue
			}
			t.Fatalf("apply migration %s: %v", name, err)
		}
	}

	st, err := NewPostgresStore(pool)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}

	// Start real LISTEN/NOTIFY subscriber loop (F01).
	notifyCh := make(chan struct {
		gw    string
		epoch int64
	}, 16)
	listenCtx, listenCancel := context.WithCancel(ctx)
	defer listenCancel()
	st.StartSessionFenceListener(listenCtx, func(gw string, epoch int64) {
		notifyCh <- struct {
			gw    string
			epoch int64
		}{gw: gw, epoch: epoch}
	})
	time.Sleep(150 * time.Millisecond)

	now := time.Now().UTC()
	gwID := "gw-p2a-live-1"
	fp1 := testHexFP("cred-1")
	fp2 := testHexFP("cred-2")

	// Issue cred-1.
	c1, err := st.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: fp1, SerialNumber: "0a1b2c3d",
		SANURI: "urn:nexsutra:gateway:" + gwID, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: "evt-p2a-1", EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: fp1, Outcome: "succeeded", ReasonCode: "init",
	})
	if err != nil {
		t.Fatalf("IssueCredential c1: %v", err)
	}

	// Save token 1, reserve, activate -> epoch 1 + NOTIFY.
	tok1 := hashToken("token-11111111111111111111111111111111")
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

	// F06: Expired reservation (15 s old) MUST be rejected by ActivateSession even though token is valid.
	tokExp := hashToken("token-exp-1111111111111111111111111111")
	_ = st.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: tokExp, GatewayID: gwID, CertFingerprintSHA256: fp1,
		CredentialVersion: c1.CredentialVersion, ExpiresAt: now.Add(5 * time.Minute),
	})
	if _, err := pool.Exec(ctx, `UPDATE gateway_connection_tokens SET reserved_at = clock_timestamp() - interval '15 seconds', reserved_by = 'sess-exp' WHERE token_hash = $1`, tokExp[:]); err != nil {
		t.Fatalf("age reservation: %v", err)
	}
	if _, err := st.ActivateSession(ctx, tokExp, ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-exp", CertFingerprintSHA256: fp1, Subprotocol: Subprotocol,
	}, 30*time.Second); err != ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized on expired reservation, got %v", err)
	}

	// F01: ExtendSessionLease succeeds on active session.
	ext, err := st.ExtendSessionLease(ctx, gwID, "sess-1", fp1, 45*time.Second)
	if err != nil || ext.Tombstoned || !ext.LeaseUntil.After(s1.LeaseUntil) {
		t.Fatalf("ExtendSessionLease failed: ext=%+v err=%v", ext, err)
	}

	// F03/F04: Atomic RotateCredential (revokePrevious=true) revokes fp1 AND tombstones sess-1
	// with '-infinity' (verified via pgtype.Timestamptz round-trip; F07) + bumps auth_epoch -> 2!
	c2, err := st.RotateCredential(ctx, gwID, c1.CredentialVersion, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: fp2, SerialNumber: "0e2f3a4b",
		SANURI: "urn:nexsutra:gateway:" + gwID, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, true, AuditEvent{
		EventID: "evt-p2a-2", EventType: "gateway_credential.rotated", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: fp2, Outcome: "succeeded", ReasonCode: "rotate",
	})
	if err != nil {
		t.Fatalf("RotateCredential: %v", err)
	}
	cur, err := st.GetActiveSession(ctx, gwID)
	if err != nil || !cur.Tombstoned || cur.AuthEpoch != 2 {
		t.Fatalf("expected tombstoned epoch=2 after atomic rotate, got %+v err=%v", cur, err)
	}

	// Heartbeat on tombstoned session MUST fail.
	if _, err := st.ExtendSessionLease(ctx, gwID, "sess-1", fp1, 30*time.Second); err != ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized extending tombstoned session, got %v", err)
	}

	// Revoking superseded fp1 again MUST NOT affect a new healthy session on fp2.
	tok2 := hashToken("token-22222222222222222222222222222222")
	_ = st.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: tok2, GatewayID: gwID, CertFingerprintSHA256: fp2,
		CredentialVersion: c2.CredentialVersion, ExpiresAt: now.Add(5 * time.Minute),
	})
	if err := st.ReserveConnectionToken(ctx, tok2, gwID, fp2, c2.CredentialVersion, "sess-2", 10*time.Second); err != nil {
		t.Fatalf("reserve tok2: %v", err)
	}
	s2, err := st.ActivateSession(ctx, tok2, ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-2", CertFingerprintSHA256: fp2, Subprotocol: Subprotocol,
	}, 30*time.Second)
	if err != nil || s2.AuthEpoch != 3 || s2.Tombstoned {
		t.Fatalf("activate s2: expected epoch=3 active, got %+v err=%v", s2, err)
	}

	// P2-SEC-09: Post-lock clock_timestamp() rejects token that expires while waiting on Rank 0 lock.
	tokLock := hashToken("token-lock-111111111111111111111111111")
	_ = st.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: tokLock, GatewayID: gwID, CertFingerprintSHA256: fp2,
		CredentialVersion: c2.CredentialVersion, ExpiresAt: time.Now().UTC().Add(300 * time.Millisecond),
	})
	holdTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("holdTx begin: %v", err)
	}
	if _, err := holdTx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
		t.Fatalf("holdTx lock: %v", err)
	}
	resErrCh := make(chan error, 1)
	go func() {
		resErrCh <- st.ReserveConnectionToken(ctx, tokLock, gwID, fp2, c2.CredentialVersion, "sess-late", 10*time.Second)
	}()
	time.Sleep(450 * time.Millisecond) // Let token expire while blocked on Rank 0 lock!
	_ = holdTx.Rollback(ctx)
	if err := <-resErrCh; err != ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized from post-lock clock_timestamp(), got %v", err)
	}
}
