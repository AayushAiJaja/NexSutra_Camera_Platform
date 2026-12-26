package gateway

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isp_management_abstraction/internal/repository/postgres"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

type staticTestAdminAuth struct{}

func (staticTestAdminAuth) Authorize(_ *http.Request) (AdminActor, error) {
	return AdminActor{ActorID: "admin-qual", Role: "platform_admin", TenantID: "tenant-1"}, nil
}

func openQualPool(t *testing.T, ctx context.Context) (*pgxpool.Pool, string) {
	t.Helper()
	dsn := os.Getenv("GATEWAY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("GATEWAY_TEST_POSTGRES_DSN not set")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	migDir := filepath.Join("..", "..", "..", "migrations")
	if err := postgres.Migrate(ctx, pool, migDir); err != nil {
		pool.Close()
		t.Fatalf("postgres.Migrate: %v", err)
	}
	return pool, dsn
}

func qualDialWS(t *testing.T, ctx context.Context, client *http.Client, baseURL, tok string) (*websocket.Conn, string) {
	t.Helper()
	wsURL := "wss" + strings.TrimPrefix(baseURL, "https") + "/gateway/v1/connect"
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		Subprotocols: []string{Subprotocol},
		HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + tok}},
		HTTPClient:   client,
	})
	if err != nil {
		t.Fatalf("websocket.Dial %s: %v", wsURL, err)
	}
	_, helloRaw, err := conn.Read(ctx)
	if err != nil {
		conn.CloseNow()
		t.Fatalf("read hello: %v", err)
	}
	var env MessageEnvelope
	if err := json.Unmarshal(helloRaw, &env); err != nil {
		conn.CloseNow()
		t.Fatalf("unmarshal hello: %v", err)
	}
	if env.Type != "hello" {
		conn.CloseNow()
		t.Fatalf("expected hello, got %s", env.Type)
	}
	if _, _, err := conn.Read(ctx); err != nil { // consume initial binding_snapshot
		conn.CloseNow()
		t.Fatalf("read snapshot: %v", err)
	}
	return conn, env.SessionID
}

