package identity

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	flowCookie       = "__Host-camera-flow"
	sessionCookie    = "__Host-camera-session"
	absoluteLifetime = 8 * time.Hour
	idleLifetime     = 30 * time.Minute
	flowLifetime     = 5 * time.Minute
	maxPendingFlows  = 1024
	maxSessions      = 16384
)

const (
	SessionAbsoluteLifetime = absoluteLifetime
	SessionIdleLifetime     = idleLifetime
)

type Principal struct {
	ID        string   `json:"principal_id"`
	Tenant    string   `json:"tenant_id"`
	Subject   string   `json:"subject"`
	CameraIDs []string `json:"camera_ids"`
}
type Session struct {
	Principal Principal
	CSRF      string
	IDToken   string
	Created   time.Time
	LastSeen  time.Time
}

type principalContextKey struct{}
type sessionContextKey struct{}

// PrincipalFromContext returns the principal authenticated by the server-side
// session middleware. Callers must not construct authorization identity from
// request parameters.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalContextKey{}).(Principal)
	return p, ok && p.ID != "" && p.Tenant != ""
}

// SessionIDFromContext returns the opaque BFF session ID authenticated by the
// session middleware. It is an internal binding value and must never be sent
// to browsers or logged.
func SessionIDFromContext(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(sessionContextKey{}).(string)
	return id, ok && id != ""
}

func withSession(r *http.Request, principal Principal, sessionID string) *http.Request {
	ctx := context.WithValue(r.Context(), principalContextKey{}, principal)
	return r.WithContext(context.WithValue(ctx, sessionContextKey{}, sessionID))
}

type flow struct {
	State, Nonce, Verifier, ReturnURI string
	Expires                           time.Time
}

// SessionStore is server-side storage for opaque credentials. Implementations
// must return errors for uncertain reads/writes; the handler fails closed.
type SessionStore interface {
	Create(context.Context, string, Session) error
	Get(context.Context, string, time.Time) (Session, bool, error)
	Delete(context.Context, string) error
}

type memoryStore struct {
	mu       sync.Mutex
	sessions map[string]Session
}

func newMemoryStore() *memoryStore { return &memoryStore{sessions: map[string]Session{}} }
func (s *memoryStore) Create(_ context.Context, id string, v Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for key, existing := range s.sessions {
		if now.Sub(existing.LastSeen) >= idleLifetime || now.Sub(existing.Created) >= absoluteLifetime {
			delete(s.sessions, key)
		}
	}
	if _, exists := s.sessions[id]; exists {
		return errors.New("session identifier collision")
	}
	if len(s.sessions) >= maxSessions {
		return errors.New("session store capacity reached")
	}
	s.sessions[id] = v
	return nil
}
func (s *memoryStore) Get(_ context.Context, id string, now time.Time) (Session, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.sessions[id]
	if !ok {
		return Session{}, false, nil
	}
	if now.Sub(v.LastSeen) >= idleLifetime || now.Sub(v.Created) >= absoluteLifetime {
		delete(s.sessions, id)
		return Session{}, false, nil
	}
	v.LastSeen = now
	s.sessions[id] = v
	return v, true, nil
}
func (s *memoryStore) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, id)
	return nil
}

type Handler struct {
	cfg           Config
	provider      Provider
	store         SessionStore
	revokeMedia   func(context.Context, Principal, string) error
	revokeSession func(context.Context, string) error
	flows         map[string]flow
	mu            sync.Mutex
	now           func() time.Time
	guards        sessionGuardSet
}

type sessionGuard struct {
	mu   sync.RWMutex
	refs int
}

type sessionGuardSet struct {
	mu     sync.Mutex
	guards map[[32]byte]*sessionGuard
}

func (s *sessionGuardSet) acquire(id string, write bool) func() {
	key := sha256.Sum256([]byte(id))
	s.mu.Lock()
	if s.guards == nil {
		s.guards = make(map[[32]byte]*sessionGuard)
	}
	g := s.guards[key]
	if g == nil {
		g = &sessionGuard{}
		s.guards[key] = g
	}
	g.refs++
	s.mu.Unlock()
	if write {
		g.mu.Lock()
	} else {
		g.mu.RLock()
	}
	return func() {
		if write {
			g.mu.Unlock()
		} else {
			g.mu.RUnlock()
		}
		s.mu.Lock()
		g.refs--
		if g.refs == 0 {
			delete(s.guards, key)
		}
		s.mu.Unlock()
	}
}

