package gateway

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type testAdminAuth struct{}

func (testAdminAuth) Authorize(r *http.Request) (AdminActor, error) {
	if r.Header.Get("X-Test-Admin") != "ok" {
		return AdminActor{}, ErrUnauthorized
	}
	return AdminActor{ActorID: "admin-1", Role: "platform_admin", TenantID: "tenant-1"}, nil
}

type testMediaRevoker struct {
	mu       sync.Mutex
	gateways []string
	children []string
}

func (m *testMediaRevoker) RevokeGatewayMedia(_ context.Context, gwID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gateways = append(m.gateways, gwID)
	return nil
}

func (m *testMediaRevoker) RevokeChildMedia(_ context.Context, gwID, childID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.children = append(m.children, gwID+":"+childID)
	return nil
}

type testPKI struct {
	caCert   *x509.Certificate
	caKey    crypto.Signer
	caPool   *x509.CertPool
	srvCert  tls.Certificate
	signer   *CertSigner
}

func newTestPKI(t *testing.T) *testPKI {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-gw-ca"},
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
	srvCert := tls.Certificate{Certificate: [][]byte{srvDER}, PrivateKey: srvKey}
	signer, err := NewCertSigner(caCert, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return &testPKI{caCert: caCert, caKey: caKey, caPool: caPool, srvCert: srvCert, signer: signer}
}

func makeECDSACSR(t *testing.T, cn string) (string, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: cn},
	}, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})), key
}

func makeClientTLSCert(t *testing.T, certPEM string, key crypto.Signer) tls.Certificate {
	t.Helper()
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		t.Fatal("failed to decode cert PEM")
	}
	return tls.Certificate{Certificate: [][]byte{block.Bytes}, PrivateKey: key}
}

func makeExpiredClientCert(t *testing.T, pki *testPKI, gwID string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(ExpectedSANURI(gwID))
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(999),
		Subject:      pkix.Name{CommonName: gwID},
		NotBefore:    time.Now().Add(-48 * time.Hour),
		NotAfter:     time.Now().Add(-24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:         []*url.URL{u},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, pki.caCert, &key.PublicKey, pki.caKey)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func newMTLSHTTPClient(t *testing.T, pki *testPKI, clientCert tls.Certificate) *http.Client {
	t.Helper()
	return &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:      pki.caPool,
				Certificates: []tls.Certificate{clientCert},
				MinVersion:   tls.VersionTLS12,
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func TestStrictJSONDecoderRejectsMalformations(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
	}{
		{"duplicate_key", []byte(`{"gateway_id":"gw-1","gateway_id":"gw-2","credential_version":1,"supported_versions":["nexsutra.gateway.v1"]}`)},
		{"trailing_object", []byte(`{"gateway_id":"gw-1","credential_version":1,"supported_versions":["nexsutra.gateway.v1"]}{}`)},
		{"unknown_field", []byte(`{"gateway_id":"gw-1","credential_version":1,"supported_versions":["nexsutra.gateway.v1"],"extra":1}`)},
		{"invalid_utf8", []byte{0x7b, 0x22, 0x61, 0x22, 0x3a, 0x22, 0xff, 0x22, 0x7d}},
		{"oversized_16k", append([]byte(`{"gateway_id":"`), append(bytes.Repeat([]byte("a"), MaxMessageBytes), []byte(`"}`)...)...)},
		{"depth_17", []byte(strings.Repeat(`{"a":`, 17) + `1` + strings.Repeat(`}`, 17))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var req EnrollmentRequest
			if err := DecodeStrictJSON(tc.raw, MaxMessageBytes, &req); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestCertSignerAcceptsP256AndEd25519RejectsRSA(t *testing.T) {
	pki := newTestPKI(t)
	now := time.Now().UTC()

	p256CSR, _ := makeECDSACSR(t, "gw-p256")
	signed, err := pki.signer.SignGatewayCSR("gw-p256", p256CSR, 30, now)
	if err != nil {
		t.Fatalf("expected ECDSA P-256 CSR to succeed: %v", err)
	}
	if signed.SANURI != ExpectedSANURI("gw-p256") {
		t.Fatalf("unexpected SAN URI: %s", signed.SANURI)
	}

	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	edDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "gw-ed"}}, edKey)
	if err != nil {
		t.Fatal(err)
	}
	edCSR := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: edDER}))
	if _, err := pki.signer.SignGatewayCSR("gw-ed", edCSR, 30, now); err != nil {
		t.Fatalf("expected Ed25519 CSR to succeed: %v", err)
	}

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "gw-rsa"}}, rsaKey)
	if err != nil {
		t.Fatal(err)
	}
	rsaCSR := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: rsaDER}))
	if _, err := pki.signer.SignGatewayCSR("gw-rsa", rsaCSR, 30, now); err == nil {
		t.Fatal("expected RSA CSR to be rejected")
	}
}

