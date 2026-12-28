package gateway

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testFixture struct {
	base       *MemoryStore
	events     *MemoryEventStore
	snapshots  *MemorySnapshotStore
	server     *Server
	handler    http.Handler
	gwID       string
	childID    string
	bindingID  string
	tenantID   string
	siteID     string
	sessionID  string
	authEpoch  int64
	cert       *x509.Certificate
	fp         string
	tlsState   *tls.ConnectionState
	now        time.Time
	subTenant  string
	subID      string
	subAllowed bool
}

type staticAdminAuth struct{ actor AdminActor }

func (a staticAdminAuth) Authorize(_ *http.Request) (AdminActor, error) { return a.actor, nil }

type dynamicSubAuth struct {
	tenant *string
	sub    *string
	allow  *bool
}

func (a dynamicSubAuth) AuthorizeSubscriber(_ *http.Request) (string, string, error) {
	if !*a.allow {
		return "", "", errors.New("denied")
	}
	return *a.tenant, *a.sub, nil
}

func makeSyntheticJPEG(size int) []byte {
	return makeSyntheticJPEGWithDims(size, 640, 360)
}

func makeSyntheticJPEGWithDims(size, width, height int) []byte {
	if size < 24 {
		size = 64
	}
	buf := make([]byte, size)
	// SOI
	buf[0] = 0xFF
	buf[1] = 0xD8
	// SOF0 marker (length 11 = 0x000B, precision 8, height BE16, width BE16, 1 component)
	buf[2] = 0xFF
	buf[3] = 0xC0
	buf[4] = 0x00
	buf[5] = 0x0B
	buf[6] = 0x08
	buf[7] = byte(height >> 8)
	buf[8] = byte(height & 0xFF)
	buf[9] = byte(width >> 8)
	buf[10] = byte(width & 0xFF)
	buf[11] = 0x01
	buf[12] = 0x01
	buf[13] = 0x11
	buf[14] = 0x00
	// SOS marker (minimal header)
	buf[15] = 0xFF
	buf[16] = 0xDA
	// EOI
	buf[size-2] = 0xFF
	buf[size-1] = 0xD9
	return buf
}

func newTestClientCert(t *testing.T, gwID string, now time.Time) (*x509.Certificate, string, *tls.ConnectionState) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(ExpectedSANURI(gwID))
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		URIs:         []*url.URL{u},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(cert.Raw)
	fp := hex.EncodeToString(sum[:])
	state := &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{cert},
		VerifiedChains:   [][]*x509.Certificate{{cert}},
	}
	return cert, fp, state
}

