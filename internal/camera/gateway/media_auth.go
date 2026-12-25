package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// GatewayMediaAuthRoute is the dedicated MediaMTX v1.12.2 HTTP auth callback
	// route for gateway paths (zero secrets in URL; authenticated via header/mTLS).
	GatewayMediaAuthRoute = "/internal/gateway/media/authorize"
	// CallbackSecretHeader carries the optional service-to-service callback secret
	// when mTLS is terminated at a pod-local boundary (never in the URL).
	CallbackSecretHeader = "X-NexSutra-MediaMTX-Auth"
)

var (
	gatewayPathPattern = regexp.MustCompile(`^gw/([A-Za-z0-9._-]{1,128})/child/([A-Za-z0-9._-]{1,128})/([A-Za-z0-9._-]{1,128})$`)
	mediaUUIDPattern   = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// GatewayPath returns the canonical isolated ingress/egress path for a child profile.
func GatewayPath(gatewayID, childID, profileID string) string {
	return fmt.Sprintf("gw/%s/child/%s/%s", gatewayID, childID, profileID)
}

// ParseGatewayPath extracts (gatewayID, childID, profileID) from a gateway path.
func ParseGatewayPath(path string) (gatewayID, childID, profileID string, ok bool) {
	m := gatewayPathPattern.FindStringSubmatch(path)
	if len(m) != 4 {
		return "", "", "", false
	}
	return m[1], m[2], m[3], true
}

// MediaMTXAuthRequest mirrors the MediaMTX v1.12.2 POST /auth JSON payload.
// Per the empirical spike (e438f0c), Authorization: Bearer <token> is forwarded
// inside Query as "jwt=<token>". NEVER log Query, Token, or Password.
type MediaMTXAuthRequest struct {
	IP       string `json:"ip"`
	User     string `json:"user"`
	Password string `json:"password"`
	Token    string `json:"token"`
	Action   string `json:"action"`
	Path     string `json:"path"`
	Protocol string `json:"protocol"`
	ID       string `json:"id"`
	Query    string `json:"query"`
}

// SanitizedAuthEvent is emitted for observability/audit without EVER containing
// req.Query, Authorization, or raw token/credential values.
type SanitizedAuthEvent struct {
	Action    string
	Path      string
	SessionID string
	Allowed   bool
	Reason    string
}

// MediaGrant is a scoped, short-lived, revocable publish or read grant bound to
// a single gateway child profile path.
type MediaGrant struct {
	GrantID               string
	Action                string // "publish" or "read"
	GatewayID             string
	CertFingerprintSHA256 string
	SessionID             string
	ChildID               string
	BindingRevision       int64
	ProfileID             string
	StreamID              string
	Path                  string
	ExpiresAt             time.Time

	tokenHash       [32]byte
	consumed        bool
	revoked         bool
	mediaSessionIDs map[string]struct{}
}

// MediaMTXControlClient lists and terminates active WebRTC sessions via the
// documented MediaMTX v3 Control API.
type MediaMTXControlClient interface {
	ListWebRTCSessions(ctx context.Context) ([]MediaMTXWebRTCSession, error)
	KickWebRTCSession(ctx context.Context, sessionID string) error
}

// MediaMTXWebRTCSession represents a session entry from GET /v3/webrtcsessions/list.
type MediaMTXWebRTCSession struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	State string `json:"state"`
}

// HTTPControlClient talks to MediaMTX v3 Control API with Basic auth over an
// isolated loopback/private link (never unauthenticated in production).
type HTTPControlClient struct {
	baseURL  string
	username string
	password string
	client   *http.Client
}

func NewHTTPControlClient(baseURL, username, password string) (*HTTPControlClient, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid MediaMTX control API base URL")
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return nil, errors.New("MediaMTX control API requires https:// for non-loopback hosts")
	}
	if username == "" || password == "" {
		return nil, errors.New("MediaMTX control API credentials are required")
	}
	return &HTTPControlClient{
		baseURL:  strings.TrimRight(baseURL, "/"),
		username: username,
		password: password,
		client:   &http.Client{Timeout: 5 * time.Second},
	}, nil
}

func isLoopbackHost(host string) bool {
	return host == "127.0.0.1" || host == "::1" || strings.EqualFold(host, "localhost")
}