func TestEnrollmentMTLSAntiEnumerationAndWSSFencing(t *testing.T) {
	pki := newTestPKI(t)
	store := NewMemoryStore()
	revoker := &testMediaRevoker{}
	srv, err := NewServer(Config{
		Store:             store,
		CertSigner:        pki.signer,
		AdminAuthorizer:   testAdminAuth{},
		MediaRevoker:      revoker,
		HeartbeatInterval: 1 * time.Second,
		SessionLease:      5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	tlsCfg, err := BuildServerTLSConfig(pki.srvCert, pki.caPool)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS = tlsCfg
	ts.StartTLS()
	defer ts.Close()

	// Issue cert for gw-01 via admin API (use plain httptest handler for admin test).
	adminTS := httptest.NewServer(srv.Handler())
	defer adminTS.Close()

	csrPEM, gwKey := makeECDSACSR(t, "gw-01")
	issueBody, _ := json.Marshal(IssueCredentialRequest{CSRPEM: csrPEM, ValidityDays: 30, Reason: "initial_provision"})
	req, _ := http.NewRequest(http.MethodPost, adminTS.URL+"/gateway/admin/v1/gateways/gw-01/credentials/issue", bytes.NewReader(issueBody))
	req.Header.Set("X-Test-Admin", "ok")
	req.Header.Set("Idempotency-Key", "idem-issue-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("issue credential request error: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("issue credential failed: status=%d", resp.StatusCode)
	}
	var credResp CredentialResponse
	if err := json.NewDecoder(resp.Body).Decode(&credResp); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	gwClientCert := makeClientTLSCert(t, credResp.CertificatePEM, gwKey)
	client := newMTLSHTTPClient(t, pki, gwClientCert)

	enroll := func(c *http.Client, body EnrollmentRequest, origin string) (int, string) {
		b, _ := json.Marshal(body)
		r, _ := http.NewRequest(http.MethodPost, ts.URL+"/gateway/v1/enroll", bytes.NewReader(b))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		res, e := c.Do(r)
		if e != nil {
			return 0, e.Error()
		}
		defer res.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(res.Body)
		return res.StatusCode, strings.TrimSpace(out.String())
	}

	// Browser Origin -> 403
	if st, _ := enroll(client, EnrollmentRequest{GatewayID: "gw-01", CredentialVersion: 1, SupportedVersions: []string{Subprotocol}}, "https://evil.example"); st != http.StatusForbidden {
		t.Fatalf("expected 403 for Origin header, got %d", st)
	}

	// Unsupported version (post-auth) -> 426
	if st, _ := enroll(client, EnrollmentRequest{GatewayID: "gw-01", CredentialVersion: 1, SupportedVersions: []string{"native.v1"}}, ""); st != http.StatusUpgradeRequired {
		t.Fatalf("expected 426 for unsupported version, got %d", st)
	}

	// Wrong gateway_id and wrong credential_version yield IDENTICAL 401 body (anti-enumeration)
	stWrongGW, bodyWrongGW := enroll(client, EnrollmentRequest{GatewayID: "gw-99", CredentialVersion: 1, SupportedVersions: []string{Subprotocol}}, "")
	stWrongVer, bodyWrongVer := enroll(client, EnrollmentRequest{GatewayID: "gw-01", CredentialVersion: 99, SupportedVersions: []string{Subprotocol}}, "")
	if stWrongGW != http.StatusUnauthorized || stWrongVer != http.StatusUnauthorized || bodyWrongGW != bodyWrongVer {
		t.Fatalf("anti-enumeration failed: (%d,%q) vs (%d,%q)", stWrongGW, bodyWrongGW, stWrongVer, bodyWrongVer)
	}

	// Expired client cert fails TLS handshake or returns 401
	expiredClient := newMTLSHTTPClient(t, pki, makeExpiredClientCert(t, pki, "gw-01"))
	if st, _ := enroll(expiredClient, EnrollmentRequest{GatewayID: "gw-01", CredentialVersion: 1, SupportedVersions: []string{Subprotocol}}, ""); st == http.StatusCreated {
		t.Fatal("expired cert must not enroll")
	}

	// Valid enroll -> 201 single-use token
	enrollOnce := func() EnrollmentSuccess {
		st, raw := enroll(client, EnrollmentRequest{GatewayID: "gw-01", CredentialVersion: 1, SupportedVersions: []string{Subprotocol}}, "")
		if st != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", st, raw)
		}
		var out EnrollmentSuccess
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	tok1 := enrollOnce()
	wsURL := "wss" + strings.TrimPrefix(ts.URL, "https") + "/gateway/v1/connect"
	dialOpts := func(tok string) *websocket.DialOptions {
		return &websocket.DialOptions{
			HTTPClient:   client,
			Subprotocols: []string{Subprotocol},
			HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + tok}},
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn1, _, err := websocket.Dial(ctx, wsURL, dialOpts(tok1.ConnectionToken))
	if err != nil {
		t.Fatalf("first WSS connect failed: %v", err)
	}
	defer conn1.Close(websocket.StatusNormalClosure, "done")

	// Read hello + binding_snapshot
	_, rawHello, err := conn1.Read(ctx)
	if err != nil || !strings.Contains(string(rawHello), `"type":"hello"`) {
		t.Fatalf("expected hello frame, got %s err=%v", rawHello, err)
	}
	_, rawSnap, err := conn1.Read(ctx)
	if err != nil || !strings.Contains(string(rawSnap), `"type":"binding_snapshot"`) {
		t.Fatalf("expected binding_snapshot frame, got %s err=%v", rawSnap, err)
	}

	// Token replay MUST fail
	if _, _, err := websocket.Dial(ctx, wsURL, dialOpts(tok1.ConnectionToken)); err == nil {
		t.Fatal("expected replayed connection_token to be rejected")
	}

	// Second connection fences first connection with 4001 FENCED
	tok2 := enrollOnce()
	conn2, _, err := websocket.Dial(ctx, wsURL, dialOpts(tok2.ConnectionToken))
	if err != nil {
		t.Fatalf("second WSS connect failed: %v", err)
	}
	defer conn2.Close(websocket.StatusNormalClosure, "done")

	_, _, err = conn1.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusCode(CloseCodeFenced) {
		t.Fatalf("expected conn1 close code %d (FENCED), got %v (err=%v)", CloseCodeFenced, websocket.CloseStatus(err), err)
	}

	// Consume conn2 hello/snapshot then revoke gateway -> 4002 REVOKED
	_, _, _ = conn2.Read(ctx)
	_, _, _ = conn2.Read(ctx)
	srv.RevokeGatewaySession(ctx, "gw-01", "revoked")
	for {
		_, data, rerr := conn2.Read(ctx)
		if rerr != nil {
			if websocket.CloseStatus(rerr) != websocket.StatusCode(CloseCodeRevoked) {
				t.Fatalf("expected conn2 close code %d (REVOKED), got %v", CloseCodeRevoked, websocket.CloseStatus(rerr))
			}
			break
		}
		if strings.Contains(string(data), `"type":"revoke_gateway"`) {
			continue
		}
	}
	revoker.mu.Lock()
	if len(revoker.gateways) != 1 || revoker.gateways[0] != "gw-01" {
		t.Fatalf("expected MediaRevoker to be called for gw-01, got %v", revoker.gateways)
	}
	revoker.mu.Unlock()
}

func TestAdminBindingUniquenessIdempotencyAndAuditFailClosed(t *testing.T) {
	store := NewMemoryStore()
	srv, err := NewServer(Config{Store: store, AdminAuthorizer: testAdminAuth{}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	post := func(path, idem string, body any) (int, string) {
		b, _ := json.Marshal(body)
		r, _ := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(b))
		r.Header.Set("X-Test-Admin", "ok")
		if idem != "" {
			r.Header.Set("Idempotency-Key", idem)
		}
		res, e := http.DefaultClient.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(res.Body)
		return res.StatusCode, strings.TrimSpace(out.String())
	}

	req1 := CreateBindingRequest{
		GatewayID:               "gw-01",
		SiteID:                  "site-1",
		LocalSourceID:           "cam-local-1",
		ChildID:                 "child-1",
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "prof-main"}},
		OperatorConfirmationRef: "confirm-1",
	}

	// Missing Idempotency-Key -> 400
	if st, _ := post("/gateway/admin/v1/bindings", "", req1); st != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing Idempotency-Key, got %d", st)
	}

	// Audit store failure -> 503 AUDIT_UNAVAILABLE, no binding persisted
	store.SetFailNextAudit(true)
	if st, raw := post("/gateway/admin/v1/bindings", "idem-fail", req1); st != http.StatusServiceUnavailable || !strings.Contains(raw, "AUDIT_UNAVAILABLE") {
		t.Fatalf("expected 503 AUDIT_UNAVAILABLE, got %d: %s", st, raw)
	}
	if list, _ := store.ListActiveBindings(context.Background(), "gw-01"); len(list) != 0 {
		t.Fatal("binding must not persist when audit insert fails")
	}

	// Success -> 201 + idempotent replay returns same body
	st1, body1 := post("/gateway/admin/v1/bindings", "idem-create-1", req1)
	if st1 != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", st1, body1)
	}
	stReplay, bodyReplay := post("/gateway/admin/v1/bindings", "idem-create-1", req1)
	if stReplay != http.StatusCreated || bodyReplay != body1 {
		t.Fatalf("idempotent replay mismatch: (%d,%s) vs (%d,%s)", stReplay, bodyReplay, st1, body1)
	}

	// Reusing Idempotency-Key with different payload -> 409 CONFLICT
	reqDiff := req1
	reqDiff.ChildID = "child-2"
	if st, _ := post("/gateway/admin/v1/bindings", "idem-create-1", reqDiff); st != http.StatusConflict {
		t.Fatalf("expected 409 on idempotency clash, got %d", st)
	}

	// Duplicate active child_id on a DIFFERENT gateway -> 409 DUPLICATE_BINDING
	reqDup := req1
	reqDup.GatewayID = "gw-02"
	if st, raw := post("/gateway/admin/v1/bindings", "idem-dup", reqDup); st != http.StatusConflict || !strings.Contains(raw, "DUPLICATE_BINDING") {
		t.Fatalf("expected 409 DUPLICATE_BINDING, got %d: %s", st, raw)
	}

	// Stale revision on PUT -> 409 STALE_REVISION
	var created BindingResponse
	_ = json.Unmarshal([]byte(body1), &created)
	putBody, _ := json.Marshal(UpdateBindingRequest{
		ExpectedBindingRevision: 99,
		Profiles:                []ProfileBinding{{LocalProfileID: "sub", ProfileID: "prof-sub"}},
		OperatorConfirmationRef: "confirm-2",
	})
	putReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/gateway/admin/v1/bindings/"+created.BindingID, bytes.NewReader(putBody))
	putReq.Header.Set("X-Test-Admin", "ok")
	putReq.Header.Set("Idempotency-Key", "idem-stale")
	putRes, err := http.DefaultClient.Do(putReq)
	if err != nil || putRes.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 STALE_REVISION, got %v err=%v", putRes.StatusCode, err)
	}
	_ = putRes.Body.Close()

	if len(store.AuditEvents()) != 1 {
		t.Fatalf("expected exactly 1 committed audit event, got %d", len(store.AuditEvents()))
	}
}
