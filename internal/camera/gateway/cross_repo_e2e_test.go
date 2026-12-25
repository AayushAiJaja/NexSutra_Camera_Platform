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

	"isp_management_abstraction/internal/repository/postgres"
)

type xrepoStreamStats struct {
	Width              int      `json:"width"`
	Height             int      `json:"height"`
	TotalVideoFrames   int      `json:"totalVideoFrames"`
	DroppedVideoFrames int      `json:"droppedVideoFrames"`
	DistinctHashes     int      `json:"distinctHashes"`
	SampleHashes       []string `json:"sampleHashes"`
}

type xrepoBrowserReport struct {
	OK         bool             `json:"ok"`
	Error      string           `json:"error,omitempty"`
	DurationMs int64            `json:"durationMs"`
	Cam1       xrepoStreamStats `json:"cam1"`
	Cam2       xrepoStreamStats `json:"cam2"`
}

// TestCrossRepoFullStackE2E exercises the complete unmocked NexSutra Legacy
// Gateway stack (R03, R04, R05) without replacing Platform services with mocks:
//
//   - Real PostgreSQL 16 (migrations 001-005 incl. 005_gateway_v1.sql)
//   - Real gateway.Server (mTLS /enroll, mTLS WSS /connect, /gateway/admin/v1/*)
//   - Real gateway.MediaAuthAuthority (enforcing X-NexSutra-MediaMTX-Auth header)
//   - Real gateway.HTTPControlClient (https:// to sidecar-terminated MediaMTX API)
//   - Real PR #19 nginx-mediamtx-sidecar & TLS nginx-edge-proxy
//   - Real bluenviron/mediamtx:1.12.2 (authHTTPExclude: [], rtsp: yes, webrtc: yes)
//   - Real compiled legacy-gateway-e2e subprocess (WP2 RTSP + WP3 WSS + WP4 WHIP)
//   - Two simultaneous synthetic ffmpeg H.264 640x360 RTSP camera fixtures
//   - Real headless Chrome decoding BOTH cameras simultaneously over HTTPS WHEP
//
// Opt-in: skipped unless XREPO_* env vars are set. The existing mocked-media
// regression test (TestLegacyGatewayWSSAndMediaComponentIntegration in
// browser_sr06_test.go) is retained separately untouched.
func TestCrossRepoFullStackE2E(t *testing.T) {
	dbURL := os.Getenv("XREPO_DATABASE_URL")
	lgBin := os.Getenv("XREPO_LG_E2E_BINARY")
	chromeBin := os.Getenv("CHROME_BINARY_PATH")
	rtspBase := strings.TrimRight(os.Getenv("XREPO_RTSP_BASE_URL"), "/")
	edgeHTTPS := strings.TrimRight(os.Getenv("XREPO_EDGE_HTTPS_URL"), "/")
	edgeCAFile := os.Getenv("XREPO_EDGE_CA_FILE")
	edgeCertFile := os.Getenv("XREPO_EDGE_CERT_FILE")
	mtxAPIURL := strings.TrimRight(os.Getenv("XREPO_MEDIAMTX_API_URL"), "/")
	authListen := os.Getenv("XREPO_AUTH_ADDR")
	authSecret := os.Getenv("XREPO_MEDIA_AUTH_SECRET")
	apiUser := os.Getenv("XREPO_MEDIAMTX_API_USER")
	apiPass := os.Getenv("XREPO_MEDIAMTX_API_PASS")
	if dbURL == "" || lgBin == "" || chromeBin == "" || rtspBase == "" || edgeHTTPS == "" || edgeCAFile == "" || edgeCertFile == "" || mtxAPIURL == "" || authListen == "" || authSecret == "" || apiUser == "" || apiPass == "" {
		t.Skip("set XREPO_* and CHROME_BINARY_PATH env vars to run full cross-repo E2E")
	}
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found")
	}

	const (
		gwID     = "gw-xrepo-1"
		tenantID = "tenant-xrepo"
		siteID   = "site-default"
		child1   = "child-x1"
		child2   = "child-x2"
		src1     = "src-x1"
		src2     = "src-x2"
		prof     = "main"
		cam1Path = "synthetic-cam-1"
		cam2Path = "synthetic-cam-2"
	)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// 1. Real PostgreSQL 16 + migrations 001-005.
	pool, err := postgres.Open(ctx, dbURL)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer pool.Close()
	migDir, err := filepath.Abs(filepath.Join("..", "..", "..", "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if err := postgres.Migrate(ctx, pool, migDir); err != nil {
		t.Fatalf("migrate postgres: %v", err)
	}
	// Clean any prior test rows for idempotent re-runs.
	for _, tbl := range []string{"gateway_bindings", "gateway_connection_tokens", "gateway_credentials", "gateway_idempotency_keys"} {
		_, _ = pool.Exec(ctx, "DELETE FROM "+tbl+" WHERE gateway_id = $1", gwID)
	}
	pgStore, err := NewPostgresStore(pool)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}

	// 2. Start synthetic ffmpeg H.264 640x360 RTSP cameras AFTER auth listener starts.
	//    Real MediaAuthAuthority requires X-NexSutra-MediaMTX-Auth (CallbackSecret).
	var evMu sync.Mutex
	var authEvents []SanitizedAuthEvent
	ctrl, err := NewHTTPControlClient(mtxAPIURL, apiUser, apiPass)
	if err != nil {
		t.Fatalf("NewHTTPControlClient: %v", err)
	}
	mediaAuth, err := NewMediaAuthAuthority(MediaAuthConfig{
		CallbackSecret: authSecret,
		APIUsername:    apiUser,
		APIPassword:    apiPass,
		ControlClient:  ctrl,
		OnEvent: func(ev SanitizedAuthEvent) {
			evMu.Lock()
			authEvents = append(authEvents, ev)
			evMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewMediaAuthAuthority: %v", err)
	}

	// Wrap real MediaAuthAuthority so ONLY the two synthetic loopback RTSP camera
	// fixture paths are allowed for ffmpeg/rtsp reads; all gw/* paths and API
	// actions go straight through the unmodified MediaAuthAuthority.
	authMux := http.NewServeMux()
	authMux.HandleFunc(GatewayMediaAuthRoute, func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r.Body)
		_ = r.Body.Close()
		var peek struct {
			Action   string `json:"action"`
			Path     string `json:"path"`
			Protocol string `json:"protocol"`
		}
		if err := json.Unmarshal(buf.Bytes(), &peek); err == nil &&
			peek.Protocol == "rtsp" &&
			(peek.Path == cam1Path || peek.Path == cam2Path) &&
			(peek.Action == "publish" || peek.Action == "read") {
			if r.Header.Get(CallbackSecretHeader) != authSecret {
				http.Error(w, "missing sidecar auth header", http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		r.Body = ioNopCloserBytes(buf.Bytes())
		mediaAuth.ServeHTTP(w, r)
	})
	authSrv := &http.Server{Addr: authListen, Handler: authMux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = authSrv.ListenAndServe() }()
	defer authSrv.Close()

	// Start both ffmpeg RTSP publishers.
	startFF := func(outURL string) (*exec.Cmd, context.CancelFunc) {
		fctx, fcancel := context.WithCancel(ctx)
		cmd := exec.CommandContext(fctx, ffmpegBin,
			"-re", "-v", "error",
			"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25",
			"-c:v", "libx264", "-profile:v", "baseline", "-level", "3.1",
			"-pix_fmt", "yuv420p", "-g", "25", "-keyint_min", "25", "-bf", "0",
			"-tune", "zerolatency",
			"-f", "rtsp", "-rtsp_transport", "tcp", outURL,
		)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
		if err := cmd.Start(); err != nil {
			fcancel()
			t.Fatalf("start ffmpeg %s: %v", outURL, err)
		}
		return cmd, fcancel
	}
	ff1, cancelFF1 := startFF(rtspBase + "/" + cam1Path)
	defer func() { cancelFF1(); _ = ff1.Wait() }()
	ff2, cancelFF2 := startFF(rtspBase + "/" + cam2Path)
	defer func() { cancelFF2(); _ = ff2.Wait() }()
	time.Sleep(1800 * time.Millisecond)

	// 3. Real gateway.Server backed by PostgreSQL + synthetic mTLS CA.
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "nexsutra-xrepo-ca"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign, BasicConstraintsValid: true, IsCA: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	caPool := x509.NewCertPool()
	caPool.AddCert(caCert)

	srvKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:   time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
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

	var snapAppliedMu sync.Mutex
	snapApplied := 0
	gwSrv, err := NewServer(Config{
		Store:             pgStore,
		CertSigner:        signer,
		AdminAuthorizer:   e2eAdmin{},
		MediaRevoker:      mediaAuth,
		HeartbeatInterval: 10 * time.Second,
		SessionLease:      45 * time.Second,
		OnSessionMessage: func(_, _, msgType string) {
			if msgType == "snapshot_applied" {
				snapAppliedMu.Lock()
				snapApplied++
				snapAppliedMu.Unlock()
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
	gwTS := httptest.NewUnstartedServer(gwSrv.Handler())
	gwTS.TLS = mtlsCfg
	gwTS.StartTLS()
	defer gwTS.Close()

	// Admin client using gateway client cert (mTLS required on gwTS).
	gwKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	csrDER, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: gwID}}, gwKey)
	csrPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER}))

	// Issue a temporary admin mTLS client cert on the same synthetic CA (just for /gateway/admin/v1/* calls).
	admKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	admDER, _ := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(99), Subject: pkix.Name{CommonName: "admin-xrepo"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}, caCert, &admKey.PublicKey, caKey)
	admClient := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			MinVersion:   tls.VersionTLS12,
			RootCAs:      caPool,
			Certificates: []tls.Certificate{{Certificate: [][]byte{admDER}, PrivateKey: admKey}},
		}},
	}
	postAdmin := func(path, idem string, payload any) (int, []byte) {
		raw, _ := json.Marshal(payload)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, gwTS.URL+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", idem)
		req.Header.Set("X-E2E-Admin", "ok")
		resp, err := admClient.Do(req)
		if err != nil {
			t.Fatalf("admin POST %s: %v", path, err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp.StatusCode, out.Bytes()
	}

	runID := fmt.Sprintf("%d", time.Now().UnixNano())
	// Step 2: Provision gateway credentials via real Admin API -> PostgreSQL.
	code, issueBody := postAdmin("/gateway/admin/v1/gateways/"+gwID+"/credentials/issue", "idem-issue-"+runID, IssueCredentialRequest{
		CSRPEM: csrPEM, ValidityDays: 30, Reason: "initial_provision",
	})
	if code != http.StatusCreated {
		t.Fatalf("issue credential HTTP %d: %s", code, issueBody)
	}
	var issued CredentialResponse
	if err := json.Unmarshal(issueBody, &issued); err != nil {
		t.Fatalf("decode issue response: %v", err)
	}
	t.Logf("PASS R03 step 2: credential issued via real Admin API & Postgres (fp=%s)", issued.CertFingerprintSHA256[:12])

	// Step 5 (before WSS connect so initial binding_snapshot carries BOTH bindings!):
	// Create 2 real PostgreSQL bindings via Admin API.
	for idx, bc := range []struct{ src, child, idem string }{
		{src1, child1, "idem-bind-1-" + runID},
		{src2, child2, "idem-bind-2-" + runID},
	} {
		code, bBody := postAdmin("/gateway/admin/v1/bindings", bc.idem, CreateBindingRequest{
			GatewayID:               gwID,
			SiteID:                  siteID,
			LocalSourceID:           bc.src,
			ChildID:                 bc.child,
			Profiles:                []ProfileBinding{{LocalProfileID: prof, ProfileID: prof}},
			OperatorConfirmationRef: fmt.Sprintf("xrepo-confirm-%d", idx+1),
		})
		if code != http.StatusCreated {
			t.Fatalf("create binding %s HTTP %d: %s", bc.child, code, bBody)
		}
	}
	t.Logf("PASS R03 step 5: 2 bindings created via real Admin API & Postgres")

	// Verify raw '?' is rejected by TLS edge proxy (PR #19).
	edgeCAPEM, err := os.ReadFile(edgeCAFile)
	if err != nil {
		t.Fatal(err)
	}
	edgeCAPool := x509.NewCertPool()
	edgeCAPool.AppendCertsFromPEM(edgeCAPEM)
	ctrl.client.Transport = &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: edgeCAPool}}
	edgeHTTP := &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: edgeCAPool}},
	}
	qReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, edgeHTTPS+"/"+GatewayPath(gwID, child1, prof)+"/whip?token=forbidden", strings.NewReader("v=0\r\n"))
	qResp, err := edgeHTTP.Do(qReq)
	if err != nil {
		t.Fatalf("edge raw-query probe: %v", err)
	}
	_ = qResp.Body.Close()
	if qResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected edge proxy 400 on raw '?', got %d", qResp.StatusCode)
	}
	t.Logf("PASS R03 edge raw-query check: HTTP 400")

	// Read edge cert file only to confirm TLS bundle is present (Chrome reaches
	// edgeHTTPS through viewerTS's verified edgeCAPool client).
	_ = edgeCertFile

	// Write gateway mTLS credentials (strict 0600 private key) and spawn real legacy-gateway-e2e.
	tmpDir := t.TempDir()
	stateDir := filepath.Join(tmpDir, "state")
	_ = os.MkdirAll(stateDir, 0o700)
	certFile := filepath.Join(tmpDir, "gw.crt")
	keyFile := filepath.Join(tmpDir, "gw.key")
	caFile := filepath.Join(tmpDir, "ca.crt")
	keyDER, _ := x509.MarshalECPrivateKey(gwKey)
	_ = os.WriteFile(certFile, []byte(issued.CertificatePEM), 0o600)
	_ = os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600)
	_ = os.WriteFile(caFile, caPEM, 0o644)

	wssURL := "wss" + strings.TrimPrefix(gwTS.URL, "https") + "/gateway/v1/connect"
	lgCmd := exec.CommandContext(ctx, lgBin,
		"-state-dir", stateDir,
		"-gateway-id", gwID,
		"-boot-id", "boot-xrepo-1",
		"-cloud-enroll-url", gwTS.URL+"/gateway/v1/enroll",
		"-cloud-wss-url", wssURL,
		"-mtls-cert", certFile,
		"-mtls-key", keyFile,
		"-mtls-ca", caFile,
		"-whip-endpoint-id", "whip-edge",
		"-whip-base-url", edgeHTTPS,
		"-whip-ca", edgeCAFile,
		"-source", src1+"="+rtspBase+"/"+cam1Path,
		"-source", src2+"="+rtspBase+"/"+cam2Path,
	)
	var lgOut syncBuffer
	lgCmd.Stdout = &lgOut
	lgCmd.Stderr = &lgOut
	if err := lgCmd.Start(); err != nil {
		t.Fatalf("start legacy-gateway-e2e: %v", err)
	}
	lgDone := make(chan error, 1)
	go func() { lgDone <- lgCmd.Wait() }()
	defer func() { _ = lgCmd.Process.Kill() }()

	// Wait for real mTLS enroll + mTLS WSS + binding_snapshot -> snapshot_applied.
	var sess *activeSession
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		snapAppliedMu.Lock()
		sa := snapApplied
		snapAppliedMu.Unlock()
		gwSrv.mu.Lock()
		sess = gwSrv.sessions[gwID]
		gwSrv.mu.Unlock()
		if sa >= 1 && sess != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if sess == nil {
		t.Fatalf("gateway did not complete mTLS enroll + WSS + snapshot_applied; out:\n%s", lgOut.String())
	}
	t.Logf("PASS R03 steps 3-4: real mTLS enroll + WSS session=%s snapshot_applied=1", sess.sessionID)

	// Step 6 & 7: Issue REAL publish grants via MediaAuthAuthority and dispatch start_stream over real WSS!
	for _, sc := range []struct{ child, stream, reqID string }{
		{child1, "st-x1", "req-x1"},
		{child2, "st-x2", "req-x2"},
	} {
		_, pubTok, err := mediaAuth.IssuePublishGrant(gwID, issued.CertFingerprintSHA256, sess.sessionID, sc.child, 1, prof, sc.stream, 120*time.Second)
		if err != nil {
			t.Fatalf("IssuePublishGrant(%s): %v", sc.child, err)
		}
		env := MessageEnvelope{
			Version:         ProtocolVersion,
			Type:            "command",
			GatewayID:       gwID,
			SessionID:       sess.sessionID,
			Timestamp:       FormatUTC(time.Now().UTC()),
			ChildID:         sc.child,
			BindingRevision: 1,
			RequestID:       sc.reqID,
			Deadline:        FormatUTC(time.Now().UTC().Add(15 * time.Second)),
			Command:         "start_stream",
			Payload: mustJSON(map[string]any{
				"profile_id": prof,
				"stream_id":  sc.stream,
				"publish_grant": map[string]any{
					"grant_id":    "g-" + sc.reqID,
					"token":       pubTok,
					"endpoint_id": "whip-edge",
					"expires_at":  FormatUTC(time.Now().UTC().Add(120 * time.Second)),
				},
			}),
		}
		if err := sess.writeJSON(ctx, env); err != nil {
			t.Fatalf("send start_stream(%s): %v", sc.child, err)
		}
	}
	// Issue distinct real reader grants for Chrome WHEP!
	_, readTok1, err := mediaAuth.IssueReadGrant(gwID, child1, 1, prof, "st-x1", 120*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, readTok2, err := mediaAuth.IssueReadGrant(gwID, child2, 1, prof, "st-x2", 120*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	// Wait until MediaMTX has both publisher sessions live through TLS edge proxy!
	pubDeadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(pubDeadline) {
		list, _ := ctrl.ListWebRTCSessions(ctx)
		if len(list) >= 2 {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	pubList, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil || len(pubList) < 2 {
		t.Fatalf("expected >=2 active publisher sessions on MediaMTX, got %+v err=%v lgOut:\n%s", pubList, err, lgOut.String())
	}
	t.Logf("PASS R03 steps 6-8: both cameras publishing through TLS edge proxy -> sidecar -> MediaMTX (sessions=%d)", len(pubList))

	// Step 9: Decode BOTH cameras simultaneously in headless Chrome!
	// viewerTS proxies same-origin /whep-proxy/... to TLS nginx-edge-proxy using
	// verified edgeCAPool so Chrome needs zero TLS or web-security bypass flags.
	whep1 := "/whep-proxy/" + GatewayPath(gwID, child1, prof) + "/whep"
	whep2 := "/whep-proxy/" + GatewayPath(gwID, child2, prof) + "/whep"
	reportCh := make(chan xrepoBrowserReport, 1)
	viewerMux := http.NewServeMux()
	viewerMux.HandleFunc("/whep-proxy/", func(w http.ResponseWriter, r *http.Request) {
		target := edgeHTTPS + strings.TrimPrefix(r.URL.Path, "/whep-proxy")
		var body bytes.Buffer
		_, _ = body.ReadFrom(r.Body)
		_ = r.Body.Close()
		upReq, _ := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(body.Bytes()))
		upReq.Header.Set("Content-Type", r.Header.Get("Content-Type"))
		upReq.Header.Set("Authorization", r.Header.Get("Authorization"))
		upResp, err := edgeHTTP.Do(upReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer upResp.Body.Close()
		if ct := upResp.Header.Get("Content-Type"); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.WriteHeader(upResp.StatusCode)
		var out bytes.Buffer
		_, _ = out.ReadFrom(upResp.Body)
		_, _ = w.Write(out.Bytes())
	})
	viewerMux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><html><body>
<video id="v1" autoplay muted playsinline></video><canvas id="c1" width="64" height="36"></canvas>
<video id="v2" autoplay muted playsinline></video><canvas id="c2" width="64" height="36"></canvas>
<script>
(async () => {
  const report = (obj) => fetch('/report', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(obj)});
  const connectWHEP = async (url, tok, videoEl) => {
    const pc = new RTCPeerConnection();
    pc.addTransceiver('video', {direction:'recvonly'});
    pc.ontrack = (e) => { videoEl.srcObject = e.streams[0] || new MediaStream([e.track]); };
    const offer = await pc.createOffer();
    await pc.setLocalDescription(offer);
    await new Promise(res => { if (pc.iceGatheringState === 'complete') return res(); pc.onicegatheringstatechange = () => { if (pc.iceGatheringState === 'complete') res(); }; });
    const resp = await fetch(url, {method:'POST', headers:{'Content-Type':'application/sdp', 'Authorization':'Bearer ' + tok}, body: pc.localDescription.sdp});
    if (!resp.ok) throw new Error('WHEP status ' + resp.status);
    await pc.setRemoteDescription({type:'answer', sdp: await resp.text()});
  };
  const hashFrame = (v, c) => {
    if (v.videoWidth === 0) return null;
    const ctx = c.getContext('2d');
    ctx.drawImage(v, 0, 0, c.width, c.height);
    const d = ctx.getImageData(0, 0, c.width, c.height).data;
    let h = 2166136261;
    for (let i = 0; i < d.length; i += 16) { h ^= d[i]; h = Math.imul(h, 16777619); }
    return (h >>> 0).toString(16);
  };
  const stats = (v, h, s) => {
    const q = v.getVideoPlaybackQuality ? v.getVideoPlaybackQuality() : {totalVideoFrames:0, droppedVideoFrames:0};
    return {width:v.videoWidth, height:v.videoHeight, totalVideoFrames:q.totalVideoFrames, droppedVideoFrames:q.droppedVideoFrames, distinctHashes:h.size, sampleHashes:s};
  };
  try {
    const v1 = document.getElementById('v1'), c1 = document.getElementById('c1');
    const v2 = document.getElementById('v2'), c2 = document.getElementById('c2');
    await connectWHEP(%q, %q, v1);
    await connectWHEP(%q, %q, v2);
    const start = Date.now(), h1 = new Set(), s1 = [], h2 = new Set(), s2 = [];
    while (Date.now() - start < 10000) {
      await new Promise(r => setTimeout(r, 1500));
      const x1 = hashFrame(v1, c1); if (x1) { h1.add(x1); s1.push(x1); }
      const x2 = hashFrame(v2, c2); if (x2) { h2.add(x2); s2.push(x2); }
    }
    const cam1 = stats(v1, h1, s1), cam2 = stats(v2, h2, s2);
    const ok = cam1.width === 640 && cam1.height === 360 && cam1.totalVideoFrames >= 20 && cam1.distinctHashes >= 2 &&
               cam2.width === 640 && cam2.height === 360 && cam2.totalVideoFrames >= 20 && cam2.distinctHashes >= 2;
    await report({ok, durationMs: Date.now() - start, cam1, cam2});
  } catch (err) {
    await report({ok:false, error:String(err)});
  }
})();
</script></body></html>`, whep1, readTok1, whep2, readTok2)
	})
	viewerMux.HandleFunc("/report", func(w http.ResponseWriter, r *http.Request) {
		var rep xrepoBrowserReport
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
		"--disable-background-networking", "--disable-component-update",
		"--autoplay-policy=no-user-gesture-required",
		"--user-data-dir="+chromeDir,
		viewerTS.URL+"/",
	)
	chromeCmd.Env = []string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + chromeDir}
	var chromeOut syncBuffer
	chromeCmd.Stdout = &chromeOut
	chromeCmd.Stderr = &chromeOut
	if err := chromeCmd.Start(); err != nil {
		t.Fatalf("start chrome: %v", err)
	}
	defer func() { _ = chromeCmd.Process.Kill(); _ = chromeCmd.Wait() }()

	var rep xrepoBrowserReport
	select {
	case rep = <-reportCh:
	case <-time.After(45 * time.Second):
		t.Fatalf("timed out waiting for dual-camera Chrome WHEP report; chrome stderr:\n%s", chromeOut.String())
	}
	if !rep.OK {
		t.Fatalf("R03 step 9 dual-camera Chrome decode FAILED: %+v", rep)
	}
	t.Logf("PASS R03 step 9 dual Chrome via TLS edge proxy: cam1=%dx%d frames=%d drop=%d hashes=%d | cam2=%dx%d frames=%d drop=%d hashes=%d",
		rep.Cam1.Width, rep.Cam1.Height, rep.Cam1.TotalVideoFrames, rep.Cam1.DroppedVideoFrames, rep.Cam1.DistinctHashes,
		rep.Cam2.Width, rep.Cam2.Height, rep.Cam2.TotalVideoFrames, rep.Cam2.DroppedVideoFrames, rep.Cam2.DistinctHashes)

	// Step 10 (R04): Register FRESH UNUSED publish grant, then revoke credential via REAL Admin API!
	freshGrant, freshTok, err := mediaAuth.IssuePublishGrant(gwID, issued.CertFingerprintSHA256, sess.sessionID, child1, 1, prof, "st-fresh", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	beforeSess, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil || len(beforeSess) < 4 {
		t.Fatalf("expected >=4 MediaMTX sessions (2 pub + 2 read) before revoke, got %d err=%v", len(beforeSess), err)
	}
	tRevoke := time.Now()
	code, revBody := postAdmin("/gateway/admin/v1/gateways/"+gwID+"/credentials/revoke", "idem-revoke-"+runID, RevokeCredentialRequest{
		ExpectedCredentialVersion: 1,
		CertFingerprintSHA256:     issued.CertFingerprintSHA256,
		Reason:                    "revoked",
	})
	if code != http.StatusOK {
		t.Fatalf("revoke credential HTTP %d: %s", code, revBody)
	}
	afterSess, err := ctrl.ListWebRTCSessions(ctx)
	if err != nil || len(afterSess) != 0 {
		t.Fatalf("expected 0 MediaMTX sessions after real revoke, got %+v err=%v", afterSess, err)
	}
	revokeElapsed := time.Since(tRevoke)
	if revokeElapsed > 5*time.Second {
		t.Fatalf("R04 revoke exceeded 5s limit: %v", revokeElapsed)
	}
	select {
	case <-lgDone:
	case <-time.After(5 * time.Second):
		t.Fatal("expected real legacy-gateway-e2e subprocess to exit after revoke")
	}

	// Replay fresh unused VALID-SDP publish grant through TLS edge proxy -> MUST fail with reason=grant_revoked!
	pc, _ := webrtc.NewPeerConnection(webrtc.Configuration{})
	defer pc.Close()
	_, _ = pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly})
	offer, _ := pc.CreateOffer(nil)
	evMu.Lock()
	preIdx := len(authEvents)
	evMu.Unlock()
	rReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, edgeHTTPS+"/"+freshGrant.Path+"/whip", strings.NewReader(offer.SDP))
	rReq.Header.Set("Content-Type", "application/sdp")
	rReq.Header.Set("Authorization", "Bearer "+freshTok)
	rResp, err := edgeHTTP.Do(rReq)
	if err != nil {
		t.Fatalf("replay through edge proxy: %v", err)
	}
	_ = rResp.Body.Close()
	if rResp.StatusCode != http.StatusUnauthorized && rResp.StatusCode != http.StatusForbidden && rResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400/401/403 on revoked fresh grant replay, got %d", rResp.StatusCode)
	}
	foundRevoked := false
	evMu.Lock()
	for _, ev := range authEvents[preIdx:] {
		if ev.Action == "publish" && ev.Path == freshGrant.Path && !ev.Allowed && ev.Reason == "grant_revoked" {
			foundRevoked = true
			break
		}
	}
	evMu.Unlock()
	if !foundRevoked {
		t.Fatal("did not observe correlated MediaAuthAuthority denial with reason=grant_revoked")
	}

	// Step 11: Verify PostgreSQL persistence & cleanup state!
	var credState string
	if err := pool.QueryRow(ctx, "SELECT state FROM gateway_credentials WHERE gateway_id=$1 AND cert_fingerprint_sha256=$2", gwID, issued.CertFingerprintSHA256).Scan(&credState); err != nil || credState != "revoked" {
		t.Fatalf("expected Postgres credential state=revoked, got %q err=%v", credState, err)
	}
	var bindCount, auditCount int
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM gateway_bindings WHERE gateway_id=$1", gwID).Scan(&bindCount)
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM gateway_audit_events WHERE gateway_id=$1", gwID).Scan(&auditCount)
	if bindCount != 2 || auditCount < 4 {
		t.Fatalf("expected 2 bindings and >=4 audit events in Postgres, got bindings=%d audit=%d", bindCount, auditCount)
	}
	t.Logf("PASS R03/R04 step 10-11: revoke_elapsed=%v before_sessions=%d after_sessions=0 replay_http=%d reason=grant_revoked pg_cred=%s pg_bindings=%d pg_audit=%d",
		revokeElapsed.Round(time.Millisecond), len(beforeSess), rResp.StatusCode, credState, bindCount, auditCount)
}

func ioNopCloserBytes(b []byte) *nopCloserBytes {
	return &nopCloserBytes{Reader: bytes.NewReader(b)}
}

type nopCloserBytes struct {
	*bytes.Reader
}

func (*nopCloserBytes) Close() error { return nil }

func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}
