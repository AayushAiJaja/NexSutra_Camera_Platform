package gateway

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type spyMediaRevoker struct {
	mu             sync.Mutex
	revokedGW      []string
	revokedChild   []string
	revokedCredFPs []string
}

func (s *spyMediaRevoker) RevokeGatewayMedia(_ context.Context, gatewayID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revokedGW = append(s.revokedGW, gatewayID)
	return nil
}

func (s *spyMediaRevoker) RevokeChildMedia(_ context.Context, gatewayID, childID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revokedChild = append(s.revokedChild, gatewayID+"/"+childID)
	return nil
}

func (s *spyMediaRevoker) RevokeCredentialMedia(_ context.Context, gatewayID, certFingerprint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revokedCredFPs = append(s.revokedCredFPs, gatewayID+":"+certFingerprint)
	return nil
}

func (s *spyMediaRevoker) snapshotCredFPs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.revokedCredFPs))
	copy(out, s.revokedCredFPs)
	return out
}

func newTestMTLSCA(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gen CA key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "nex-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create CA cert: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse CA cert: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return cert, key, pool
}

func issueTestClientCert(t *testing.T, caCert *x509.Certificate, caKey *ecdsa.PrivateKey, gwID string, serial int64) (tls.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gen client key: %v", err)
	}
	uri, err := url.Parse(ExpectedSANURI(gwID))
	if err != nil {
		t.Fatalf("parse SAN URI: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: gwID},
		URIs:         []*url.URL{uri},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create client cert: %v", err)
	}
	sum := sha256.Sum256(der)
	fp := hex.EncodeToString(sum[:])
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, fp
}

// F02: A higher-epoch fence notification arriving while s.sessions[gwID] is empty
// MUST record the monotonic fenceEpoch watermark so a paused lower-epoch socket
// cannot subsequently register.
func TestPhase2AFenceWatermarkBlocksStaleSocketInstall(t *testing.T) {
	st := NewMemoryStore()
	srv, err := NewServer(Config{Store: st})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	gwID := "gw-watermark-1"
	srv.HandleSessionFence(gwID, 2)

	srv.mu.Lock()
	wm := srv.fenceEpoch[gwID]
	srv.mu.Unlock()
	if wm != 2 {
		t.Fatalf("expected fenceEpoch=2, got %d", wm)
	}

	// Delayed older notification must never lower the watermark.
	srv.HandleSessionFence(gwID, 1)
	srv.mu.Lock()
	wm = srv.fenceEpoch[gwID]
	srv.mu.Unlock()
	if wm != 2 {
		t.Fatalf("older notification lowered fenceEpoch to %d", wm)
	}
}

// F04 + R01: Immediate rotation revokes ONLY exact revoked fingerprint(s) via
// FingerprintMediaRevoker and MUST NOT terminate a newer v3 session even when
// cleanup for v1 runs after v3 connected.
func TestPhase2ARotationScopedMediaAndSessionCleanup(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	rev := &spyMediaRevoker{}
	srv, err := NewServer(Config{Store: st, MediaRevoker: rev})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	gwID := "gw-rot-1"
	fp1 := testHexFP("rot-fp-1")
	fp2 := testHexFP("rot-fp-2")
	fp3 := testHexFP("rot-fp-3")
	seedTestCredAndToken(t, st, gwID, fp1, 1, "tok-rot-1111111111111111111111111111")

	now := time.Now().UTC()
	c2, revoked1, err := st.RotateCredentialWithRevoked(ctx, gwID, 1, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-a", SiteID: "site-a",
		CertFingerprintSHA256: fp2, SerialNumber: "02", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, true, AuditEvent{EventID: "e2", EventType: "gateway_credential.rotated", ActorID: "admin", TenantID: "tenant-a", SiteID: "site-a", GatewayID: gwID})
	if err != nil || len(revoked1) != 1 || revoked1[0] != fp1 {
		t.Fatalf("RotateCredentialWithRevoked v2: c2=%+v revoked=%v err=%v", c2, revoked1, err)
	}
	_, revoked2, err := st.RotateCredentialWithRevoked(ctx, gwID, c2.CredentialVersion, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-a", SiteID: "site-a",
		CertFingerprintSHA256: fp3, SerialNumber: "03", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, false, AuditEvent{EventID: "e3", EventType: "gateway_credential.rotated", ActorID: "admin", TenantID: "tenant-a", SiteID: "site-a", GatewayID: gwID})
	if err != nil || len(revoked2) != 0 {
		t.Fatalf("non-immediate RotateCredentialWithRevoked v3: revoked=%v err=%v", revoked2, err)
	}

	// Simulate an active healthy v3 session in the local map.
	srv.mu.Lock()
	srv.sessions[gwID] = &activeSession{sessionID: "sess-v3", gatewayID: gwID, certFingerprint: fp3, authEpoch: 1}
	srv.mu.Unlock()

	// Delayed cleanup from Rotation A (for fp1) MUST NOT delete sess-v3 AND MUST revoke fp1 media.
	for _, rfp := range revoked1 {
		srv.cleanupRevokedCredential(ctx, gwID, rfp, "rotated")
	}
	srv.mu.Lock()
	stillPresent := srv.sessions[gwID]
	srv.mu.Unlock()
	if stillPresent == nil || stillPresent.sessionID != "sess-v3" {
		t.Fatalf("delayed rotation cleanup killed healthy v3 session: %+v", stillPresent)
	}
	fps := rev.snapshotCredFPs()
	if len(fps) != 1 || fps[0] != gwID+":"+fp1 {
		t.Fatalf("expected RevokeCredentialMedia for %s:%s, got %v", gwID, fp1, fps)
	}
}