func NewHandler(cfg Config, provider Provider, store SessionStore) (http.Handler, error) {
	return newHandler(cfg, provider, store, nil)
}

// NewHandlerWithAPI serves the OIDC endpoints alongside an API protected by
// the same server-side session. Health checks remain available anonymously.
func NewHandlerWithAPI(cfg Config, provider Provider, store SessionStore, api http.Handler) (http.Handler, error) {
	return NewHandlerWithAPIAndLogout(cfg, provider, store, api, nil)
}

// NewHandlerWithAPIAndLogout couples local BFF logout to revocation of the
// caller's active media grants. The session is deleted first; revocation
// failures are surfaced after local logout remains effective.
func NewHandlerWithAPIAndLogout(cfg Config, provider Provider, store SessionStore, api http.Handler, revokeMedia func(context.Context, Principal) error) (http.Handler, error) {
	if api == nil {
		return nil, errors.New("protected camera API is required")
	}
	var bound func(context.Context, Principal, string) error
	if revokeMedia != nil {
		bound = func(ctx context.Context, principal Principal, _ string) error { return revokeMedia(ctx, principal) }
	}
	return newHandlerWithRevocation(cfg, provider, store, api, bound, nil)
}

// NewHandlerWithSessionLogout binds media lifecycle revocation to the exact
// BFF session. The callback runs under an exclusive session guard, so logout
// cannot race with protected media creation or renewal.
func NewHandlerWithSessionLogout(cfg Config, provider Provider, store SessionStore, api http.Handler, revokeMedia func(context.Context, Principal, string) error) (http.Handler, error) {
	if api == nil {
		return nil, errors.New("protected camera API is required")
	}
	var revokeSession func(context.Context, string) error
	if revokeMedia != nil {
		revokeSession = func(ctx context.Context, sessionID string) error { return revokeMedia(ctx, Principal{}, sessionID) }
	}
	return newHandlerWithRevocation(cfg, provider, store, api, revokeMedia, revokeSession)
}

func newHandler(cfg Config, provider Provider, store SessionStore, api http.Handler) (http.Handler, error) {
	return newHandlerWithRevocation(cfg, provider, store, api, nil, nil)
}

func newHandlerWithRevocation(cfg Config, provider Provider, store SessionStore, api http.Handler, revokeMedia func(context.Context, Principal, string) error, revokeSession func(context.Context, string) error) (http.Handler, error) {
	if cfg.Profile != ProfileSecure || provider == nil {
		return nil, errors.New("secure camera identity requires a configured OIDC provider")
	}
	if store == nil {
		store = newMemoryStore()
	}
	h := &Handler{cfg: cfg, provider: provider, store: store, flows: map[string]flow{}, now: time.Now, revokeMedia: revokeMedia, revokeSession: revokeSession, guards: sessionGuardSet{guards: make(map[[32]byte]*sessionGuard)}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready\n"))
	})
	mux.HandleFunc("POST /api/v1/auth/sessions", h.begin)
	mux.HandleFunc("POST /api/v1/auth/sessions/{flowId}/complete", h.complete)
	callbackURL, _ := url.Parse(cfg.RedirectURI)
	mux.HandleFunc("GET "+callbackURL.EscapedPath(), h.callback)
	mux.HandleFunc("GET /api/v1/auth/session", h.current)
	mux.HandleFunc("POST /api/v1/auth/logout", h.logout)
	if api != nil {
		mux.Handle("/", h.protect(api))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if origin := r.Header.Get("Origin"); origin != "" {
			if origin != cfg.PublicOrigin {
				writeError(w, http.StatusForbidden, "FORBIDDEN")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type, X-CSRF-Token")
			w.Header().Add("Vary", "Origin")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		mux.ServeHTTP(w, r)
	}), nil
}

