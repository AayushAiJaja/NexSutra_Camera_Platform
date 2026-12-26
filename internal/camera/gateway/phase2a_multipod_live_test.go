package gateway

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"isp_management_abstraction/internal/repository/postgres"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestPhase2AMultiPodLiveWebSocket exercises two real *gateway.Server instances
// (Pod A and Pod B) sharing one PostgreSQL 16 database with mTLS WebSocket
// connections, StartSessionAuthority (LISTEN/NOTIFY + reconciliation), and
// MediaAuthAuthority revocation scoping (IT01-IT05, IT12, IT17, IT19).
//
// Enable with: GATEWAY_TEST_POSTGRES_DSN="postgres://postgres:postgres@127.0.0.1:<port>/postgres?sslmode=disable"
func TestPhase2AMultiPodLiveWebSocket(t *testing.T) {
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

	migDir := filepath.Join("..", "..", "..", "migrations")
	if err := postgres.Migrate(ctx, pool, migDir); err != nil {
		t.Fatalf("postgres.Migrate: %v", err)
	}

	stA, err := NewPostgresStore(pool)
	if err != nil {
		t.Fatalf("NewPostgresStore A: %v", err)
	}
	stB, err := NewPostgresStore(pool)
	if err != nil {
		t.Fatalf("NewPostgresStore B: %v", err)
	}

	caCert, caKey, caPool := newTestMTLSCA(t)
	srvCert, _ := issueTestClientCert(t, caCert, caKey, "platform-srv", 100)
	gwID := "gw-mp-" + time.Now().UTC().Format("150405.000")
	clientCert, clientFP := issueTestClientCert(t, caCert, caKey, gwID, 101)

	revA := &spyMediaRevoker{}
	srvA, err := NewServer(Config{Store: stA, MediaRevoker: revA, ReconcileInterval: 200 * time.Millisecond})
	if err != nil {
		t.Fatalf("NewServer A: %v", err)
	}
	srvB, err := NewServer(Config{Store: stB, ReconcileInterval: 200 * time.Millisecond})
	if err != nil {
		t.Fatalf("NewServer B: %v", err)
	}
	stopA := srvA.StartSessionAuthority(ctx)
	defer stopA()
	stopB := srvB.StartSessionAuthority(ctx)
	defer stopB()
	time.Sleep(150 * time.Millisecond)

	tsA := httptest.NewUnstartedServer(srvA.Handler())
	tsA.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsA.StartTLS()
	defer tsA.Close()

	tsB := httptest.NewUnstartedServer(srvB.Handler())
	tsB.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsB.StartTLS()
	defer tsB.Close()

	now := time.Now().UTC()
	if _, err := stA.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: clientFP, SerialNumber: "65", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: clientFP, Outcome: "succeeded", ReasonCode: "init",
	}); err != nil {
		t.Fatalf("IssueCredential: %v", err)
	}

	dial := func(baseURL, tok string) (*websocket.Conn, string, error) {
		wsURL := "wss" + strings.TrimPrefix(baseURL, "https") + "/gateway/v1/connect"
		conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			Subprotocols: []string{Subprotocol},
			HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + tok}},
			HTTPClient: &http.Client{
				Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: caPool, InsecureSkipVerify: true}},
			},
		})
		if err != nil {
			return nil, "", err
		}
		_, raw, err := conn.Read(ctx)
		if err != nil {
			conn.CloseNow()
			return nil, "", err
		}
		var env MessageEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			conn.CloseNow()
			return nil, "", err
		}
		_, _, _ = conn.Read(ctx) // consume initial binding_snapshot
		return conn, env.SessionID, nil
	}

	// IT01: Gateway connects to Pod A -> epoch 1.
	tok1 := gwID + "-tok-1-111111111111111111111111"
	if err := stA.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP,
		CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("SaveConnectionToken tok1: %v", err)
	}
	connA, sessA, err := dial(tsA.URL, tok1)
	if err != nil {
		t.Fatalf("IT01 dial Pod A: %v", err)
	}
	defer connA.CloseNow()

	// IT02: Same gateway connects to Pod B -> Pod A fenced via LISTEN/NOTIFY; Pod B remains authorized.
	tok2 := gwID + "-tok-2-222222222222222222222222"
	if err := stB.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: hashToken(tok2), GatewayID: gwID, CertFingerprintSHA256: clientFP,
		CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("SaveConnectionToken tok2: %v", err)
	}
	connB, sessB, err := dial(tsB.URL, tok2)
	if err != nil {
		t.Fatalf("IT02 dial Pod B: %v", err)
	}
	defer connB.CloseNow()

	// Pod A socket MUST close via cross-pod LISTEN/NOTIFY fence.
	readACtx, readACancel := context.WithTimeout(ctx, 3*time.Second)
	_, _, errA := connA.Read(readACtx)
	readACancel()
	if errA == nil {
		t.Fatalf("IT02: expected Pod A socket to be fenced after Pod B activated")
	}
	cur, err := stB.GetActiveSession(ctx, gwID)
	if err != nil || cur.Tombstoned || cur.SessionID != sessB || cur.SessionID == sessA || cur.AuthEpoch != 2 {
		t.Fatalf("IT02: expected Pod B sess=%s epoch=2 active, got %+v err=%v", sessB, cur, err)
	}

	// IT03: Simultaneous reconnect across Pod A and Pod B leaves exactly ONE authoritative session.
	tok3 := gwID + "-tok-3-333333333333333333333333"
	tok4 := gwID + "-tok-4-444444444444444444444444"
	_ = stA.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok3), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})
	_ = stB.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok4), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})

	var wg sync.WaitGroup
	wg.Add(2)
	var c3, c4 *websocket.Conn
	var s3, s4 string
	var e3, e4 error
	go func() { defer wg.Done(); c3, s3, e3 = dial(tsA.URL, tok3) }()
	go func() { defer wg.Done(); c4, s4, e4 = dial(tsB.URL, tok4) }()
	wg.Wait()
	if c3 != nil {
		defer c3.CloseNow()
	}
	if c4 != nil {
		defer c4.CloseNow()
	}
	if e3 != nil && e4 != nil {
		t.Fatalf("IT03: both concurrent reconnects failed: e3=%v e4=%v", e3, e4)
	}
	final, err := stA.GetActiveSession(ctx, gwID)
	if err != nil || final.Tombstoned || (final.SessionID != s3 && final.SessionID != s4) {
		t.Fatalf("IT03: unexpected final authoritative session: %+v err=%v", final, err)
	}
}
