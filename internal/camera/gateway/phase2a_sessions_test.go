package gateway

import (
	"context"
	"testing"
	"time"
)

func seedTestCredAndToken(t *testing.T, st *MemoryStore, gwID, fp string, ver int64, tok string) [32]byte {
	t.Helper()
	now := time.Now().UTC()
	_, err := st.IssueCredential(context.Background(), CredentialRecord{
		GatewayID:             gwID,
		TenantID:              "tenant-a",
		SiteID:                "site-a",
		CredentialVersion:     ver,
		CertFingerprintSHA256: fp,
		SerialNumber:          "ser-" + fp,
		SANURI:                "spiffe://nexsutra/gateway/" + gwID,
		State:                 "active",
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
	}, AuditEvent{
		EventType: "gateway_credential.issued",
		ActorID:   "admin-1",
		TenantID:  "tenant-a",
		SiteID:    "site-a",
		GatewayID: gwID,
	})
	if err != nil {
		t.Fatalf("IssueCredential %s: %v", fp, err)
	}
	h := hashToken(tok)
	if err := st.SaveConnectionToken(context.Background(), ConnectionTokenRecord{
		TokenHash:             h,
		GatewayID:             gwID,
		CertFingerprintSHA256: fp,
		CredentialVersion:     ver,
		ExpiresAt:             now.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("SaveConnectionToken: %v", err)
	}
	return h
}

// P2-SEC-10 (S04): Reserve -> failed handshake -> release MUST preserve healthy prior session.
func TestPhase2AReserveReleaseAndMonotonicActivation(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	h1 := seedTestCredAndToken(t, st, "gw-1", "fp-1", 1, "tok-11111111111111111111111111111111")

	if err := st.ReserveConnectionToken(ctx, h1, "gw-1", "fp-1", 1, "sess-1", 10*time.Second); err != nil {
		t.Fatalf("reserve 1: %v", err)
	}
	s1, err := st.ActivateSession(ctx, h1, ActiveSessionRecord{
		GatewayID: "gw-1", SessionID: "sess-1", CertFingerprintSHA256: "fp-1", Subprotocol: Subprotocol,
	}, 30*time.Second)
	if err != nil || s1.AuthEpoch != 1 {
		t.Fatalf("activate 1: s1=%+v err=%v", s1, err)
	}

	// Second connection reserves token, fails upgrade, releases reservation.
	h2 := hashToken("tok-22222222222222222222222222222222")
	_ = st.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: h2, GatewayID: "gw-1", CertFingerprintSHA256: "fp-1", CredentialVersion: 1,
		ExpiresAt: time.Now().UTC().Add(5 * time.Minute),
	})
	if err := st.ReserveConnectionToken(ctx, h2, "gw-1", "fp-1", 1, "sess-2-fail", 10*time.Second); err != nil {
		t.Fatalf("reserve 2: %v", err)
	}
	if err := st.ReleaseConnectionTokenReservation(ctx, h2, "sess-2-fail"); err != nil {
		t.Fatalf("release 2: %v", err)
	}
	// Healthy sess-1 MUST still be active with AuthEpoch == 1!
	cur, err := st.GetActiveSession(ctx, "gw-1")
	if err != nil || cur.SessionID != "sess-1" || cur.AuthEpoch != 1 {
		t.Fatalf("failed upgrade disturbed healthy session: cur=%+v err=%v", cur, err)
	}

	// Re-reserve h2, activate sess-2 -> monotonic AuthEpoch == 2!
	if err := st.ReserveConnectionToken(ctx, h2, "gw-1", "fp-1", 1, "sess-2", 10*time.Second); err != nil {
		t.Fatalf("re-reserve 2: %v", err)
	}
	s2, err := st.ActivateSession(ctx, h2, ActiveSessionRecord{
		GatewayID: "gw-1", SessionID: "sess-2", CertFingerprintSHA256: "fp-1", Subprotocol: Subprotocol,
	}, 30*time.Second)
	if err != nil || s2.AuthEpoch != 2 {
		t.Fatalf("activate 2: s2=%+v err=%v", s2, err)
	}

	// Disconnect cleanup from OLD sess-1 MUST NOT clobber newer sess-2!
	if err := st.FenceSession(ctx, "gw-1", "sess-1"); err != nil {
		t.Fatalf("fence old sess-1: %v", err)
	}
	cur, _ = st.GetActiveSession(ctx, "gw-1")
	if cur.SessionID != "sess-2" || !time.Now().UTC().Before(cur.LeaseUntil) {
		t.Fatalf("old disconnect clobbered newer session: %+v", cur)
	}
}

// P2-SEC-04 (P1-3): Single-cert revoke preserves healthy rotated session; revoking active cert
// tombstones row WITHOUT deleting so auth_epoch stays strictly monotonic.
func TestPhase2ASingleCertRevokeAndMonotonicEpoch(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	seedTestCredAndToken(t, st, "gw-1", "fp-old", 1, "tok-old-1111111111111111111111111111")
	hNew := seedTestCredAndToken(t, st, "gw-1", "fp-new", 2, "tok-new-2222222222222222222222222222")

	if err := st.ReserveConnectionToken(ctx, hNew, "gw-1", "fp-new", 2, "sess-new", 10*time.Second); err != nil {
		t.Fatalf("reserve new: %v", err)
	}
	s1, err := st.ActivateSession(ctx, hNew, ActiveSessionRecord{
		GatewayID: "gw-1", SessionID: "sess-new", CertFingerprintSHA256: "fp-new", Subprotocol: Subprotocol,
	}, 30*time.Second)
	if err != nil || s1.AuthEpoch != 1 {
		t.Fatalf("activate new: %+v err=%v", s1, err)
	}

	// Revoking superseded fp-old MUST NOT drop healthy fp-new session.
	if err := st.FenceGatewayCredentialSession(ctx, "gw-1", "fp-old"); err != nil {
		t.Fatalf("fence old: %v", err)
	}
	cur, _ := st.GetActiveSession(ctx, "gw-1")
	if cur.AuthEpoch != 1 || !time.Now().UTC().Before(cur.LeaseUntil) {
		t.Fatalf("superseded cert revoke dropped healthy session: %+v", cur)
	}

	// Revoking active fp-new tombstones row (AuthEpoch -> 2, LeaseUntil expired, row NOT deleted).
	if err := st.FenceGatewayCredentialSession(ctx, "gw-1", "fp-new"); err != nil {
		t.Fatalf("fence new: %v", err)
	}
	cur, err = st.GetActiveSession(ctx, "gw-1")
	if err != nil || cur.AuthEpoch != 2 || time.Now().UTC().Before(cur.LeaseUntil) {
		t.Fatalf("expected tombstoned epoch=2 row, got %+v err=%v", cur, err)
	}

	// Heartbeat extend on tombstoned session MUST fail.
	if _, err := st.ExtendSessionLease(ctx, "gw-1", "sess-new", "fp-new", 30*time.Second); err != ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized extending fenced session, got %v", err)
	}
}
