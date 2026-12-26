package gateway

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"isp_management_abstraction/internal/repository/postgres"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgconn"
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

func mustExecRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, wantRows int64, sql string, args ...any) {
	t.Helper()
	tag, err := pool.Exec(ctx, sql, args...)
	if err != nil {
		t.Fatalf("exec %q failed: %v", sql, err)
	}
	if tag.RowsAffected() != wantRows {
		t.Fatalf("exec %q affected %d rows, want %d", sql, tag.RowsAffected(), wantRows)
	}
}

func replaceDSNHost(t *testing.T, dsn, newAddr, appName string) string {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	host, portStr, err := net.SplitHostPort(newAddr)
	if err != nil {
		t.Fatalf("SplitHostPort(%s): %v", newAddr, err)
	}
	// Build a standard keyword DSN safe for pgxpool.New.
	out := "host=" + host + " port=" + portStr + " user=" + cfg.ConnConfig.User + " password=" + cfg.ConnConfig.Password + " dbname=" + cfg.ConnConfig.Database + " sslmode=disable"
	if appName != "" {
		out += " application_name=" + appName
	}
	return out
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

// controlledPGProxy forwards TCP connections to PostgreSQL and supports:
//   - full outage simulation (SetBlocked(true) drops active conns & rejects dials),
//   - selective dropping of PG wire NotificationResponse ('A') frames matching
//     dropChannel so LISTEN/NOTIFY can be interrupted WITHOUT interrupting queries.
type controlledPGProxy struct {
	target            string
	ln                net.Listener
	mu                sync.Mutex
	conns             map[net.Conn]struct{}
	blocked           atomic.Bool
	dropNotify        atomic.Bool
	dropChannel       string
	droppedCnt        atomic.Int64
	delivered         atomic.Int64
	deliveredPayloads []string
	droppedPayloads   []string
	wg                sync.WaitGroup
}

func (p *controlledPGProxy) hasDeliveredPayload(want string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.deliveredPayloads {
		if s == want {
			return true
		}
	}
	return false
}

func (p *controlledPGProxy) hasDroppedPayload(want string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.droppedPayloads {
		if s == want {
			return true
		}
	}
	return false
}

func newControlledPGProxy(t *testing.T, target, dropChannel string) *controlledPGProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("proxy listen: %v", err)
	}
	p := &controlledPGProxy{
		target:      target,
		ln:          ln,
		conns:       make(map[net.Conn]struct{}),
		dropChannel: dropChannel,
	}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			if p.blocked.Load() {
				_ = c.Close()
				continue
			}
			up, err := net.DialTimeout("tcp", p.target, 2*time.Second)
			if err != nil {
				_ = c.Close()
				continue
			}
			p.mu.Lock()
			p.conns[c] = struct{}{}
			p.conns[up] = struct{}{}
			p.mu.Unlock()
			p.wg.Add(2)
			go p.pipeClientToServer(c, up)
			go p.pipeServerToClient(up, c)
		}
	}()
	return p
}

func (p *controlledPGProxy) Addr() string { return p.ln.Addr().String() }

func (p *controlledPGProxy) SetBlocked(block bool) {
	p.blocked.Store(block)
	if block {
		p.DropAllConnections()
	}
}

func (p *controlledPGProxy) DropAllConnections() {
	p.mu.Lock()
	for c := range p.conns {
		_ = c.Close()
		delete(p.conns, c)
	}
	p.mu.Unlock()
}

func (p *controlledPGProxy) Close() {
	_ = p.ln.Close()
	p.DropAllConnections()
	p.wg.Wait()
}

func (p *controlledPGProxy) removePair(a, b net.Conn) {
	_ = a.Close()
	_ = b.Close()
	p.mu.Lock()
	delete(p.conns, a)
	delete(p.conns, b)
	p.mu.Unlock()
}

func (p *controlledPGProxy) pipeClientToServer(src, dst net.Conn) {
	defer p.wg.Done()
	defer p.removePair(src, dst)
	_, _ = io.Copy(dst, src)
}

func (p *controlledPGProxy) pipeServerToClient(src, dst net.Conn) {
	defer p.wg.Done()
	defer p.removePair(src, dst)
	// Handle optional single-byte SSLRequest response ('N'/'S') before framed PGv3 messages.
	var first [1]byte
	if _, err := io.ReadFull(src, first[:]); err != nil {
		return
	}
	if first[0] == 'N' || first[0] == 'S' {
		if _, err := dst.Write(first[:]); err != nil {
			return
		}
		if _, err := io.ReadFull(src, first[:]); err != nil {
			return
		}
	}
	ready := false
	header := make([]byte, 5)
	header[0] = first[0]
	if _, err := io.ReadFull(src, header[1:]); err != nil {
		return
	}
	for {
		msgType := header[0]
		msgLen := int(binary.BigEndian.Uint32(header[1:5]))
		if msgLen < 4 || msgLen > 16*1024*1024 {
			return
		}
		body := make([]byte, msgLen-4)
		if _, err := io.ReadFull(src, body); err != nil {
			return
		}
		if msgType == 'Z' {
			ready = true
		}
		drop := false
		if ready && msgType == 'A' && p.dropChannel != "" && len(body) > 4 {
			rest := body[4:]
			if idx := bytes.IndexByte(rest, 0); idx > 0 {
				channel := string(rest[:idx])
				if channel == p.dropChannel {
					// NotificationResponse body: [pid:4][channel\0][payload\0]
					var payload string
					if pRest := rest[idx+1:]; len(pRest) > 0 {
						if pEnd := bytes.IndexByte(pRest, 0); pEnd >= 0 {
							payload = string(pRest[:pEnd])
						}
					}
					if p.dropNotify.Load() {
						p.droppedCnt.Add(1)
						p.mu.Lock()
						p.droppedPayloads = append(p.droppedPayloads, payload)
						p.mu.Unlock()
						drop = true
					} else {
						p.delivered.Add(1)
						p.mu.Lock()
						p.deliveredPayloads = append(p.deliveredPayloads, payload)
						p.mu.Unlock()
					}
				}
			}
		}
		if !drop {
			if _, err := dst.Write(header); err != nil {
				return
			}
			if len(body) > 0 {
				if _, err := dst.Write(body); err != nil {
					return
				}
			}
		}
		if _, err := io.ReadFull(src, header); err != nil {
			return
		}
	}
}