func (c *HTTPControlClient) ListWebRTCSessions(ctx context.Context) ([]MediaMTXWebRTCSession, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v3/webrtcsessions/list", nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.username, c.password)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mediamtx list sessions returned %d", resp.StatusCode)
	}
	var payload struct {
		Items []MediaMTXWebRTCSession `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func (c *HTTPControlClient) KickWebRTCSession(ctx context.Context, sessionID string) error {
	if !mediaUUIDPattern.MatchString(sessionID) {
		return errors.New("invalid MediaMTX session UUID")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v3/webrtcsessions/kick/"+sessionID, nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.username, c.password)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("mediamtx kick session returned %d", resp.StatusCode)
	}
	return nil
}

// MediaAuthConfig configures the MediaMTX v1.12.2 gateway /auth authority.
type MediaAuthConfig struct {
	// CallbackSecret is checked via CallbackSecretHeader when mTLS is not
	// directly terminated on this listener. Zero secrets in URLs.
	CallbackSecret                string
	AllowUnauthenticatedCallback  bool
	APIUsername                   string
	APIPassword                   string
	ControlClient                 MediaMTXControlClient
	Now                           func() time.Time
	OnEvent                       func(SanitizedAuthEvent)
	OnQuarantine                  func(path, sessionID, reason string)
}

// MediaAuthAuthority enforces per-child publish/read grants, MediaMTX v1.12.2
// query:"jwt=<token>" parsing, active kick, orphan reconciliation, and
// failed-kick quarantine.
type MediaAuthAuthority struct {
	cfg            MediaAuthConfig
	now            func() time.Time
	callbackSecret []byte

	mu          sync.Mutex
	grants      map[string]*MediaGrant   // grant_id -> grant
	grantByHash map[[32]byte]string      // sha256(token) -> grant_id
	quarantined map[string]string        // path -> reason
}

func NewMediaAuthAuthority(cfg MediaAuthConfig) (*MediaAuthAuthority, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.APIUsername == "" || cfg.APIPassword == "" {
		return nil, errors.New("MediaMTX API service credentials are required")
	}
	var secret []byte
	if cfg.CallbackSecret != "" {
		if len(cfg.CallbackSecret) < 32 {
			return nil, errors.New("MediaMTX callback secret must be at least 32 bytes")
		}
		sum := sha256.Sum256([]byte(cfg.CallbackSecret))
		secret = sum[:]
	} else if !cfg.AllowUnauthenticatedCallback {
		return nil, errors.New("MediaMTX callback authentication secret (or explicit AllowUnauthenticatedCallback for mTLS/isolated tests) is required")
	}
	return &MediaAuthAuthority{
		cfg:            cfg,
		now:            cfg.Now,
		callbackSecret: secret,
		grants:         make(map[string]*MediaGrant),
		grantByHash:    make(map[[32]byte]string),
		quarantined:    make(map[string]string),
	}, nil
}

// RejectRawQueryStringMiddleware enforces the mandatory edge/proxy rule from
// the MediaMTX v1.12.2 spike: reject any WHIP/WHEP request containing a raw `?`
// query string before it reaches MediaMTX.
func RejectRawQueryStringMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" || strings.Contains(r.RequestURI, "?") {
			http.Error(w, "query strings are forbidden on media endpoints", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// IssuePublishGrant creates a single-use, short-lived (<= 120s) publish grant
// bound to a specific gateway child profile path.
func (a *MediaAuthAuthority) IssuePublishGrant(gatewayID, certFingerprint, sessionID, childID string, bindingRevision int64, profileID, streamID string, ttl time.Duration) (MediaGrant, string, error) {
	if ttl <= 0 || ttl > MaxPublishGrantTTL {
		ttl = MaxPublishGrantTTL
	}
	return a.issueGrant("publish", gatewayID, certFingerprint, sessionID, childID, bindingRevision, profileID, streamID, ttl)
}

// IssueReadGrant creates a short-lived read grant scoped to one child profile path.
func (a *MediaAuthAuthority) IssueReadGrant(gatewayID, childID string, bindingRevision int64, profileID, streamID string, ttl time.Duration) (MediaGrant, string, error) {
	if ttl <= 0 || ttl > 5*time.Minute {
		ttl = 5 * time.Minute
	}
	return a.issueGrant("read", gatewayID, "", "", childID, bindingRevision, profileID, streamID, ttl)
}

func (a *MediaAuthAuthority) issueGrant(action, gatewayID, certFingerprint, sessionID, childID string, bindingRevision int64, profileID, streamID string, ttl time.Duration) (MediaGrant, string, error) {
	if !SafeIdentifier(gatewayID) || !SafeIdentifier(childID) || !SafeIdentifier(profileID) || !SafeIdentifier(streamID) || bindingRevision < 1 {
		return MediaGrant{}, "", errors.New("invalid media grant parameters")
	}
	path := GatewayPath(gatewayID, childID, profileID)
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return MediaGrant{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b[:])
	hash := sha256.Sum256([]byte(token))

	a.mu.Lock()
	defer a.mu.Unlock()
	if reason, q := a.quarantined[path]; q {
		return MediaGrant{}, "", fmt.Errorf("media path is quarantined: %s", reason)
	}
	g := &MediaGrant{
		GrantID:               newID("grant"),
		Action:                action,
		GatewayID:             gatewayID,
		CertFingerprintSHA256: certFingerprint,
		SessionID:             sessionID,
		ChildID:               childID,
		BindingRevision:       bindingRevision,
		ProfileID:             profileID,
		StreamID:              streamID,
		Path:                  path,
		ExpiresAt:             a.now().UTC().Add(ttl),
		tokenHash:             hash,
	}
	a.grants[g.GrantID] = g
	a.grantByHash[hash] = g.GrantID
	return *g, token, nil
}

// ServeHTTP handles POST /internal/gateway/media/authorize.
func (a *MediaAuthAuthority) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	// Reject any secret passed in URL query string.
	if r.URL.RawQuery != "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if len(a.callbackSecret) > 0 {
		provided := r.Header.Get(CallbackSecretHeader)
		sum := sha256.Sum256([]byte(provided))
		if subtle.ConstantTimeCompare(sum[:], a.callbackSecret) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var req MediaMTXAuthRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	allowed, reason := a.evaluate(req)
	if a.cfg.OnEvent != nil {
		// Strictly sanitized: NEVER include req.Query, req.Token, or req.Password.
		a.cfg.OnEvent(SanitizedAuthEvent{
			Action:    req.Action,
			Path:      req.Path,
			SessionID: req.ID,
			Allowed:   allowed,
			Reason:    reason,
		})
	}
	if !allowed {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (a *MediaAuthAuthority) evaluate(req MediaMTXAuthRequest) (bool, string) {
	switch req.Action {
	case "api":
		if constantTimeEqualString(req.User, a.cfg.APIUsername) && constantTimeEqualString(req.Password, a.cfg.APIPassword) {
			return true, "api_authorized"
		}
		return false, "api_auth_failed"
	case "publish", "read":
		// Continue below.
	default:
		return false, "unsupported_action"
	}

	if _, _, _, ok := ParseGatewayPath(req.Path); !ok {
		return false, "invalid_gateway_path"
	}
	// Reject static Basic credentials on gateway paths.
	if req.User != "" || req.Password != "" {
		return false, "static_basic_credentials_forbidden"
	}
	if req.Protocol != "webrtc" || !mediaUUIDPattern.MatchString(req.ID) {
		return false, "invalid_protocol_or_session_id"
	}
	token, reason := extractSingleJWTParam(req.Query)
	if reason != "" {
		return false, reason
	}
	hash := sha256.Sum256([]byte(token))
	now := a.now().UTC()

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, q := a.quarantined[req.Path]; q {
		return false, "path_quarantined"
	}
	grantID, ok := a.grantByHash[hash]
	if !ok {
		return false, "unknown_token"
	}
	g := a.grants[grantID]
	if g == nil || g.revoked {
		return false, "grant_revoked"
	}
	if !now.Before(g.ExpiresAt) {
		return false, "grant_expired"
	}
	if g.Action != req.Action {
		return false, "action_mismatch"
	}
	if g.Path != req.Path {
		return false, "path_mismatch"
	}
	if req.Action == "publish" && g.consumed {
		return false, "grant_replayed"
	}
	g.consumed = true
	if g.mediaSessionIDs == nil {
		g.mediaSessionIDs = make(map[string]struct{})
	}
	g.mediaSessionIDs[req.ID] = struct{}{}
	return true, "authorized"
}

// extractSingleJWTParam enforces the MediaMTX v1.12.2 spike rule: extract
// strictly a single `jwt` parameter from req.Query and reject everything else.
func extractSingleJWTParam(rawQuery string) (string, string) {
	if rawQuery == "" {
		return "", "missing_bearer_token"
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return "", "malformed_query"
	}
	if len(values) != 1 {
		return "", "unexpected_query_params"
	}
	jwtVals, ok := values["jwt"]
	if !ok || len(jwtVals) != 1 {
		return "", "unexpected_query_params"
	}
	if strings.TrimSpace(jwtVals[0]) == "" || strings.ContainsAny(jwtVals[0], " \t\r\n") {
		return "", "missing_bearer_token"
	}
	return jwtVals[0], ""
}

// RevokeGrant invalidates a specific grant and kicks its bound MediaMTX session.
// If kick fails, the path is quarantined to block new grants until cleared.
func (a *MediaAuthAuthority) RevokeGrant(ctx context.Context, grantID string) error {
	a.mu.Lock()
	g, ok := a.grants[grantID]
	if !ok {
		a.mu.Unlock()
		return ErrNotFound
	}
	g.revoked = true
	path := g.Path
	sessionIDs := make([]string, 0, len(g.mediaSessionIDs))
	for sid := range g.mediaSessionIDs {
		sessionIDs = append(sessionIDs, sid)
	}
	a.mu.Unlock()

	if a.cfg.ControlClient != nil {
		var errs []error
		for _, sid := range sessionIDs {
			if err := a.cfg.ControlClient.KickWebRTCSession(ctx, sid); err != nil {
				a.quarantine(path, sid, "kick_failed")
				errs = append(errs, err)
			}
		}
		if len(errs) > 0 {
			return errors.Join(errs...)
		}
	}
	return nil
}

// RevokeGatewayMedia implements MediaRevoker for gateway-wide revocation.
func (a *MediaAuthAuthority) RevokeGatewayMedia(ctx context.Context, gatewayID string) error {
	return a.revokeMatching(ctx, func(g *MediaGrant) bool {
		return g.GatewayID == gatewayID
	})
}

// RevokeChildMedia implements MediaRevoker for single-child revocation.
func (a *MediaAuthAuthority) RevokeChildMedia(ctx context.Context, gatewayID, childID string) error {
	return a.revokeMatching(ctx, func(g *MediaGrant) bool {
		return g.GatewayID == gatewayID && g.ChildID == childID
	})
}

// RevokeCredentialMedia revokes only grants bound to a specific revoked
// gateway certificate fingerprint, preserving grants issued under a rotated cert.
func (a *MediaAuthAuthority) RevokeCredentialMedia(ctx context.Context, gatewayID, certFingerprint string) error {
	if certFingerprint == "" {
		return a.RevokeGatewayMedia(ctx, gatewayID)
	}
	return a.revokeMatching(ctx, func(g *MediaGrant) bool {
		return g.GatewayID == gatewayID && constantTimeEqualString(g.CertFingerprintSHA256, certFingerprint)
	})
}

func (a *MediaAuthAuthority) revokeMatching(ctx context.Context, match func(*MediaGrant) bool) error {
	type kickTarget struct {
		path      string
		sessionID string
	}
	var targets []kickTarget
	a.mu.Lock()
	for _, g := range a.grants {
		if match(g) && !g.revoked {
			g.revoked = true
			for sid := range g.mediaSessionIDs {
				targets = append(targets, kickTarget{path: g.Path, sessionID: sid})
			}
		}
	}
	a.mu.Unlock()

	if a.cfg.ControlClient == nil {
		return nil
	}
	var errs []error
	for _, t := range targets {
		if err := a.cfg.ControlClient.KickWebRTCSession(ctx, t.sessionID); err != nil {
			a.quarantine(t.path, t.sessionID, "kick_failed")
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

// ReconcileOrphans lists all active MediaMTX WebRTC sessions on gw/* paths and
// kicks any session not backed by an active non-revoked grant.
func (a *MediaAuthAuthority) ReconcileOrphans(ctx context.Context) (int, error) {
	if a.cfg.ControlClient == nil {
		return 0, errors.New("MediaMTX control client is required for orphan reconciliation")
	}
	sessions, err := a.cfg.ControlClient.ListWebRTCSessions(ctx)
	if err != nil {
		return 0, err
	}
	a.mu.Lock()
	activeSessions := make(map[string]struct{}, len(a.grants))
	now := a.now().UTC()
	for _, g := range a.grants {
		if !g.revoked && now.Before(g.ExpiresAt) {
			for sid := range g.mediaSessionIDs {
				activeSessions[sid] = struct{}{}
			}
		}
	}
	a.mu.Unlock()

	kicked := 0
	var errs []error
	for _, sess := range sessions {
		if !strings.HasPrefix(sess.Path, "gw/") {
			continue
		}
		if _, ok := activeSessions[sess.ID]; ok {
			continue
		}
		if err := a.cfg.ControlClient.KickWebRTCSession(ctx, sess.ID); err != nil {
			a.quarantine(sess.Path, sess.ID, "orphan_kick_failed")
			errs = append(errs, err)
			continue
		}
		kicked++
	}
	if len(errs) > 0 {
		return kicked, errors.Join(errs...)
	}
	return kicked, nil
}

// ClearQuarantine clears a quarantined path after operator/reconciliation confirmation.
func (a *MediaAuthAuthority) ClearQuarantine(path string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.quarantined, path)
}

// IsQuarantined reports whether a path is currently quarantined.
func (a *MediaAuthAuthority) IsQuarantined(path string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.quarantined[path]
	return ok
}

func (a *MediaAuthAuthority) quarantine(path, sessionID, reason string) {
	a.mu.Lock()
	a.quarantined[path] = reason
	a.mu.Unlock()
	if a.cfg.OnQuarantine != nil {
		a.cfg.OnQuarantine(path, sessionID, reason)
	}
}
