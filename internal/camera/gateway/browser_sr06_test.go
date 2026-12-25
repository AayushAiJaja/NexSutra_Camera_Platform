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
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

type browserReport struct {
	OK                 bool   `json:"ok"`
	Error              string `json:"error,omitempty"`
	Width              int    `json:"width"`
	Height             int    `json:"height"`
	TotalVideoFrames   int    `json:"totalVideoFrames"`
	DroppedVideoFrames int    `json:"droppedVideoFrames"`
}

// TestLegacyGatewayWSSAndMediaComponentIntegration combines two explicit checks:
//  1. Control-plane compatibility with the REAL compiled legacy-gateway binary
//     (mTLS /enroll -> mTLS WSS /connect -> hello + binding_snapshot ->
//     snapshot_applied ack -> sustained heartbeat exchange -> 4002 REVOKED).
//  2. Media-plane component integration test (synthetic H.264 published via a
//     Pion WebRTC WHIP driver — NOT the gateway binary's RTSP->WHIP bridge —
//     through live MediaMTX v1.12.2 + MediaAuthAuthority to headless Chrome 159).
func TestLegacyGatewayWSSAndMediaComponentIntegration(t *testing.T) {
	lgBin := os.Getenv("LG_BINARY_PATH")
	chromeBin := os.Getenv("CHROME_BINARY_PATH")
	apiURL := os.Getenv("BROWSER_SR06_MEDIAMTX_API_URL")
	webrtcURL := os.Getenv("BROWSER_SR06_MEDIAMTX_WEBRTC_URL")
	authListen := os.Getenv("BROWSER_SR06_AUTH_ADDR")
	if lgBin == "" || chromeBin == "" || apiURL == "" || webrtcURL == "" || authListen == "" {
		t.Skip("set LG_BINARY_PATH, CHROME_BINARY_PATH, BROWSER_SR06_* env vars")
	}
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found")
	}

	tmpDir := t.TempDir()
	// 1. Generate synthetic 640x360 H.264 Constrained Baseline bitstream
	srcH264 := filepath.Join(tmpDir, "src.h264")
	genCmd := exec.Command(ffmpegBin,
		"-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25:duration=4",
		"-c:v", "libx264", "-profile:v", "baseline", "-level", "3.1",
		"-pix_fmt", "yuv420p", "-g", "25", "-keyint_min", "25", "-bf", "0",
		"-tune", "zerolatency", "-f", "h264", srcH264,
	)
	if out, err := genCmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate failed: %v\n%s", err, out)
	}
	rawH264, err := os.ReadFile(srcH264)
	if err != nil {
		t.Fatal(err)
	}
	accessUnits := splitAnnexBFrames(rawH264)

	// 2. Synthetic PKI (Gateway CA + Platform server cert)
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "nexsutra-sr06-ca"},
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
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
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
	srvCert := tls.Certificate{Certificate: [][]byte{srvDER}, PrivateKey: srvKey}
	signer, err := NewCertSigner(caCert, caKey)
	if err != nil {
		t.Fatal(err)
	}

	// 3. Start MediaAuthAuthority + Gateway Server with R02 session message observer
	var evMu sync.Mutex
	var authEvents []SanitizedAuthEvent
	ctrl, err := NewHTTPControlClient(apiURL, "ctrl-svc", "ctrl-browser-pass-only")
	if err != nil {
		t.Fatal(err)
	}
	mediaAuth, err := NewMediaAuthAuthority(MediaAuthConfig{
		AllowUnauthenticatedCallback: true, // isolated single-host loopback test only
		APIUsername:                  "ctrl-svc",
		APIPassword:                  "ctrl-browser-pass-only",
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
	defer authSrv.Close()

	var msgMu sync.Mutex
	var snapAppliedCount int
	var heartbeatCount int
	var heartbeatAckCount int
	var firstSessionID string
	var sessionChanged bool
	var enrollCount atomic.Int32
	var connectCount atomic.Int32

	store := NewMemoryStore()
	gwSrv, err := NewServer(Config{
		Store:             store,
		CertSigner:        signer,
		AdminAuthorizer:   e2eAdmin{},
		MediaRevoker:      mediaAuth,
		HeartbeatInterval: 1 * time.Second,
		SessionLease:      3 * time.Second,
		OnSessionMessage: func(_, sessionID, msgType string) {
			msgMu.Lock()
			defer msgMu.Unlock()
			if firstSessionID == "" {
				firstSessionID = sessionID
			} else if firstSessionID != sessionID {
				sessionChanged = true
			}
			switch msgType {
			case "snapshot_applied":
				snapAppliedCount++
			case "heartbeat":
				heartbeatCount++
			case "heartbeat_ack":
				heartbeatAckCount++
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mtlsCfg, err := BuildServerTLSConfig(srvCert, caPool)
	if err != nil {
		t.Fatal(err)
	}
	loggedGWHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gateway/v1/enroll":
			enrollCount.Add(1)
		case "/gateway/v1/connect":
			connectCount.Add(1)
		}
		gwSrv.Handler().ServeHTTP(w, r)
	})
	gwTS := httptest.NewUnstartedServer(loggedGWHandler)
	gwTS.TLS = mtlsCfg
	gwTS.StartTLS()
	defer gwTS.Close()

	// 4. Generate gateway keypair + CSR locally; sign leaf cert & create binding
	gwKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "gw-bin-01"}}, gwKey)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.SignGatewayCSR("gw-bin-01", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER})), 30, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.IssueCredential(context.Background(), CredentialRecord{
		GatewayID:             "gw-bin-01",
		TenantID:              "tenant-e2e",
		SiteID:                "site-e2e",
		CertFingerprintSHA256: signed.CertFingerprintSHA256,
		SerialNumber:          signed.SerialNumber,
		SANURI:                signed.SANURI,
		State:                 "active",
		NotBefore:             signed.NotBefore,
		NotAfter:              signed.NotAfter,
	}, AuditEvent{EventID: "evt-bin-cred", EventType: "gateway_credential.issued", OccurredAt: FormatUTC(time.Now()), ActorID: "admin", ActorRole: "platform_admin", TenantID: "tenant-e2e", SiteID: "site-e2e", GatewayID: "gw-bin-01", CertFingerprintSHA256: signed.CertFingerprintSHA256, Outcome: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateBinding(context.Background(), BindingRecord{
		BindingID:               "bind-bin-01",
		GatewayID:               "gw-bin-01",
		TenantID:                "tenant-e2e",
		SiteID:                  "site-e2e",
		LocalSourceID:           "src-1",
		ChildID:                 "child-bin-1",
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "main"}},
		OperatorConfirmationRef: "ok-bin",
	}, AuditEvent{EventID: "evt-bin-bind", EventType: "binding.approved", OccurredAt: FormatUTC(time.Now()), ActorID: "admin", ActorRole: "platform_admin", TenantID: "tenant-e2e", SiteID: "site-e2e", GatewayID: "gw-bin-01", ChildID: "child-bin-1", BindingID: "bind-bin-01", Outcome: "succeeded"}); err != nil {
		t.Fatal(err)
	}

	// Short /tmp dir stays under macOS 104-byte Unix socket path limit.
	shortDir, err := os.MkdirTemp("/tmp", "lg-sr06-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortDir) })
	stateDir := filepath.Join(shortDir, "st")
	sockDir := filepath.Join(shortDir, "sk")
	_ = os.MkdirAll(stateDir, 0o700)
	_ = os.MkdirAll(sockDir, 0o750)
	certFile := filepath.Join(tmpDir, "gw.crt")
	keyFile := filepath.Join(tmpDir, "gw.key")
	caFile := filepath.Join(tmpDir, "ca.crt")
	keyDER, err := x509.MarshalECPrivateKey(gwKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certFile, []byte(signed.CertPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caFile, caPEM, 0o644); err != nil {
		t.Fatal(err)
	}

	// 5. Launch real compiled legacy-gateway CLI binary and verify R02:
	//    snapshot_applied + >= 2 heartbeats + single sustained session (no reconnect loop).
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	wssURL := "wss" + strings.TrimPrefix(gwTS.URL, "https") + "/gateway/v1/connect"
	lgCmd := exec.CommandContext(ctx, lgBin,
		"-state-dir", stateDir,
		"-socket-dir", sockDir,
		"-gateway-id", "gw-bin-01",
		"-boot-id", "boot-e2e-1",
		"-cloud-enroll-url", gwTS.URL+"/gateway/v1/enroll",
		"-cloud-wss-url", wssURL,
		"-mtls-cert", certFile,
		"-mtls-key", keyFile,
		"-mtls-ca", caFile,
	)
	var lgOut syncBuffer
	lgCmd.Stdout = &lgOut
	lgCmd.Stderr = &lgOut
	if err := lgCmd.Start(); err != nil {
		t.Fatalf("start legacy-gateway binary failed: %v", err)
	}
	lgExited := make(chan error, 1)
	go func() { lgExited <- lgCmd.Wait() }()
	defer func() {
		_ = lgCmd.Process.Kill()
	}()

	// STRICT R02: Require snapshot_applied >= 1, >= 3 consecutive heartbeat/ack
	// exchanges, AND sustained WSS connectivity BEYOND the original 3s SessionLease
	// on the exact same session (enroll=1, connect=1, zero reconnect loops).
	sessionStart := time.Now()
	deadline := sessionStart.Add(10 * time.Second)
	sustainedOK := false
	for time.Now().Before(deadline) {
		msgMu.Lock()
		sa, hb, hba, changed := snapAppliedCount, heartbeatCount, heartbeatAckCount, sessionChanged
		msgMu.Unlock()
		if changed {
			t.Fatalf("R02 failed: WSS session changed unexpectedly (reconnect loop); enroll=%d connect=%d", enrollCount.Load(), connectCount.Load())
		}
		if sa >= 1 && hb >= 3 && hba >= 3 && time.Since(sessionStart) >= 3500*time.Millisecond {
			sustainedOK = true
			t.Logf("PASS R02 sustained WSS beyond lease (elapsed=%v > 3s): enroll=1 connect=1 snapshot_applied=%d heartbeat=%d heartbeat_ack=%d session_id=%s",
				time.Since(sessionStart).Round(time.Millisecond), sa, hb, hba, firstSessionID)
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !sustainedOK {
		msgMu.Lock()
		sa, hb, hba := snapAppliedCount, heartbeatCount, heartbeatAckCount
		msgMu.Unlock()
		t.Fatalf("R02 failed: snapshot_applied=%d heartbeat=%d heartbeat_ack=%d elapsed=%v enroll=%d connect=%d out=%s",
			sa, hb, hba, time.Since(sessionStart).Round(time.Millisecond), enrollCount.Load(), connectCount.Load(), lgOut.String())
	}
	if enrollCount.Load() != 1 || connectCount.Load() != 1 {
		t.Fatalf("R02 expected exactly 1 enroll and 1 connect, got enroll=%d connect=%d", enrollCount.Load(), connectCount.Load())
	}

	// 6. Media component integration: Pion WHIP driver -> live MediaMTX v1.12.2 -> headless Chrome 159
	pubGrant, pubTok, err := mediaAuth.IssuePublishGrant("gw-bin-01", signed.CertFingerprintSHA256, firstSessionID, "child-bin-1", 1, "main", "stream-bin", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, readTok, err := mediaAuth.IssueReadGrant("gw-bin-01", "child-bin-1", 1, "main", "stream-bin", 60*time.Second)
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
	}, "video", "nex-bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pubPC.AddTrack(track); err != nil {
		t.Fatal(err)
	}
	offer, err := pubPC.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gather := webrtc.GatheringCompletePromise(pubPC)
	if err := pubPC.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gather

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
		t.Fatalf("WHIP failed: %d %s", whipResp.StatusCode, whipAns.String())
	}
	if err := pubPC.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: whipAns.String()}); err != nil {
		t.Fatal(err)
	}
	stopPub := make(chan struct{})
	go func() {
		ticker := time.NewTicker(40 * time.Millisecond)
		defer ticker.Stop()
		i := 0
		for {
			select {
			case <-stopPub:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := track.WriteSample(media.Sample{Data: accessUnits[i%len(accessUnits)], Duration: 40 * time.Millisecond}); err != nil {
					return
				}
				i++
			}
		}
	}()
	defer close(stopPub)
	time.Sleep(800 * time.Millisecond)

	reportCh := make(chan browserReport, 1)
	viewerMux := http.NewServeMux()
	whepURL := webrtcURL + "/" + pubGrant.Path + "/whep"
	viewerMux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><html><body><video id="v" autoplay muted playsinline></video><script>