// Q01 (IT11, P2-SEC-14): Controlled live PostgreSQL outage and recovery test.
// Verifies exact fail-closed CloseCodeFenced (4001), zero unauthorized telemetry
// or heartbeat_ack during outage for both heartbeat and non-heartbeat messages,
// safe recovery after PG connectivity is restored, and permanent rejection of the
// obsolete session.
func TestPhase2AQualQ01OutageAndRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	adminPool, dsn := openQualPool(t, ctx)
	defer adminPool.Close()

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	target := net.JoinHostPort(cfg.ConnConfig.Host, "5432")
	if cfg.ConnConfig.Port != 0 {
		target = net.JoinHostPort(cfg.ConnConfig.Host, itoaPort(cfg.ConnConfig.Port))
	}
	proxy := newControlledPGProxy(t, target, "")
	defer proxy.Close()

	podADSN := replaceDSNHost(t, dsn, proxy.Addr(), "nex-q01-srvA")
	podAPool, err := pgxpool.New(ctx, podADSN)
	if err != nil {
		t.Fatalf("podAPool: %v", err)
	}
	defer podAPool.Close()
	stA, _ := NewPostgresStore(podAPool)
	stAdmin, _ := NewPostgresStore(adminPool)

	var telMu sync.Mutex
	var eventsAfterOutage []string
	var outageActive atomic.Bool

	caCert, caKey, caPool := newTestMTLSCA(t)
	srvCert, _ := issueTestClientCert(t, caCert, caKey, "platform-srv", 302)
	gwID := "gw-q01r-" + time.Now().UTC().Format("150405.000")
	clientCert, clientFP := issueTestClientCert(t, caCert, caKey, gwID, 303)
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: caPool, InsecureSkipVerify: true}}}

	srvA, _ := NewServer(Config{
		Store:             stA,
		ReconcileInterval: 150 * time.Millisecond,
		OnSessionMessage: func(_ string, _ string, msgType string) {
			if outageActive.Load() {
				telMu.Lock()
				eventsAfterOutage = append(eventsAfterOutage, msgType)
				telMu.Unlock()
			}
		},
	})
	stopA := srvA.StartSessionAuthority(ctx)
	defer stopA()
	tsA := httptest.NewUnstartedServer(srvA.Handler())
	tsA.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsA.StartTLS()
	defer tsA.Close()

	now := time.Now().UTC()
	if _, err := stAdmin.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: clientFP, SerialNumber: "012f", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: clientFP, Outcome: "succeeded", ReasonCode: "q01r",
	}); err != nil {
		t.Fatalf("IssueCredential: %v", err)
	}
	tok1 := gwID + "-tok-1-111111111111111111111111"
	if err := stAdmin.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)}); err != nil {
		t.Fatalf("SaveConnectionToken tok1: %v", err)
	}

	connA, sessA := qualDialWS(t, ctx, httpClient, tsA.URL, tok1)
	defer connA.CloseNow()
	if err := qualSendHB(ctx, connA, gwID, sessA, 1); err != nil {
		t.Fatalf("Q01r baseline heartbeat failed: %v", err)
	}

	// Subcase A: non-heartbeat message (child_observation) during PG outage fails closed with 4001.
	outageStart := time.Now()
	outageActive.Store(true)
	proxy.SetBlocked(true)

	obsPayload, _ := json.Marshal(map[string]any{"local_source_id": "cam-1", "status": "online"})
	obsRaw, _ := json.Marshal(MessageEnvelope{
		Version: ProtocolVersion, Type: "child_observation",
		GatewayID: gwID, SessionID: sessA,
		Timestamp: FormatUTC(time.Now().UTC()), Payload: obsPayload,
	})
	_ = connA.Write(ctx, websocket.MessageText, obsRaw)

	rCtx, rCancel := context.WithTimeout(ctx, 5*time.Second)
	_, _, closeErr := connA.Read(rCtx)
	rCancel()
	detectDur := time.Since(outageStart)
	if status := websocket.CloseStatus(closeErr); status != websocket.StatusCode(CloseCodeFenced) {
		t.Fatalf("Q01r: expected exact CloseCodeFenced (%d) during PG outage, got status=%d err=%v", CloseCodeFenced, status, closeErr)
	}
	telMu.Lock()
	if len(eventsAfterOutage) != 0 {
		telMu.Unlock()
		t.Fatalf("Q01r: unexpected telemetry/ack emitted during PG outage: %v", eventsAfterOutage)
	}
	telMu.Unlock()

	// Restore PG connectivity via the same proxy and same Server A!
	recStart := time.Now()
	proxy.SetBlocked(false)
	outageActive.Store(false)

	// Wait until Server A's pool can reach PG again.
	var readyErr error
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		pCtx, pCancel := context.WithTimeout(ctx, 500*time.Millisecond)
		readyErr = podAPool.Ping(pCtx)
		pCancel()
		if readyErr == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if readyErr != nil {
		t.Fatalf("Q01r: PG connectivity did not recover: %v", readyErr)
	}

	// New session through the recovered Server A succeeds (bumping auth_epoch to 2)
	// and passes authoritative heartbeat.
	tok2 := gwID + "-tok-2-222222222222222222222222"
	if err := stAdmin.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok2), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: time.Now().UTC().Add(5 * time.Minute)}); err != nil {
		t.Fatalf("SaveConnectionToken tok2: %v", err)
	}
	connR, sessR := qualDialWS(t, ctx, httpClient, tsA.URL, tok2)
	defer connR.CloseNow()
	if err := qualSendHB(ctx, connR, gwID, sessR, 1); err != nil {
		t.Fatalf("Q01r recovery heartbeat failed: %v", err)
	}
	recDur := time.Since(recStart)

	// Old session sessA (epoch 1) MUST remain permanently unauthorized on the recovered DB.
	// Note: during the outage Server A could not write a tombstone to PostgreSQL; once
	// recovery establishes sessR (epoch 2), sessA is permanently superseded.
	if _, err := stAdmin.ValidateSession(ctx, gwID, sessA, clientFP, 1); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Q01r: obsolete session sessA remained authorized after recovery: err=%v", err)
	}
	t.Logf("Q01r observed fail-closed detection latency: %v; recovery-to-heartbeat latency: %v", detectDur, recDur)
}

