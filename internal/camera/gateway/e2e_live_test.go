package gateway

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// Synthetic H.264 Constrained Baseline (42c01f) Annex-B SPS + PPS + IDR frame.
var e2eSyntheticH264 = []byte{
	0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xc0, 0x1f, 0x8c, 0x8d, 0x40, 0x28, 0x02, 0xdd, 0x35, 0x01, 0x01, 0x01, 0x40, 0x00, 0x00, 0x03, 0x00, 0x40, 0x00, 0x00, 0x0c, 0x83, 0xc6, 0x0c, 0x44, 0x80,
	0x00, 0x00, 0x00, 0x01, 0x68, 0xce, 0x3c, 0x80,
	0x00, 0x00, 0x00, 0x01, 0x65, 0x88, 0x84, 0x00, 0x33, 0xff,
}

type e2eAdmin struct{}

func (e2eAdmin) Authorize(r *http.Request) (AdminActor, error) {
	if r.Header.Get("X-E2E-Admin") != "ok" {
		return AdminActor{}, ErrUnauthorized
	}
	return AdminActor{ActorID: "e2e-admin", Role: "platform_admin", TenantID: "tenant-e2e"}, nil
}

// TestGatewayFullWireE2ELive exercises the complete WP1-C v0.4 + MediaMTX v1.12.2
// flow end-to-end using a wire-compatible gateway client (matching
// NexSutra_Legacy_Gateway @ 016530e) and a live MediaMTX v1.12.2 container:
//   CSR sign -> binding -> mTLS /enroll -> mTLS WSS /connect (hello+snapshot)
//   -> WHIP H.264 publish (Bearer, no ?) -> WHEP RTP read (>=5 pkts)
//   -> RevokeGatewaySession (WSS 4002 REVOKED + MediaMTX kick -> 0 sessions)
//   -> sanitized event redaction verification.
func TestGatewayFullWireE2ELive(t *testing.T) {
	apiURL := os.Getenv("E2E_MEDIAMTX_API_URL")
	webrtcURL := os.Getenv("E2E_MEDIAMTX_WEBRTC_URL")
	authListen := os.Getenv("E2E_MEDIAMTX_AUTH_ADDR")
	if apiURL == "" || webrtcURL == "" || authListen == "" {
		t.Skip("set E2E_MEDIAMTX_API_URL, E2E_MEDIAMTX_WEBRTC_URL, E2E_MEDIAMTX_AUTH_ADDR to run full wire E2E")
	}

	// 1. Synthetic PKI (Gateway CA + Platform server cert)
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "nexsutra-e2e-gw-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	caPool := x509.NewCertPool()
	caPool.AddCert(caCert)

	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	srvTLSCert := tls.Certificate{Certificate: [][]byte{srvDER}, PrivateKey: srvKey}
	signer, err := NewCertSigner(caCert, caKey)
	if err != nil {
		t.Fatal(err)
	}

	// 2. Real MediaAuthAuthority backed by live MediaMTX v1.12.2 Control API
	var evMu sync.Mutex
	var authEvents []SanitizedAuthEvent
	ctrl, err := NewHTTPControlClient(apiURL, "ctrl-svc", "ctrl-e2e-pass-only")
	if err != nil {
		t.Fatal(err)
	}
	mediaAuth, err := NewMediaAuthAuthority(MediaAuthConfig{
		AllowUnauthenticatedCallback: true, // isolated single-host loopback container test only
		APIUsername:                  "ctrl-svc",
		APIPassword:                  "ctrl-e2e-pass-only",
		ControlClient:                ctrl,
		OnEvent: func(ev SanitizedAuthEvent) {
			evMu.Lock()
			authEvents = append(authEvents, ev)
			evMu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	authMux := http.NewServeMux()
	authMux.Handle(GatewayMediaAuthRoute, mediaAuth)
	authSrv := &http.Server{Addr: authListen, Handler: authMux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = authSrv.ListenAndServe() }()
	defer func() { _ = authSrv.Close() }()
	time.Sleep(250 * time.Millisecond)

	// 3. Real Platform gateway.Server
	store := NewMemoryStore()
	gwSrv, err := NewServer(Config{
		Store:             store,
		CertSigner:        signer,
		AdminAuthorizer:   e2eAdmin{},
		MediaRevoker:      mediaAuth,
		HeartbeatInterval: 1 * time.Second,
		SessionLease:      10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	mtlsCfg, err := BuildServerTLSConfig(srvTLSCert, caPool)
	if err != nil {
		t.Fatal(err)
	}
	gwTS := httptest.NewUnstartedServer(gwSrv.Handler())
	gwTS.TLS = mtlsCfg
	gwTS.StartTLS()
	defer gwTS.Close()
	adminTS := httptest.NewServer(gwSrv.Handler())
	defer adminTS.Close()

	adminPost := func(path, idem string, body, dst any) {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, adminTS.URL+path, bytes.NewReader(b))
		req.Header.Set("X-E2E-Admin", "ok")
		req.Header.Set("Idempotency-Key", idem)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
			t.Fatalf("admin POST %s returned %d", path, resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
			t.Fatal(err)
		}
	}

	// 4. Gateway generates keypair + CSR locally; Platform signs leaf cert & binds child
	gwKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "gw-e2e-01"}}, gwKey)
	if err != nil {
		t.Fatal(err)
	}
	csrPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER}))

	var credResp CredentialResponse
	adminPost("/gateway/admin/v1/gateways/gw-e2e-01/credentials/issue", "idem-e2e-cred",
		IssueCredentialRequest{CSRPEM: csrPEM, ValidityDays: 30, Reason: "initial_provision"}, &credResp)
	block, _ := pem.Decode([]byte(credResp.CertificatePEM))
	if block == nil {
		t.Fatal("decode leaf cert PEM failed")
	}
	gwClientCert := tls.Certificate{Certificate: [][]byte{block.Bytes}, PrivateKey: gwKey}

	var bindResp BindingResponse
	adminPost("/gateway/admin/v1/bindings", "idem-e2e-bind", CreateBindingRequest{
		GatewayID:               "gw-e2e-01",
		SiteID:                  "site-e2e",
		LocalSourceID:           "src-cam-1",
		ChildID:                 "child-cam-1",
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "main"}},
		OperatorConfirmationRef: "e2e-confirm-1",
	}, &bindResp)

	// 5. Wire-compatible mTLS POST /gateway/v1/enroll
	clientTLS := &tls.Config{RootCAs: caPool, Certificates: []tls.Certificate{gwClientCert}, MinVersion: tls.VersionTLS12}
	mtlsHTTP := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: clientTLS},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	enrollBody, _ := json.Marshal(EnrollmentRequest{
		GatewayID:         "gw-e2e-01",
		CredentialVersion: credResp.CredentialVersion,
		SupportedVersions: []string{Subprotocol},
	})
	enrollReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, gwTS.URL+"/gateway/v1/enroll", bytes.NewReader(enrollBody))
	enrollReq.Header.Set("Content-Type", "application/json")
	enrollResp, err := mtlsHTTP.Do(enrollReq)
	if err != nil {
		t.Fatal(err)
	}
	var ticket EnrollmentSuccess
	if err := json.NewDecoder(enrollResp.Body).Decode(&ticket); err != nil {
		t.Fatal(err)
	}
	_ = enrollResp.Body.Close()
	if enrollResp.StatusCode != http.StatusCreated || ticket.SelectedVersion != Subprotocol {
		t.Fatalf("enroll failed: status=%d ticket=%+v", enrollResp.StatusCode, ticket)
	}

	// 6. Wire-compatible mTLS WSS /gateway/v1/connect -> hello + binding_snapshot
	wsURL := "wss" + strings.TrimPrefix(gwTS.URL, "https") + "/gateway/v1/connect"
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPClient:   mtlsHTTP,
		Subprotocols: []string{Subprotocol},
		HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + ticket.ConnectionToken}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "done")
	_, helloRaw, err := conn.Read(ctx)
	if err != nil || !strings.Contains(string(helloRaw), `"type":"hello"`) {
		t.Fatalf("expected hello, got %s err=%v", helloRaw, err)
	}
	_, snapRaw, err := conn.Read(ctx)
	if err != nil || !strings.Contains(string(snapRaw), "child-cam-1") {
		t.Fatalf("expected binding_snapshot with child-cam-1, got %s err=%v", snapRaw, err)
	}

	// 7. WHIP H.264 publish (Authorization: Bearer, zero ?) -> live MediaMTX v1.12.2
	pubGrant, pubTok, err := mediaAuth.IssuePublishGrant("gw-e2e-01", credResp.CertFingerprintSHA256, "sess-e2e", "child-cam-1", bindResp.BindingRevision, "main", "stream-e2e", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, readTok, err := mediaAuth.IssueReadGrant("gw-e2e-01", "child-cam-1", bindResp.BindingRevision, "main", "stream-e2e", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	pubPC, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pubPC.Close()
	track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{
		MimeType:    webrtc.MimeTypeH264,
		ClockRate:   90000,
		SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42c01f",
	}, "video", "nex-e2e")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pubPC.AddTrack(track); err != nil {
		t.Fatal(err)
	}
	pubOffer, err := pubPC.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	pubGather := webrtc.GatheringCompletePromise(pubPC)
	if err := pubPC.SetLocalDescription(pubOffer); err != nil {
		t.Fatal(err)
	}
	<-pubGather

	whipURL := webrtcURL + "/" + pubGrant.Path + "/whip"
	whipReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, whipURL, strings.NewReader(pubPC.LocalDescription().SDP))
	whipReq.Header.Set("Content-Type", "application/sdp")
	whipReq.Header.Set("Authorization", "Bearer "+pubTok)
	whipResp, err := http.DefaultClient.Do(whipReq)
	if err != nil {
		t.Fatal(err)
	}
	var whipAns bytes.Buffer
	_, _ = whipAns.ReadFrom(whipResp.Body)
	_ = whipResp.Body.Close()
	if whipResp.StatusCode != http.StatusCreated {
		t.Fatalf("WHIP publish failed: status=%d body=%s", whipResp.StatusCode, whipAns.String())
	}
	if err := pubPC.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: whipAns.String()}); err != nil {
		t.Fatal(err)
	}

	go func() {
		ticker := time.NewTicker(40 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := track.WriteSample(media.Sample{Data: e2eSyntheticH264, Duration: 40 * time.Millisecond}); err != nil {
					return
				}
			}
		}
	}()

	// Wait briefly for MediaMTX to receive the first H.264 packets before WHEP read.
	time.Sleep(800 * time.Millisecond)

	// 8. WHEP reader receives >=5 H.264 RTP packets
	readerPC, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer readerPC.Close()
	if _, err := readerPC.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	rtpCh := make(chan int, 100)
	readerPC.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		count := 0
		for {
			if _, _, rerr := tr.ReadRTP(); rerr != nil {
				return
			}
			count++
			select {
			case rtpCh <- count:
			default:
			}
		}
	})
	rOffer, err := readerPC.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	rGather := webrtc.GatheringCompletePromise(readerPC)
	if err := readerPC.SetLocalDescription(rOffer); err != nil {
		t.Fatal(err)
	}
	<-rGather

	whepURL := webrtcURL + "/" + pubGrant.Path + "/whep"
	whepReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, whepURL, strings.NewReader(readerPC.LocalDescription().SDP))
	whepReq.Header.Set("Content-Type", "application/sdp")
	whepReq.Header.Set("Authorization", "Bearer "+readTok)
	whepResp, err := http.DefaultClient.Do(whepReq)
	if err != nil {
		t.Fatal(err)
	}
	var whepAns bytes.Buffer
	_, _ = whepAns.ReadFrom(whepResp.Body)
	_ = whepResp.Body.Close()
	if whepResp.StatusCode != http.StatusCreated {
		t.Fatalf("WHEP read failed: status=%d body=%s", whepResp.StatusCode, whepAns.String())
	}
	if err := readerPC.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: whepAns.String()}); err != nil {
		t.Fatal(err)
	}

	pkts := 0
	deadline := time.After(6 * time.Second)
	for pkts < 5 {
		select {
		case n := <-rtpCh:
			pkts = n
		case <-deadline:
			t.Fatalf("timed out waiting for >=5 H.264 RTP packets, got %d", pkts)
		}
	}
	t.Logf("PASS E2E H.264 RTP packets received via WHEP: %d", pkts)

	// 9. Active gateway revocation closes WSS (4002 REVOKED) AND kicks all MediaMTX sessions
	gwSrv.RevokeGatewaySession(ctx, "gw-e2e-01", "revoked")
	for {
		_, data, rerr := conn.Read(ctx)
		if rerr != nil {
			if code := websocket.CloseStatus(rerr); code != websocket.StatusCode(CloseCodeRevoked) {
				t.Fatalf("expected close code %d (REVOKED), got %v", CloseCodeRevoked, code)
			}
			break
		}
		if strings.Contains(string(data), `"type":"revoke_gateway"`) {
			continue
		}
	}
	after, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 0 {
		t.Fatalf("expected 0 MediaMTX sessions after RevokeGatewaySession, got %+v", after)
	}

	// 10. Confirm zero token/query leaks in sanitized auth events
	evMu.Lock()
	defer evMu.Unlock()
	for _, ev := range authEvents {
		b, _ := json.Marshal(ev)
		s := string(b)
		if strings.Contains(s, pubTok) || strings.Contains(s, readTok) || strings.Contains(s, "jwt=") {
			t.Fatalf("redaction violation: %s", s)
		}
	}
	t.Logf("PASS E2E complete: WSS 4002 REVOKED, 0 remaining MediaMTX sessions, %d sanitized auth events", len(authEvents))
}