(async () => {
  const report = (obj) => fetch('/report', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(obj)});
  try {
    const pc = new RTCPeerConnection();
    pc.addTransceiver('video', {direction:'recvonly'});
    const v = document.getElementById('v');
    pc.ontrack = (e) => { v.srcObject = e.streams[0] || new MediaStream([e.track]); };
    const offer = await pc.createOffer();
    await pc.setLocalDescription(offer);
    await new Promise(res => { if (pc.iceGatheringState === 'complete') return res(); pc.onicegatheringstatechange = () => { if (pc.iceGatheringState === 'complete') res(); }; });
    const resp = await fetch(%q, {method:'POST', headers:{'Content-Type':'application/sdp', 'Authorization':'Bearer ' + %q}, body: pc.localDescription.sdp});
    if (!resp.ok) throw new Error('WHEP status ' + resp.status);
    const answer = await resp.text();
    await pc.setRemoteDescription({type:'answer', sdp:answer});
    const start = Date.now();
    while (Date.now() - start < 12000) {
      const q = v.getVideoPlaybackQuality ? v.getVideoPlaybackQuality() : {totalVideoFrames:0, droppedVideoFrames:0};
      if (v.videoWidth > 0 && q.totalVideoFrames >= 10) {
        await report({ok:true, width:v.videoWidth, height:v.videoHeight, totalVideoFrames:q.totalVideoFrames, droppedVideoFrames:q.droppedVideoFrames});
        return;
      }
      await new Promise(r => setTimeout(r, 200));
    }
    const q = v.getVideoPlaybackQuality ? v.getVideoPlaybackQuality() : {totalVideoFrames:0, droppedVideoFrames:0};
    await report({ok:false, error:'timeout', width:v.videoWidth, height:v.videoHeight, totalVideoFrames:q.totalVideoFrames, droppedVideoFrames:q.droppedVideoFrames});
  } catch (err) {
    await report({ok:false, error:String(err)});
  }
})();
</script></body></html>`, whepURL, readTok)
	})
	viewerMux.HandleFunc("/report", func(w http.ResponseWriter, r *http.Request) {
		var rep browserReport
		_ = json.NewDecoder(r.Body).Decode(&rep)
		select {
		case reportCh <- rep:
		default:
		}
		w.WriteHeader(http.StatusNoContent)
	})
	viewerTS := httptest.NewServer(viewerMux)
	defer viewerTS.Close()

	chromeDir := filepath.Join(tmpDir, "chrome-profile")
	chromeCmd := exec.CommandContext(ctx, chromeBin,
		"--headless=new", "--no-sandbox", "--disable-gpu-sandbox",
		"--autoplay-policy=no-user-gesture-required",
		"--user-data-dir="+chromeDir,
		viewerTS.URL+"/",
	)
	var chromeOut syncBuffer
	chromeCmd.Stdout = &chromeOut
	chromeCmd.Stderr = &chromeOut
	if err := chromeCmd.Start(); err != nil {
		t.Fatalf("start Chrome failed: %v", err)
	}
	defer func() {
		_ = chromeCmd.Process.Kill()
		_ = chromeCmd.Wait()
	}()

	var rep browserReport
	select {
	case rep = <-reportCh:
	case <-time.After(18 * time.Second):
		t.Fatalf("timed out waiting for headless Chrome report; chrome stderr:\n%s", chromeOut.String())
	}
	if !rep.OK || rep.Width != 640 || rep.Height != 360 || rep.TotalVideoFrames < 10 {
		t.Fatalf("R05 Chrome component integration decode FAILED: %+v", rep)
	}
	t.Logf("PASS R05 Chrome component integration decoded frames: %dx%d totalVideoFrames=%d dropped=%d", rep.Width, rep.Height, rep.TotalVideoFrames, rep.DroppedVideoFrames)

	// 7. R03 Strengthened revocation assertions:
	//    - confirm >=2 active MediaMTX sessions (publisher + reader) BEFORE revocation
	//    - confirm active WSS session exists BEFORE revocation and is removed AFTER
	//    - confirm 0 MediaMTX sessions remain AFTER revocation
	//    - confirm revoked publish grant replay is DENIED
	//    - confirm real legacy-gateway binary exits and does NOT re-enroll after 4002 REVOKED
	beforeSessions, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil || len(beforeSessions) < 2 {
		t.Fatalf("R03 expected >=2 active MediaMTX sessions before revoke, got %+v err=%v", beforeSessions, err)
	}
	gwSrv.mu.Lock()
	_, hadSession := gwSrv.sessions["gw-bin-01"]
	gwSrv.mu.Unlock()
	if !hadSession {
		t.Fatal("R03 expected active WSS session before revoke")
	}

	preRevokeEnroll := enrollCount.Load()
	gwSrv.RevokeGatewaySession(ctx, "gw-bin-01", "revoked")

	gwSrv.mu.Lock()
	_, stillHasSession := gwSrv.sessions["gw-bin-01"]
	gwSrv.mu.Unlock()
	if stillHasSession {
		t.Fatal("R03 active WSS session was not removed on RevokeGatewaySession")
	}
	afterSessions, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil || len(afterSessions) != 0 {
		t.Fatalf("R03 expected 0 MediaMTX sessions after revoke, got %+v err=%v", afterSessions, err)
	}
	// Replay revoked publish grant -> assert BOTH HTTP denial AND explicit
	// correlated MediaAuthAuthority SanitizedAuthEvent reason ("grant_revoked").
	evMu.Lock()
	preReplayEvents := len(authEvents)
	evMu.Unlock()

	replayReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, whipURL, strings.NewReader(pubPC.LocalDescription().SDP))
	replayReq.Header.Set("Content-Type", "application/sdp")
	replayReq.Header.Set("Authorization", "Bearer "+pubTok)
	replayResp, err := http.DefaultClient.Do(replayReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = replayResp.Body.Close()
	if replayResp.StatusCode == http.StatusCreated || replayResp.StatusCode == http.StatusOK {
		t.Fatalf("R03 expected revoked publish grant replay to be denied, got HTTP %d", replayResp.StatusCode)
	}
	replayReasonFound := false
	evMu.Lock()
	for _, ev := range authEvents[preReplayEvents:] {
		if ev.Action == "publish" && ev.Path == pubGrant.Path && !ev.Allowed && ev.Reason == "grant_revoked" {
			replayReasonFound = true
			break
		}
	}
	evMu.Unlock()
	if !replayReasonFound {
		t.Fatal("R03 failed: did not observe correlated MediaAuthAuthority denial event with reason=grant_revoked")
	}
	// Real legacy-gateway binary must exit on 4002 REVOKED without re-enrolling.
	select {
	case <-lgExited:
	case <-time.After(5 * time.Second):
		t.Fatal("R03 expected legacy-gateway binary to exit after 4002 REVOKED")
	}
	if enrollCount.Load() != preRevokeEnroll {
		t.Fatalf("R03 legacy-gateway binary re-enrolled after 4002 REVOKED: before=%d after=%d", preRevokeEnroll, enrollCount.Load())
	}

	evMu.Lock()
	defer evMu.Unlock()
	for _, ev := range authEvents {
		b, _ := json.Marshal(ev)
		if strings.Contains(string(b), pubTok) || strings.Contains(string(b), readTok) || strings.Contains(string(b), "jwt=") {
			t.Fatalf("redaction violation: %s", b)
		}
	}
	t.Logf("PASS R03 revocation: before_sessions=%d after_sessions=0 wss_removed=true binary_exited=true no_reenroll=true replay_denied=%d sanitized_events=%d", len(beforeSessions), replayResp.StatusCode, len(authEvents))
}
