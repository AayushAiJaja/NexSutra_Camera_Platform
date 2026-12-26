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
	"io"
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
	"github.com/pion/webrtc/v4/pkg/media"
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
	tmpl := &x509.CertificateRequest{URIs: []*url.URL{san}}
	der, err := x509.CreateCertificateRequest(rand.Reader, tmpl, priv)
	if err != nil {
		t.Fatalf("CreateCertificateRequest: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})), priv
}

type whipPublisher struct {
	pc       *webrtc.PeerConnection
	track    *webrtc.TrackLocalStaticSample
	stopSend chan struct{}
	sendDone chan struct{}
}

func (p *whipPublisher) Close() {
	select {
	case <-p.stopSend:
	default:
		close(p.stopSend)
	}
	<-p.sendDone
	_ = p.pc.Close()
}

func startWHIPFlowingPublisher(t *testing.T, ctx context.Context, whipURL, bearer string) (*whipPublisher, string) {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	track, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{
			MimeType:    webrtc.MimeTypeH264,
			ClockRate:   90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42c01f",
		},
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
	connected := make(chan struct{})
	var connOnce sync.Once
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		if st == webrtc.PeerConnectionStateConnected {
			connOnce.Do(func() { close(connected) })
		}
	})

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

	resp, err := postWHIP(ctx, whipURL, bearer, pc.LocalDescription().SDP)
	if err != nil {
		_ = pc.Close()
		t.Fatalf("WHIP POST: %v", err)
	}
	ansBytes, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || readErr != nil {
		_ = pc.Close()
		t.Fatalf("WHIP expected 201 Created, got status=%d err=%v body=%s", resp.StatusCode, readErr, string(ansBytes))
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(ansBytes)}); err != nil {
		_ = pc.Close()
		t.Fatalf("SetRemoteDescription(answer): %v", err)
	}

	select {
	case <-connected:
	case <-time.After(5 * time.Second):
		_ = pc.Close()
		t.Fatalf("WHIP PeerConnection did not reach Connected state within 5s (state=%s)", pc.ConnectionState())
	case <-ctx.Done():
		_ = pc.Close()
		t.Fatalf("context canceled waiting for WHIP Connected: %v", ctx.Err())
	}

	pub := &whipPublisher{
		pc:       pc,
		track:    track,
		stopSend: make(chan struct{}),
		sendDone: make(chan struct{}),
	}
	go func() {
		defer close(pub.sendDone)
		ticker := time.NewTicker(40 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-pub.stopSend:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = track.WriteSample(media.Sample{Data: e2eSyntheticH264, Duration: 40 * time.Millisecond})
			}
		}
	}()
	return pub, pc.ConnectionState().String()
}

func makeFreshWHIPOfferSDP(t *testing.T) (*webrtc.PeerConnection, string) {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	track, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{
			MimeType:    webrtc.MimeTypeH264,
			ClockRate:   90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42c01f",
		},
		"video", "nex-q05-replay",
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

type mtxPathStatus struct {
	Name          string `json:"name"`
	Ready         bool   `json:"ready"`
	BytesReceived uint64 `json:"bytesReceived"`
}

func getMediaMTXPathStatus(ctx context.Context, apiURL, user, pass, path string) (mtxPathStatus, bool, error) {
	// MediaMTX v3 Control API expects the raw slash-separated path name after /v3/paths/get/.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(apiURL, "/")+"/v3/paths/get/"+path, nil)
	if err != nil {
		return mtxPathStatus{}, false, err
	}
	req.SetBasicAuth(user, pass)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return mtxPathStatus{}, false, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return mtxPathStatus{}, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return mtxPathStatus{}, false, io.ErrUnexpectedEOF
	}
	var st mtxPathStatus
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return mtxPathStatus{}, false, err
	}
	return st, true, nil
}

