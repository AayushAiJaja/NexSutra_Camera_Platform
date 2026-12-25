package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAdminStreamControlAndReadGrantRoutes(t *testing.T) {
	store := NewMemoryStore()
	mediaAuth, err := NewMediaAuthAuthority(MediaAuthConfig{
		AllowUnauthenticatedCallback: true,
		APIUsername:                  "api-user",
		APIPassword:                  "api-pass",
	})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(Config{
		Store:            store,
		AdminAuthorizer:  e2eAdmin{},
		MediaRevoker:     mediaAuth,
		MediaGrantIssuer: mediaAuth,
		WHIPEndpointID:   "whip-edge",
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := srv.Handler()

	// Seed active binding for gw-1 / child-1 / main.
	if _, err := store.CreateBinding(context.Background(), BindingRecord{
		BindingID:               "bind-1",
		GatewayID:               "gw-1",
		TenantID:                "tenant-e2e",
		SiteID:                  "site-1",
		LocalSourceID:           "src-1",
		ChildID:                 "child-1",
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "main"}},
		OperatorConfirmationRef: "ok",
	}, AuditEvent{
		EventID:    "evt-1",
		EventType:  "binding.approved",
		OccurredAt: FormatUTC(time.Now().UTC()),
		ActorID:    "admin",
		ActorRole:  "platform_admin",
		TenantID:   "tenant-e2e",
		SiteID:     "site-1",
		GatewayID:  "gw-1",
		ChildID:    "child-1",
		BindingID:  "bind-1",
		Outcome:    "succeeded",
	}); err != nil {
		t.Fatal(err)
	}

	doPost := func(path string, body any, admin bool) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if admin {
			req.Header.Set("X-E2E-Admin", "ok")
			req.Header.Set("Idempotency-Key", "idem-"+strings.ReplaceAll(path, "/", "-"))
		}
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		return rr
	}

	// 1. Auth required on all 3 endpoints.
	for _, p := range []string{
		"/gateway/admin/v1/gateways/gw-1/children/child-1/streams/start",
		"/gateway/admin/v1/gateways/gw-1/children/child-1/streams/stop",
		"/gateway/admin/v1/gateways/gw-1/children/child-1/read-grants",
	} {
		if rr := doPost(p, StreamControlRequest{ProfileID: "main", StreamID: "st-1"}, false); rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s expected 401 without admin auth, got %d", p, rr.Code)
		}
	}

	// 2. Invalid TTL (> 120s) rejected with 400.
	if rr := doPost("/gateway/admin/v1/gateways/gw-1/children/child-1/read-grants", StreamControlRequest{ProfileID: "main", StreamID: "st-1", TTLSeconds: 300}, true); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on ttl > 120, got %d", rr.Code)
	}

	// 3. Unknown binding returns 404.
	if rr := doPost("/gateway/admin/v1/gateways/gw-1/children/child-missing/read-grants", StreamControlRequest{ProfileID: "main", StreamID: "st-1"}, true); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown binding, got %d", rr.Code)
	}

	// 4. Start stream without active WSS session returns 409 CONFLICT.
	if rr := doPost("/gateway/admin/v1/gateways/gw-1/children/child-1/streams/start", StreamControlRequest{ProfileID: "main", StreamID: "st-1"}, true); rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 without active WSS session, got %d (%s)", rr.Code, rr.Body.String())
	}

	// 5. Issue reader grant returns 201 with Cache-Control: no-store and scoped path.
	rr := doPost("/gateway/admin/v1/gateways/gw-1/children/child-1/read-grants", StreamControlRequest{ProfileID: "main", StreamID: "st-1", TTLSeconds: 60}, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201 on read-grants, got %d (%s)", rr.Code, rr.Body.String())
	}
	if cc := rr.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
	var rg ReadGrantResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &rg); err != nil {
		t.Fatalf("decode read grant: %v", err)
	}
	if rg.Token == "" || rg.GrantID == "" || rg.Path != "gw/gw-1/child/child-1/main" {
		t.Fatalf("unexpected read grant response: %+v", rg)
	}
	// Verify issued reader grant cannot be used to publish.
	allowed, reason := mediaAuth.evaluate(MediaMTXAuthRequest{
		Action:   "publish",
		Path:     rg.Path,
		Protocol: "webrtc",
		ID:       "11111111-1111-4111-8111-111111111111",
		Query:    "jwt=" + rg.Token,
	})
	if allowed {
		t.Fatalf("reader grant must NOT allow publish (reason=%s)", reason)
	}
	allowed, reason = mediaAuth.evaluate(MediaMTXAuthRequest{
		Action:   "read",
		Path:     rg.Path,
		Protocol: "webrtc",
		ID:       "22222222-2222-4222-8222-222222222222",
		Query:    "jwt=" + rg.Token,
	})
	if !allowed {
		t.Fatalf("expected reader grant allowed for read, got reason=%s", reason)
	}
	if strings.Contains(rr.Body.String(), "publish_grant") {
		t.Fatal("read-grants response must not reference publish_grant")
	}

	// 6. Cross-tenant binding MUST return 404 (tenant isolation).
	if _, err := store.CreateBinding(context.Background(), BindingRecord{
		BindingID:               "bind-other-tenant",
		GatewayID:               "gw-1",
		TenantID:                "tenant-other",
		SiteID:                  "site-2",
		LocalSourceID:           "src-2",
		ChildID:                 "child-other",
		Profiles:                []ProfileBinding{{LocalProfileID: "main", ProfileID: "main"}},
		OperatorConfirmationRef: "ok",
	}, AuditEvent{
		EventID: "evt-other", EventType: "binding.approved", OccurredAt: FormatUTC(time.Now().UTC()),
		ActorID: "admin", ActorRole: "platform_admin", TenantID: "tenant-other",
		SiteID: "site-2", GatewayID: "gw-1", ChildID: "child-other", BindingID: "bind-other-tenant", Outcome: "succeeded",
	}); err != nil {
		t.Fatal(err)
	}
	if rr := doPost("/gateway/admin/v1/gateways/gw-1/children/child-other/read-grants", StreamControlRequest{ProfileID: "main", StreamID: "st-2"}, true); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant binding, got %d", rr.Code)
	}
}