func newPhase2bFixture(t *testing.T, analyticsEnabled bool) *testFixture {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	base := NewMemoryStore()
	events := NewMemoryEventStore(base)
	snapshots := NewMemorySnapshotStore()
	events.SetClock(func() time.Time { return now })

	gwID := "gw-001"
	childID := "cam-001"
	bindingID := "bind-001"
	tenantID := "tenant-a"
	siteID := "site-1"
	cert, fp, tlsState := newTestClientCert(t, gwID, now)

	base.mu.Lock()
	base.credentials[fp] = CredentialRecord{
		GatewayID:             gwID,
		TenantID:              tenantID,
		SiteID:                siteID,
		CredentialVersion:     1,
		CertFingerprintSHA256: fp,
		SerialNumber:          "1",
		SANURI:                ExpectedSANURI(gwID),
		State:                 "active",
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
	}
	base.bindings[bindingID] = BindingRecord{
		BindingID:               bindingID,
		GatewayID:               gwID,
		TenantID:                tenantID,
		SiteID:                  siteID,
		LocalSourceID:           "src-1",
		ChildID:                 childID,
		BindingRevision:         1,
		State:                   "active",
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "main"}},
		OperatorConfirmationRef: "op-ref-1",
	}
	base.ensureSessionsLocked()
	base.sessions[gwID] = ActiveSessionRecord{
		GatewayID:             gwID,
		SessionID:             "sess-1",
		CertFingerprintSHA256: fp,
		AuthEpoch:             1,
		Subprotocol:           SubprotocolV2,
		LeaseUntil:            now.Add(10 * time.Minute),
		ConnectedAt:           now,
		UpdatedAt:             now,
	}
	base.mu.Unlock()

	f := &testFixture{
		base:       base,
		events:     events,
		snapshots:  snapshots,
		gwID:       gwID,
		childID:    childID,
		bindingID:  bindingID,
		tenantID:   tenantID,
		siteID:     siteID,
		sessionID:  "sess-1",
		authEpoch:  1,
		cert:       cert,
		fp:         fp,
		tlsState:   tlsState,
		now:        now,
		subTenant:  tenantID,
		subID:      "sub-owner",
		subAllowed: true,
	}
	events.SetClock(func() time.Time { return f.now })

	srv, err := NewServer(Config{
		Store:            base,
		EventStore:       events,
		SnapshotStore:    snapshots,
		AnalyticsEnabled: analyticsEnabled,
		AdminAuthorizer: staticAdminAuth{actor: AdminActor{
			ActorID: "admin-1", Role: "platform_admin", TenantID: tenantID,
		}},
		SubscriberAuthorizer: dynamicSubAuth{tenant: &f.subTenant, sub: &f.subID, allow: &f.subAllowed},
		Now:                  func() time.Time { return f.now },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.server = srv
	f.handler = srv.Handler()

	// Enable analytics policy v1 and grant subscriber entitlement.
	if _, err := events.UpdateAnalyticsPolicy(context.Background(), AnalyticsPolicyRecord{
		BindingID:        bindingID,
		AnalyticsEnabled: true,
		CooldownSeconds:  10,
		MaskRegions:      []NormalizedRect{{X: 0.1, Y: 0.1, W: 0.2, H: 0.2}},
	}, "admin-1"); err != nil {
		t.Fatal(err)
	}
	if err := events.GrantCameraEntitlement(context.Background(), CameraEntitlementRecord{
		SubscriberID: "sub-owner",
		BindingID:    bindingID,
		Scope:        "owner",
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *testFixture) issueEventGrant(t *testing.T, eventID string, jpeg []byte) ChildMotionEventAckPayload {
	t.Helper()
	sum := sha256.Sum256(jpeg)
	ack, err := f.events.IssueMotionEventGrant(context.Background(), f.gwID, f.fp, f.sessionID, f.authEpoch, ChildMotionEventPayload{
		EventID:           eventID,
		ChildID:           f.childID,
		BindingRevision:   1,
		MaskPolicyVersion: 1,
		CapturedAt:        FormatUTC(f.now),
		MotionScore:       0.75,
		SnapshotBytes:     len(jpeg),
		SnapshotSHA256:    hex.EncodeToString(sum[:]),
		Width:             640,
		Height:            360,
	})
	if err != nil {
		t.Fatal(err)
	}
	return ack
}

func (f *testFixture) postSnapshot(token string, jpeg []byte, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, SnapshotUploadRoute, bytes.NewReader(jpeg))
	req.TLS = f.tlsState
	req.Header.Set("Content-Type", "image/jpeg")
	req.Header.Set("Authorization", "Bearer "+token)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	f.handler.ServeHTTP(rr, req)
	return rr
}

// P2-SEC-01: 2x2 v1/v2 enrollment matrix (strict v0.4 fallback preserved).
func TestPhase2bEnrollmentVersionNegotiation(t *testing.T) {
	enroll := func(f *testFixture, versions []string) (int, EnrollmentSuccess) {
		raw, _ := json.Marshal(EnrollmentRequest{
			GatewayID:         f.gwID,
			CredentialVersion: 1,
			SupportedVersions: versions,
		})
		req := httptest.NewRequest(http.MethodPost, "/gateway/v1/enroll", bytes.NewReader(raw))
		req.TLS = f.tlsState
		rr := httptest.NewRecorder()
		f.handler.ServeHTTP(rr, req)
		var out EnrollmentSuccess
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}

	// Flag OFF -> always v1 even if gateway advertises v2.
	fOff := newPhase2bFixture(t, false)
	if code, out := enroll(fOff, []string{SubprotocolV2, Subprotocol}); code != http.StatusCreated || out.SelectedVersion != Subprotocol {
		t.Fatalf("flag=false with v2+v1: code=%d selected=%q", code, out.SelectedVersion)
	}
	if code, _ := enroll(fOff, []string{SubprotocolV2}); code != http.StatusUpgradeRequired {
		t.Fatalf("flag=false with v2 only: expected 426, got %d", code)
	}

	// Flag ON -> prefers v2, falls back cleanly to v1, rejects unknown with 426.
	fOn := newPhase2bFixture(t, true)
	if code, out := enroll(fOn, []string{EnrollmentVersionV1, EnrollmentVersionV2}); code != http.StatusCreated || out.SelectedVersion != EnrollmentVersionV2 {
		t.Fatalf("flag=true with literal v1+v2: code=%d selected=%q", code, out.SelectedVersion)
	}
	if code, out := enroll(fOn, []string{EnrollmentVersionV1}); code != http.StatusCreated || out.SelectedVersion != EnrollmentVersionV1 {
		t.Fatalf("flag=true with literal v1: code=%d selected=%q", code, out.SelectedVersion)
	}
	if code, out := enroll(fOn, []string{SubprotocolV2, Subprotocol}); code != http.StatusCreated || out.SelectedVersion != SubprotocolV2 {
		t.Fatalf("flag=true with v2+v1: code=%d selected=%q", code, out.SelectedVersion)
	}
	if code, out := enroll(fOn, []string{Subprotocol}); code != http.StatusCreated || out.SelectedVersion != Subprotocol {
		t.Fatalf("flag=true with v1 only: code=%d selected=%q", code, out.SelectedVersion)
	}
	if code, _ := enroll(fOn, []string{"nexsutra.gateway.v99"}); code != http.StatusUpgradeRequired {
		t.Fatalf("flag=true with unknown: expected 426, got %d", code)
	}
}

// R3 / P2-SEC-06: Crash recovery for non-expired COMMITTED snapshots (both success & fail-closed).
func TestPhase2bCommittedSnapshotCrashRecovery(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEG(320)

	// Case A: Crash after TX1 commit before copy/TX2 -> sweeper promotes & enqueues outbox.
	ackA := f.issueEventGrant(t, "evt-crash-ok", jpeg)
	admA, err := f.events.BeginUploadAttempt(context.Background(), hashToken(ackA.UploadGrant), f.gwID, f.fp)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.snapshots.PutImmutable(context.Background(), admA.StagingKey, jpeg); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(jpeg)
	tx1A, err := f.events.CommitUploadTX1(context.Background(), admA.AttemptID, f.gwID, f.fp, hex.EncodeToString(sum[:]), len(jpeg), 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	sr, err := f.events.SweepExpiredAndOrphans(context.Background(), f.snapshots)
	if err != nil || sr.RecoveredObjects != 1 {
		t.Fatalf("expected 1 recovered COMMITTED object, got %+v err=%v", sr, err)
	}
	if st, _ := f.events.EventState(tx1A.EventPK); st != EventStateAvailable {
		t.Fatalf("expected AVAILABLE after recovery, got %s", st)
	}
	if f.events.OutboxCount() != 1 {
		t.Fatalf("expected 1 outbox row after recovery, got %d", f.events.OutboxCount())
	}
	if _, err := f.snapshots.Get(context.Background(), tx1A.StagingKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected staging key deleted after recovery, err=%v", err)
	}

	// Case B: Crash after TX1 + policy bump -> sweeper fails closed & deletes both keys.
	ackB := f.issueEventGrant(t, "evt-crash-revoked", jpeg)
	admB, err := f.events.BeginUploadAttempt(context.Background(), hashToken(ackB.UploadGrant), f.gwID, f.fp)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.snapshots.PutImmutable(context.Background(), admB.StagingKey, jpeg); err != nil {
		t.Fatal(err)
	}
	tx1B, err := f.events.CommitUploadTX1(context.Background(), admB.AttemptID, f.gwID, f.fp, hex.EncodeToString(sum[:]), len(jpeg), 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.events.UpdateAnalyticsPolicy(context.Background(), AnalyticsPolicyRecord{
		BindingID:        f.bindingID,
		AnalyticsEnabled: false,
		CooldownSeconds:  10,
	}, "admin-1"); err != nil {
		t.Fatal(err)
	}
	sr, err = f.events.SweepExpiredAndOrphans(context.Background(), f.snapshots)
	if err != nil || sr.RecoveredObjects != 0 {
		t.Fatalf("expected 0 recovered on revoked policy, got %+v err=%v", sr, err)
	}
	if st, _ := f.events.EventState(tx1B.EventPK); st != EventStateCancelledRevoked {
		t.Fatalf("expected CANCELLED_REVOKED, got %s", st)
	}
	if f.events.OutboxCount() != 1 {
		t.Fatalf("expected still 1 outbox row total, got %d", f.events.OutboxCount())
	}
	if _, err := f.snapshots.Get(context.Background(), tx1B.StagingKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected staging key deleted on failed recovery, err=%v", err)
	}
	if _, err := f.snapshots.Get(context.Background(), tx1B.FinalKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected final key deleted on failed recovery, err=%v", err)
	}
}

// Round 2 R1: Concurrent promotion vs sweeper NEVER deletes an AVAILABLE object,
// and non-terminal / transient TX2 errors preserve owned objects for recovery.
func TestPhase2bConcurrentPromotionNeverDeletesAvailableObject(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEG(320)
	ack := f.issueEventGrant(t, "evt-race-promote", jpeg)
	adm, err := f.events.BeginUploadAttempt(context.Background(), hashToken(ack.UploadGrant), f.gwID, f.fp)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.snapshots.PutImmutable(context.Background(), adm.StagingKey, jpeg); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(jpeg)
	tx1, err := f.events.CommitUploadTX1(context.Background(), adm.AttemptID, f.gwID, f.fp, hex.EncodeToString(sum[:]), len(jpeg), 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.snapshots.CopyImmutable(context.Background(), tx1.StagingKey, tx1.FinalKey); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		err := f.events.PromoteUploadTX2(context.Background(), tx1.EventPK, tx1.AcceptedAttemptID, f.gwID, f.fp)
		if err != nil && isTerminalTX2Rejection(err) {
			t.Errorf("unexpected terminal rejection during competing promotion: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = f.events.SweepExpiredAndOrphans(context.Background(), f.snapshots)
	}()
	wg.Wait()

	if st, _ := f.events.EventState(tx1.EventPK); st != EventStateAvailable {
		t.Fatalf("expected AVAILABLE after concurrent promote/sweep, got %s", st)
	}
	if f.events.OutboxCount() != 1 {
		t.Fatalf("expected 1 outbox row, got %d", f.events.OutboxCount())
	}
	got, err := f.snapshots.Get(context.Background(), tx1.FinalKey)
	if err != nil || !bytes.Equal(got, jpeg) {
		t.Fatalf("AVAILABLE object missing or corrupted after race: len=%d err=%v", len(got), err)
	}

	// Repeated PromoteUploadTX2 on an already-AVAILABLE event must be non-terminal.
	dupErr := f.events.PromoteUploadTX2(context.Background(), tx1.EventPK, tx1.AcceptedAttemptID, f.gwID, f.fp)
	if dupErr == nil || isTerminalTX2Rejection(dupErr) {
		t.Fatalf("expected non-terminal error on duplicate TX2, got %v", dupErr)
	}
	if isTerminalTX2Rejection(errors.New("transient db timeout")) {
		t.Fatal("transient error must never be treated as terminal TX2 rejection")
	}
}

// P2-SEC-02: Concurrent single-use grant replay (N=10 POSTs, same grant).
func TestPhase2bConcurrentGrantReplay(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEG(512)
	ack := f.issueEventGrant(t, "evt-replay-1", jpeg)
	if ack.Status != EventStateGrantIssued {
		t.Fatalf("expected GRANT_ISSUED, got %+v", ack)
	}

	const n = 10
	var created int32
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			rr := f.postSnapshot(ack.UploadGrant, jpeg, nil)
			if rr.Code == http.StatusCreated {
				atomic.AddInt32(&created, 1)
			}
		}()
	}
	wg.Wait()

	if created != 1 {
		t.Fatalf("expected exactly 1 winning upload, got %d", created)
	}
	if f.events.OutboxCount() != 1 {
		t.Fatalf("expected exactly 1 inference outbox row, got %d", f.events.OutboxCount())
	}
	if f.snapshots.Count() != 1 {
		t.Fatalf("expected exactly 1 final object (no orphan staging keys), got %d", f.snapshots.Count())
	}
}

// P2-SEC-03: Policy disable / mask bump between TX1 and TX2 blocks AVAILABLE & outbox.
func TestPhase2bTX2FailsClosedOnConcurrentPolicyBump(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEG(256)
	ack := f.issueEventGrant(t, "evt-tx2-race", jpeg)
	if ack.Status != EventStateGrantIssued {
		t.Fatalf("expected GRANT_ISSUED, got %+v", ack)
	}
	tokHash := hashToken(ack.UploadGrant)
	adm, err := f.events.BeginUploadAttempt(context.Background(), tokHash, f.gwID, f.fp)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(jpeg)
	tx1, err := f.events.CommitUploadTX1(context.Background(), adm.AttemptID, f.gwID, f.fp, hex.EncodeToString(sum[:]), len(jpeg), 640, 360)
	if err != nil {
		t.Fatal(err)
	}

	// Verify COMMITTED snapshot is strictly invisible to subscribers before TX2.
	if _, err := f.events.GetSubscriberEvent(context.Background(), f.tenantID, "sub-owner", f.childID, "evt-tx2-race"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("COMMITTED snapshot leaked before AVAILABLE: err=%v", err)
	}

	// Bump mandatory mask policy version between TX1 and TX2.
	if _, err := f.events.UpdateAnalyticsPolicy(context.Background(), AnalyticsPolicyRecord{
		BindingID:        f.bindingID,
		AnalyticsEnabled: true,
		CooldownSeconds:  10,
		MaskRegions:      []NormalizedRect{{X: 0.0, Y: 0.0, W: 0.5, H: 0.5}},
	}, "admin-1"); err != nil {
		t.Fatal(err)
	}

	// TX2 MUST fail closed with zero outbox rows.
	if err := f.events.PromoteUploadTX2(context.Background(), tx1.EventPK, tx1.AcceptedAttemptID, f.gwID, f.fp); err == nil {
		t.Fatal("expected TX2 to fail after policy version bump")
	}
	if f.events.OutboxCount() != 0 {
		t.Fatalf("expected 0 outbox rows after failed TX2, got %d", f.events.OutboxCount())
	}
	st, _ := f.events.EventState(tx1.EventPK)
	if st != EventStateCancelledRevoked {
		t.Fatalf("expected CANCELLED_REVOKED, got %s", st)
	}
}

// P2-SEC-07, P2-SEC-08, P2-SEC-16: Read-time expiry, cross-subscriber isolation & entitlement revoke.
func TestPhase2bSubscriberIsolationAndReadTimeExpiry(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEG(256)
	ack := f.issueEventGrant(t, "evt-sub-1", jpeg)
	rr := f.postSnapshot(ack.UploadGrant, jpeg, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d %s", rr.Code, rr.Body.String())
	}

	// Entitled owner can read event and snapshot with Cache-Control: no-store.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/"+f.childID+"/events/evt-sub-1/snapshot", nil)
	res := httptest.NewRecorder()
	f.handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("owner snapshot read failed: code=%d cache=%q", res.Code, res.Header().Get("Cache-Control"))
	}

	// Same-tenant DIFFERENT subscriber gets 404 (no existence leak; S01).
	f.subID = "sub-other-same-tenant"
	res = httptest.NewRecorder()
	f.handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/cameras/"+f.childID+"/events/evt-sub-1", nil))
	if res.Code != http.StatusNotFound {
		t.Fatalf("same-tenant cross-subscriber read: expected 404, got %d", res.Code)
	}

	// Restore owner, then revoke entitlement -> immediate 404 (P2-SEC-16).
	f.subID = "sub-owner"
	if err := f.events.RevokeCameraEntitlement(context.Background(), "sub-owner", f.bindingID); err != nil {
		t.Fatal(err)
	}
	res = httptest.NewRecorder()
	f.handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/cameras/"+f.childID+"/events/evt-sub-1", nil))
	if res.Code != http.StatusNotFound {
		t.Fatalf("revoked entitlement read: expected 404, got %d", res.Code)
	}

	// Re-grant entitlement, then advance clock past expires_at -> immediate 404 before sweeper runs (P2-SEC-07).
	_ = f.events.GrantCameraEntitlement(context.Background(), CameraEntitlementRecord{SubscriberID: "sub-owner", BindingID: f.bindingID})
	f.now = f.now.Add(25 * time.Hour)
	res = httptest.NewRecorder()
	f.handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/cameras/"+f.childID+"/events/evt-sub-1/snapshot", nil))
	if res.Code != http.StatusNotFound {
		t.Fatalf("expired read before sweeper: expected 404, got %d", res.Code)
	}

	// Sweeper deletes the expired object and records analytics.snapshot_deleted audit.
	sr, err := f.events.SweepExpiredAndOrphans(context.Background(), f.snapshots)
	if err != nil || sr.DeletedObjects != 1 {
		t.Fatalf("sweeper: deleted=%d err=%v", sr.DeletedObjects, err)
	}
	if f.snapshots.Count() != 0 {
		t.Fatalf("expected 0 remaining objects after sweep, got %d", f.snapshots.Count())
	}
}

// P2-SEC-11 & P2-SEC-13: Upload rejects Origin, query strings, wrong content type, bad JPEG; audits sanitized.
func TestPhase2bUploadHygieneAndAuditSanitization(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEG(256)
	ack := f.issueEventGrant(t, "evt-hygiene-1", jpeg)

	if rr := f.postSnapshot(ack.UploadGrant, jpeg, map[string]string{"Origin": "https://evil.example"}); rr.Code != http.StatusForbidden {
		t.Fatalf("Origin header: expected 403, got %d", rr.Code)
	}
	if rr := f.postSnapshot(ack.UploadGrant, jpeg, map[string]string{"Content-Type": "image/png"}); rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-JPEG content type: expected 415, got %d", rr.Code)
	}
	badReq := httptest.NewRequest(http.MethodPost, SnapshotUploadRoute+"?token=leak", bytes.NewReader(jpeg))
	badReq.TLS = f.tlsState
	badReq.Header.Set("Content-Type", "image/jpeg")
	badReq.Header.Set("Authorization", "Bearer "+ack.UploadGrant)
	badRR := httptest.NewRecorder()
	f.handler.ServeHTTP(badRR, badReq)
	if badRR.Code != http.StatusBadRequest {
		t.Fatalf("raw query string: expected 400, got %d", badRR.Code)
	}
	// Bare trailing '?' (URL.ForceQuery == true, RawQuery == "") must also be rejected (R-02).
	bareReq := httptest.NewRequest(http.MethodPost, SnapshotUploadRoute+"?", bytes.NewReader(jpeg))
	bareReq.TLS = f.tlsState
	bareReq.Header.Set("Content-Type", "image/jpeg")
	bareReq.Header.Set("Authorization", "Bearer "+ack.UploadGrant)
	bareRR := httptest.NewRecorder()
	f.handler.ServeHTTP(bareRR, bareReq)
	if bareRR.Code != http.StatusBadRequest {
		t.Fatalf("bare trailing ?: expected 400, got %d", bareRR.Code)
	}

	// Verify idempotency conflict detection.
	diffAck := f.issueEventGrant(t, "evt-hygiene-1", makeSyntheticJPEG(128))
	if diffAck.Status != "REJECTED" || diffAck.ReasonCode != CodeIdempotencyConflict {
		t.Fatalf("expected IDEMPOTENCY_CONFLICT, got %+v", diffAck)
	}

	// Audit rows must never contain raw bearer grant tokens.
	for _, a := range f.events.Audits() {
		if strings.Contains(a.ReasonCode, ack.UploadGrant) || strings.Contains(a.ActorID, ack.UploadGrant) {
			t.Fatalf("secret grant token leaked into audit record: %+v", a)
		}
	}
}

// Round 3 R2: JPEG dimension parsing rejects missing SOF, out-of-range dimensions,
// and mismatched dimensions versus child_motion_event metadata.
func TestPhase2bJPEGDimensionValidation(t *testing.T) {
	f := newPhase2bFixture(t, true)
	valid := makeSyntheticJPEGWithDims(256, 640, 360)
	ack := f.issueEventGrant(t, "evt-dims-1", valid)

	// Missing SOF marker (SOI + EOI only).
	noSOF := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x02, 0xFF, 0xD9}
	if rr := f.postSnapshot(ack.UploadGrant, noSOF, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("missing SOF: expected 400, got %d", rr.Code)
	}

	// Out-of-range dimensions (8x8 < 16x16, and 2000x1080 > 1920x1080).
	if rr := f.postSnapshot(ack.UploadGrant, makeSyntheticJPEGWithDims(64, 8, 8), nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("too small JPEG: expected 400, got %d", rr.Code)
	}
	if rr := f.postSnapshot(ack.UploadGrant, makeSyntheticJPEGWithDims(64, 2000, 1080), nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("too large JPEG: expected 400, got %d", rr.Code)
	}

	// Valid JPEG bounds (320x240) but mismatched against event metadata (640x360).
	if rr := f.postSnapshot(ack.UploadGrant, makeSyntheticJPEGWithDims(256, 320, 240), nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("mismatched dimensions: expected 400, got %d", rr.Code)
	}

	// Matching JPEG succeeds with 201 Created.
	if rr := f.postSnapshot(ack.UploadGrant, valid, nil); rr.Code != http.StatusCreated {
		t.Fatalf("valid matching JPEG: expected 201, got %d %s", rr.Code, rr.Body.String())
	}
}
