package cameraapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"isp_management_abstraction/internal/camera/identity"
	"isp_management_abstraction/internal/domain"
)

type stubGatewayReadGrantIssuer struct {
	calls           atomic.Int32
	revokedGrants   []string
	revokedSessions []string
	lastTenant      string
	lastCamera      string
	lastPrincipal   string
	lastSession     string
	lastReq         GatewayReadGrantRequest
	resp            GatewayReadGrantResponse
	err             error
	onIssue         func()
}

func (s *stubGatewayReadGrantIssuer) IssueSubscriberReadGrant(_ context.Context, tenantID, cameraID, principalID, bffSessionID string, req GatewayReadGrantRequest) (GatewayReadGrantResponse, error) {
	s.calls.Add(1)
	s.lastTenant = tenantID
	s.lastCamera = cameraID
	s.lastPrincipal = principalID
	s.lastSession = bffSessionID
	s.lastReq = req
	if s.onIssue != nil {
		s.onIssue()
	}
	if s.err != nil {
		return GatewayReadGrantResponse{}, s.err
	}
	return s.resp, nil
}

func (s *stubGatewayReadGrantIssuer) RevokeGrant(_ context.Context, grantID string) error {
	s.revokedGrants = append(s.revokedGrants, grantID)
	return nil
}

func (s *stubGatewayReadGrantIssuer) RevokeByBFFSession(_ context.Context, bffSessionID string) error {
	s.revokedSessions = append(s.revokedSessions, bffSessionID)
	return nil
}

func (s *stubGatewayReadGrantIssuer) RevokeByPrincipalCamera(_ context.Context, _, _, cameraID string) error {
	s.revokedGrants = append(s.revokedGrants, "principal:"+cameraID)
	return nil
}

type toggleAuthPolicy struct {
	allowed atomic.Bool
}

func (p *toggleAuthPolicy) AllowsCamera(context.Context, identity.Principal, domain.CameraID) (bool, error) {
	return p.allowed.Load(), nil
}

func newFixtureJSONRequest(method, path, body, fixtureID string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if fixtureID != "" {
		req.Header.Set("X-Camera-Dev-Fixture", fixtureID)
	}
	return req
}

func TestSubscriberGatewayReadGrantAuthorization(t *testing.T) {
	camID := domain.CameraID("TM-CAM-0004")
	owner := identity.Principal{ID: "sub-owner", Subject: "sub-owner", Tenant: "tenant-a"}
	other := identity.Principal{ID: "sub-other", Subject: "sub-other", Tenant: "tenant-a"}
	crossTenant := identity.Principal{ID: "sub-owner", Subject: "sub-owner", Tenant: "tenant-b"}

	validBody := `{"gateway_id":"gw-dlink-1","child_id":"TM-CAM-0004","profile_id":"main","stream_id":"st-dlink-1","ttl_seconds":60}`
	mismatchBody := `{"gateway_id":"gw-dlink-1","child_id":"child-other","profile_id":"main","stream_id":"st-dlink-1","ttl_seconds":60}`
	expectedResp := GatewayReadGrantResponse{
		GrantID:   "grant-123",
		Token:     "tok-read-secret",
		Path:      "gw/gw-dlink-1/child/TM-CAM-0004/main",
		ExpiresAt: "2026-12-30T15:00:00Z",
	}

	policy, err := NewConfiguredAccessPolicy([]AccessGrant{{PrincipalID: owner.ID, TenantID: owner.Tenant, CameraID: camID}})
	if err != nil {
		t.Fatal(err)
	}
	issuer := &stubGatewayReadGrantIssuer{resp: expectedResp}
	apiHandler := NewHandlerWithAuthorization(nil, nil, nil, policy)
	apiHandler.SetGatewayReadGrantIssuer(issuer)

	h, err := identity.NewDevelopmentFixtureMiddleware(map[string]identity.Principal{
		"fix-owner": owner,
		"fix-other": other,
		"fix-cross": crossTenant,
	}, apiHandler)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Unauthenticated -> 401, issuer not called.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newFixtureJSONRequest(http.MethodPost, "/api/v1/cameras/"+string(camID)+"/gateway-read-grants", validBody, ""))
	if rec.Code != http.StatusUnauthorized || issuer.calls.Load() != 0 {
		t.Fatalf("unauthenticated: got status=%d calls=%d, want 401/0", rec.Code, issuer.calls.Load())
	}

	// 2. Unauthorized subscriber -> 403, issuer not called.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newFixtureJSONRequest(http.MethodPost, "/api/v1/cameras/"+string(camID)+"/gateway-read-grants", validBody, "fix-other"))
	if rec.Code != http.StatusForbidden || issuer.calls.Load() != 0 {
		t.Fatalf("unauthorized subscriber: got status=%d calls=%d, want 403/0", rec.Code, issuer.calls.Load())
	}

	// 3. Cross-tenant principal -> 403, issuer not called.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newFixtureJSONRequest(http.MethodPost, "/api/v1/cameras/"+string(camID)+"/gateway-read-grants", validBody, "fix-cross"))
	if rec.Code != http.StatusForbidden || issuer.calls.Load() != 0 {
		t.Fatalf("cross-tenant subscriber: got status=%d calls=%d, want 403/0", rec.Code, issuer.calls.Load())
	}

	// 4. Mismatched child_id != cameraId (R1) -> 403, issuer not called.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newFixtureJSONRequest(http.MethodPost, "/api/v1/cameras/"+string(camID)+"/gateway-read-grants", mismatchBody, "fix-owner"))
	if rec.Code != http.StatusForbidden || issuer.calls.Load() != 0 {
		t.Fatalf("mismatched child_id: got status=%d calls=%d, want 403/0", rec.Code, issuer.calls.Load())
	}

	// 5. Invalid body -> 400, issuer not called.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newFixtureJSONRequest(http.MethodPost, "/api/v1/cameras/"+string(camID)+"/gateway-read-grants", `{"gateway_id":"gw-dlink-1"}`, "fix-owner"))
	if rec.Code != http.StatusBadRequest || issuer.calls.Load() != 0 {
		t.Fatalf("invalid body: got status=%d calls=%d, want 400/0", rec.Code, issuer.calls.Load())
	}

	// 6. Authorized subscriber with matching camera/child and BFF session -> 201 Created, Cache-Control: no-store.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newFixtureJSONRequest(http.MethodPost, "/api/v1/cameras/"+string(camID)+"/gateway-read-grants", validBody, "fix-owner"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("authorized: got status=%d body=%s, want 201", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
	if issuer.lastTenant != owner.Tenant || issuer.lastCamera != string(camID) || issuer.lastPrincipal != owner.ID || issuer.lastSession == "" {
		t.Fatalf("unexpected issuer binding: tenant=%q camera=%q principal=%q session=%q", issuer.lastTenant, issuer.lastCamera, issuer.lastPrincipal, issuer.lastSession)
	}
	var got GatewayReadGrantResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got != expectedResp {
		t.Fatalf("unexpected response: got %+v want %+v", got, expectedResp)
	}
}

