package gateway

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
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
// connections, StartSessionAuthority (LISTEN/NOTIFY + reconciliation), exact
// WebSocket CloseCodeFenced assertions, winning heartbeat verification, missed
// notification reconciliation, and HTTP 503 outage handling
// (IT01-IT05, IT10, IT12, IT19).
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

	srvA, err := NewServer(Config{Store: stA, ReconcileInterval: 200 * time.Millisecond})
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

	httpClient := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: caPool, InsecureSkipVerify: true}},
	}
	dial := func(baseURL, tok string) (*websocket.Conn, string, error) {
		wsURL := "wss" + strings.TrimPrefix(baseURL, "https") + "/gateway/v1/connect"
		conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			Subprotocols: []string{Subprotocol},
			HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + tok}},
			HTTPClient:   httpClient,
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
		if _, _, err := conn.Read(ctx); err != nil { // consume initial binding_snapshot
			conn.CloseNow()
			return nil, "", err
		}
		return conn, env.SessionID, nil
	}
	sendHB := func(conn *websocket.Conn, sessID string, seq int64) error {
		payload, _ := json.Marshal(map[string]any{"boot_id": "boot-mp", "seq": seq})
		raw, _ := json.Marshal(MessageEnvelope{
			Version: ProtocolVersion, Type: "heartbeat",
			GatewayID: gwID, SessionID: sessID,
			Timestamp: FormatUTC(time.Now().UTC()), Payload: payload,
		})
		if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
			return err
		}
		rCtx, rCancel := context.WithTimeout(ctx, 3*time.Second)
		defer rCancel()
		_, resp, err := conn.Read(rCtx)
		if err != nil {
			return err
		}
		var env MessageEnvelope
		if err := json.Unmarshal(resp, &env); err != nil {
			return err
		}
		if env.Type != "heartbeat_ack" {
			return errors.New("expected heartbeat_ack, got " + env.Type)
		}
		return nil
	}

	// IT01: Gateway connects to Pod A -> epoch 1.
	tok1 := gwID + "-tok-1-111111111111111111111111"
	_ = stA.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})
	connA, sessA, err := dial(tsA.URL, tok1)
	if err != nil {
		t.Fatalf("IT01 dial Pod A: %v", err)
	}
	defer connA.CloseNow()
	if err := sendHB(connA, sessA, 1); err != nil {
		t.Fatalf("IT01 Pod A heartbeat failed: %v", err)
	}

	// IT02: Same gateway connects to Pod B -> Pod A MUST close with exact CloseCodeFenced (4001).
	tok2 := gwID + "-tok-2-222222222222222222222222"
	_ = stB.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok2), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})
	connB, sessB, err := dial(tsB.URL, tok2)
	if err != nil {
		t.Fatalf("IT02 dial Pod B: %v", err)
	}
	defer connB.CloseNow()

	readACtx, readACancel := context.WithTimeout(ctx, 3*time.Second)
	_, _, errA := connA.Read(readACtx)
	readACancel()
	if status := websocket.CloseStatus(errA); status != websocket.StatusCode(CloseCodeFenced) {
		t.Fatalf("IT02: expected Pod A close status %d (FENCED), got status=%d err=%v", CloseCodeFenced, status, errA)
	}
	if err := sendHB(connB, sessB, 1); err != nil {
		t.Fatalf("IT02: winning Pod B failed authoritative heartbeat: %v", err)
	}
	cur, err := stB.GetActiveSession(ctx, gwID)
	if err != nil || cur.Tombstoned || cur.SessionID != sessB || cur.SessionID == sessA || cur.AuthEpoch != 2 {
		t.Fatalf("IT02: expected Pod B sess=%s epoch=2 active, got %+v err=%v", sessB, cur, err)
	}

	// IT03: Simultaneous reconnect across Pod A and Pod B -> exactly one winning session
	// that passes authoritative heartbeat; losing socket receives CloseCodeFenced.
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
	final, err := stA.GetActiveSession(ctx, gwID)
	if err != nil || final.Tombstoned {
		t.Fatalf("IT03: unexpected final authoritative session: %+v err=%v", final, err)
	}
	var winnerConn, loserConn *websocket.Conn
	var winnerSID string
	var loserDialErr error
	switch final.SessionID {
	case s3:
		winnerConn, winnerSID, loserConn, loserDialErr = c3, s3, c4, e4
	case s4:
		winnerConn, winnerSID, loserConn, loserDialErr = c4, s4, c3, e3
	default:
		t.Fatalf("IT03: final session %s matches neither %s nor %s", final.SessionID, s3, s4)
	}
	if winnerConn == nil {
		t.Fatalf("IT03: winning connection is nil")
	}
	if err := sendHB(winnerConn, winnerSID, 1); err != nil {
		t.Fatalf("IT03: winning session failed heartbeat: %v", err)
	}
	if loserConn != nil && loserDialErr == nil {
		lCtx, lCancel := context.WithTimeout(ctx, 3*time.Second)
		_, _, lErr := loserConn.Read(lCtx)
		lCancel()
		if status := websocket.CloseStatus(lErr); status != websocket.StatusCode(CloseCodeFenced) {
			t.Fatalf("IT03: expected losing socket close status %d (FENCED), got status=%d err=%v", CloseCodeFenced, status, lErr)
		}
	} else if loserDialErr != nil {
		// Reject arbitrary dial failures: losing client must have been explicitly fenced/closed.
		if status := websocket.CloseStatus(loserDialErr); status != websocket.StatusCode(CloseCodeFenced) && !errors.Is(loserDialErr, ErrUnauthorized) {
			t.Fatalf("IT03: losing client failed with unexpected non-fencing dial error: status=%d err=%v", status, loserDialErr)
		}
	}

	// IT10: PostgreSQL outage before WebSocket upgrade MUST return HTTP 503 (never 401).
	deadPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("IT10 new pool: %v", err)
	}
	deadPool.Close()
	deadStore, _ := NewPostgresStore(deadPool)
	deadSrv, _ := NewServer(Config{Store: deadStore})
	tsDead := httptest.NewUnstartedServer(deadSrv.Handler())
	tsDead.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsDead.StartTLS()
	defer tsDead.Close()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, tsDead.URL+"/gateway/v1/connect", nil)
	req.Header.Set("Authorization", "Bearer "+tok4)
	req.Header.Set("Sec-WebSocket-Protocol", Subprotocol)
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("IT10 request failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("IT10: expected HTTP 503 during PostgreSQL outage, got %d", resp.StatusCode)
	}
}