// F03: RevokeGatewayCredentialSession MUST NOT double-bump auth_epoch after an
// already-atomic RevokeCredential call.
func TestPhase2ANoDoubleEpochBumpOnRevokeCleanup(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	rev := &spyMediaRevoker{}
	srv, err := NewServer(Config{Store: st, MediaRevoker: rev})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	gwID := "gw-nodouble-1"
	fp1 := testHexFP("nd-fp-1")
	h1 := seedTestCredAndToken(t, st, gwID, fp1, 1, "tok-nd-11111111111111111111111111111")
	if err := st.ReserveConnectionToken(ctx, h1, gwID, fp1, 1, "sess-1", 10*time.Second); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if _, err := st.ActivateSession(ctx, h1, ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-1", CertFingerprintSHA256: fp1, Subprotocol: Subprotocol,
	}, 30*time.Second); err != nil {
		t.Fatalf("activate: %v", err)
	}
	if _, err := st.RevokeCredential(ctx, gwID, 1, fp1, AuditEvent{
		EventID: "ev-rev", EventType: "gateway_credential.revoked", ActorID: "admin", TenantID: "tenant-a", SiteID: "site-a", GatewayID: gwID,
	}); err != nil {
		t.Fatalf("RevokeCredential: %v", err)
	}
	afterStore, _ := st.GetActiveSession(ctx, gwID)
	if afterStore.AuthEpoch != 2 || !afterStore.Tombstoned {
		t.Fatalf("expected epoch=2 tombstoned after RevokeCredential, got %+v", afterStore)
	}
	srv.RevokeGatewayCredentialSession(ctx, gwID, fp1, "revoked")
	afterCleanup, _ := st.GetActiveSession(ctx, gwID)
	if afterCleanup.AuthEpoch != 2 {
		t.Fatalf("RevokeGatewayCredentialSession double-bumped auth_epoch: %d -> %d", afterStore.AuthEpoch, afterCleanup.AuthEpoch)
	}
}

// F01: Stale non-heartbeat inbound message MUST be rejected when authoritative
// session is tombstoned, and StartSessionAuthority stops boundedly.
func TestPhase2AStaleInboundControlMessageRejected(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	caCert, caKey, caPool := newTestMTLSCA(t)
	srvCert, _ := issueTestClientCert(t, caCert, caKey, "platform-srv", 10)
	clientCert, clientFP := issueTestClientCert(t, caCert, caKey, "gw-inbound-1", 11)

	st := NewMemoryStore()
	gwID := "gw-inbound-1"
	tok := "tok-inb-1111111111111111111111111111"
	seedTestCredAndToken(t, st, gwID, clientFP, 1, tok)

	msgSeen := make(chan string, 8)
	srv, err := NewServer(Config{
		Store:             st,
		ReconcileInterval: 100 * time.Millisecond,
		OnSessionMessage: func(_, _, msgType string) {
			msgSeen <- msgType
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	stopAuth := srv.StartSessionAuthority(ctx)
	defer stopAuth()

	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS, err = BuildServerTLSConfig(srvCert, caPool)
	if err != nil {
		t.Fatalf("BuildServerTLSConfig: %v", err)
	}
	ts.StartTLS()
	defer ts.Close()

	wsURL := "wss" + strings.TrimPrefix(ts.URL, "https") + "/gateway/v1/connect"
	hdr := http.Header{"Authorization": []string{"Bearer " + tok}}
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		Subprotocols: []string{Subprotocol},
		HTTPHeader:   hdr,
		HTTPClient: &http.Client{
			Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: caPool, InsecureSkipVerify: true}},
		},
	})
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer conn.CloseNow()

	// Read hello and extract session_id.
	_, helloRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read hello: %v", err)
	}
	var env MessageEnvelope
	if err := json.Unmarshal(helloRaw, &env); err != nil {
		t.Fatalf("unmarshal hello: %v", err)
	}
	// Consume initial binding_snapshot.
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatalf("read snapshot: %v", err)
	}

	// Fence the authoritative session directly in Store.
	if err := st.FenceGatewayCredentialSession(ctx, gwID, clientFP); err != nil {
		t.Fatalf("FenceGatewayCredentialSession: %v", err)
	}

	// Send non-heartbeat control message; server MUST reject and close with FENCED.
	payload, _ := json.Marshal(map[string]string{"snapshot_id": "snap_1"})
	rawMsg, _ := json.Marshal(MessageEnvelope{
		Version: ProtocolVersion, Type: "snapshot_applied",
		GatewayID: gwID, SessionID: env.SessionID,
		Timestamp: FormatUTC(time.Now().UTC()), Payload: payload,
	})
	_ = conn.Write(ctx, websocket.MessageText, rawMsg)
	_, _, err = conn.Read(ctx)
	if err == nil {
		t.Fatalf("expected fenced close on stale inbound control message")
	}
	select {
	case m := <-msgSeen:
		if m == "snapshot_applied" {
			t.Fatalf("stale snapshot_applied was accepted by server")
		}
	default:
	}
}