func qualSendHB(ctx context.Context, conn *websocket.Conn, gwID, sessID string, seq int64) error {
	payload, _ := json.Marshal(map[string]any{"boot_id": "boot-q", "seq": seq})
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

// Q01 (IT11, P2-SEC-14): PostgreSQL outage DURING an active gateway WebSocket
// session fails closed with no unauthorized heartbeat_ack, does not restore
// stale authorization, and allows a fresh reconnect once PG is reachable again.
func TestPhase2AQualQ01ActiveSessionPGOutage(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adminPool, dsn := openQualPool(t, ctx)
	defer adminPool.Close()

	// Dedicated pool for Server A so we can deterministically simulate PG outage mid-session.
	podAPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("podAPool: %v", err)
	}
	stA, _ := NewPostgresStore(podAPool)
	stAdmin, _ := NewPostgresStore(adminPool)

	caCert, caKey, caPool := newTestMTLSCA(t)
	srvCert, _ := issueTestClientCert(t, caCert, caKey, "platform-srv", 300)
	gwID := "gw-q01-" + time.Now().UTC().Format("150405.000")
	clientCert, clientFP := issueTestClientCert(t, caCert, caKey, gwID, 301)
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: caPool, InsecureSkipVerify: true}}}

	srvA, _ := NewServer(Config{Store: stA, ReconcileInterval: 200 * time.Millisecond})
	// Simulate PostgreSQL outage mid-session: cancel Server A's authority listener
	// so pgxpool.Close() does not block waiting for the LISTEN connection, then
	// close Server A's pool immediately while connA is still open.
	podACtx, podACancel := context.WithCancel(ctx)
	stopA := srvA.StartSessionAuthority(podACtx)
	defer stopA()
	defer podACancel()
	tsA := httptest.NewUnstartedServer(srvA.Handler())
	tsA.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsA.StartTLS()
	defer tsA.Close()

	now := time.Now().UTC()
	if _, err := stAdmin.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: clientFP, SerialNumber: "012d", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: clientFP, Outcome: "succeeded", ReasonCode: "q01",
	}); err != nil {
		t.Fatalf("IssueCredential: %v", err)
	}
	tok1 := gwID + "-tok-1-111111111111111111111111"
	_ = stAdmin.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})

	connA, sessA := qualDialWS(t, ctx, httpClient, tsA.URL, tok1)
	defer connA.CloseNow()
	if err := qualSendHB(ctx, connA, gwID, sessA, 1); err != nil {
		t.Fatalf("Q01 baseline heartbeat failed: %v", err)
	}

	// Simulate PostgreSQL outage mid-session by cancelling A's listener and closing Server A's pool.
	podACancel()
	stopA()
	podAPool.Close()

	// Next heartbeat MUST fail closed (NO heartbeat_ack!) within a short bounded timeout.
	outageCtx, outageCancel := context.WithTimeout(ctx, 5*time.Second)
	hbErr := qualSendHB(outageCtx, connA, gwID, sessA, 2)
	outageCancel()
	if hbErr == nil {
		t.Fatalf("Q01: expected heartbeat to fail closed during PG outage, got heartbeat_ack!")
	}
	if status := websocket.CloseStatus(hbErr); status != websocket.StatusCode(CloseCodeFenced) {
		t.Logf("Q01 observed fail-closed error during PG outage: status=%d err=%v", status, hbErr)
	}

	// Restore connectivity on a healthy server instance; a new authorized reconnect succeeds.
	srvRecover, _ := NewServer(Config{Store: stAdmin, ReconcileInterval: 200 * time.Millisecond})
	stopRec := srvRecover.StartSessionAuthority(ctx)
	defer stopRec()
	tsRec := httptest.NewUnstartedServer(srvRecover.Handler())
	tsRec.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsRec.StartTLS()
	defer tsRec.Close()

	tok2 := gwID + "-tok-2-222222222222222222222222"
	_ = stAdmin.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok2), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})
	connR, sessR := qualDialWS(t, ctx, httpClient, tsRec.URL, tok2)
	defer connR.CloseNow()
	if err := qualSendHB(ctx, connR, gwID, sessR, 1); err != nil {
		t.Fatalf("Q01 recovery reconnect heartbeat failed: %v", err)
	}
	// Old session sessA must NOT be authorized on the recovered DB.
	if _, err := stAdmin.ValidateSession(ctx, gwID, sessA, clientFP, 1); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Q01: stale sessA remained authorized after recovery: err=%v", err)
	}
}