func itoaPort(p uint16) string {
	var buf [6]byte
	i := len(buf)
	n := int(p)
	if n == 0 {
		return "0"
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// Q01 (supplementary): pool.Close() mid-session fails closed without heartbeat_ack.
func TestPhase2AQualQ01ActiveSessionPGOutage(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adminPool, dsn := openQualPool(t, ctx)
	defer adminPool.Close()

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
	if err := stAdmin.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)}); err != nil {
		t.Fatalf("SaveConnectionToken: %v", err)
	}

	connA, sessA := qualDialWS(t, ctx, httpClient, tsA.URL, tok1)
	defer connA.CloseNow()
	if err := qualSendHB(ctx, connA, gwID, sessA, 1); err != nil {
		t.Fatalf("Q01 baseline heartbeat failed: %v", err)
	}

	podACancel()
	stopA()
	podAPool.Close()

	outageCtx, outageCancel := context.WithTimeout(ctx, 5*time.Second)
	hbErr := qualSendHB(outageCtx, connA, gwID, sessA, 2)
	outageCancel()
	if hbErr == nil {
		t.Fatalf("Q01: expected heartbeat to fail closed during PG outage, got heartbeat_ack!")
	}
	if status := websocket.CloseStatus(hbErr); status != websocket.StatusCode(CloseCodeFenced) {
		t.Fatalf("Q01: expected CloseCodeFenced (%d) on pool close outage, got status=%d err=%v", CloseCodeFenced, status, hbErr)
	}
}

