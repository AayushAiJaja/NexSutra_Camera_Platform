package gateway

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/pion/webrtc/v4"
)

func createTestGatewayCSR(t *testing.T, gatewayID string) (string, *ecdsa.PrivateKey) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	san, err := url.Parse(ExpectedSANURI(gatewayID))
	if err != nil {
		t.Fatalf("parse SAN: %v", err)
	}
	tmpl := &x509.CertificateRequest{
		URIs: []*url.URL{san},
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, tmpl, priv)
	if err != nil {
		t.Fatalf("CreateCertificateRequest: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})
	return string(pemBytes), priv
}

func makeWHIPOfferSDP(t *testing.T) (*webrtc.PeerConnection, string) {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	track, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000},
		"video", "nex-q05",
	)
	if err != nil {
		_ = pc.Close()
		t.Fatalf("NewTrackLocalStaticSample: %v", err)
	}
	if _, err := pc.AddTrack(track); err != nil {
		_ = pc.Close()
		t.Fatalf("AddTrack: %v", err)
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		_ = pc.Close()
		t.Fatalf("CreateOffer: %v", err)
	}
	gatherDone := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		_ = pc.Close()
		t.Fatalf("SetLocalDescription: %v", err)
	}
	<-gatherDone
	return pc, pc.LocalDescription().SDP
}

func postWHIP(ctx context.Context, whipURL, bearer, sdp string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, whipURL, strings.NewReader(sdp))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/sdp")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return http.DefaultClient.Do(req)
}