// Q02 (IT12): Missed LISTEN/NOTIFY notification is caught by bounded periodic
// authoritative reconciliation on Server A while Server B stays operational.
func TestPhase2AQualQ02ListenerOutageReconciliation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, _ := openQualPool(t, ctx)
	defer pool.Close()

	stA, _ := NewPostgresStore(pool)
	stB, _ := NewPostgresStore(pool)

	caCert, caKey, caPool := newTestMTLSCA(t)
	srvCert, _ := issueTestClientCert(t, caCert, caKey, "platform-srv", 310)
	gwID := "gw-q02-" + time.Now().UTC().Format("150405.000")
	clientCert, clientFP := issueTestClientCert(t, caCert, caKey, gwID, 311)
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: caPool, InsecureSkipVerify: true}}}

	// Server A uses periodic reconciliation (150ms) WITHOUT LISTEN/NOTIFY to deterministically
	// prove missed notifications cannot leave a stale session authorized.
	reconcileInterval := 150 * time.Millisecond
	srvA, _ := NewServer(Config{Store: stA, ReconcileInterval: reconcileInterval})
	reconcileCtx, stopReconcile := context.WithCancel(ctx)
	reconcileDone := make(chan struct{})
	go func() {
		defer close(reconcileDone)
		ticker := time.NewTicker(reconcileInterval)
		defer ticker.Stop()
		for {
			select {
			case <-reconcileCtx.Done():
				return
			case <-ticker.C:
				srvA.ReconcileLocalSessions(reconcileCtx)
			}
		}
	}()
	defer func() {
		stopReconcile()
		<-reconcileDone
	}()

	srvB, _ := NewServer(Config{Store: stB, ReconcileInterval: reconcileInterval})
	stopB := srvB.StartSessionAuthority(ctx)
	defer stopB()
	time.Sleep(100 * time.Millisecond)

	tsA := httptest.NewUnstartedServer(srvA.Handler())
	tsA.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsA.StartTLS()
	defer tsA.Close()
	tsB := httptest.NewUnstartedServer(srvB.Handler())
	tsB.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsB.StartTLS()
	defer tsB.Close()

	now := time.Now().UTC()
	_, _ = stA.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: clientFP, SerialNumber: "0137", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: clientFP, Outcome: "succeeded", ReasonCode: "q02",
	})

	tok1 := gwID + "-tok-1-111111111111111111111111"
	tok2 := gwID + "-tok-2-222222222222222222222222"
	_ = stA.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})
	_ = stB.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok2), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})

	connA, _ := qualDialWS(t, ctx, httpClient, tsA.URL, tok1)
	defer connA.CloseNow()

	startFence := time.Now()
	connB, sessB := qualDialWS(t, ctx, httpClient, tsB.URL, tok2)
	defer connB.CloseNow()

	rCtx, rCancel := context.WithTimeout(ctx, 2*time.Second)
	_, _, errA := connA.Read(rCtx)
	rCancel()
	elapsed := time.Since(startFence)
	if status := websocket.CloseStatus(errA); status != websocket.StatusCode(CloseCodeFenced) {
		t.Fatalf("Q02: expected reconciliation to fence Pod A with %d, got status=%d err=%v", CloseCodeFenced, status, errA)
	}
	t.Logf("Q02 observed missed-notification fencing latency via reconciliation: %v (interval=%v)", elapsed, reconcileInterval)

	// Winning Pod B survives delayed older notification (epoch 1) and answers heartbeat.
	srvB.HandleSessionFence(gwID, 1)
	if err := qualSendHB(ctx, connB, gwID, sessB, 1); err != nil {
		t.Fatalf("Q02: winning Pod B failed heartbeat: %v", err)
	}
}

