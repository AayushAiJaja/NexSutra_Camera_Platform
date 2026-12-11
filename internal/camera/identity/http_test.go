package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type fakeProvider struct {
	state, nonce, challenge string
	identity                VerifiedIdentity
	exchangeErr             error
	verifier                string
	endSessionCalls         int
}

func (p *fakeProvider) AuthorizationURL(state, nonce, challenge string) (string, error) {
	p.state, p.nonce, p.challenge = state, nonce, challenge
	return "https://idp.example.invalid/authorize?state=" + url.QueryEscape(state) + "&nonce=" + url.QueryEscape(nonce) + "&code_challenge=" + url.QueryEscape(challenge), nil
}
func (p *fakeProvider) Exchange(_ context.Context, code, verifier, nonce string) (VerifiedIdentity, error) {
	p.verifier = verifier
	if code == "" || nonce != p.nonce {
		return VerifiedIdentity{}, context.Canceled
	}
	return p.identity, p.exchangeErr
}
func (p *fakeProvider) EndSessionURL(_, _ string) (string, error) {
	p.endSessionCalls++
	return "https://idp.example.invalid/logout", nil
}

func testConfig() Config {
	return Config{Profile: ProfileSecure, Issuer: "https://idp.example.invalid", ClientID: "synthetic-client", ClientSecret: "synthetic-secret", RedirectURI: "https://camera.example.invalid/oidc/callback", PublicOrigin: "https://camera.example.invalid", Mappings: []PrincipalMapping{{Issuer: "https://idp.example.invalid", Subject: "subject-1", Principal: "principal-1", Tenant: "tenant-1", CameraIDs: []string{"TM-CAM-0005"}}}}
}
func request(handler http.Handler, method, path, origin string, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func TestSecureLoginSessionAndLocalLogout(t *testing.T) {
	p := &fakeProvider{identity: VerifiedIdentity{Issuer: "https://idp.example.invalid", Subject: "subject-1"}}
	h, err := NewHandler(testConfig(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	begin := request(h, "POST", "/api/v1/auth/sessions", "https://camera.example.invalid", `{"return_uri":"https://camera.example.invalid/cameras"}`)
	if begin.Code != 201 {
		t.Fatalf("begin returned %d %s", begin.Code, begin.Body.String())
	}
	flowCookie := cookie(t, begin, flowCookie)
	if !flowCookie.Secure || !flowCookie.HttpOnly || flowCookie.SameSite != http.SameSiteLaxMode || flowCookie.Domain != "" {
		t.Fatalf("flow cookie attributes: %#v", flowCookie)
	}
	if len(p.challenge) != 43 || p.state == "" || p.nonce == "" {
		t.Fatal("flow did not create server-bound state, nonce, and S256 challenge")
	}
	var created map[string]any
	if json.Unmarshal(begin.Body.Bytes(), &created) != nil {
		t.Fatal("invalid begin response")
	}
	flowID, _ := created["flow_id"].(string)
	complete := request(h, "POST", "/api/v1/auth/sessions/"+flowID+"/complete", "https://camera.example.invalid", `{"authorization_code":"synthetic-code","state":"`+p.state+`"}`, flowCookie)
	if complete.Code != 204 {
		t.Fatalf("complete returned %d %s", complete.Code, complete.Body.String())
	}
	authCookie := cookie(t, complete, sessionCookie)
	if !authCookie.Secure || !authCookie.HttpOnly || authCookie.SameSite != http.SameSiteLaxMode || authCookie.Domain != "" || len(authCookie.Value) < 40 {
		t.Fatalf("session cookie attributes/opacity: %#v", authCookie)
	}
	current := request(h, "GET", "/api/v1/auth/session", "https://camera.example.invalid", "", authCookie)
	if current.Code != 200 || !strings.Contains(current.Body.String(), `"tenant_id":"tenant-1"`) {
		t.Fatalf("session result %d %s", current.Code, current.Body.String())
	}
	noOrigin := httptest.NewRequest("GET", "/api/v1/auth/session", nil)
	noOrigin.Header.Set("Referer", "https://camera.example.invalid/dashboard")
	noOrigin.AddCookie(authCookie)
	noOriginResponse := httptest.NewRecorder()
	h.ServeHTTP(noOriginResponse, noOrigin)
	if noOriginResponse.Code != 200 {
		t.Fatalf("same-origin Referer fallback returned %d", noOriginResponse.Code)
	}
	for _, referer := range []string{"", "https://attacker.example.invalid/dashboard"} {
		denied := httptest.NewRequest("GET", "/api/v1/auth/session", nil)
		if referer != "" {
			denied.Header.Set("Referer", referer)
		}
		denied.AddCookie(authCookie)
		deniedResponse := httptest.NewRecorder()
		h.ServeHTTP(deniedResponse, denied)
		if deniedResponse.Code != 403 {
			t.Errorf("missing/cross-origin Referer %q returned %d", referer, deniedResponse.Code)
		}
	}
	var sessionResponse struct {
		CSRFToken string `json:"csrf_token"`
	}
	if json.Unmarshal(current.Body.Bytes(), &sessionResponse) != nil || sessionResponse.CSRFToken == "" {
		t.Fatal("missing session CSRF token")
	}
	logoutReq := httptest.NewRequest("POST", "/api/v1/auth/logout", nil)
	logoutReq.Header.Set("Origin", "https://camera.example.invalid")
	logoutReq.Header.Set("X-CSRF-Token", sessionResponse.CSRFToken)
	logoutReq.AddCookie(authCookie)
	logout := httptest.NewRecorder()
	h.ServeHTTP(logout, logoutReq)
	if logout.Code != http.StatusNoContent || logout.Body.Len() != 0 || strings.Contains(logout.Body.String(), "logout_url") {
		t.Fatalf("logout returned %d %s", logout.Code, logout.Body.String())
	}
	if p.endSessionCalls != 0 {
		t.Fatalf("application logout invoked provider logout %d times", p.endSessionCalls)
	}
	clearedCookie := cookie(t, logout, sessionCookie)
	if clearedCookie.Value != "" || clearedCookie.MaxAge >= 0 || !clearedCookie.Secure || !clearedCookie.HttpOnly || clearedCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("logout did not securely clear the session cookie: %#v", clearedCookie)
	}
	again := request(h, "GET", "/api/v1/auth/session", "https://camera.example.invalid", "", authCookie)
	if again.Code != 401 {
		t.Fatalf("logout did not invalidate session: %d", again.Code)
	}
	for _, route := range []struct{ method, path string }{{"GET", "/api/v1/cameras"}, {"GET", "/api/v1/cameras/TM-CAM-0004"}, {"GET", "/api/v1/demo-subscribers/TM-SUB-0003/cameras"}, {"POST", "/api/v1/cameras/TM-CAM-0004/media-sessions"}, {"GET", "/api/v1/media-sessions/synthetic-session"}, {"GET", "/api/v1/demo-subscribers/TM-SUB-0003/cameras/TM-CAM-0004/runtime"}, {"POST", "/api/v1/demo-subscribers/TM-SUB-0003/cameras/TM-CAM-0004/commands"}} {
		if got := request(h, route.method, route.path, "https://camera.example.invalid", "{}", authCookie); got.Code != 404 {
			t.Errorf("secure mode exposed %s %s: %d", route.method, route.path, got.Code)
		}
	}
	if strings.Contains(complete.Body.String(), "access_token") || strings.Contains(complete.Body.String(), "refresh_token") {
		t.Fatal("token values were returned to browser")
	}
}

func TestVerifiedSessionProtectsAPIAndLogoutRevokesAccess(t *testing.T) {
	p := &fakeProvider{identity: VerifiedIdentity{Issuer: "https://idp.example.invalid", Subject: "subject-1"}}
	mediaRevocations := 0
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := PrincipalFromContext(r.Context())
		if !ok {
			t.Error("protected API received no verified principal")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"principal_id": principal.ID, "tenant_id": principal.Tenant})
	})
	h, err := NewHandlerWithAPIAndLogout(testConfig(), p, nil, api, func(_ context.Context, principal Principal) error {
		mediaRevocations++
		if principal.ID != "principal-1" || principal.Tenant != "tenant-1" {
			t.Errorf("logout revoked media for unexpected principal: %+v", principal)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	unauth := request(h, http.MethodGet, "/api/v1/cameras", "https://camera.example.invalid", "")
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated API returned %d", unauth.Code)
	}
	forgedFixture := httptest.NewRequest(http.MethodGet, "/api/v1/cameras", nil)
	forgedFixture.Header.Set("X-Camera-Dev-Fixture", "principal-1")
	forgedFixtureRecorder := httptest.NewRecorder()
	h.ServeHTTP(forgedFixtureRecorder, forgedFixture)
	if forgedFixtureRecorder.Code != http.StatusUnauthorized {
		t.Fatalf("development fixture bypassed secure API: %d", forgedFixtureRecorder.Code)
	}
	begin := request(h, http.MethodPost, "/api/v1/auth/sessions", "https://camera.example.invalid", `{"return_uri":"https://camera.example.invalid/cameras"}`)
	var beginBody map[string]any
	if json.Unmarshal(begin.Body.Bytes(), &beginBody) != nil {
		t.Fatal("invalid auth begin response")
	}
	flowID := beginBody["flow_id"].(string)
	complete := request(h, http.MethodPost, "/api/v1/auth/sessions/"+flowID+"/complete", "https://camera.example.invalid", `{"authorization_code":"synthetic-code","state":"`+p.state+`"}`, cookie(t, begin, flowCookie))
	if complete.Code != http.StatusNoContent {
		t.Fatalf("login returned %d: %s", complete.Code, complete.Body.String())
	}
	authCookie := cookie(t, complete, sessionCookie)
	accepted := request(h, http.MethodGet, "/api/v1/cameras", "https://camera.example.invalid", "", authCookie)
	if accepted.Code != http.StatusOK || !strings.Contains(accepted.Body.String(), `"principal_id":"principal-1"`) || !strings.Contains(accepted.Body.String(), `"tenant_id":"tenant-1"`) {
		t.Fatalf("valid session was not accepted with mapped identity: %d %s", accepted.Code, accepted.Body.String())
	}
	current := request(h, http.MethodGet, "/api/v1/auth/session", "https://camera.example.invalid", "", authCookie)
	var currentBody struct {
		CSRF string `json:"csrf_token"`
	}
	if current.Code != http.StatusOK || json.Unmarshal(current.Body.Bytes(), &currentBody) != nil || currentBody.CSRF == "" {
		t.Fatal("could not obtain session CSRF token")
	}
	logoutRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logoutRequest.Header.Set("Origin", "https://camera.example.invalid")
	logoutRequest.Header.Set("X-CSRF-Token", currentBody.CSRF)
	logoutRequest.AddCookie(authCookie)
	logoutRecorder := httptest.NewRecorder()
	h.ServeHTTP(logoutRecorder, logoutRequest)
	logout := logoutRecorder
	if logout.Code != http.StatusNoContent || logout.Body.Len() != 0 || strings.Contains(logout.Body.String(), "logout_url") {
		t.Fatalf("logout returned non-local response %d %s", logout.Code, logout.Body.String())
	}
	if p.endSessionCalls != 0 {
		t.Fatalf("application logout invoked provider logout %d times", p.endSessionCalls)
	}
	if mediaRevocations != 1 {
		t.Fatalf("logout did not revoke subscriber media grants: calls=%d", mediaRevocations)
	}
	after := request(h, http.MethodGet, "/api/v1/cameras", "https://camera.example.invalid", "", authCookie)
	if after.Code != http.StatusUnauthorized {
		t.Fatalf("logout did not revoke API access: %d", after.Code)
	}
}

func TestExpiredServerSessionAndUnconfiguredDevelopmentFixtureAreRejected(t *testing.T) {
	p := &fakeProvider{identity: VerifiedIdentity{Issuer: "https://idp.example.invalid", Subject: "subject-1"}}
	store := newMemoryStore()
	now := time.Now().UTC()
	if err := store.Create(context.Background(), "expired-session", Session{Principal: Principal{ID: "principal-1", Tenant: "tenant-1"}, CSRF: "csrf", Created: now.Add(-idleLifetime), LastSeen: now.Add(-idleLifetime)}); err != nil {
		t.Fatal(err)
	}
	h, err := NewHandlerWithAPI(testConfig(), p, store, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	if err != nil {
		t.Fatal(err)
	}
	expired := request(h, http.MethodGet, "/api/v1/cameras", "https://camera.example.invalid", "", &http.Cookie{Name: sessionCookie, Value: "expired-session"})
	if expired.Code != http.StatusUnauthorized {
		t.Fatalf("expired session returned %d", expired.Code)
	}
	fixtureHandler, err := NewDevelopmentFixtureMiddleware(map[string]Principal{"fixture-a": {ID: "fixture-a", Tenant: "dev-tenant", Subject: "fixture-a"}}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := PrincipalFromContext(r.Context()); !ok {
			t.Error("fixture principal was not injected")
		}
		w.WriteHeader(http.StatusOK)
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []string{"", "unconfigured"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/cameras", nil)
		if fixture != "" {
			req.Header.Set("X-Camera-Dev-Fixture", fixture)
		}
		rec := httptest.NewRecorder()
		fixtureHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("unconfigured fixture %q returned %d", fixture, rec.Code)
		}
	}
	legacyPath := httptest.NewRequest(http.MethodGet, "/api/v1/demo-subscribers/fixture-a/cameras", nil)
	legacyPathRecorder := httptest.NewRecorder()
	fixtureHandler.ServeHTTP(legacyPathRecorder, legacyPath)
	if legacyPathRecorder.Code != http.StatusOK {
		t.Fatalf("configured legacy demo path did not select its dev fixture: %d", legacyPathRecorder.Code)
	}
	legacyBody := httptest.NewRequest(http.MethodPost, "/api/v1/cameras/cam/media-sessions", strings.NewReader(`{"demo_subscriber_id":"fixture-a"}`))
	legacyBodyRecorder := httptest.NewRecorder()
	fixtureHandler.ServeHTTP(legacyBodyRecorder, legacyBody)
	if legacyBodyRecorder.Code != http.StatusOK {
		t.Fatalf("configured legacy media body did not select its dev fixture: %d", legacyBodyRecorder.Code)
	}
}

func TestLoopbackHTTPLoginKeepsSecureCookiesAndExactOrigin(t *testing.T) {
	cfg := testConfig()
	cfg.Issuer = "http://localhost:9000/application/o/camera/"
	cfg.PublicOrigin = "http://localhost:8080"
	cfg.RedirectURI = cfg.PublicOrigin + "/oidc/callback"
	cfg.Mappings[0].Issuer = cfg.Issuer
	p := &fakeProvider{identity: VerifiedIdentity{Issuer: cfg.Issuer, Subject: "subject-1"}}
	h, err := NewHandler(cfg, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	wrongOrigin := request(h, "POST", "/api/v1/auth/sessions", "http://localhost.attacker.test:8080", `{"return_uri":"http://localhost:8080/cameras"}`)
	if wrongOrigin.Code != http.StatusForbidden {
		t.Fatalf("wrong loopback origin returned %d", wrongOrigin.Code)
	}
	begin := request(h, "POST", "/api/v1/auth/sessions", cfg.PublicOrigin, `{"return_uri":"http://localhost:8080/cameras"}`)
	if begin.Code != http.StatusCreated {
		t.Fatalf("loopback login returned %d %s", begin.Code, begin.Body.String())
	}
	flow := cookie(t, begin, flowCookie)
	if !flow.Secure || !flow.HttpOnly || flow.Domain != "" {
		t.Fatalf("loopback flow cookie lost secure host-only attributes: %#v", flow)
	}
}

func TestSecureLoginRejectsOriginStateMappingReplayAndCSRF(t *testing.T) {
	p := &fakeProvider{identity: VerifiedIdentity{Issuer: "https://idp.example.invalid", Subject: "unmapped"}}
	h, _ := NewHandler(testConfig(), p, nil)
	badOrigin := request(h, "POST", "/api/v1/auth/sessions", "https://attacker.example.invalid", `{"return_uri":"https://camera.example.invalid/"}`)
	if badOrigin.Code != 403 {
		t.Fatalf("wrong origin returned %d", badOrigin.Code)
	}
	badReturn := request(h, "POST", "/api/v1/auth/sessions", "https://camera.example.invalid", `{"return_uri":"https://attacker.example.invalid/"}`)
	if badReturn.Code != 400 {
		t.Fatalf("arbitrary return URI returned %d", badReturn.Code)
	}
	begin := request(h, "POST", "/api/v1/auth/sessions", "https://camera.example.invalid", `{"return_uri":"https://camera.example.invalid/"}`)
	fc := cookie(t, begin, flowCookie)
	var b map[string]any
	_ = json.Unmarshal(begin.Body.Bytes(), &b)
	id := b["flow_id"].(string)
	wrongState := request(h, "POST", "/api/v1/auth/sessions/"+id+"/complete", "https://camera.example.invalid", `{"authorization_code":"code","state":"wrong"}`, fc)
	if wrongState.Code != 401 {
		t.Fatalf("bad state returned %d", wrongState.Code)
	}
	replay := request(h, "POST", "/api/v1/auth/sessions/"+id+"/complete", "https://camera.example.invalid", `{"authorization_code":"code","state":"`+p.state+`"}`, fc)
	if replay.Code != 409 {
		t.Fatalf("consumed flow replay returned %d", replay.Code)
	}
	begin = request(h, "POST", "/api/v1/auth/sessions", "https://camera.example.invalid", `{"return_uri":"https://camera.example.invalid/"}`)
	fc = cookie(t, begin, flowCookie)
	_ = json.Unmarshal(begin.Body.Bytes(), &b)
	id = b["flow_id"].(string)
	complete := request(h, "POST", "/api/v1/auth/sessions/"+id+"/complete", "https://camera.example.invalid", `{"authorization_code":"code","state":"`+p.state+`"}`, fc)
	if complete.Code != 401 || complete.Result().Cookies() != nil && len(complete.Result().Cookies()) > 1 {
		t.Fatalf("unmapped subject got session: %d", complete.Code)
	}
	if len(p.verifier) < 43 {
		t.Fatal("PKCE verifier was not server held and exchanged")
	}
	store := newMemoryStore()
	sid := "session-id"
	now := time.Now()
	_ = store.Create(context.Background(), sid, Session{Principal: Principal{ID: "p", Tenant: "t"}, CSRF: "csrf", Created: now, LastSeen: now})
	s, ok, err := store.Get(context.Background(), sid, now.Add(idleLifetime))
	if err != nil || ok || s.Principal.ID != "" {
		t.Fatalf("idle-expired session remained valid: %#v %v %v", s, ok, err)
	}
	absoluteStore := newMemoryStore()
	absoluteID := "absolute-session"
	_ = absoluteStore.Create(context.Background(), absoluteID, Session{Principal: Principal{ID: "p", Tenant: "t"}, CSRF: "csrf", Created: now, LastSeen: now})
	if _, ok, err := absoluteStore.Get(context.Background(), absoluteID, now.Add(absoluteLifetime)); err != nil || ok {
		t.Fatalf("absolute-expired session remained valid: %v %v", ok, err)
	}
}

func TestOIDCCallbackExchangesCodeServerSideAndUsesBoundReturnURI(t *testing.T) {
	p := &fakeProvider{identity: VerifiedIdentity{Issuer: "https://idp.example.invalid", Subject: "subject-1"}}
	h, err := NewHandler(testConfig(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	begin := request(h, "POST", "/api/v1/auth/sessions", "https://camera.example.invalid", `{"return_uri":"https://camera.example.invalid/cameras"}`)
	var body map[string]any
	if json.Unmarshal(begin.Body.Bytes(), &body) != nil {
		t.Fatal("invalid begin response")
	}
	fc := cookie(t, begin, flowCookie)
	callback := request(h, "GET", "/oidc/callback?code=synthetic-code&state="+url.QueryEscape(p.state), "", "", fc)
	if callback.Code != http.StatusSeeOther || callback.Header().Get("Location") != "https://camera.example.invalid/cameras" {
		t.Fatalf("callback did not redirect to bound URI: %d %s", callback.Code, callback.Header().Get("Location"))
	}
	if callback.Header().Get("Cache-Control") != "no-store" || callback.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("callback did not protect one-use code from caching and Referer leakage")
	}
	if len(p.verifier) < 43 {
		t.Fatal("callback did not perform server-side PKCE exchange")
	}
	_ = cookie(t, callback, sessionCookie)
	begin = request(h, "POST", "/api/v1/auth/sessions", "https://camera.example.invalid", `{"return_uri":"https://camera.example.invalid/cameras"}`)
	fc = cookie(t, begin, flowCookie)
	denied := request(h, "GET", "/oidc/callback?error=access_denied&state="+url.QueryEscape(p.state), "", "", fc)
	if denied.Code != http.StatusUnauthorized || denied.Header().Get("Cache-Control") != "no-store" || denied.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("callback failure was not protected: %d", denied.Code)
	}
}

type unavailableStore struct{}

func (unavailableStore) Create(context.Context, string, Session) error {
	return errors.New("store unavailable")
}
func (unavailableStore) Get(context.Context, string, time.Time) (Session, bool, error) {
	return Session{}, false, errors.New("store unavailable")
}
func (unavailableStore) Delete(context.Context, string) error { return errors.New("store unavailable") }

func TestSessionStoreUncertaintyFailsClosed(t *testing.T) {
	h, err := NewHandler(testConfig(), &fakeProvider{}, unavailableStore{})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/v1/auth/session", nil)
	r.Header.Set("Origin", "https://camera.example.invalid")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "opaque-session"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 503 || strings.Contains(w.Body.String(), "principal") {
		t.Fatalf("session store uncertainty did not fail closed: %d %s", w.Code, w.Body.String())
	}
}

func TestLogoutRejectsWrongOriginAndCSRF(t *testing.T) {
	p := &fakeProvider{identity: VerifiedIdentity{Issuer: "https://idp.example.invalid", Subject: "subject-1"}}
	store := newMemoryStore()
	now := time.Now()
	if err := store.Create(context.Background(), "opaque-session", Session{Principal: Principal{ID: "principal-1", Tenant: "tenant-1"}, CSRF: "expected-csrf", IDToken: "synthetic-id-token", Created: now, LastSeen: now}); err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(testConfig(), p, store)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ origin, csrf string }{{"https://attacker.example.invalid", "expected-csrf"}, {"https://camera.example.invalid", "wrong-csrf"}} {
		r := httptest.NewRequest("POST", "/api/v1/auth/logout", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-CSRF-Token", tc.csrf)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "opaque-session"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("bad origin/CSRF returned %d", w.Code)
		}
	}
	if _, ok, err := store.Get(context.Background(), "opaque-session", time.Now()); err != nil || !ok {
		t.Fatal("rejected logout invalidated session")
	}
}

type deleteFailStore struct{ *memoryStore }

func (deleteFailStore) Delete(context.Context, string) error { return errors.New("delete unavailable") }

func TestLogoutFailuresDoNotReportSuccess(t *testing.T) {
	newSession := func(t *testing.T, store SessionStore) *http.Cookie {
		t.Helper()
		now := time.Now()
		if err := store.Create(context.Background(), "opaque-session", Session{Principal: Principal{ID: "principal-1", Tenant: "tenant-1"}, CSRF: "csrf-value", IDToken: "synthetic-id-token", Created: now, LastSeen: now}); err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: sessionCookie, Value: "opaque-session"}
	}
	logoutRequest := func(handler http.Handler, sessionCookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		r.Header.Set("Origin", "https://camera.example.invalid")
		r.Header.Set("X-CSRF-Token", "csrf-value")
		r.AddCookie(sessionCookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	t.Run("session deletion failure", func(t *testing.T) {
		p := &fakeProvider{}
		store := deleteFailStore{memoryStore: newMemoryStore()}
		requestCookie := newSession(t, store)
		h, err := NewHandler(testConfig(), p, store)
		if err != nil {
			t.Fatal(err)
		}
		response := logoutRequest(h, requestCookie)
		if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "logout_url") {
			t.Fatalf("failed deletion was reported as success: %d %s", response.Code, response.Body.String())
		}
		if got := response.Result().Cookies(); len(got) != 0 {
			t.Fatalf("cookie was cleared despite uncertain session deletion: %#v", got)
		}
		if p.endSessionCalls != 0 {
			t.Fatalf("logout invoked provider logout %d times", p.endSessionCalls)
		}
	})

	t.Run("media revocation failure", func(t *testing.T) {
		p := &fakeProvider{}
		store := newMemoryStore()
		requestCookie := newSession(t, store)
		h, err := NewHandlerWithAPIAndLogout(testConfig(), p, store, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), func(context.Context, Principal) error {
			return errors.New("media revocation unavailable")
		})
		if err != nil {
			t.Fatal(err)
		}
		response := logoutRequest(h, requestCookie)
		if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "MEDIA_TERMINATION_PENDING") || strings.Contains(response.Body.String(), "logout_url") {
			t.Fatalf("failed media revocation was reported as success: %d %s", response.Code, response.Body.String())
		}
		clearedCookie := cookie(t, response, sessionCookie)
		if clearedCookie.Value != "" || clearedCookie.MaxAge >= 0 {
			t.Fatalf("session cookie was not cleared after local invalidation: %#v", clearedCookie)
		}
		if _, ok, err := store.Get(context.Background(), requestCookie.Value, time.Now()); err != nil || ok {
			t.Fatalf("BFF session remains valid after logout: ok=%v err=%v", ok, err)
		}
		if p.endSessionCalls != 0 {
			t.Fatalf("logout invoked provider logout %d times", p.endSessionCalls)
		}
	})
}

func cookie(t *testing.T, w *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("cookie %q missing", name)
	return nil
}