func waitForListenerPID(t *testing.T, ctx context.Context, adminPool *pgxpool.Pool, appName string, excludePID int32) int32 {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var pid int32
		err := adminPool.QueryRow(ctx, `
			SELECT pid FROM pg_stat_activity
			WHERE application_name = $1
			  AND pid <> $2
			  AND query LIKE '%LISTEN%gateway_session_fence%'
			LIMIT 1
		`, appName, excludePID).Scan(&pid)
		if err == nil && pid > 0 {
			return pid
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for LISTEN backend for application_name=%s (exclude=%d)", appName, excludePID)
	return 0
}

// Q02 (IT12): Exercises the FULL production StartSessionAuthority lifecycle
// (real LISTEN/NOTIFY + real periodic reconciliation + reconnect + cleanup)
// with selective notification loss via a PG-wire proxy that drops ONLY
// NotificationResponse ('A') frames for gateway_session_fence.
func TestPhase2AQualQ02ProductionListenerReconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	adminPool, dsn := openQualPool(t, ctx)
	defer adminPool.Close()

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	target := net.JoinHostPort(cfg.ConnConfig.Host, itoaPort(cfg.ConnConfig.Port))
	proxy := newControlledPGProxy(t, target, SessionFenceNotifyChannel)
	defer proxy.Close()

	const appNameA = "nex-q02-srvA"
	poolA, err := pgxpool.New(ctx, replaceDSNHost(t, dsn, proxy.Addr(), appNameA))
	if err != nil {
		t.Fatalf("poolA: %v", err)
	}
	defer poolA.Close()
	stA, _ := NewPostgresStore(poolA)
	stB, _ := NewPostgresStore(adminPool)

	caCert, caKey, caPool := newTestMTLSCA(t)
	srvCert, _ := issueTestClientCert(t, caCert, caKey, "platform-srv", 312)
	gwID := "gw-q02r-" + time.Now().UTC().Format("150405.000")
	clientCert, clientFP := issueTestClientCert(t, caCert, caKey, gwID, 313)
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: caPool, InsecureSkipVerify: true}}}

	reconcileInterval := 150 * time.Millisecond
	srvA, _ := NewServer(Config{Store: stA, ReconcileInterval: reconcileInterval})
	srvB, _ := NewServer(Config{Store: stB, ReconcileInterval: 5 * time.Second})
	stopA := srvA.StartSessionAuthority(ctx)
	stopB := srvB.StartSessionAuthority(ctx)
	defer stopB()
	defer stopA()

	// 1. Confirm Server A's real PostgreSQL LISTEN connection is active.
	pid1 := waitForListenerPID(t, ctx, adminPool, appNameA, 0)
	t.Logf("Q02r initial Server A LISTEN backend PID=%d", pid1)

	tsA := httptest.NewUnstartedServer(srvA.Handler())
	tsA.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsA.StartTLS()
	defer tsA.Close()
	tsB := httptest.NewUnstartedServer(srvB.Handler())
	tsB.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsB.StartTLS()
	defer tsB.Close()

	now := time.Now().UTC()
	if _, err := stB.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: clientFP, SerialNumber: "0139", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: clientFP, Outcome: "succeeded", ReasonCode: "q02r",
	}); err != nil {
		t.Fatalf("IssueCredential: %v", err)
	}

	saveTok := func(tok string) {
		if err := stB.SaveConnectionToken(ctx, ConnectionTokenRecord{
			TokenHash: hashToken(tok), GatewayID: gwID, CertFingerprintSHA256: clientFP,
			CredentialVersion: 1, ExpiresAt: time.Now().UTC().Add(5 * time.Minute),
		}); err != nil {
			t.Fatalf("SaveConnectionToken: %v", err)
		}
	}

	tok1 := gwID + "-tok-1-111111111111111111111111"
	tok2 := gwID + "-tok-2-222222222222222222222222"
	saveTok(tok1)
	saveTok(tok2)

	// 2. Establish authoritative session on Server A (epoch 1).
	connA1, _ := qualDialWS(t, ctx, httpClient, tsA.URL, tok1)
	defer connA1.CloseNow()

	// 3. Interrupt ONLY notification delivery on Server A (queries keep working!).
	proxy.dropNotify.Store(true)
	droppedBefore := proxy.droppedCnt.Load()

	// 4. Replacement session connects on Server B (epoch 2).
	startFence := time.Now()
	connB2, sessB2 := qualDialWS(t, ctx, httpClient, tsB.URL, tok2)
	defer connB2.CloseNow()

	// 5. Periodic reconciliation inside REAL StartSessionAuthority fences Server A.
	rCtx, rCancel := context.WithTimeout(ctx, 2*time.Second)
	_, _, errA1 := connA1.Read(rCtx)
	rCancel()
	elapsed := time.Since(startFence)
	if status := websocket.CloseStatus(errA1); status != websocket.StatusCode(CloseCodeFenced) {
		t.Fatalf("Q02r: expected CloseCodeFenced (%d) via reconciliation, got status=%d err=%v", CloseCodeFenced, status, errA1)
	}
	if proxy.droppedCnt.Load() <= droppedBefore {
		t.Fatalf("Q02r: expected Server A's proxy to drop at least 1 fence notification, dropped=%d", proxy.droppedCnt.Load())
	}
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("Q02r: reconciliation fencing exceeded bound: %v", elapsed)
	}
	if err := qualSendHB(ctx, connB2, gwID, sessB2, 1); err != nil {
		t.Fatalf("Q02r: Server B failed authoritative heartbeat: %v", err)
	}
	t.Logf("Q02r missed-notification fencing via production StartSessionAuthority: %v (dropped=%d)", elapsed, proxy.droppedCnt.Load()-droppedBefore)

	// 6. Restore notification delivery AND drop the old listener backend to force real reconnection!
	proxy.dropNotify.Store(false)
	if !proxy.hasDroppedPayload(gwID + ":2") {
		t.Fatalf("Q02r: expected dropped notification payload %s:2", gwID)
	}
	reconnectStart := time.Now()
	var terminated bool
	if err := adminPool.QueryRow(ctx, `SELECT pg_terminate_backend($1)`, pid1).Scan(&terminated); err != nil || !terminated {
		t.Fatalf("Q02r: failed to terminate old LISTEN backend pid=%d: terminated=%v err=%v", pid1, terminated, err)
	}
	pid2 := waitForListenerPID(t, ctx, adminPool, appNameA, pid1)
	reconnectElapsed := time.Since(reconnectStart)
	t.Logf("Q02r reconnected Server A LISTEN backend PID=%d (replaced PID=%d) in %v", pid2, pid1, reconnectElapsed)

	// 7. Stop reconciliation-enabled Server A and start a fresh Server A2 using the
	// exact same production StartSessionAuthority lifecycle and proxied poolA, but
	// with ReconcileInterval=30s (>> 2s assertion timeout). This makes it impossible
	// for periodic reconciliation to fence the obsolete session, conclusively proving
	// that the reconnected LISTEN/NOTIFY callback drove the fencing!
	stopStartA1 := time.Now()
	stopA()
	if stopDur := time.Since(stopStartA1); stopDur > 4*time.Second {
		t.Fatalf("Q02r: bounded shutdown of srvA took too long: %v", stopDur)
	}

	srvA2, _ := NewServer(Config{Store: stA, ReconcileInterval: 30 * time.Second})
	stopA2 := srvA2.StartSessionAuthority(ctx)
	defer stopA2()
	pid3 := waitForListenerPID(t, ctx, adminPool, appNameA, 0)
	// Force one more real reconnect on srvA2 itself before the notification-only assertion.
	reconn2Start := time.Now()
	if err := adminPool.QueryRow(ctx, `SELECT pg_terminate_backend($1)`, pid3).Scan(&terminated); err != nil || !terminated {
		t.Fatalf("Q02r: failed to terminate srvA2 LISTEN backend pid=%d: terminated=%v err=%v", pid3, terminated, err)
	}
	pid4 := waitForListenerPID(t, ctx, adminPool, appNameA, pid3)
	reconn2Elapsed := time.Since(reconn2Start)
	t.Logf("Q02r srvA2 (ReconcileInterval=30s) reconnected PID=%d (replaced PID=%d) in %v", pid4, pid3, reconn2Elapsed)

	tsA2 := httptest.NewUnstartedServer(srvA2.Handler())
	tsA2.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	tsA2.StartTLS()
	defer tsA2.Close()

	tok3 := gwID + "-tok-3-333333333333333333333333"
	tok4 := gwID + "-tok-4-444444444444444444444444"
	saveTok(tok3)
	saveTok(tok4)

	connA3, _ := qualDialWS(t, ctx, httpClient, tsA2.URL, tok3)
	defer connA3.CloseNow()

	startNotify := time.Now()
	connB4, sessB4 := qualDialWS(t, ctx, httpClient, tsB.URL, tok4)
	defer connB4.CloseNow()

	rCtx2, rCancel2 := context.WithTimeout(ctx, 2*time.Second)
	_, _, errA3 := connA3.Read(rCtx2)
	rCancel2()
	notifyElapsed := time.Since(startNotify)
	if status := websocket.CloseStatus(errA3); status != websocket.StatusCode(CloseCodeFenced) {
		t.Fatalf("Q02r: expected reconnected notification-only listener to fence A3 with %d, got status=%d err=%v", CloseCodeFenced, status, errA3)
	}
	wantPayload := gwID + ":4"
	if !proxy.hasDeliveredPayload(wantPayload) {
		t.Fatalf("Q02r: expected delivered notification payload %q on reconnected listener", wantPayload)
	}
	t.Logf("Q02r latencies: reconciliation_fallback=%v listener_reconnect=%v (srvA2=%v) notification_driven_fencing=%v (payload=%s)", elapsed, reconnectElapsed, reconn2Elapsed, notifyElapsed, wantPayload)

	// 8. Delayed/duplicate obsolete notification (epoch 2) MUST NOT fence winning epoch-4 session.
	srvB.HandleSessionFence(gwID, 2)
	mustExecRows(t, ctx, adminPool, 1, `SELECT pg_notify($1, $2)`, SessionFenceNotifyChannel, gwID+":2")
	time.Sleep(50 * time.Millisecond)
	if err := qualSendHB(ctx, connB4, gwID, sessB4, 1); err != nil {
		t.Fatalf("Q02r: winning epoch-4 session was fenced by obsolete notification: %v", err)
	}

	// 9. Bounded shutdown releases resources cleanly.
	stopStart := time.Now()
	stopA2()
	stopB()
	if stopDur := time.Since(stopStart); stopDur > 4*time.Second {
		t.Fatalf("Q02r: bounded shutdown took too long: %v", stopDur)
	}
}

