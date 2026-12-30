package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSubscriberModeIsolatesPrivilegedRoutes(t *testing.T) {
	var gotPath, gotFixture string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotFixture = r.Header.Get("X-Camera-Dev-Fixture")
		if gotFixture == "denied" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"FORBIDDEN"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"grant_id": "g-1",
			"token":    "tok-sub",
			"path":     "gw/gw-dlink-1/child/TM-CAM-0004/main",
		})
	}))
	defer upstream.Close()

	subCfg := &viewerConfig{
		mode:           "subscriber",
		platformBFFURL: upstream.URL,
		devFixture:     "default-fixture",
		edgeURL:        "http://127.0.0.1:2",
		platformCLI:    upstream.Client(),
		edgeCLI:        upstream.Client(),
	}
	h := subCfg.handler()

	// Privileged operator routes MUST NOT be exposed on subscriber listener (R3).
	for _, path := range []string{"/api/streams/start", "/api/streams/stop", "/api/read-grants"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
		req.Host = "127.0.0.1:28091"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("subscriber mode exposed %s: got %d, want 404/405", path, rec.Code)
		}
	}

	// Authorized subscriber using default fixture.
	req := httptest.NewRequest(http.MethodPost, "/api/subscriber-read-grants", strings.NewReader(`{"camera_id":"TM-CAM-0004","gateway_id":"gw-dlink-1","child_id":"TM-CAM-0004","profile_id":"main","stream_id":"st-dlink-1","ttl_seconds":60}`))
	req.Host = "127.0.0.1:28091"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d body=%s", rec.Code, rec.Body.String())
	}
	if gotPath != "/api/v1/cameras/TM-CAM-0004/gateway-read-grants" || gotFixture != "default-fixture" {
		t.Fatalf("unexpected upstream request: path=%q fixture=%q", gotPath, gotFixture)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}

	// Unauthorized subscriber override -> 403 forwarded.
	req2 := httptest.NewRequest(http.MethodPost, "/api/subscriber-read-grants", strings.NewReader(`{"camera_id":"TM-CAM-0004","gateway_id":"gw-dlink-1","child_id":"TM-CAM-0004","profile_id":"main","stream_id":"st-dlink-1","subscriber_fixture":"denied"}`))
	req2.Host = "127.0.0.1:28091"
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec2.Code)
	}

	// GET /subscriber serves the login & playback page with no-store.
	subReq := httptest.NewRequest(http.MethodGet, "/subscriber", nil)
	subReq.Host = "127.0.0.1:28091"
	subRec := httptest.NewRecorder()
	h.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusOK || subRec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(subRec.Body.String(), "Subscriber Camera Portal") {
		t.Fatalf("unexpected /subscriber response: code=%d cc=%q", subRec.Code, subRec.Header().Get("Cache-Control"))
	}

	// Operator mode MUST NOT expose subscriber BFF routes (R3).
	var opUpstreamCalls int
	opUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		opUpstreamCalls++
		w.WriteHeader(http.StatusOK)
	}))
	defer opUpstream.Close()
	opCfg := &viewerConfig{
		mode:           "operator",
		platformURL:    opUpstream.URL,
		platformBFFURL: opUpstream.URL,
		adminToken:     "tok-admin",
		edgeURL:        "http://127.0.0.1:2",
		platformCLI:    opUpstream.Client(),
	}
	opH := opCfg.handler()
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/subscriber", ""},
		{http.MethodPost, "/api/subscriber-read-grants", `{"camera_id":"child-dlink-1","gateway_id":"gw-dlink-1","child_id":"child-dlink-1","profile_id":"main","stream_id":"st-dlink-1"}`},
		{http.MethodGet, "/api/v1/auth/session", ""},
	} {
		reqOp := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		reqOp.Host = "127.0.0.1:28090"
		if tc.body != "" {
			reqOp.Header.Set("Content-Type", "application/json")
		}
		recOp := httptest.NewRecorder()
		opH.ServeHTTP(recOp, reqOp)
		if recOp.Code != http.StatusNotFound && recOp.Code != http.StatusMethodNotAllowed {
			t.Fatalf("operator mode exposed %s %s: got %d, want 404/405", tc.method, tc.path, recOp.Code)
		}
	}
	if opUpstreamCalls != 0 {
		t.Fatalf("operator mode forwarded %d request(s) to upstream for subscriber routes", opUpstreamCalls)
	}
}