// TestPhase2AQualQ05LivePGAndMediaMTXRevocation qualifies the full end-to-end
// administrative credential rotation and live MediaMTX revocation chain:
//   - Live PostgreSQL 16 (migration + authoritative session + atomic rotation)
//   - Real *gateway.Server with AdminAuthorizer & CertSigner
//   - Real MediaAuthAuthority & real HTTPControlClient
//   - Live bluenviron/mediamtx:1.12.2 (WHIP publish path; WHEP read path not exercised)
//
// Enable with GATEWAY_TEST_POSTGRES_DSN, GATEWAY_MEDIAMTX_API_URL,
// GATEWAY_MEDIAMTX_WEBRTC_URL, and GATEWAY_MEDIAMTX_AUTH_ADDR.
func TestPhase2AQualQ05LivePGAndMediaMTXRevocation(t *testing.T) {
	apiURL := os.Getenv("GATEWAY_MEDIAMTX_API_URL")
	webrtcURL := os.Getenv("GATEWAY_MEDIAMTX_WEBRTC_URL")
	authListen := os.Getenv("GATEWAY_MEDIAMTX_AUTH_ADDR")
	if os.Getenv("GATEWAY_TEST_POSTGRES_DSN") == "" || apiURL == "" || webrtcURL == "" || authListen == "" {
		t.Skip("set GATEWAY_TEST_POSTGRES_DSN, GATEWAY_MEDIAMTX_API_URL, GATEWAY_MEDIAMTX_WEBRTC_URL, GATEWAY_MEDIAMTX_AUTH_ADDR")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	pool, _ := openQualPool(t, ctx)
	defer pool.Close()

	st, err := NewPostgresStore(pool)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}

	var evMu sync.Mutex
	var events []SanitizedAuthEvent
	auth, err := NewMediaAuthAuthority(MediaAuthConfig{
		AllowUnauthenticatedCallback: true, // isolated localhost test only
		APIUsername:                  "ctrl-svc",
		APIPassword:                  "ctrl-test-pass-only",
		OnEvent: func(ev SanitizedAuthEvent) {
			evMu.Lock()
			events = append(events, ev)
			evMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewMediaAuthAuthority: %v", err)
	}
	ctrl, err := NewHTTPControlClient(apiURL, "ctrl-svc", "ctrl-test-pass-only")
	if err != nil {
		t.Fatalf("NewHTTPControlClient: %v", err)
	}
	auth.cfg.ControlClient = ctrl

	mux := http.NewServeMux()
	mux.Handle(GatewayMediaAuthRoute, auth)
	authSrv := &http.Server{Addr: authListen, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = authSrv.ListenAndServe() }()
	t.Cleanup(func() { _ = authSrv.Close() })
	time.Sleep(300 * time.Millisecond)

	caCert, caKey, caPool := newTestMTLSCA(t)
	srvCert, _ := issueTestClientCert(t, caCert, caKey, "platform-srv", 400)
	signer, err := NewCertSigner(caCert, caKey)
	if err != nil {
		t.Fatalf("NewCertSigner: %v", err)
	}

	gwID := "gw-q05-" + time.Now().UTC().Format("150405.000")
	clientCert1, clientFP1 := issueTestClientCert(t, caCert, caKey, gwID, 401)
	client1 := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert1}, RootCAs: caPool, InsecureSkipVerify: true}}}

	srv, err := NewServer(Config{
		Store:             st,
		CertSigner:        signer,
		AdminAuthorizer:   staticTestAdminAuth{},
		MediaRevoker:      auth,
		MediaGrantIssuer:  auth,
		ReconcileInterval: 200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	stopAuth := srv.StartSessionAuthority(ctx)
	defer stopAuth()
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS, _ = BuildServerTLSConfig(srvCert, caPool)
	ts.StartTLS()
	defer ts.Close()

	now := time.Now().UTC()
	if _, err := st.IssueCredential(ctx, CredentialRecord{
		GatewayID: gwID, TenantID: "tenant-1", SiteID: "site-1",
		CertFingerprintSHA256: clientFP1, SerialNumber: "0191", SANURI: ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
	}, AuditEvent{
		EventID: newID("evt"), EventType: "gateway_credential.issued", OccurredAt: FormatUTC(now),
		ActorID: "admin-1", ActorRole: "platform_admin", TenantID: "tenant-1",
		SiteID: "site-1", GatewayID: gwID, CertFingerprintSHA256: clientFP1, Outcome: "succeeded", ReasonCode: "q05",
	}); err != nil {
		t.Fatalf("IssueCredential: %v", err)
	}

	// 1. Establish authoritative gateway session #1 on PG16.
	tok1 := gwID + "-tok-1-111111111111111111111111"
	if err := st.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: hashToken(tok1), GatewayID: gwID, CertFingerprintSHA256: clientFP1,
		CredentialVersion: 1, ExpiresAt: now.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("SaveConnectionToken tok1: %v", err)
	}
	conn1, sess1 := qualDialWS(t, ctx, client1, ts.URL, tok1)
	defer conn1.CloseNow()

	// 2. Issue publish grant bound to (gwID, clientFP1, sess1) and establish live MediaMTX WHIP session.
	pubGrant1, pubTok1, err := auth.IssuePublishGrant(gwID, clientFP1, sess1, "child-a", 1, "main", "stream-q05-1", 60*time.Second)
	if err != nil {
		t.Fatalf("IssuePublishGrant #1: %v", err)
	}
	t.Cleanup(func() {
		cCtx, cCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cCancel()
		_ = auth.RevokeGrant(cCtx, pubGrant1.GrantID)
	})
	whipURL1 := webrtcURL + "/" + pubGrant1.Path + "/whip"
	pc1, sdp1 := makeWHIPOfferSDP(t)
	defer func() { _ = pc1.Close() }()
	resp1, err := postWHIP(ctx, whipURL1, pubTok1, sdp1)
	if err != nil {
		t.Fatalf("WHIP #1 POST: %v", err)
	}
	_ = resp1.Body.Close()
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("WHIP #1 expected 201 Created, got %d", resp1.StatusCode)
	}

	// 3. Verify live MediaMTX session #1 is active.
	active1, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatalf("ListWebRTCSessions #1: %v", err)
	}
	if len(active1) != 1 || active1[0].Path != pubGrant1.Path {
		t.Fatalf("expected 1 active WHIP session on %s, got %+v", pubGrant1.Path, active1)
	}

	// 4. Execute REAL administrative HTTP credential rotation endpoint (RevokePreviousImmediately: true).
	csr2, priv2 := createTestGatewayCSR(t, gwID)
	rotBody, _ := json.Marshal(RotateCredentialRequest{
		ExpectedCredentialVersion: 1,
		CSRPEM:                    csr2,
		ValidityDays:              7,
		RevokePreviousImmediately: true,
		Reason:                    "scheduled_rotation",
	})
	rotStart := time.Now()
	rotReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/gateway/admin/v1/gateways/"+gwID+"/credentials/rotate", bytes.NewReader(rotBody))
	rotReq.Header.Set("Idempotency-Key", newID("idem"))
	rotReq.Header.Set("Content-Type", "application/json")
	rotResp, err := client1.Do(rotReq)
	if err != nil {
		t.Fatalf("admin rotate request: %v", err)
	}
	var rotOut CredentialResponse
	decErr := json.NewDecoder(rotResp.Body).Decode(&rotOut)
	_ = rotResp.Body.Close()
	rotDur := time.Since(rotStart)
	if rotResp.StatusCode != http.StatusOK || decErr != nil {
		t.Fatalf("admin rotate expected 200 OK, got status=%d err=%v", rotResp.StatusCode, decErr)
	}
	if rotOut.CredentialVersion != 2 || rotOut.CertFingerprintSHA256 == clientFP1 {
		t.Fatalf("unexpected rotated credential output: %+v", rotOut)
	}

	// 5. Verify authoritative PG16 state: old cred revoked (revoked_at IS NOT NULL), session tombstoned, epoch=2.
	var oldState string
	var oldRevokedAt *time.Time
	if err := pool.QueryRow(ctx, `SELECT state, revoked_at FROM gateway_credentials WHERE gateway_id = $1 AND credential_version = 1`, gwID).Scan(&oldState, &oldRevokedAt); err != nil {
		t.Fatalf("inspect old credential: %v", err)
	}
	if oldState != "revoked" || oldRevokedAt == nil {
		t.Fatalf("expected old credential revoked with revoked_at, got state=%s revoked_at=%v", oldState, oldRevokedAt)
	}
	cur, err := st.GetActiveSession(ctx, gwID)
	if err != nil || !cur.Tombstoned || cur.AuthEpoch != 2 {
		t.Fatalf("expected tombstoned epoch=2 after rotation, got %+v err=%v", cur, err)
	}

	// 6. Verify obsolete gateway WebSocket #1 closed with REVOKED (4002) or FENCED (4001).
	rCtx, rCancel := context.WithTimeout(ctx, 3*time.Second)
	var closeErr error
	for i := 0; i < 3; i++ {
		_, _, err := conn1.Read(rCtx)
		if err != nil {
			closeErr = err
			break
		}
	}
	rCancel()
	if status := websocket.CloseStatus(closeErr); status != websocket.StatusCode(CloseCodeRevoked) && status != websocket.StatusCode(CloseCodeFenced) {
		t.Fatalf("expected WS close 4002 or 4001 after rotation, got status=%d err=%v", status, closeErr)
	}

	// 7. Verify live MediaMTX session #1 was terminated through the production rotation path.
	afterRev, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatalf("ListWebRTCSessions after rotate: %v", err)
	}
	if len(afterRev) != 0 {
		t.Fatalf("expected 0 MediaMTX sessions after admin rotate, got %+v", afterRev)
	}
	t.Logf("Q05 admin rotate + PG fencing + live MediaMTX WHIP termination latency: %v (WHIP publish path exercised; WHEP read path not exercised)", rotDur)

	// 8. Verify obsolete publish grant replay is denied.
	respReplay, err := postWHIP(ctx, whipURL1, pubTok1, sdp1)
	if err != nil {
		t.Fatalf("WHIP replay POST: %v", err)
	}
	_ = respReplay.Body.Close()
	if respReplay.StatusCode == http.StatusCreated {
		t.Fatalf("expected replayed obsolete publish grant to be denied, got 201")
	}

	// 9. Establish replacement gateway session #2 using the newly rotated mTLS certificate.
	privPEM, err := x509.MarshalECPrivateKey(priv2)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey: %v", err)
	}
	clientCert2, err := tls.X509KeyPair([]byte(rotOut.CertificatePEM), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: privPEM}))
	if err != nil {
		t.Fatalf("X509KeyPair: %v", err)
	}
	client2 := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{clientCert2}, RootCAs: caPool, InsecureSkipVerify: true}}}

	tok2 := gwID + "-tok-2-222222222222222222222222"
	if err := st.SaveConnectionToken(ctx, ConnectionTokenRecord{
		TokenHash: hashToken(tok2), GatewayID: gwID, CertFingerprintSHA256: rotOut.CertFingerprintSHA256,
		CredentialVersion: 2, ExpiresAt: time.Now().UTC().Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("SaveConnectionToken tok2: %v", err)
	}
	conn2, sess2 := qualDialWS(t, ctx, client2, ts.URL, tok2)
	defer conn2.CloseNow()

	// 10. Issue replacement publish grant bound to clientFP2 / sess2 and establish live MediaMTX WHIP session #2.
	pubGrant2, pubTok2, err := auth.IssuePublishGrant(gwID, rotOut.CertFingerprintSHA256, sess2, "child-a", 1, "main", "stream-q05-2", 60*time.Second)
	if err != nil {
		t.Fatalf("IssuePublishGrant #2: %v", err)
	}
	t.Cleanup(func() {
		cCtx, cCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cCancel()
		_ = auth.RevokeGrant(cCtx, pubGrant2.GrantID)
	})
	whipURL2 := webrtcURL + "/" + pubGrant2.Path + "/whip"
	pc2, sdp2 := makeWHIPOfferSDP(t)
	defer func() { _ = pc2.Close() }()
	resp2, err := postWHIP(ctx, whipURL2, pubTok2, sdp2)
	if err != nil {
		t.Fatalf("WHIP #2 POST: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("WHIP #2 expected 201 Created, got %d", resp2.StatusCode)
	}

	// 11. Delayed obsolete credential cleanup MUST NOT terminate the replacement session!
	if err := auth.RevokeCredentialMedia(ctx, gwID, clientFP1); err != nil {
		t.Fatalf("delayed RevokeCredentialMedia(old fp): %v", err)
	}
	active2, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatalf("ListWebRTCSessions #2: %v", err)
	}
	if len(active2) != 1 || active2[0].Path != pubGrant2.Path {
		t.Fatalf("replacement WHIP session was NOT preserved after delayed obsolete cleanup: %+v", active2)
	}
	if err := qualSendHB(ctx, conn2, gwID, sess2, 1); err != nil {
		t.Fatalf("replacement gateway session failed heartbeat: %v", err)
	}

	// 12. Verify zero token/query leaks in sanitized auth events.
	evMu.Lock()
	defer evMu.Unlock()
	for _, ev := range events {
		if strings.Contains(ev.Reason, pubTok1) || strings.Contains(ev.Reason, pubTok2) || strings.Contains(ev.Path, "jwt=") {
			t.Fatalf("sanitized event leaked token: %+v", ev)
		}
	}
}