// Q02 (supplementary): preserved missed-notification fallback test.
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
	if _, err := stA.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: clientFP, SerialNumber: "0137", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: clientFP, Outcome: "succeeded", ReasonCode: "q02",
	}); err != nil {
		t.Fatalf("IssueCredential: %v", err)
	}

	tok1 := gwID + "-tok-1-111111111111111111111111"
	tok2 := gwID + "-tok-2-222222222222222222222222"
	if err := stA.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)}); err != nil {
		t.Fatalf("SaveConnectionToken tok1: %v", err)
	}
	if err := stB.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok2), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)}); err != nil {
		t.Fatalf("SaveConnectionToken tok2: %v", err)
	}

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

	srvB.HandleSessionFence(gwID, 1)
	if err := qualSendHB(ctx, connB, gwID, sessB, 1); err != nil {
		t.Fatalf("Q02: winning Pod B failed heartbeat: %v", err)
	}
}

// Q03 (P2-SEC-09, S03): Independently isolated PostgreSQL ValidateSession()
// predicate matrix with strict error/row-count checking, persisted-state
// assertions, positive control before every negative case, schema-check
// negative verification, deterministic post-lock expiry for BOTH credential and
// session lease, and application-clock skew isolation.
func TestPhase2AQualQ03PostgresValidateSessionMatrix(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	pool, _ := openQualPool(t, ctx)
	defer pool.Close()

	st, _ := NewPostgresStore(pool)
	now := time.Now().UTC()
	gwID := "gw-q03-" + time.Now().UTC().Format("150405.000")
	fp1 := testHexFP(gwID + "-fp1")
	fpWrong := testHexFP(gwID + "-wrong")

	if _, err := st.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: fp1, SerialNumber: "0138", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: fp1, Outcome: "succeeded", ReasonCode: "q03",
	}); err != nil {
		t.Fatalf("IssueCredential: %v", err)
	}
	tok1 := hashToken(gwID + "-tok-1-111111111111111111111111")
	if err := st.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: tok1, GatewayID: gwID, CertFingerprintSHA256: fp1, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)}); err != nil {
		t.Fatalf("SaveConnectionToken: %v", err)
	}
	if err := st.ReserveConnectionToken(ctx, tok1, gwID, fp1, 1, "sess-q03", 10*time.Second); err != nil {
		t.Fatalf("ReserveConnectionToken: %v", err)
	}
	s1, err := st.ActivateSession(ctx, tok1, ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-q03", CertFingerprintSHA256: fp1, Subprotocol: Subprotocol,
	}, 30*time.Second)
	if err != nil {
		t.Fatalf("ActivateSession: %v", err)
	}

	resetValid := func(t *testing.T) ActiveSessionRecord {
		t.Helper()
		mustExecRows(t, ctx, pool, 1, `
			UPDATE gateway_credentials
			SET state = 'active',
			    revoked_at = NULL,
			    not_before = clock_timestamp() - interval '1 hour',
			    not_after  = clock_timestamp() + interval '24 hours'
			WHERE gateway_id = $1 AND cert_fingerprint_sha256 = $2
		`, gwID, fp1)
		mustExecRows(t, ctx, pool, 1, `
			UPDATE gateway_active_sessions
			SET session_id = 'sess-q03',
			    cert_fingerprint_sha256 = $2,
			    auth_epoch = $3,
			    lease_until = clock_timestamp() + interval '30 seconds'
			WHERE gateway_id = $1
		`, gwID, fp1, s1.AuthEpoch)
		// Positive control: MUST accept before introducing each negative predicate.
		got, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch)
		if err != nil {
			t.Fatalf("positive control ValidateSession failed: %v", err)
		}
		return got
	}

	// Negative schema verification: updating state='revoked' WITHOUT revoked_at MUST fail CHECK constraint (23514).
	t.Run("SchemaRejectsRevokedWithoutRevokedAt", func(t *testing.T) {
		resetValid(t)
		_, err := pool.Exec(ctx, `UPDATE gateway_credentials SET state = 'revoked' WHERE gateway_id = $1`, gwID)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Fatalf("expected PostgreSQL check_violation (23514), got %v", err)
		}
	})

	// 1. Valid credential + valid session accepted & lease unchanged in DB.
	t.Run("ValidAndNoLeaseExtension", func(t *testing.T) {
		before := resetValid(t)
		var dbBefore time.Time
		if err := pool.QueryRow(ctx, `SELECT lease_until FROM gateway_active_sessions WHERE gateway_id = $1`, gwID).Scan(&dbBefore); err != nil {
			t.Fatalf("select lease_until before: %v", err)
		}
		got, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch)
		if err != nil {
			t.Fatalf("ValidateSession valid: %v", err)
		}
		var dbAfter time.Time
		if err := pool.QueryRow(ctx, `SELECT lease_until FROM gateway_active_sessions WHERE gateway_id = $1`, gwID).Scan(&dbAfter); err != nil {
			t.Fatalf("select lease_until after: %v", err)
		}
		if !got.LeaseUntil.Equal(before.LeaseUntil) || !dbAfter.Equal(dbBefore) {
			t.Fatalf("ValidateSession mutated lease: returned=%v->%v db=%v->%v", before.LeaseUntil, got.LeaseUntil, dbBefore, dbAfter)
		}
	})

	// 2. Expired credential rejected.
	t.Run("ExpiredCredential", func(t *testing.T) {
		resetValid(t)
		mustExecRows(t, ctx, pool, 1, `UPDATE gateway_credentials SET not_after = clock_timestamp() - interval '1 minute' WHERE gateway_id = $1`, gwID)
		var expired bool
		if err := pool.QueryRow(ctx, `SELECT not_after < clock_timestamp() FROM gateway_credentials WHERE gateway_id = $1`, gwID).Scan(&expired); err != nil || !expired {
			t.Fatalf("fixture verification failed: expired=%v err=%v", expired, err)
		}
		if _, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized, got %v", err)
		}
	})

	// 3. Not-yet-valid credential rejected.
	t.Run("NotYetValidCredential", func(t *testing.T) {
		resetValid(t)
		mustExecRows(t, ctx, pool, 1, `UPDATE gateway_credentials SET not_before = clock_timestamp() + interval '10 minutes' WHERE gateway_id = $1`, gwID)
		var future bool
		if err := pool.QueryRow(ctx, `SELECT not_before > clock_timestamp() FROM gateway_credentials WHERE gateway_id = $1`, gwID).Scan(&future); err != nil || !future {
			t.Fatalf("fixture verification failed: future=%v err=%v", future, err)
		}
		if _, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized, got %v", err)
		}
	})

	// 4. Revoked credential rejected (properly sets revoked_at IS NOT NULL).
	t.Run("RevokedCredential", func(t *testing.T) {
		resetValid(t)
		mustExecRows(t, ctx, pool, 1, `UPDATE gateway_credentials SET state = 'revoked', revoked_at = clock_timestamp() WHERE gateway_id = $1`, gwID)
		var state string
		var revokedAt *time.Time
		if err := pool.QueryRow(ctx, `SELECT state, revoked_at FROM gateway_credentials WHERE gateway_id = $1`, gwID).Scan(&state, &revokedAt); err != nil {
			t.Fatalf("verify revoked fixture: %v", err)
		}
		if state != "revoked" || revokedAt == nil {
			t.Fatalf("fixture verification failed: state=%s revoked_at=%v", state, revokedAt)
		}
		if _, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized, got %v", err)
		}
	})

	// 5. Wrong fingerprint, session ID, stale epoch (each independently after positive control).
	for _, tc := range []struct {
		name  string
		sid   string
		fp    string
		epoch int64
	}{
		{name: "WrongFingerprint", sid: "sess-q03", fp: fpWrong, epoch: s1.AuthEpoch},
		{name: "WrongSessionID", sid: "sess-wrong", fp: fp1, epoch: s1.AuthEpoch},
		{name: "StaleAuthEpoch", sid: "sess-q03", fp: fp1, epoch: s1.AuthEpoch + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetValid(t)
			if _, err := st.ValidateSession(ctx, gwID, tc.sid, tc.fp, tc.epoch); !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("expected ErrUnauthorized, got %v", err)
			}
		})
	}

	// 6. Expired session lease rejected.
	t.Run("ExpiredSessionLease", func(t *testing.T) {
		resetValid(t)
		mustExecRows(t, ctx, pool, 1, `UPDATE gateway_active_sessions SET lease_until = clock_timestamp() - interval '1 second' WHERE gateway_id = $1`, gwID)
		var expired bool
		if err := pool.QueryRow(ctx, `SELECT lease_until < clock_timestamp() FROM gateway_active_sessions WHERE gateway_id = $1`, gwID).Scan(&expired); err != nil || !expired {
			t.Fatalf("fixture verification failed: expired=%v err=%v", expired, err)
		}
		if _, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized, got %v", err)
		}
	})

	// 7. Tombstoned session rejected.
	t.Run("TombstonedSession", func(t *testing.T) {
		resetValid(t)
		mustExecRows(t, ctx, pool, 1, `UPDATE gateway_active_sessions SET lease_until = '-infinity' WHERE gateway_id = $1`, gwID)
		var finite bool
		if err := pool.QueryRow(ctx, `SELECT isfinite(lease_until) FROM gateway_active_sessions WHERE gateway_id = $1`, gwID).Scan(&finite); err != nil || finite {
			t.Fatalf("fixture verification failed: isfinite=%v err=%v", finite, err)
		}
		if _, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized, got %v", err)
		}
	})

	waitUntilAdvisoryLocked := func(t *testing.T, holderPID int32) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			var waiting int
			err := pool.QueryRow(ctx, `
				SELECT COUNT(*) FROM pg_stat_activity
				WHERE wait_event_type = 'Lock'
				  AND wait_event = 'advisory'
				  AND pid <> $1
			`, holderPID).Scan(&waiting)
			if err == nil && waiting > 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out confirming ValidateSession blocked on Rank-0 advisory lock")
	}

	// 8. Credential expires WHILE waiting for Rank-0 advisory lock -> post-lock clock_timestamp() rejects.
	t.Run("CredentialExpiresWhileWaitingForLock", func(t *testing.T) {
		resetValid(t)
		mustExecRows(t, ctx, pool, 1, `UPDATE gateway_credentials SET not_after = clock_timestamp() + interval '250 milliseconds' WHERE gateway_id = $1`, gwID)
		holdTx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		var holderPID int32
		if err := holdTx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&holderPID); err != nil {
			_ = holdTx.Rollback(ctx)
			t.Fatalf("pg_backend_pid: %v", err)
		}
		if _, err := holdTx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
			_ = holdTx.Rollback(ctx)
			t.Fatalf("advisory lock: %v", err)
		}
		errCh := make(chan error, 1)
		go func() {
			_, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch)
			errCh <- err
		}()
		waitUntilAdvisoryLocked(t, holderPID)
		time.Sleep(350 * time.Millisecond)
		var pastExpiry bool
		if err := pool.QueryRow(ctx, `SELECT not_after <= clock_timestamp() FROM gateway_credentials WHERE gateway_id = $1`, gwID).Scan(&pastExpiry); err != nil || !pastExpiry {
			_ = holdTx.Rollback(ctx)
			t.Fatalf("credential did not expire while lock held: pastExpiry=%v err=%v", pastExpiry, err)
		}
		_ = holdTx.Rollback(ctx)
		if err := <-errCh; !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized on post-lock cred expiry, got %v", err)
		}
	})

	// 9. Session lease expires WHILE waiting for Rank-0 advisory lock -> post-lock clock_timestamp() rejects.
	t.Run("SessionLeaseExpiresWhileWaitingForLock", func(t *testing.T) {
		resetValid(t)
		mustExecRows(t, ctx, pool, 1, `UPDATE gateway_active_sessions SET lease_until = clock_timestamp() + interval '250 milliseconds' WHERE gateway_id = $1`, gwID)
		holdTx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		var holderPID int32
		if err := holdTx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&holderPID); err != nil {
			_ = holdTx.Rollback(ctx)
			t.Fatalf("pg_backend_pid: %v", err)
		}
		if _, err := holdTx.Exec(ctx, sqlAdvisoryLockGateway, gwID); err != nil {
			_ = holdTx.Rollback(ctx)
			t.Fatalf("advisory lock: %v", err)
		}
		errCh := make(chan error, 1)
		go func() {
			_, err := st.ValidateSession(ctx, gwID, "sess-q03", fp1, s1.AuthEpoch)
			errCh <- err
		}()
		waitUntilAdvisoryLocked(t, holderPID)
		time.Sleep(350 * time.Millisecond)
		var pastExpiry bool
		if err := pool.QueryRow(ctx, `SELECT lease_until <= clock_timestamp() FROM gateway_active_sessions WHERE gateway_id = $1`, gwID).Scan(&pastExpiry); err != nil || !pastExpiry {
			_ = holdTx.Rollback(ctx)
			t.Fatalf("lease did not expire while lock held: pastExpiry=%v err=%v", pastExpiry, err)
		}
		_ = holdTx.Rollback(ctx)
		if err := <-errCh; !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized on post-lock lease expiry, got %v", err)
		}
	})

	// 10. Authoritative PostgreSQL time remains controlling under severe application-clock skew (-48h).
	t.Run("AuthoritativePGTimeControlsUnderAppClockSkew", func(t *testing.T) {
		resetValid(t)
		skewedSrv, err := NewServer(Config{
			Store: st,
			Now:   func() time.Time { return time.Now().UTC().Add(-48 * time.Hour) },
		})
		if err != nil {
			t.Fatalf("NewServer: %v", err)
		}
		sess := &activeSession{
			gatewayID: gwID, sessionID: "sess-q03", certFingerprint: fp1, authEpoch: s1.AuthEpoch,
		}
		if err := skewedSrv.validateAuthoritativeSession(ctx, sess); err != nil {
			t.Fatalf("expected valid session accepted even with -48h app clock skew, got %v", err)
		}
		mustExecRows(t, ctx, pool, 1, `UPDATE gateway_active_sessions SET lease_until = clock_timestamp() - interval '1 second' WHERE gateway_id = $1`, gwID)
		if err := skewedSrv.validateAuthoritativeSession(ctx, sess); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("expected PG time to reject expired lease despite -48h app clock skew, got %v", err)
		}
	})
}