func TestProxyBFFAuthForwardsCookiesCSRFAndOrigin(t *testing.T) {
	var gotCookie, gotCSRF, gotOrigin, gotReferer, gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotCookie = r.Header.Get("Cookie")
		gotCSRF = r.Header.Get("X-CSRF-Token")
		gotOrigin = r.Header.Get("Origin")
		gotReferer = r.Header.Get("Referer")
		w.Header().Add("Set-Cookie", "bff_sess=abc; HttpOnly; SameSite=Lax")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"csrf_token":"csrf-1"}`))
	}))
	defer upstream.Close()

	cfg := &viewerConfig{
		mode:           "subscriber",
		platformBFFURL: upstream.URL,
		edgeURL:        "http://127.0.0.1:2",
		platformCLI:    upstream.Client(),
		edgeCLI:        upstream.Client(),
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
	req.Host = "127.0.0.1:28091"
	req.Header.Set("Cookie", "authentik_session=secret; __Host-camera-session=cam-1; other=drop")
	req.Header.Set("X-CSRF-Token", "csrf-old")
	req.Header.Set("Origin", "http://127.0.0.1:28091")
	req.Header.Set("Referer", "http://127.0.0.1:28091/subscriber")
	rec := httptest.NewRecorder()
	cfg.handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if gotPath != "/api/v1/auth/session" || gotCookie != "__Host-camera-session=cam-1" || gotCSRF != "csrf-old" || gotOrigin == "" || gotReferer == "" {
		t.Fatalf("unexpected forwarded headers: path=%q cookie=%q csrf=%q origin=%q referer=%q", gotPath, gotCookie, gotCSRF, gotOrigin, gotReferer)
	}
	if len(rec.Header().Values("Set-Cookie")) != 1 {
		t.Fatalf("expected Set-Cookie forwarded, got %v", rec.Header().Values("Set-Cookie"))
	}

	// Non-BFF WHEP upstream MUST invoke upstream, return 200, and suppress Set-Cookie (R4).
	gotPath = ""
	whepReq := httptest.NewRequest(http.MethodPost, "/api/whep/gw-dlink-1/child-dlink-1/main", strings.NewReader("v=0\r\n"))
	whepReq.Host = "127.0.0.1:28091"
	whepReq.Header.Set("Content-Type", "application/sdp")
	whepReq.Header.Set("Authorization", "Bearer tok-sub")
	whepCfg := &viewerConfig{
		mode:        "subscriber",
		edgeURL:     upstream.URL,
		edgeCLI:     upstream.Client(),
		platformCLI: upstream.Client(),
	}
	whepRec := httptest.NewRecorder()
	whepCfg.handler().ServeHTTP(whepRec, whepReq)
	if whepRec.Code != http.StatusOK || gotPath != "/gw/gw-dlink-1/child/child-dlink-1/main/whep" || !strings.Contains(whepRec.Body.String(), "csrf-1") {
		t.Fatalf("unexpected WHEP proxy result: code=%d path=%q body=%q", whepRec.Code, gotPath, whepRec.Body.String())
	}
	if len(whepRec.Header().Values("Set-Cookie")) != 0 {
		t.Fatalf("expected WHEP Set-Cookie suppressed, got %v", whepRec.Header().Values("Set-Cookie"))
	}

	// validatePlatformBFFURL rejects non-loopback HTTP (R1).
	if err := validatePlatformBFFURL("http://remote.example.com:28080"); err == nil {
		t.Fatalf("expected non-loopback HTTP BFF URL rejected")
	}
	if err := validatePlatformBFFURL("http://127.0.0.1:28080"); err != nil {
		t.Fatalf("expected loopback HTTP BFF URL accepted, got %v", err)
	}
	if err := validatePlatformBFFURL("https://remote.example.com"); err != nil {
		t.Fatalf("expected remote HTTPS BFF URL accepted, got %v", err)
	}
}