func (h *Handler) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != h.cfg.PublicOrigin {
			writeError(w, http.StatusForbidden, "FORBIDDEN")
			return
		}
		cookie, cookieErr := r.Cookie(sessionCookie)
		if cookieErr != nil || cookie.Value == "" {
			_, _, _ = h.authenticated(w, r)
			return
		}
		release := h.guards.acquire(cookie.Value, false)
		defer release()
		session, sessionID, ok := h.authenticated(w, r)
		if !ok {
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if !h.originOK(r) {
				writeError(w, http.StatusForbidden, "FORBIDDEN")
				return
			}
			provided := r.Header.Get("X-CSRF-Token")
			if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(session.CSRF)) != 1 {
				writeError(w, http.StatusForbidden, "CSRF_INVALID")
				return
			}
		}
		next.ServeHTTP(w, withSession(r, session.Principal, sessionID))
	})
}

// NewDevelopmentFixtureMiddleware injects a synthetic principal only when an
// explicitly configured fixture is selected. The camera platform mounts this
// middleware only for APP_ENV=development and the development auth profile.
func NewDevelopmentFixtureMiddleware(fixtures map[string]Principal, next http.Handler) (http.Handler, error) {
	if next == nil || len(fixtures) == 0 {
		return nil, errors.New("development camera fixtures and handler are required")
	}
	copyFixtures := make(map[string]Principal, len(fixtures))
	for id, principal := range fixtures {
		id = strings.TrimSpace(id)
		if id == "" || principal.ID == "" || principal.Tenant == "" || principal.Subject == "" {
			return nil, errors.New("development camera fixture identity is invalid")
		}
		copyFixtures[id] = principal
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		fixtureID := strings.TrimSpace(r.Header.Get("X-Camera-Dev-Fixture"))
		if fixtureID == "" {
			fixtureID = fixtureIDFromDemoPath(r.URL.Path)
		}
		if fixtureID == "" && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/media-sessions") {
			fixtureID = fixtureIDFromMediaBody(r)
		}
		principal, ok := copyFixtures[fixtureID]
		if !ok {
			writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED")
			return
		}
		next.ServeHTTP(w, withSession(r, principal, "development-fixture:"+fixtureID))
	}), nil
}

func fixtureIDFromDemoPath(requestPath string) string {
	parts := strings.Split(strings.Trim(requestPath, "/"), "/")
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "demo-subscribers" {
		return parts[3]
	}
	return ""
}

func fixtureIDFromMediaBody(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	const maxFixtureBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(r.Body, maxFixtureBody+1))
	if err != nil || len(body) > maxFixtureBody {
		return ""
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var request struct {
		SubscriberID string `json:"demo_subscriber_id"`
	}
	if json.Unmarshal(body, &request) != nil {
		return ""
	}
	return strings.TrimSpace(request.SubscriberID)
}