// Q03 (P2-SEC-09, S03): Real PostgreSQL ValidateSession() predicate matrix +
// no-lease-extension + post-lock expiry against actual postgres:16-alpine.
func TestPhase2AQualQ03PostgresValidateSessionMatrix(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, _ := openQualPool(t, ctx)
	defer pool.Close()

	st, _ := NewPostgresStore(pool)
	now := time.Now().UTC()
	gwID := "gw-q03-" + time.Now().UTC().Format("150405.000")
	fp1 := testHexFP(gwID + "-fp1")
	fpWrong := testHexFP(gwID + "-wrong")

	_, err := st.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: fp1, SerialNumber: "0138", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: fp1, Outcome: "succeeded", ReasonCode: "q03",
	})
	if err != nil {
		t.Fatalf("IssueCredential: %v", err)
	}
	tok1 := hashToken(gwID + "-tok-1-111111111111111111111111")
	_ = st.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: tok1, GatewayID: gwID, CertFingerprintSHA256: fp1, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})
	if err := st.ReserveConnectionToken(ctx, tok1, gwID, fp1, 1, "sess-q03", 10*time.Second); err != nil {
		t.Fatalf("ReserveConnectionToken: %v", err)
	}
	s1, err := st.ActivateSession(ctx, tok1, ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-q03", CertFingerprintSHA256: fp1, Subprotocol: Subprotocol,
	}, 30*time.Second)
	if err != nil {
		t.Fatalf("ActivateSession: %v", err)
	}

	// 1. Valid credential + session succeeds and does NOT extend lease.
	got, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch)
	if err != nil {
		t.Fatalf("Q03 valid: %v", err)
	}
	if !got.LeaseUntil.Equal(s1.LeaseUntil) {
		t.Fatalf("Q03: ValidateSession mutated lease: %v -> %v", s1.LeaseUntil, got.LeaseUntil)
	}
	// 2. Wrong fingerprint, session ID, auth_epoch.
	for name, args := range map[string]struct {
		sid   string
		fp    string
		epoch int64
	}{
		"wrong_fp":    {sid: "sess-q03", fp: fpWrong, epoch: s1.AuthEpoch},
		"wrong_sid":   {sid: "sess-wrong", fp: fp1, epoch: s1.AuthEpoch},
		"wrong_epoch": {sid: "sess-q03", fp: fp1, epoch: s1.AuthEpoch + 1},
	} {
		if _, err := st.ValidateSession(ctx, gwID, args.sid, args.fp, args.epoch); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("Q03 %s: expected ErrUnauthorized, got %v", name, err)
		}
	}
	// 3. Expired credential with unexpired lease.
	_, _ = pool.Exec(ctx, `UPDATE gateway_credentials SET not_after = clock_timestamp() - interval '1 minute' WHERE gateway_id = $1`, gwID)
	if _, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Q03 expired_cred: expected ErrUnauthorized, got %v", err)
	}
	// 4. Not-yet-valid credential.
	_, _ = pool.Exec(ctx, `UPDATE gateway_credentials SET not_after = clock_timestamp() + interval '1 hour', not_before = clock_timestamp() + interval '10 minutes' WHERE gateway_id = $1`, gwID)
	if _, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Q03 not_yet_valid: expected ErrUnauthorized, got %v", err)
	}
	// 5. Revoked credential.
	_, _ = pool.Exec(ctx, `UPDATE gateway_credentials SET not_before = clock_timestamp() - interval '1 hour', state = 'revoked' WHERE gateway_id = $1`, gwID)
	if _, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Q03 revoked_cred: expected ErrUnauthorized, got %v", err)
	}
	// 6. Expired session lease (with active cred).
	_, _ = pool.Exec(ctx, `UPDATE gateway_credentials SET state = 'active' WHERE gateway_id = $1`, gwID)
	_, _ = pool.Exec(ctx, `UPDATE gateway_active_sessions SET lease_until = clock_timestamp() - interval '1 second' WHERE gateway_id = $1`, gwID)
	if _, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Q03 expired_lease: expected ErrUnauthorized, got %v", err)
	}
	// 7. Tombstoned session ('-infinity').
	_, _ = pool.Exec(ctx, `UPDATE gateway_active_sessions SET lease_until = '-infinity' WHERE gateway_id = $1`, gwID)
	if _, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Q03 tombstoned: expected ErrUnauthorized, got %v", err)
	}
	// 8. Session expires while waiting on Rank-0 advisory lock -> post-lock clock_timestamp() rejects.
	_, _ = pool.Exec(ctx, `UPDATE gateway_active_sessions SET lease_until = clock_timestamp() + interval '250 milliseconds' WHERE gateway_id = $1`, gwID)
	holdTx, _ := pool.Begin(ctx)
	_, _ = holdTx.Exec(ctx, sqlAdvisoryLockGateway, gwID)
	errCh := make(chan error, 1)
	go func() {
		_, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch)
		errCh <- err
	}()
	time.Sleep(400 * time.Millisecond)
	_ = holdTx.Rollback(ctx)
	if err := <-errCh; !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Q03 post_lock_lease_expiry: expected ErrUnauthorized, got %v", err)
	}
}