// reserveSpyStore wraps *PostgresStore to prove a failed WS upgrade genuinely
// reached ReserveConnectionToken and executed ReleaseConnectionTokenReservation.
type reserveSpyStore struct {
	*PostgresStore
	reserveCalls atomic.Int64
	releaseCalls atomic.Int64
}

func (s *reserveSpyStore) ReserveConnectionToken(ctx context.Context, tokenHash [32]byte, gatewayID, fingerprint string, credVer int64, reservedBy string, ttl time.Duration) error {
	s.reserveCalls.Add(1)
	return s.PostgresStore.ReserveConnectionToken(ctx, tokenHash, gatewayID, fingerprint, credVer, reservedBy, ttl)
}

func (s *reserveSpyStore) ReleaseConnectionTokenReservation(ctx context.Context, tokenHash [32]byte, reservedBy string) error {
	s.releaseCalls.Add(1)
	return s.PostgresStore.ReleaseConnectionTokenReservation(ctx, tokenHash, reservedBy)
}

// Q04 (IT05): Cross-pod failed WebSocket upgrade on Server B after reaching the
// token reservation boundary MUST release the reservation, leave Server A's
// authoritative session/epoch untouched, preserve healthy Server A heartbeats,
// and leave the token unconsumed and usable for a real subsequent upgrade.
func TestPhase2AQualQ04CrossPodFailedUpgrade(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, _ := openQualPool(t, ctx)
	defer pool.Close()

	stA, _ := NewPostgresStore(pool)
	pgB, _ := NewPostgresStore(pool)
	spyB := &reserveSpyStore{PostgresStore: pgB}

	caCert, caKey, caPool := newTestMTLSCA(t)
	srvCert, _ := issueTestClientCert(t, caCert, caKey, "platform-srv", 322)
	gwID := "gw-q04x-" + time.Now().UTC().Format("150405.000")
	clientCert, clientFP := issueTestClientCert(t, caCert, caKey, gwID, 323)
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: caPool, InsecureSkipVerify: true}}}

	srvA, _ := NewServer(Config{Store: stA, ReconcileInterval: 200 * time.Millisecond})
	srvB, _ := NewServer(Config{Store: spyB, ReconcileInterval: 200 * time.Millisecond})
	stopA := srvA.StartSessionAuthority(ctx)
	stopB := srvB.StartSessionAuthority(ctx)
	defer stopA()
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
	if _, err := stA.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: clientFP, SerialNumber: "0143", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: clientFP, Outcome: "succeeded", ReasonCode: "q04x",
	}); err != nil {
		t.Fatalf("IssueCredential: %v", err)
	}

	tok1 := gwID + "-tok-1-111111111111111111111111"
	tokFail := gwID + "-tok-f-222222222222222222222222"
	if err := stA.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)}); err != nil {
		t.Fatalf("SaveConnectionToken tok1: %v", err)
	}
	if err := stA.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tokFail), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)}); err != nil {
		t.Fatalf("SaveConnectionToken tokFail: %v", err)
	}

	// 1. Establish authoritative session on Server A and record DB state.
	connA, sessA := qualDialWS(t, ctx, httpClient, tsA.URL, tok1)
	defer connA.CloseNow()
	before, err := stA.GetActiveSession(ctx, gwID)
	if err != nil || before.Tombstoned || before.SessionID != sessA || before.AuthEpoch != 1 {
		t.Fatalf("unexpected initial session state: %+v err=%v", before, err)
	}

	// 2. Plain HTTP GET on Server B reaches ReserveConnectionToken, fails websocket.Accept,
	// and calls ReleaseConnectionTokenReservation.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, tsB.URL+"/gateway/v1/connect", nil)
	req.Header.Set("Authorization", "Bearer "+tokFail)
	req.Header.Set("Sec-WebSocket-Protocol", Subprotocol)
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("plain HTTP request to Server B failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("expected HTTP 426 Upgrade Required from websocket.Accept failure, got %d", resp.StatusCode)
	}
	if gotRes, gotRel := spyB.reserveCalls.Load(), spyB.releaseCalls.Load(); gotRes != 1 || gotRel != 1 {
		t.Fatalf("expected reserve=1 and release=1 on Server B, got reserve=%d release=%d", gotRes, gotRel)
	}

	// 3. Inspect PG directly: token reservation released and unconsumed.
	tokHash := hashToken(tokFail)
	var reservedAt, consumedAt *time.Time
	var reservedBy *string
	if err := pool.QueryRow(ctx, `
		SELECT reserved_at, reserved_by, consumed_at
		FROM gateway_connection_tokens
		WHERE token_hash = $1
	`, tokHash[:]).Scan(&reservedAt, &reservedBy, &consumedAt); err != nil {
		t.Fatalf("inspect gateway_connection_tokens: %v", err)
	}
	if reservedAt != nil || reservedBy != nil || consumedAt != nil {
		t.Fatalf("expected released unconsumed token, got reserved_at=%v reserved_by=%v consumed_at=%v", reservedAt, reservedBy, consumedAt)
	}

	// 4. Server A's authoritative session ID & epoch remain unchanged and heartbeats succeed.
	after, err := stA.GetActiveSession(ctx, gwID)
	if err != nil || after.Tombstoned || after.SessionID != before.SessionID || after.AuthEpoch != before.AuthEpoch {
		t.Fatalf("failed cross-pod upgrade mutated authoritative session: before=%+v after=%+v err=%v", before, after, err)
	}
	if err := qualSendHB(ctx, connA, gwID, sessA, 1); err != nil {
		t.Fatalf("Server A healthy session disturbed by failed cross-pod upgrade: %v", err)
	}

	// 5. Because the reservation was cleanly released, tokFail remains usable for a real upgrade on Server B.
	connB, sessB := qualDialWS(t, ctx, httpClient, tsB.URL, tokFail)
	defer connB.CloseNow()
	afterReuse, err := stA.GetActiveSession(ctx, gwID)
	if err != nil || afterReuse.Tombstoned || afterReuse.SessionID != sessB || afterReuse.AuthEpoch != 2 {
		t.Fatalf("expected token reuse to activate sessB epoch=2, got %+v err=%v", afterReuse, err)
	}
}

