package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"isp_management_abstraction/internal/camera/gateway"
	"isp_management_abstraction/internal/camera/identity"
)

// R1 + R2 + R3: Verify subscriber event routes are mounted through BFF middleware
// (NOT the gateway mTLS listener), return 401 when unauthenticated, and return
// opaque 404 on same-tenant unauthorized camera, cross-tenant access, and revoked access.
func TestBFFSubscriberAuthorizerProductionRoutingD06(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	base := gateway.NewMemoryStore()
	events := gateway.NewMemoryEventStore(base)
	events.SetClock(func() time.Time { return now })
	snaps := gateway.NewMemorySnapshotStore()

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

	gwSrv, err := gateway.NewServer(gateway.Config{
		Store:                 base,
		EventStore:            events,
		SnapshotStore:         snaps,
		AnalyticsEnabled:      true,
		SubscriberAuthorizer:  bffSubscriberAuthorizer{},
		SeparateSubscriberMux: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// R1: Separate gateway mTLS listener MUST NOT expose subscriber routes.
	gwReq := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/cam-1/events", nil)
	gwRec := httptest.NewRecorder()
	gwSrv.Handler().ServeHTTP(gwRec, gwReq)
	if gwRec.Code != http.StatusNotFound {
		t.Fatalf("expected gateway listener to NOT serve subscriber routes (404), got %d", gwRec.Code)
	}

	if err := events.GrantCameraEntitlement(context.Background(), gateway.CameraEntitlementRecord{
		TenantID: tenantA, SubscriberID: "sub-entitled-nonmember", BindingID: bindingID,
	}); err != nil {
		t.Fatal(err)
	}
	// Mount SubscriberHandler() using the shared production helper (mirrors main.go).
	subMux := mountSubscriberEventRoutes(nil, &gatewayRuntime{server: gwSrv, eventStore: events})
	apiHandler, err := identity.NewDevelopmentFixtureMiddleware(map[string]identity.Principal{
		"sub-1":                  {ID: "sub-1", Tenant: tenantA, Subject: "oidc-sub-1", CameraIDs: []string{"cam-1"}},
		"sub-other":              {ID: "sub-other", Tenant: tenantA, Subject: "oidc-sub-2", CameraIDs: []string{"cam-2"}},
		"sub-revoked-member":     {ID: "sub-revoked-member", Tenant: tenantA, Subject: "oidc-sub-3", CameraIDs: []string{"cam-1"}},
		"sub-entitled-nonmember": {ID: "sub-entitled-nonmember", Tenant: tenantA, Subject: "oidc-sub-4", CameraIDs: nil},
		"cross-tenant":           {ID: "sub-1", Tenant: "tenant-b", Subject: "oidc-sub-b", CameraIDs: []string{"cam-1"}},
	}, subMux)
	if err != nil {
		t.Fatal(err)
	}

	do := func(fixture, path string) int {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if fixture != "" {
			r.Header.Set("X-Camera-Dev-Fixture", fixture)
		}
		w := httptest.NewRecorder()
		apiHandler.ServeHTTP(w, r)
		return w.Code
	}

	// 1. Authorized subscriber succeeds on all three endpoints.
	for _, p := range []string{
		"/api/v1/cameras/cam-1/events",
		"/api/v1/cameras/cam-1/events/evt-d06-1",
		"/api/v1/cameras/cam-1/events/evt-d06-1/snapshot",
	} {
		if code := do("sub-1", p); code != http.StatusOK {
			t.Fatalf("authorized GET %s: expected 200, got %d", p, code)
		}
	}

	// 2. Unauthenticated request with spoofed headers/query returns 401.
	spoof := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/cam-1/events?tenant_id=tenant-a&subscriber_id=sub-1", nil)
	spoof.Header.Set("X-Tenant-ID", tenantA)
	spoof.Header.Set("X-Subscriber-ID", "sub-1")
	spoofRec := httptest.NewRecorder()
	apiHandler.ServeHTTP(spoofRec, spoof)
	if spoofRec.Code != http.StatusUnauthorized {
		t.Fatalf("spoofed unauthenticated request: expected 401, got %d", spoofRec.Code)
	}

	// 3. R2/R3: Same-tenant unauthorized, camera-member without entitlement, entitled nonmember,
	// and cross-tenant ALL return opaque 404 on ALL 3 endpoints.
	for _, fx := range []string{"sub-other", "sub-revoked-member", "sub-entitled-nonmember", "cross-tenant"} {
		for _, p := range []string{
			"/api/v1/cameras/cam-1/events",
			"/api/v1/cameras/cam-1/events/evt-d06-1",
			"/api/v1/cameras/cam-1/events/evt-d06-1/snapshot",
		} {
			if code := do(fx, p); code != http.StatusNotFound {
				t.Fatalf("%s GET %s: expected opaque 404, got %d", fx, p, code)
			}
		}
	}

	// 4. R1 / P2-SEC-16: Revoked entitlement immediately denies ALL 3 endpoints (including list!) with opaque 404.
	if err := events.RevokeCameraEntitlement(context.Background(), "sub-1", bindingID); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"/api/v1/cameras/cam-1/events",
		"/api/v1/cameras/cam-1/events/evt-d06-1",
		"/api/v1/cameras/cam-1/events/evt-d06-1/snapshot",
	} {
		if code := do("sub-1", p); code != http.StatusNotFound {
			t.Fatalf("revoked entitlement GET %s: expected opaque 404, got %d", p, code)
		}
	}
}