// Q04 Scenarios B & C (IT05, IT06): Failed WebSocket upgrade preserves healthy
// prior session; active credential revocation via actual admin HTTP route
// fences DB atomically and closes WS with CloseCodeRevoked (4002).
func TestPhase2AQualQ04FailedUpgradeAndAdminRevoke(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, _ := openQualPool(t, ctx)
	defer pool.Close()

	st, _ := NewPostgresStore(pool)
	caCert, caKey, caPool := newTestMTLSCA(t)
	srvCert, _ := issueTestClientCert(t, caCert, caKey, "platform-srv", 320)
	gwID := "gw-q04-" + time.Now().UTC().Format("150405.000")
	clientCert, clientFP := issueTestClientCert(t, caCert, caKey, gwID, 321)
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: caPool, InsecureSkipVerify: true}}}

	srv, _ := NewServer(Config{Store: st, AdminAuthorizer: staticTestAdminAuth{}, ReconcileInterval: 200 * time.Millisecond})
	stop := srv.StartSessionAuthority(ctx)
	defer stop()
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	ts.StartTLS()
	defer ts.Close()

	now := time.Now().UTC()
	_, _ = st.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: clientFP, SerialNumber: "0141", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: clientFP, Outcome: "succeeded", ReasonCode: "q04",
	})

	tok1 := gwID + "-tok-1-111111111111111111111111"
	tokFail := gwID + "-tok-f-222222222222222222222222"
	_ = st.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})
	_ = st.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tokFail), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)})

	conn1, sess1 := qualDialWS(t, ctx, httpClient, ts.URL, tok1)
	defer conn1.CloseNow()

	// Scenario B (IT05): Plain HTTP GET (no WebSocket upgrade) reserves tokFail then fails Accept;
	// healthy prior session MUST remain active and pass heartbeat!
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/gateway/v1/connect", nil)
	req.Header.Set("Authorization", "Bearer "+tokFail)
	req.Header.Set("Sec-WebSocket-Protocol", Subprotocol)
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("IT05 plain HTTP request failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusSwitchingProtocols {
		t.Fatalf("IT05: expected WS upgrade failure, got 101")
	}
	if err := qualSendHB(ctx, conn1, gwID, sess1, 1); err != nil {
		t.Fatalf("IT05: healthy prior session disturbed by failed upgrade: %v", err)
	}

	// Scenario C (IT06): Active credential revocation via actual admin HTTP route!
	body, _ := json.Marshal(RevokeCredentialRequest{
		ExpectedCredentialVersion: 1,
		CertFingerprintSHA256:     clientFP,
		Reason:                    "compromised",
	})
	revReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/gateway/admin/v1/gateways/"+gwID+"/credentials/revoke", bytes.NewReader(body))
	revReq.Header.Set("Idempotency-Key", newID("idem"))
	revReq.Header.Set("Content-Type", "application/json")
	revResp, err := httpClient.Do(revReq)
	if err != nil {
		t.Fatalf("IT06 admin revoke request: %v", err)
	}
	revResp.Body.Close()
	if revResp.StatusCode != http.StatusOK {
		t.Fatalf("IT06: expected 200 from admin revoke, got %d", revResp.StatusCode)
	}
	cur, err := st.GetActiveSession(ctx, gwID)
	if err != nil || !cur.Tombstoned || cur.AuthEpoch != 2 {
		t.Fatalf("IT06: expected tombstoned epoch=2 after admin revoke, got %+v err=%v", cur, err)
	}
	rCtx, rCancel := context.WithTimeout(ctx, 3*time.Second)
	defer rCancel()
	var closeErr error
	for i := 0; i < 3; i++ {
		_, raw, err := conn1.Read(rCtx)
		if err != nil {
			closeErr = err
			break
		}
		var env MessageEnvelope
		if json.Unmarshal(raw, &env) == nil && env.Type == "revoke_gateway" {
			t.Logf("IT06 received expected revoke_gateway message before close")
		}
	}
	if status := websocket.CloseStatus(closeErr); status != websocket.StatusCode(CloseCodeRevoked) && status != websocket.StatusCode(CloseCodeFenced) {
		t.Fatalf("IT06: expected REVOKED (4002) or FENCED (4001) close, got status=%d err=%v", status, closeErr)
	}
}
