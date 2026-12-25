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

func TestLegacyGatewayBinaryAndChromeSR06Live(t *testing.T) {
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

	// 3. Start MediaAuthAuthority + Gateway Server
	var evMu sync.Mutex
	var authEvents []SanitizedAuthEvent
	ctrl, err := NewHTTPControlClient(apiURL, "ctrl-svc", "ctrl-browser-pass-only")
	if err != nil {
		t.Fatal(err)
	}
	mediaAuth, err := NewMediaAuthAuthority(MediaAuthConfig{
		AllowUnauthenticatedCallback: true, // isolated single-host test only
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

	store := NewMemoryStore()
	gwSrv, err := NewServer(Config{
		Store:             store,
		CertSigner:        signer,
		AdminAuthorizer:   e2eAdmin{},
		MediaRevoker:      mediaAuth,
		HeartbeatInterval: 2 * time.Second,
		SessionLease:      15 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	mtlsCfg, err := BuildServerTLSConfig(srvCert, caPool)
	if err != nil {
		t.Fatal(err)
	}
	loggedGWHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Logf("GW HTTP %s %s", r.Method, r.URL.Path)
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

	// Write restricted mTLS files (0600 key) for the real legacy-gateway CLI binary
	// Use short /tmp dir to stay under macOS 104-byte Unix domain socket path limit.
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

	// 5. Launch the REAL compiled legacy-gateway CLI binary!
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	defer func() {
		_ = lgCmd.Process.Kill()
		_ = lgCmd.Wait()
	}()

	// Wait until the real legacy-gateway binary enrolls & establishes an active WSS session!
	deadline := time.Now().Add(8 * time.Second)
	connected := false
	for time.Now().Before(deadline) {
		gwSrv.mu.Lock()
		_, ok := gwSrv.sessions["gw-bin-01"]
		gwSrv.mu.Unlock()
		if ok {
			connected = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !connected {
		t.Fatalf("legacy-gateway binary did not establish mTLS WSS session; output:\n%s", lgOut.String())
	}
	t.Log("PASS real legacy-gateway CLI binary enrolled via mTLS and connected via WSS nexsutra.gateway.v1")

	// 6. Publish synthetic H.264 stream via WHIP (Authorization: Bearer, zero ?)
	pubGrant, pubTok, err := mediaAuth.IssuePublishGrant("gw-bin-01", signed.CertFingerprintSHA256, "sess-bin", "child-bin-1", 1, "main", "stream-bin", 60*time.Second)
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

	whipReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, webrtcURL+"/"+pubGrant.Path+"/whip", strings.NewReader(pubPC.LocalDescription().SDP))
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

	// 7. Serve minimal WHEP viewer HTML to real headless Google Chrome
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
		"--headless=new",
		"--no-sandbox",
		"--disable-gpu-sandbox",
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
		t.Fatalf("LG-SR06 headless Chrome decode FAILED: %+v", rep)
	}
	t.Logf("PASS LG-SR06 headless Chrome decoded frames: %dx%d totalVideoFrames=%d dropped=%d", rep.Width, rep.Height, rep.TotalVideoFrames, rep.DroppedVideoFrames)

	// 8. Active revocation closes real legacy-gateway WSS AND kicks all MediaMTX sessions!
	gwSrv.RevokeGatewaySession(ctx, "gw-bin-01", "revoked")
	after, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil || len(after) != 0 {
		t.Fatalf("expected 0 remaining MediaMTX sessions after RevokeGatewaySession, got %+v err=%v", after, err)
	}
	evMu.Lock()
	defer evMu.Unlock()
	for _, ev := range authEvents {
		b, _ := json.Marshal(ev)
		if strings.Contains(string(b), pubTok) || strings.Contains(string(b), readTok) || strings.Contains(string(b), "jwt=") {
			t.Fatalf("redaction violation: %s", b)
		}
	}
	t.Logf("PASS active revocation left 0 MediaMTX sessions; %d sanitized auth events verified", len(authEvents))
}
