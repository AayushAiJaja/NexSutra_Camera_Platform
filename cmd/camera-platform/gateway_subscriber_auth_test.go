package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"isp_management_abstraction/internal/camera/identity"
)

func TestBFFSubscriberAuthorizerD06(t *testing.T) {
	auth := bffSubscriberAuthorizer{}

	// 1. Missing session principal with spoofed headers/query params MUST fail closed.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/cam-1/events?tenant_id=tenant-a&subscriber_id=sub-1", nil)
	req.SetPathValue("child_id", "cam-1")
	req.Header.Set("X-Tenant-ID", "tenant-a")
	req.Header.Set("X-Subscriber-ID", "sub-1")
	if _, _, err := auth.AuthorizeSubscriber(req); err == nil {
		t.Fatal("expected spoofed headers/query without BFF principal to fail closed")
	}

	// 2. Authorized principal via identity.NewDevelopmentFixtureMiddleware for allowed cam-1.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenant, sub, err := auth.AuthorizeSubscriber(r)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if tenant != "tenant-a" || sub != "sub-1" {
			t.Errorf("unexpected identity: tenant=%q sub=%q", tenant, sub)
		}
		w.WriteHeader(http.StatusOK)
	})
	mw, err := identity.NewDevelopmentFixtureMiddleware(map[string]identity.Principal{
		"sub-1": {ID: "sub-1", Tenant: "tenant-a", Subject: "oidc-sub-1", CameraIDs: []string{"cam-1"}},
	}, handler)
	if err != nil {
		t.Fatal(err)
	}

	okReq := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/cam-1/events", nil)
	okReq.SetPathValue("child_id", "cam-1")
	okReq.Header.Set("X-Camera-Dev-Fixture", "sub-1")
	okRec := httptest.NewRecorder()
	mw.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for authorized camera, got %d", okRec.Code)
	}

	// 3. Same-tenant unauthorized camera (cam-2 not in CameraIDs) MUST fail closed.
	denyReq := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/cam-2/events", nil)
	denyReq.SetPathValue("child_id", "cam-2")
	denyReq.Header.Set("X-Camera-Dev-Fixture", "sub-1")
	denyRec := httptest.NewRecorder()
	mw.ServeHTTP(denyRec, denyReq)
	if denyRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthorized same-tenant camera, got %d", denyRec.Code)
	}

	// 4. Empty context fallback.
	bgReq := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/cam-1/events", nil).WithContext(context.Background())
	bgReq.SetPathValue("child_id", "cam-1")
	if _, _, err := auth.AuthorizeSubscriber(bgReq); err == nil {
		t.Fatal("expected empty context to fail closed")
	}
}