func waitBytesIncreasing(t *testing.T, ctx context.Context, apiURL, user, pass, path string, minBaseline uint64) (first, second uint64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, found, err := getMediaMTXPathStatus(ctx, apiURL, user, pass, path)
		if err == nil && found && st.BytesReceived > minBaseline {
			if first == 0 {
				first = st.BytesReceived
			} else if st.BytesReceived > first {
				return first, st.BytesReceived
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for MediaMTX bytesReceived on %s to increase past baseline=%d (first=%d)", path, minBaseline, first)
	return 0, 0
}

func hasWebRTCSessionID(sessions []MediaMTXWebRTCSession, id string) bool {
	for _, s := range sessions {
		if s.ID == id {
			return true
		}
	}
	return false
}

// TestPhase2AQualQ05LivePGAndMediaMTXRevocation qualifies the full end-to-end
// administrative credential rotation and live flowing WHIP media revocation chain:
//   - Live PostgreSQL 16 (migration + authoritative session + atomic rotation)
//   - Real *gateway.Server with AdminAuthorizer & CertSigner
//   - Real MediaAuthAuthority & real HTTPControlClient
//   - Live bluenviron/mediamtx:1.12.2 with actual flowing H.264 RTP media
//   - Same gateway & child path used for replacement session to prove scoped fencing
//
// Scope note: WHIP publisher-side flow is qualified here. WHEP subscriber-side
// enforcement remains governed by WP1-C v0.4 outside Phase 2a scope.
func TestPhase2AQualQ05LivePGAndMediaMTXRevocation(t *testing.T) {
	apiURL := os.Getenv("GATEWAY_MEDIAMTX_API_URL")
	webrtcURL := os.Getenv("GATEWAY_MEDIAMTX_WEBRTC_URL")
	authListen := os.Getenv("GATEWAY_MEDIAMTX_AUTH_ADDR")
	if os.Getenv("GATEWAY_TEST_POSTGRES_DSN") == "" || apiURL == "" || webrtcURL == "" || authListen == "" {
		t.Skip("set GATEWAY_TEST_POSTGRES_DSN, GATEWAY_MEDIAMTX_API_URL, GATEWAY_MEDIAMTX_WEBRTC_URL, GATEWAY_MEDIAMTX_AUTH_ADDR")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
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
	// LIFO cleanup: authSrv.Close runs LAST so grant revokes still reach the callback server.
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

	// 2. Establish flowing H.264 WHIP session #1 on MediaMTX 1.12.2 and prove bytesReceived increases.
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
	pub1, connState1 := startWHIPFlowingPublisher(t, ctx, whipURL1, pubTok1)
	defer pub1.Close()

	origB1, origB2 := waitBytesIncreasing(t, ctx, apiURL, "ctrl-svc", "ctrl-test-pass-only", pubGrant1.Path, 0)
	sessions1, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatalf("ListWebRTCSessions #1: %v", err)
	}
	if len(sessions1) != 1 || sessions1[0].Path != pubGrant1.Path {
		t.Fatalf("expected 1 active WHIP session on %s, got %+v", pubGrant1.Path, sessions1)
	}
	origMTXSessionID := sessions1[0].ID

	// 3. Execute REAL admin HTTP credential rotation (RevokePreviousImmediately: true) while media is flowing.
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
	adminLatency := time.Since(rotStart)
	if rotResp.StatusCode != http.StatusOK || decErr != nil {
		t.Fatalf("admin rotate expected 200 OK, got status=%d err=%v", rotResp.StatusCode, decErr)
	}
	if rotOut.CredentialVersion != 2 || rotOut.CertFingerprintSHA256 == clientFP1 {
		t.Fatalf("unexpected rotated credential output: %+v", rotOut)
	}

	// 4. Verify authoritative PG16 state: old cred revoked (revoked_at IS NOT NULL), session tombstoned, epoch=2.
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

	// 5. Measure gateway WebSocket fencing latency.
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
	gwFenceLatency := time.Since(rotStart)
	wsCloseStatus := websocket.CloseStatus(closeErr)
	if wsCloseStatus != websocket.StatusCode(CloseCodeRevoked) && wsCloseStatus != websocket.StatusCode(CloseCodeFenced) {
		t.Fatalf("expected WS close 4002 or 4001 after rotation, got status=%d err=%v", wsCloseStatus, closeErr)
	}

	// 6. Verify specific obsolete MediaMTX session ID is removed.
	afterRev, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatalf("ListWebRTCSessions after rotate: %v", err)
	}
	if hasWebRTCSessionID(afterRev, origMTXSessionID) {
		t.Fatalf("obsolete MediaMTX session %s still active after rotate: %+v", origMTXSessionID, afterRev)
	}
	mediaTermLatency := time.Since(rotStart)

	// 7. Verify media-flow cessation even while pub1 sender goroutine is still attempting to write samples.
	postStopSt, postFound, err := getMediaMTXPathStatus(ctx, apiURL, "ctrl-svc", "ctrl-test-pass-only", pubGrant1.Path)
	if err != nil {
		t.Fatalf("getMediaMTXPathStatus after revoke: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	postStopSt2, postFound2, err := getMediaMTXPathStatus(ctx, apiURL, "ctrl-svc", "ctrl-test-pass-only", pubGrant1.Path)
	if err != nil {
		t.Fatalf("getMediaMTXPathStatus +300ms after revoke: %v", err)
	}
	flowCessationLatency := time.Since(rotStart)
	if (postFound && postStopSt.Ready) || (postFound2 && postStopSt2.Ready && postStopSt2.BytesReceived > postStopSt.BytesReceived) {
		t.Fatalf("obsolete media flow continued after revocation: s1=%+v(found=%v) s2=%+v(found=%v)", postStopSt, postFound, postStopSt2, postFound2)
	}
	pub1.Close()

	// 8. Explicit obsolete grant replay rejection using a FRESH valid WHIP offer.
	evMu.Lock()
	evBeforeReplay := len(events)
	evMu.Unlock()
	replayPC, replaySDP := makeFreshWHIPOfferSDP(t)
	defer func() { _ = replayPC.Close() }()
	respReplay, err := postWHIP(ctx, whipURL1, pubTok1, replaySDP)
	if err != nil {
		t.Fatalf("WHIP replay POST: %v", err)
	}
	replayBodyBytes, _ := io.ReadAll(respReplay.Body)
	_ = respReplay.Body.Close()
	replayBody := string(replayBodyBytes)
	// MediaMTX v1.12.2 translates HTTP auth callback 401 into WHIP HTTP 400 with
	// error body "authentication failed: ..." (also accept 401/403 directly).
	if respReplay.StatusCode != http.StatusUnauthorized && respReplay.StatusCode != http.StatusForbidden &&
		!(respReplay.StatusCode == http.StatusBadRequest && strings.Contains(strings.ToLower(replayBody), "authentication failed")) {
		t.Fatalf("expected explicit auth rejection on revoked grant replay, got HTTP %d body=%q", respReplay.StatusCode, replayBody)
	}
	evMu.Lock()
	replayDeniedReason := ""
	for _, ev := range events[evBeforeReplay:] {
		if !ev.Allowed && ev.Action == "publish" && ev.Path == pubGrant1.Path {
			replayDeniedReason = ev.Reason
		}
	}
	evMu.Unlock()
	if replayDeniedReason == "" {
		t.Fatalf("expected sanitized denied publish event correlating revoked grant replay")
	}

	// 9. Establish replacement gateway session #2 using the newly rotated mTLS cert.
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

	// 10. Issue replacement publish grant on the SAME gateway & child path to prove scoped fencing.
	repStart := time.Now()
	pubGrant2, pubTok2, err := auth.IssuePublishGrant(gwID, rotOut.CertFingerprintSHA256, sess2, "child-a", 1, "main", "stream-q05-2", 60*time.Second)
	if err != nil {
		t.Fatalf("IssuePublishGrant #2: %v", err)
	}
	if pubGrant2.Path != pubGrant1.Path {
		t.Fatalf("expected same path for replacement scope test: %s != %s", pubGrant2.Path, pubGrant1.Path)
	}
	t.Cleanup(func() {
		cCtx, cCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cCancel()
		_ = auth.RevokeGrant(cCtx, pubGrant2.GrantID)
	})
	whipURL2 := webrtcURL + "/" + pubGrant2.Path + "/whip"
	pub2, connState2 := startWHIPFlowingPublisher(t, ctx, whipURL2, pubTok2)
	defer pub2.Close()

	preCleanB1, preCleanB2 := waitBytesIncreasing(t, ctx, apiURL, "ctrl-svc", "ctrl-test-pass-only", pubGrant2.Path, 0)
	replacementReadyLatency := time.Since(repStart)
	sessions2, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatalf("ListWebRTCSessions #2: %v", err)
	}
	if len(sessions2) != 1 || sessions2[0].Path != pubGrant2.Path {
		t.Fatalf("expected 1 replacement session on %s, got %+v", pubGrant2.Path, sessions2)
	}
	repMTXSessionID := sessions2[0].ID

	// 11. Delayed obsolete credential cleanup MUST NOT terminate or halt replacement flowing media!
	if err := auth.RevokeCredentialMedia(ctx, gwID, clientFP1); err != nil {
		t.Fatalf("delayed RevokeCredentialMedia(old fp): %v", err)
	}
	sessionsAfterCleanup, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatalf("ListWebRTCSessions after delayed cleanup: %v", err)
	}
	if !hasWebRTCSessionID(sessionsAfterCleanup, repMTXSessionID) {
		t.Fatalf("replacement MediaMTX session %s was terminated by delayed obsolete cleanup: %+v", repMTXSessionID, sessionsAfterCleanup)
	}
	postCleanB1, postCleanB2 := waitBytesIncreasing(t, ctx, apiURL, "ctrl-svc", "ctrl-test-pass-only", pubGrant2.Path, preCleanB2)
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

	t.Logf("Q05 evidence: orig_state=%s orig_mtx_id=%s orig_bytes=%d->%d ws_close=%d replay_http=%d replay_reason=%s rep_state=%s rep_mtx_id=%s pre_cleanup_bytes=%d->%d post_cleanup_bytes=%d->%d",
		connState1, origMTXSessionID, origB1, origB2, wsCloseStatus, respReplay.StatusCode, replayDeniedReason, connState2, repMTXSessionID, preCleanB1, preCleanB2, postCleanB1, postCleanB2)
	t.Logf("Q05 latencies: admin_op=%v gateway_fencing=%v media_termination=%v media_flow_cessation=%v replacement_media_ready=%v (WHIP publish path; WHEP subscriber path deferred outside Phase 2a)",
		adminLatency, gwFenceLatency, mediaTermLatency, flowCessationLatency, replacementReadyLatency)
}