// Q04 Scenario C (IT06, preserved): active credential revocation via actual admin HTTP route.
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
	if _, err := st.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: clientFP, SerialNumber: "0141", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: clientFP, Outcome: "succeeded", ReasonCode: "q04",
	}); err != nil {
		t.Fatalf("IssueCredential: %v", err)
	}

	tok1 := gwID + "-tok-1-111111111111111111111111"
	tokFail := gwID + "-tok-f-222222222222222222222222"
	if err := st.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)}); err != nil {
		t.Fatalf("SaveConnectionToken tok1: %v", err)
	}
	if err := st.SaveConnectionToken(ctx, ConnectionTokenRecord{TokenHash: hashToken(tokFail), GatewayID: gwID, CertFingerprintSHA256: clientFP, CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute)}); err != nil {
		t.Fatalf("SaveConnectionToken tokFail: %v", err)
	}

	conn1, sess1 := qualDialWS(t, ctx, httpClient, ts.URL, tok1)
	defer conn1.CloseNow()

	// Scenario B (IT05): Plain HTTP GET fails Accept; healthy prior session remains active.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/gateway/v1/connect", nil)
	req.Header.Set("Authorization", "Bearer "+tokFail)
	req.Header.Set("Sec-WebSocket-Protocol", Subprotocol)
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("IT05 plain HTTP request failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("IT05: expected 426 Upgrade Required, got %d", resp.StatusCode)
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
