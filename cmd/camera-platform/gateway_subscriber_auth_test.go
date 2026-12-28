package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	cameraapi "isp_management_abstraction/internal/camera/api"
	"isp_management_abstraction/internal/camera/gateway"
	"isp_management_abstraction/internal/camera/identity"
	"isp_management_abstraction/internal/domain"
)

type toggleAuthPolicy struct {
	allow map[string]bool // key: tenant + ":" + sub + ":" + cameraID
	err   error
}

func (p *toggleAuthPolicy) AllowsCamera(_ context.Context, principal identity.Principal, cam domain.CameraID) (bool, error) {
	if p.err != nil {
		return false, p.err
	}
	return p.allow[principal.Tenant+":"+principal.ID+":"+string(cam)], nil
}

var _ cameraapi.AuthorizationPolicy = (*toggleAuthPolicy)(nil)

type hookingSnapshotStore struct {
	gateway.EventSnapshotStore
	onGet func()
}

func (h *hookingSnapshotStore) Get(ctx context.Context, key string) ([]byte, error) {
	data, err := h.EventSnapshotStore.Get(ctx, key)
	if h.onGet != nil {
		h.onGet()
	}
	return data, err
}

// Decision A + Decision B + P2-SEC-16: Verify live AllowsCamera + gateway_camera_entitlements
// (never Principal.CameraIDs), consistent historical visibility across revoked bindings,
// and opaque 404 with zero JPEG bytes when revoked during snapshot retrieval.
func TestBFFSubscriberAuthorizerProductionRoutingD06(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	base := gateway.NewMemoryStore()
	events := gateway.NewMemoryEventStore(base)
	events.SetClock(func() time.Time { return now })
	rawSnaps := gateway.NewMemorySnapshotStore()
	snaps := &hookingSnapshotStore{EventSnapshotStore: rawSnaps}

	const (
		gwID      = "gw-d06"
		childID   = "cam-1"
		bindingID = "bind-d06"
		tenantA   = "tenant-a"
		fp        = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	)
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xC0, 0x00, 0x0B, 0x08, 0x01, 0x68, 0x02, 0x80, 0x01, 0x01, 0x11, 0x00, 0xFF, 0xDA, 0xFF, 0xD9}
	sum := sha256.Sum256(jpeg)
	if _, err := base.CreateBinding(context.Background(), gateway.BindingRecord{
		BindingID: bindingID, GatewayID: gwID, TenantID: tenantA, SiteID: "site-1",
		LocalSourceID: "src-1", ChildID: childID, BindingRevision: 1, State: "active",
		Profiles: []gateway.ProfileBinding{{LocalProfileID: "main", ProfileID: "main"}}, OperatorConfirmationRef: "op-1",
	}, gateway.AuditEvent{ActorID: "admin-1", EventType: "binding.created"}); err != nil {
		t.Fatal(err)
	}
	if _, err := base.IssueCredential(context.Background(), gateway.CredentialRecord{
		GatewayID: gwID, TenantID: tenantA, SiteID: "site-1", CredentialVersion: 1,
		CertFingerprintSHA256: fp, SerialNumber: "1", SANURI: gateway.ExpectedSANURI(gwID),
		State: "active", NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
	}, gateway.AuditEvent{ActorID: "admin-1", EventType: "credential.issued"}); err != nil {
		t.Fatal(err)
	}
	if err := base.SaveConnectionToken(context.Background(), gateway.ConnectionTokenRecord{
		TokenHash: sha256.Sum256([]byte("tok-d06")), GatewayID: gwID, CertFingerprintSHA256: fp,
		CredentialVersion: 1, ExpiresAt: now.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := base.ReserveConnectionToken(context.Background(), sha256.Sum256([]byte("tok-d06")), gwID, fp, 1, "sess-1", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := base.ActivateSession(context.Background(), sha256.Sum256([]byte("tok-d06")), gateway.ActiveSessionRecord{
		GatewayID: gwID, SessionID: "sess-1", CertFingerprintSHA256: fp, Subprotocol: gateway.SubprotocolV2,
	}, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := events.UpdateAnalyticsPolicy(context.Background(), gateway.AnalyticsPolicyRecord{
		BindingID: bindingID, AnalyticsEnabled: true, CooldownSeconds: 10,
	}, "admin-1"); err != nil {
		t.Fatal(err)
	}
	ack, err := events.IssueMotionEventGrant(context.Background(), gwID, fp, "sess-1", 1, gateway.ChildMotionEventPayload{
		EventID: "evt-d06-1", ChildID: childID, BindingRevision: 1, MaskPolicyVersion: 1,
		CapturedAt: gateway.FormatUTC(now), MotionScore: 0.8, SnapshotBytes: len(jpeg),
		SnapshotSHA256: hex.EncodeToString(sum[:]), Width: 640, Height: 360,
	})
	if err != nil || ack.Status != gateway.EventStateGrantIssued {
		t.Fatalf("IssueMotionEventGrant: ack=%+v err=%v", ack, err)
	}
	adm, err := events.BeginUploadAttempt(context.Background(), sha256.Sum256([]byte(ack.UploadGrant)), gwID, fp)
	if err != nil {
		t.Fatal(err)
	}
	if err := snaps.PutImmutable(context.Background(), adm.StagingKey, jpeg); err != nil {
		t.Fatal(err)
	}
	tx1, err := events.CommitUploadTX1(context.Background(), adm.AttemptID, gwID, fp, hex.EncodeToString(sum[:]), len(jpeg), 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	if err := snaps.CopyImmutable(context.Background(), tx1.StagingKey, tx1.FinalKey); err != nil {
		t.Fatal(err)
	}
	if err := events.PromoteUploadTX2(context.Background(), tx1.EventPK, tx1.AcceptedAttemptID, gwID, fp); err != nil {
		t.Fatal(err)
	}
	if err := events.GrantCameraEntitlement(context.Background(), gateway.CameraEntitlementRecord{
		TenantID: tenantA, SubscriberID: "sub-1", BindingID: bindingID,
	}); err != nil {
		t.Fatal(err)
	}

	policy := &toggleAuthPolicy{allow: map[string]bool{
		tenantA + ":sub-1:" + childID:          true,
		tenantA + ":sub-unentitled:" + childID: true,
	}}
	gwSrv, err := gateway.NewServer(gateway.Config{
		Store:                 base,
		EventStore:            events,
		SnapshotStore:         snaps,
		AnalyticsEnabled:      true,
		SubscriberAuthorizer:  bffSubscriberAuthorizer{authPolicy: policy},
		SeparateSubscriberMux: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Gateway mTLS listener MUST NOT expose subscriber routes.
	gwReq := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/cam-1/events", nil)
	gwRec := httptest.NewRecorder()
	gwSrv.Handler().ServeHTTP(gwRec, gwReq)
	if gwRec.Code != http.StatusNotFound {
		t.Fatalf("expected gateway listener to NOT serve subscriber routes (404), got %d", gwRec.Code)
	}

	subMux := mountSubscriberEventRoutes(nil, &gatewayRuntime{server: gwSrv, eventStore: events})
	apiHandler, err := identity.NewDevelopmentFixtureMiddleware(map[string]identity.Principal{
		// Decision A: sub-1 has NO CameraIDs, yet live AllowsCamera grants access!
		"sub-1":          {ID: "sub-1", Tenant: tenantA, Subject: "oidc-sub-1", CameraIDs: nil},
		"sub-unentitled": {ID: "sub-unentitled", Tenant: tenantA, Subject: "oidc-sub-2", CameraIDs: []string{"cam-1"}},
		// Decision A: stale CameraIDs without live AllowsCamera is denied!
		"sub-stale-mem":  {ID: "sub-stale-mem", Tenant: tenantA, Subject: "oidc-sub-3", CameraIDs: []string{"cam-1"}},
		"cross-tenant":   {ID: "sub-1", Tenant: "tenant-b", Subject: "oidc-sub-b", CameraIDs: []string{"cam-1"}},
	}, subMux)
	if err != nil {
		t.Fatal(err)
	}

	do := func(fixture, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if fixture != "" {
			r.Header.Set("X-Camera-Dev-Fixture", fixture)
		}
		w := httptest.NewRecorder()
		apiHandler.ServeHTTP(w, r)
		return w
	}

	// 1. Authorized principal (even with empty CameraIDs) reads list, detail, snapshot with exact bodies.
	if w := do("sub-1", "/api/v1/cameras/cam-1/events"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "evt-d06-1") {
		t.Fatalf("list: expected 200 with evt-d06-1, got %d %s", w.Code, w.Body.String())
	}
	if w := do("sub-1", "/api/v1/cameras/cam-1/events/evt-d06-1"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "evt-d06-1") {
		t.Fatalf("detail: expected 200 with evt-d06-1, got %d %s", w.Code, w.Body.String())
	}
	if w := do("sub-1", "/api/v1/cameras/cam-1/events/evt-d06-1/snapshot"); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), jpeg) {
		t.Fatalf("snapshot: expected 200 with exact JPEG, got %d len=%d", w.Code, w.Body.Len())
	}

	// 2. Spoofed unauthenticated request returns 401.
	spoof := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/cam-1/events?tenant_id=tenant-a&subscriber_id=sub-1", nil)
	spoof.Header.Set("X-Tenant-ID", tenantA)
	spoof.Header.Set("X-Subscriber-ID", "sub-1")
	spoofRec := httptest.NewRecorder()
	apiHandler.ServeHTTP(spoofRec, spoof)
	if spoofRec.Code != http.StatusUnauthorized {
		t.Fatalf("spoofed unauthenticated: expected 401, got %d", spoofRec.Code)
	}

	// 3. Decision A: stale CameraIDs denied by AllowsCamera, AllowsCamera without entitlement, and cross-tenant -> ALL opaque 404.
	for _, fx := range []string{"sub-stale-mem", "sub-unentitled", "cross-tenant"} {
		for _, p := range []string{
			"/api/v1/cameras/cam-1/events",
			"/api/v1/cameras/cam-1/events/evt-d06-1",
			"/api/v1/cameras/cam-1/events/evt-d06-1/snapshot",
		} {
			if w := do(fx, p); w.Code != http.StatusNotFound {
				t.Fatalf("%s GET %s: expected opaque 404, got %d", fx, p, w.Code)
			}
		}
	}

	// 4. R1: Revoking entitlement during paused snapshot retrieval (while ownership remains allowed)
	// returns opaque 404 with ZERO image bytes.
	snaps.onGet = func() {
		_ = events.RevokeCameraEntitlement(context.Background(), "sub-1", bindingID)
	}
	wEntRev := do("sub-1", "/api/v1/cameras/cam-1/events/evt-d06-1/snapshot")
	snaps.onGet = nil
	if wEntRev.Code != http.StatusNotFound || bytes.Contains(wEntRev.Body.Bytes(), jpeg) {
		t.Fatalf("in-flight entitlement revocation: expected opaque 404 with zero JPEG bytes, got %d len=%d", wEntRev.Code, wEntRev.Body.Len())
	}

	// 5. R1: Revoked entitlement denies ALL 3 routes with opaque 404.
	for _, p := range []string{
		"/api/v1/cameras/cam-1/events",
		"/api/v1/cameras/cam-1/events/evt-d06-1",
		"/api/v1/cameras/cam-1/events/evt-d06-1/snapshot",
	} {
		if w := do("sub-1", p); w.Code != http.StatusNotFound {
			t.Fatalf("revoked entitlement GET %s: expected opaque 404, got %d", p, w.Code)
		}
	}

	// 6. Re-grant entitlement while binding is still active.
	if err := events.GrantCameraEntitlement(context.Background(), gateway.CameraEntitlementRecord{
		TenantID: tenantA, SubscriberID: "sub-1", BindingID: bindingID,
	}); err != nil {
		t.Fatal(err)
	}

	// 7. Decision B: Revoking the binding while keeping entitlement remains consistently visible across ALL 3 endpoints.
	if _, err := base.RevokeBinding(context.Background(), bindingID, 1, "replaced", gateway.AuditEvent{ActorID: "admin-1", EventType: "binding.revoked"}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"/api/v1/cameras/cam-1/events",
		"/api/v1/cameras/cam-1/events/evt-d06-1",
		"/api/v1/cameras/cam-1/events/evt-d06-1/snapshot",
	} {
		if w := do("sub-1", p); w.Code != http.StatusOK {
			t.Fatalf("Decision B revoked binding with active entitlement GET %s: expected 200, got %d", p, w.Code)
		}
	}

	// 8. Ownership revocation during paused snapshot retrieval returns opaque 404 with ZERO image bytes.
	snaps.onGet = func() {
		policy.allow[tenantA+":sub-1:"+childID] = false
	}
	wRev := do("sub-1", "/api/v1/cameras/cam-1/events/evt-d06-1/snapshot")
	snaps.onGet = nil
	if wRev.Code != http.StatusNotFound || bytes.Contains(wRev.Body.Bytes(), jpeg) {
		t.Fatalf("in-flight ownership revocation: expected opaque 404 with zero JPEG bytes, got %d len=%d", wRev.Code, wRev.Body.Len())
	}

	// 9. R3: Ownership backend failure returns sanitized 503 SERVICE_UNAVAILABLE (not 401/404).
	policy.err = context.DeadlineExceeded
	if w := do("sub-1", "/api/v1/cameras/cam-1/events"); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("R3 backend failure: expected 503, got %d %s", w.Code, w.Body.String())
	}
	policy.err = nil
}