func TestSubscriberGatewayReadGrantRevokedDuringIssue(t *testing.T) {
	camID := domain.CameraID("TM-CAM-0004")
	owner := identity.Principal{ID: "sub-owner", Subject: "sub-owner", Tenant: "tenant-a"}
	toggle := &toggleAuthPolicy{}
	toggle.allowed.Store(true)

	issuer := &stubGatewayReadGrantIssuer{
		resp: GatewayReadGrantResponse{GrantID: "grant-x", Token: "must-not-leak", Path: "gw/g/child/TM-CAM-0004/main"},
		onIssue: func() {
			toggle.allowed.Store(false)
		},
	}
	apiHandler := NewHandlerWithAuthorization(nil, nil, nil, toggle)
	apiHandler.SetGatewayReadGrantIssuer(issuer)

	h, err := identity.NewDevelopmentFixtureMiddleware(map[string]identity.Principal{
		"fix-owner": owner,
	}, apiHandler)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newFixtureJSONRequest(
		http.MethodPost,
		"/api/v1/cameras/"+string(camID)+"/gateway-read-grants",
		`{"gateway_id":"gw-dlink-1","child_id":"TM-CAM-0004","profile_id":"main","stream_id":"st-dlink-1"}`,
		"fix-owner",
	))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("revoked during issue: got status=%d body=%s, want 403", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "must-not-leak") {
		t.Fatalf("bearer token leaked after revocation")
	}
	if len(issuer.revokedGrants) != 1 || issuer.revokedGrants[0] != "grant-x" {
		t.Fatalf("expected grant-x revoked, got %v", issuer.revokedGrants)
	}
}

func TestSubscriberGatewayReadGrantUnavailableWhenUnconfigured(t *testing.T) {
	camID := domain.CameraID("TM-CAM-0004")
	owner := identity.Principal{ID: "sub-owner", Subject: "sub-owner", Tenant: "tenant-a"}
	policy, err := NewConfiguredAccessPolicy([]AccessGrant{{PrincipalID: owner.ID, TenantID: owner.Tenant, CameraID: camID}})
	if err != nil {
		t.Fatal(err)
	}
	apiHandler := NewHandlerWithAuthorization(nil, nil, nil, policy)
	h, err := identity.NewDevelopmentFixtureMiddleware(map[string]identity.Principal{
		"fix-owner": owner,
	}, apiHandler)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newFixtureJSONRequest(
		http.MethodPost,
		"/api/v1/cameras/"+string(camID)+"/gateway-read-grants",
		`{"gateway_id":"gw-dlink-1","child_id":"TM-CAM-0004","profile_id":"main","stream_id":"st-dlink-1"}`,
		"fix-owner",
	))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured issuer: got status=%d, want 503", rec.Code)
	}
}

func TestRevokeCameraAccessRevokesGatewayReadGrants(t *testing.T) {
	camID := domain.CameraID("TM-CAM-0004")
	owner := identity.Principal{ID: "sub-owner", Subject: "sub-owner", Tenant: "tenant-a"}
	policy, err := NewConfiguredAccessPolicy([]AccessGrant{{PrincipalID: owner.ID, TenantID: owner.Tenant, CameraID: camID}})
	if err != nil {
		t.Fatal(err)
	}
	issuer := &stubGatewayReadGrantIssuer{}
	apiHandler := NewHandlerWithAuthorization(nil, nil, nil, policy)
	apiHandler.SetGatewayReadGrantIssuer(issuer)

	if err := apiHandler.RevokeCameraAccess(context.Background(), owner.ID, owner.Tenant, camID); err != nil {
		t.Fatalf("RevokeCameraAccess: %v", err)
	}
	if len(issuer.revokedGrants) != 1 || issuer.revokedGrants[0] != "principal:"+string(camID) {
		t.Fatalf("expected gateway read grants revoked for %s, got %v", camID, issuer.revokedGrants)
	}
}