func (h *Handler) originOK(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin != "" {
		return origin == h.cfg.PublicOrigin
	}
	if r.Method != http.MethodGet {
		return false
	}
	referer, err := url.Parse(r.Referer())
	return err == nil && secureURL(r.Referer(), false) && referer.User == nil && canonicalOrigin(referer) == h.cfg.PublicOrigin
}
func (h *Handler) begin(w http.ResponseWriter, r *http.Request) {
	if !h.originOK(r) {
		writeError(w, 403, "FORBIDDEN")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var req struct {
		ReturnURI string `json:"return_uri"`
	}
	if !decodeStrict(r.Body, &req) || !h.validReturnURI(req.ReturnURI) {
		writeError(w, 400, "INVALID")
		return
	}
	id, err := randomToken(32)
	if err != nil {
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	state, err := randomToken(32)
	if err != nil {
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	nonce, err := randomToken(32)
	if err != nil {
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	verifier, err := randomToken(32)
	if err != nil {
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	challengeBytes := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(challengeBytes[:])
	authURL, err := h.provider.AuthorizationURL(state, nonce, challenge)
	if err != nil {
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	parsed, err := url.Parse(authURL)
	if err != nil || !secureURL(authURL, false) || parsed.User != nil || parsed.Fragment != "" {
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	now := h.now()
	h.mu.Lock()
	h.pruneFlows(now)
	if _, exists := h.flows[id]; exists {
		h.mu.Unlock()
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	if len(h.flows) >= maxPendingFlows {
		h.mu.Unlock()
		writeError(w, http.StatusTooManyRequests, "FLOW_CAPACITY")
		return
	}
	h.flows[id] = flow{State: state, Nonce: nonce, Verifier: verifier, ReturnURI: req.ReturnURI, Expires: now.Add(flowLifetime)}
	h.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: flowCookie, Value: id, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: int(flowLifetime.Seconds())})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"flow_id": id, "flow_state": "REDIRECT_REQUIRED", "authorization_url": authURL, "expires_at": now.Add(flowLifetime).UTC().Format(time.RFC3339)})
}

func (h *Handler) complete(w http.ResponseWriter, r *http.Request) {
	if !h.originOK(r) {
		writeError(w, 403, "FORBIDDEN")
		return
	}
	cookie, err := r.Cookie(flowCookie)
	if err != nil || cookie.Value == "" || cookie.Value != r.PathValue("flowId") {
		slog.Warn("camera OIDC completion rejected", "reason", "flow_cookie_missing_or_mismatched")
		writeError(w, 401, "UNAUTHENTICATED")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var req struct {
		Code  string `json:"authorization_code"`
		State string `json:"state"`
	}
	if !decodeStrict(r.Body, &req) || req.Code == "" || len(req.Code) > 4096 || req.State == "" {
		writeError(w, 400, "INVALID")
		return
	}
	h.finish(w, r, cookie.Value, req.Code, req.State, false)
}

// callback is the OIDC authorization-code redirect. The Lax flow cookie and
// one-use state bind this top-level GET; the code is exchanged only server-side.
func (h *Handler) callback(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(flowCookie)
	if err != nil || cookie.Value == "" {
		slog.Warn("camera OIDC callback rejected", "reason", "flow_cookie_missing")
		writeError(w, 401, "UNAUTHENTICATED")
		return
	}
	query := r.URL.Query()
	codes, states := query["code"], query["state"]
	if r.URL.Query().Get("error") != "" || len(codes) != 1 || len(states) != 1 || codes[0] == "" || states[0] == "" {
		slog.Warn("camera OIDC callback rejected", "reason", "provider_error_or_invalid_response")
		writeError(w, 401, "UNAUTHENTICATED")
		return
	}
	h.finish(w, r, cookie.Value, codes[0], states[0], true)
}

func (h *Handler) finish(w http.ResponseWriter, r *http.Request, flowID, code, state string, redirect bool) {
	now := h.now()
	h.mu.Lock()
	f, ok := h.flows[flowID]
	delete(h.flows, flowID)
	h.mu.Unlock()
	if !ok {
		slog.Warn("camera OIDC callback rejected", "reason", "flow_missing_or_replayed")
		writeError(w, 409, "FLOW_REPLAY")
		return
	}
	if !now.Before(f.Expires) {
		slog.Warn("camera OIDC callback rejected", "reason", "flow_expired")
		writeError(w, 410, "FLOW_EXPIRED")
		return
	}
	if subtle.ConstantTimeCompare([]byte(state), []byte(f.State)) != 1 {
		slog.Warn("camera OIDC callback rejected", "reason", "state_mismatch")
		writeError(w, 401, "UNAUTHENTICATED")
		return
	}
	verified, err := h.provider.Exchange(r.Context(), code, f.Verifier, f.Nonce)
	if err != nil {
		if errors.Is(err, ErrProviderUnavailable) {
			slog.Warn("camera OIDC callback failed", "reason", "provider_unavailable")
			writeError(w, 503, "UNAVAILABLE")
		} else {
			slog.Warn("camera OIDC callback rejected", "reason", "token_exchange_or_validation_failed")
			writeError(w, 401, "UNAUTHENTICATED")
		}
		return
	}
	principal, ok := h.mapPrincipal(verified)
	if !ok {
		slog.Warn("camera OIDC callback rejected", "reason", "principal_mapping_not_found")
		writeError(w, 401, "UNAUTHENTICATED")
		return
	}
	sid, err := randomToken(32)
	if err != nil {
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	csrf, err := randomToken(32)
	if err != nil {
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	s := Session{Principal: principal, CSRF: csrf, IDToken: verified.IDToken, Created: now, LastSeen: now}
	if err = h.store.Create(r.Context(), sid, s); err != nil {
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: flowCookie, Value: "", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: sid, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: now.Add(absoluteLifetime), MaxAge: int(absoluteLifetime.Seconds())})
	w.Header().Set("Cache-Control", "no-store")
	if redirect {
		http.Redirect(w, r, f.ReturnURI, http.StatusSeeOther)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) current(w http.ResponseWriter, r *http.Request) {
	if !h.originOK(r) {
		writeError(w, 403, "FORBIDDEN")
		return
	}
	s, _, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"principal_id": s.Principal.ID, "tenant_id": s.Principal.Tenant, "subject": s.Principal.Subject, "camera_ids": s.Principal.CameraIDs, "csrf_token": s.CSRF})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if !h.originOK(r) {
		writeError(w, 403, "FORBIDDEN")
		return
	}
	cookie, cookieErr := r.Cookie(sessionCookie)
	if cookieErr != nil || cookie.Value == "" {
		_, _, _ = h.authenticated(w, r)
		return
	}
	release := h.guards.acquire(cookie.Value, true)
	defer release()
	s, sessionID, ok := h.authenticated(w, r)
	if !ok {
		return
	}
	provided := r.Header.Get("X-CSRF-Token")
	if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(s.CSRF)) != 1 {
		writeError(w, 403, "CSRF_INVALID")
		return
	}
	if err := h.store.Delete(r.Context(), sessionID); err != nil {
		writeError(w, 503, "UNAVAILABLE")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	w.Header().Set("Cache-Control", "no-store")
	if h.revokeMedia != nil {
		if err := h.revokeMedia(r.Context(), s.Principal, sessionID); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "MEDIA_TERMINATION_PENDING", "message": "local session was revoked; active media termination is pending"})
			return
		}
	}
	// Logout is application-local: deleting the BFF session and revoking its
	// media grants completes the operation. Keep the response independent of
	// the identity provider so the browser remains on the NexSutra dashboard.
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) authenticated(w http.ResponseWriter, r *http.Request) (Session, string, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		writeError(w, 401, "UNAUTHENTICATED")
		return Session{}, "", false
	}
	s, ok, err := h.store.Get(r.Context(), cookie.Value, h.now())
	if err != nil {
		writeError(w, 503, "UNAVAILABLE")
		return Session{}, "", false
	}
	if !ok {
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
		if h.revokeSession != nil {
			// Expiration or server-side deletion also terminates media tied to this
			// opaque session. The callback is idempotent and never logs the ID.
			if revokeErr := h.revokeSession(r.Context(), cookie.Value); revokeErr != nil {
				slog.Warn("camera session media termination pending", "reason", "session_invalid")
			}
		}
		writeError(w, 401, "UNAUTHENTICATED")
		return Session{}, "", false
	}
	return s, cookie.Value, true
}

func (h *Handler) mapPrincipal(v VerifiedIdentity) (Principal, bool) {
	for _, m := range h.cfg.Mappings {
		if v.Issuer == m.Issuer && v.Subject == m.Subject {
			return Principal{ID: m.Principal, Tenant: m.Tenant, Subject: m.Subject, CameraIDs: append([]string(nil), m.CameraIDs...)}, true
		}
	}
	return Principal{}, false
}
func (h *Handler) validReturnURI(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || !secureURL(raw, false) || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path == "" {
		return false
	}
	return canonicalOrigin(u) == h.cfg.PublicOrigin
}

func (h *Handler) pruneFlows(now time.Time) {
	for id, f := range h.flows {
		if !now.Before(f.Expires) {
			delete(h.flows, id)
		}
	}
}
func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func decodeStrict(r io.Reader, dst any) bool {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil {
		return false
	}
	var extra any
	return dec.Decode(&extra) == io.EOF
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": "authentication request could not be completed", "retryable": status == 503}})
}
