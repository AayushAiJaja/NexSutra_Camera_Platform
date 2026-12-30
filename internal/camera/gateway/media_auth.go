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
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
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
	BindingID             string
	BindingRevision       int64
	ProfileID             string
	StreamID              string
	Path                  string
	ExpiresAt             time.Time
	SubscriberPrincipal   string
	SubscriberTenant      string
	SubscriberCameraID    string
	SubscriberSessionID   string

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

const (
	mediaMTXListPageSize = 100
	mediaMTXMaxPages     = 10000
	maxListResponseBytes = 4 << 20
)

type mediaMTXWebRTCSessionPage struct {
	ItemCount *int                    `json:"itemCount"`
	PageCount *int                    `json:"pageCount"`
	Items     []MediaMTXWebRTCSession `json:"items"`
}

func (c *HTTPControlClient) ListWebRTCSessions(ctx context.Context) ([]MediaMTXWebRTCSession, error) {
	var allItems []MediaMTXWebRTCSession
	expectedItemCount := -1
	pageCount := -1
	for page := 0; page < mediaMTXMaxPages; page++ {
		payload, err := c.listWebRTCSessionPage(ctx, page)
		if err != nil {
			return nil, err
		}
		pc := *payload.PageCount
		ic := *payload.ItemCount
		if pc < 0 || pc > mediaMTXMaxPages || page >= max(1, pc) {
			return nil, fmt.Errorf("invalid mediamtx session pagination: page %d of %d", page, pc)
		}
		if page == 0 {
			pageCount = pc
			expectedItemCount = ic
		} else if pc != pageCount || ic != expectedItemCount {
			return nil, errors.New("mediamtx session pagination changed during enumeration")
		}
		for _, item := range payload.Items {
			if !mediaUUIDPattern.MatchString(item.ID) || item.Path == "" || item.State == "" {
				return nil, errors.New("mediamtx returned an invalid session record")
			}
			allItems = append(allItems, item)
		}
		if page+1 >= max(1, pageCount) {
			break
		}
	}
	if pageCount < 0 || len(allItems) != expectedItemCount {
		return nil, fmt.Errorf("mediamtx session item count mismatch: reported %d, enumerated %d", expectedItemCount, len(allItems))
	}
	expectedPages := 0
	if expectedItemCount > 0 {
		expectedPages = (expectedItemCount + mediaMTXListPageSize - 1) / mediaMTXListPageSize
	}
	if pageCount != expectedPages && !(expectedItemCount == 0 && pageCount == 1) {
		return nil, fmt.Errorf("mediamtx session page count mismatch: reported %d, expected %d", pageCount, expectedPages)
	}
	seen := make(map[string]struct{}, len(allItems))
	for _, item := range allItems {
		if _, dup := seen[item.ID]; dup {
			return nil, errors.New("mediamtx returned a duplicate session ID")
		}
		seen[item.ID] = struct{}{}
	}
	return allItems, nil
}

func (c *HTTPControlClient) listWebRTCSessionPage(ctx context.Context, page int) (mediaMTXWebRTCSessionPage, error) {
	u, err := url.Parse(c.baseURL + "/v3/webrtcsessions/list")
	if err != nil {
		return mediaMTXWebRTCSessionPage{}, err
	}
	q := u.Query()
	q.Set("page", strconv.Itoa(page))
	q.Set("itemsPerPage", strconv.Itoa(mediaMTXListPageSize))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return mediaMTXWebRTCSessionPage{}, err
	}
	req.SetBasicAuth(c.username, c.password)
	resp, err := c.client.Do(req)
	if err != nil {
		return mediaMTXWebRTCSessionPage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return mediaMTXWebRTCSessionPage{}, fmt.Errorf("mediamtx list sessions returned %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxListResponseBytes+1))
	if err != nil {
		return mediaMTXWebRTCSessionPage{}, err
	}
	if len(body) > maxListResponseBytes {
		return mediaMTXWebRTCSessionPage{}, errors.New("mediamtx session list response exceeds size limit")
	}
	var payload mediaMTXWebRTCSessionPage
	if err := json.Unmarshal(body, &payload); err != nil {
		return mediaMTXWebRTCSessionPage{}, err
	}
	if payload.ItemCount == nil || payload.PageCount == nil || payload.Items == nil ||
		*payload.ItemCount < 0 || *payload.PageCount < 0 || len(payload.Items) > mediaMTXListPageSize || *payload.ItemCount < len(payload.Items) {
		return mediaMTXWebRTCSessionPage{}, errors.New("invalid mediamtx session list metadata")
	}
	return payload, nil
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

	mu                   sync.Mutex
	grants               map[string]*MediaGrant       // grant_id -> grant
	grantByHash          map[[32]byte]string          // sha256(token) -> grant_id
	quarantineReasons    map[string]map[string]string // path -> (sessionKey -> reason)
	bindingCheck         func(gatewayID, childID string, revision int64) bool
	bindingIdentityCheck func(gatewayID, childID, bindingID string, revision int64) bool
	sessionCheck         func(ctx context.Context, bffSessionID string, now time.Time) bool
	valCursor            int
}

// SetBindingValidator installs an optional check invoked during grant
// redemption to reject stale or revoked binding revisions fail-closed (R1).
func (a *MediaAuthAuthority) SetBindingValidator(fn func(gatewayID, childID string, revision int64) bool) {
	a.mu.Lock()
	a.bindingCheck = fn
	a.mu.Unlock()
}

// SetBindingIdentityValidator installs an optional check that validates the
// immutable BindingID in addition to (gatewayID, childID, revision) so a
// replacement binding reusing revision 1 cannot authorize old grants (R1).
func (a *MediaAuthAuthority) SetBindingIdentityValidator(fn func(gatewayID, childID, bindingID string, revision int64) bool) {
	a.mu.Lock()
	a.bindingIdentityCheck = fn
	a.mu.Unlock()
}

// SetSessionValidator installs an optional check verifying that a subscriber
// grant's authenticated BFF session is still active (R2).
func (a *MediaAuthAuthority) SetSessionValidator(fn func(ctx context.Context, bffSessionID string, now time.Time) bool) {
	a.mu.Lock()
	a.sessionCheck = fn
	a.mu.Unlock()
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
		grants:            make(map[string]*MediaGrant),
		grantByHash:       make(map[[32]byte]string),
		quarantineReasons: make(map[string]map[string]string),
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

// IssueSubscriberReadGrant creates a short-lived read grant bound to the
// authenticated subscriber principal, tenant, camera, and BFF session ID so
// logout and ownership release can revoke unredeemed tokens and active sessions.
func (a *MediaAuthAuthority) IssueSubscriberReadGrant(
	gatewayID, childID string,
	bindingRevision int64,
	profileID, streamID string,
	principalID, tenantID, cameraID, bffSessionID string,
	ttl time.Duration,
) (MediaGrant, string, error) {
	return a.IssueSubscriberReadGrantWithBinding(
		gatewayID, childID, "", bindingRevision, profileID, streamID,
		principalID, tenantID, cameraID, bffSessionID, ttl,
	)
}

// IssueSubscriberReadGrantWithBinding creates a short-lived read grant bound
// atomically to the immutable bindingID as well as the subscriber principal,
// tenant, camera, and BFF session ID.
func (a *MediaAuthAuthority) IssueSubscriberReadGrantWithBinding(
	gatewayID, childID, bindingID string,
	bindingRevision int64,
	profileID, streamID string,
	principalID, tenantID, cameraID, bffSessionID string,
	ttl time.Duration,
) (MediaGrant, string, error) {
	if strings.TrimSpace(principalID) == "" || strings.TrimSpace(tenantID) == "" || strings.TrimSpace(cameraID) == "" || strings.TrimSpace(bffSessionID) == "" {
		return MediaGrant{}, "", errors.New("subscriber binding fields are required")
	}
	if ttl <= 0 || ttl > 5*time.Minute {
		ttl = 5 * time.Minute
	}
	g, tok, err := a.issueGrant("read", gatewayID, "", "", childID, bindingRevision, profileID, streamID, ttl)
	if err != nil {
		return MediaGrant{}, "", err
	}
	a.mu.Lock()
	if stored := a.grants[g.GrantID]; stored != nil {
		stored.BindingID = bindingID
		stored.SubscriberPrincipal = principalID
		stored.SubscriberTenant = tenantID
		stored.SubscriberCameraID = cameraID
		stored.SubscriberSessionID = bffSessionID
		g = *stored
	}
	a.mu.Unlock()
	return g, tok, nil
}

// HasControlClient reports whether active WebRTC session termination is wired.
func (a *MediaAuthAuthority) HasControlClient() bool {
	return a != nil && a.cfg.ControlClient != nil
}

// RevokeByBFFSession invalidates all subscriber grants bound to bffSessionID
// and kicks any active WebRTC sessions opened with them.
func (a *MediaAuthAuthority) RevokeByBFFSession(ctx context.Context, bffSessionID string) error {
	if strings.TrimSpace(bffSessionID) == "" {
		return nil
	}
	return a.revokeMatching(ctx, func(g *MediaGrant) bool {
		return g.SubscriberSessionID == bffSessionID
	})
}

// RevokeByPrincipalCamera invalidates all subscriber grants bound to
// (principalID, tenantID, cameraID) and kicks any active WebRTC sessions.
func (a *MediaAuthAuthority) RevokeByPrincipalCamera(ctx context.Context, principalID, tenantID, cameraID string) error {
	return a.revokeMatching(ctx, func(g *MediaGrant) bool {
		return g.SubscriberPrincipal == principalID &&
			g.SubscriberTenant == tenantID &&
			g.SubscriberCameraID == cameraID
	})
}

// SweepExpired actively kicks WebRTC sessions bound to expired grants,
// quarantines paths whose kick fails, and prunes expired/revoked grants whose
// active sessions are gone to bound in-memory retention (R2, R5).
// clearQuarantineEntryLocked removes a single session's quarantine entry on path
// and deletes the path map when no unresolved quarantine entries remain.
func (a *MediaAuthAuthority) clearQuarantineEntryLocked(path, sessionKey string) {
	reasons := a.quarantineReasons[path]
	if reasons == nil {
		return
	}
	delete(reasons, sessionKey)
	if len(reasons) == 0 {
		delete(a.quarantineReasons, path)
	}
}

func (a *MediaAuthAuthority) quarantineReasonLocked(path string) (string, bool) {
	reasons := a.quarantineReasons[path]
	if len(reasons) == 0 {
		return "", false
	}
	best := ""
	for _, r := range reasons {
		if best == "" || r < best {
			best = r
		}
	}
	return best, true
}

type sweepKickTarget struct {
	grantID   string
	path      string
	sessionID string
}

func (a *MediaAuthAuthority) kickSubscriberTargets(ctx context.Context, targets []sweepKickTarget, perKickTimeout, passBudget time.Duration) error {
	if len(targets) == 0 {
		return nil
	}
	if a.cfg.ControlClient == nil {
		return errors.New("mediamtx control client unavailable for expired subscriber termination")
	}
	passCtx, passCancel := context.WithTimeout(ctx, passBudget)
	defer passCancel()
	var errs []error
	for i, tgt := range targets {
		if passCtx.Err() != nil {
			errs = append(errs, fmt.Errorf("subscriber expiry kick budget exceeded (%d remaining)", len(targets)-i))
			break
		}
		kickCtx, cancel := context.WithTimeout(passCtx, perKickTimeout)
		err := a.cfg.ControlClient.KickWebRTCSession(kickCtx, tgt.sessionID)
		cancel()
		if err != nil {
			a.quarantineIfSessionActive(tgt.grantID, tgt.path, tgt.sessionID, "expiry_kick_failed")
			errs = append(errs, err)
			continue
		}
		a.mu.Lock()
		if g := a.grants[tgt.grantID]; g != nil {
			delete(g.mediaSessionIDs, tgt.sessionID)
			if len(g.mediaSessionIDs) == 0 && !a.now().UTC().Before(g.ExpiresAt) {
				delete(a.grantByHash, g.tokenHash)
				delete(a.grants, tgt.grantID)
			}
		}
		// Remove only this session's quarantine entry; independent unresolved
		// failures on the same path keep the path quarantined.
		a.clearQuarantineEntryLocked(tgt.path, tgt.sessionID)
		a.mu.Unlock()
	}
	return errors.Join(errs...)
}

func (a *MediaAuthAuthority) SweepExpired(ctx context.Context) error {
	const (
		perKickTimeout   = 2 * time.Second
		kickPassBudget   = 5 * time.Second
		validationBudget = 2 * time.Second
		reconcileTimeout = 2 * time.Second
	)
	now := a.now().UTC()
	var errs []error

	// Phase 1: Revoke and kick already-expired/already-revoked subscriber grants
	// FIRST so slow BFF validation or publisher reconciliation can never starve
	// established-playback termination (R2, R3).
	var immediateTargets []sweepKickTarget
	var reconcileSnapshot []sweepKickTarget
	var sessionIDs []string
	a.mu.Lock()
	sessionCheck := a.sessionCheck
	seenSessions := make(map[string]struct{})
	for id, g := range a.grants {
		if g == nil {
			delete(a.grants, id)
			continue
		}
		expired := !now.Before(g.ExpiresAt)
		if expired && !g.revoked {
			g.revoked = true
		}
		if !g.revoked {
			if sessionCheck != nil && g.SubscriberSessionID != "" {
				if _, ok := seenSessions[g.SubscriberSessionID]; !ok {
					seenSessions[g.SubscriberSessionID] = struct{}{}
					sessionIDs = append(sessionIDs, g.SubscriberSessionID)
				}
			}
			continue
		}
		// Keep explicitly revoked unexpired token hashes until original expiry
		// so replay denials continue emitting grant_revoked evidence (R4).
		if expired {
			delete(a.grantByHash, g.tokenHash)
		}
		if len(g.mediaSessionIDs) == 0 {
			if expired {
				delete(a.grants, id)
			}
			continue
		}
		// Scope active expiry kicks to subscriber grants so expired publisher or
		// operator grants do not abruptly interrupt shared playback, while keeping
		// active publisher/operator records in a.grants for explicit revocation (F2).
		if g.SubscriberSessionID == "" {
			for sid := range g.mediaSessionIDs {
				reconcileSnapshot = append(reconcileSnapshot, sweepKickTarget{grantID: id, path: g.Path, sessionID: sid})
			}
			continue
		}
		for sid := range g.mediaSessionIDs {
			immediateTargets = append(immediateTargets, sweepKickTarget{grantID: id, path: g.Path, sessionID: sid})
		}
	}
	a.mu.Unlock()

	if err := a.kickSubscriberTargets(ctx, immediateTargets, perKickTimeout, kickPassBudget); err != nil {
		errs = append(errs, err)
	}

	// Phase 2: Validate active subscriber BFF sessions in deterministic order
	// within a bounded budget using a rotating cursor that advances past
	// timed-out sessions so later sessions cannot starve (R1).
	if sessionCheck != nil && len(sessionIDs) > 0 {
		sort.Strings(sessionIDs)
		a.mu.Lock()
		start := a.valCursor % len(sessionIDs)
		a.mu.Unlock()

		valCtx, cancel := context.WithTimeout(ctx, validationBudget)
		invalidSessions := make(map[string]struct{})
		checked := 0
		timedOut := false
		for checked < len(sessionIDs) {
			if valCtx.Err() != nil {
				timedOut = true
				errs = append(errs, fmt.Errorf("bff session validation budget exceeded (%d remaining)", len(sessionIDs)-checked))
				break
			}
			bffID := sessionIDs[(start+checked)%len(sessionIDs)]
			valid := sessionCheck(valCtx, bffID, now)
			if valCtx.Err() != nil {
				timedOut = true
				errs = append(errs, fmt.Errorf("bff session validation budget exceeded (%d remaining)", len(sessionIDs)-checked))
				break
			}
			if !valid {
				invalidSessions[bffID] = struct{}{}
			}
			checked++
		}
		cancel()

		advance := checked
		if timedOut && checked == 0 {
			// Skip past a session only when it exhausted a fresh budget on its own;
			// partial-budget timeouts resume on that same session next sweep (R1).
			advance = 1
		}
		a.mu.Lock()
		a.valCursor = (start + advance) % len(sessionIDs)
		a.mu.Unlock()

		if len(invalidSessions) > 0 {
			var sessionTargets []sweepKickTarget
			a.mu.Lock()
			for id, g := range a.grants {
				if g == nil || g.SubscriberSessionID == "" {
					continue
				}
				if _, invalid := invalidSessions[g.SubscriberSessionID]; !invalid {
					continue
				}
				g.revoked = true
				if !now.Before(g.ExpiresAt) {
					delete(a.grantByHash, g.tokenHash)
					if len(g.mediaSessionIDs) == 0 {
						delete(a.grants, id)
						continue
					}
				} else if len(g.mediaSessionIDs) == 0 {
					continue
				}
				for sid := range g.mediaSessionIDs {
					sessionTargets = append(sessionTargets, sweepKickTarget{grantID: id, path: g.Path, sessionID: sid})
				}
			}
			a.mu.Unlock()

			if err := a.kickSubscriberTargets(ctx, sessionTargets, perKickTimeout, kickPassBudget); err != nil {
				errs = append(errs, err)
			}
		}
	}

	// Phase 3: Reconcile only the snapshotted (grantID, sessionID) pairs against
	// the complete paginated session list so publishers connecting concurrently
	// after the snapshot can never be pruned or lose quarantine (R1, R2, R3).
	if len(reconcileSnapshot) > 0 && a.cfg.ControlClient != nil {
		listCtx, cancel := context.WithTimeout(ctx, reconcileTimeout)
		activeList, err := a.cfg.ControlClient.ListWebRTCSessions(listCtx)
		cancel()
		if err != nil {
			errs = append(errs, err)
		} else {
			live := make(map[string]struct{}, len(activeList))
			for _, sess := range activeList {
				live[sess.ID] = struct{}{}
			}
			a.mu.Lock()
			for _, snap := range reconcileSnapshot {
				if _, stillLive := live[snap.sessionID]; stillLive {
					continue
				}
				g := a.grants[snap.grantID]
				if g == nil || !g.revoked || g.SubscriberSessionID != "" {
					continue
				}
				if _, present := g.mediaSessionIDs[snap.sessionID]; !present {
					continue
				}
				delete(g.mediaSessionIDs, snap.sessionID)
				a.clearQuarantineEntryLocked(snap.path, snap.sessionID)
				if len(g.mediaSessionIDs) == 0 && !now.Before(g.ExpiresAt) {
					delete(a.grants, snap.grantID)
				}
			}
			a.mu.Unlock()
		}
	}

	return errors.Join(errs...)
}

// RunExpirySweeper periodically calls SweepExpired until ctx is cancelled.
func (a *MediaAuthAuthority) RunExpirySweeper(ctx context.Context, interval time.Duration) {
	if a == nil {
		return
	}
	if interval <= 0 {
		interval = 15 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := a.SweepExpired(ctx); err != nil && a.cfg.OnEvent != nil {
				a.cfg.OnEvent(SanitizedAuthEvent{
					Action:  "sweep_expired",
					Allowed: false,
					Reason:  "sweep_error",
				})
			}
		}
	}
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
	if reason, q := a.quarantineReasonLocked(path); q {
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
	if _, q := a.quarantineReasonLocked(req.Path); q {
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
	// Atomically bind subscriber read grants to a single WebRTC session ID (R2).
	if g.SubscriberSessionID != "" && len(g.mediaSessionIDs) > 0 {
		if _, sameSession := g.mediaSessionIDs[req.ID]; !sameSession {
			return false, "subscriber_grant_replayed"
		}
	}
	needBindingCheck := (a.bindingIdentityCheck != nil && g.BindingID != "") || a.bindingCheck != nil
	needSessionCheck := a.sessionCheck != nil && g.SubscriberSessionID != ""
	if needBindingCheck || needSessionCheck {
		gwID, childID, bindingID, rev := g.GatewayID, g.ChildID, g.BindingID, g.BindingRevision
		bffSessionID := g.SubscriberSessionID
		idCheck, revCheck, sessCheck := a.bindingIdentityCheck, a.bindingCheck, a.sessionCheck
		a.mu.Unlock()
		bindingValid := true
		if idCheck != nil && bindingID != "" {
			bindingValid = idCheck(gwID, childID, bindingID, rev)
		} else if revCheck != nil {
			bindingValid = revCheck(gwID, childID, rev)
		}
		sessionValid := true
		if bindingValid && sessCheck != nil && bffSessionID != "" {
			checkCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			sessionValid = sessCheck(checkCtx, bffSessionID, time.Now().UTC())
			cancel()
		}
		a.mu.Lock()
		if !bindingValid {
			return false, "binding_revoked_or_stale"
		}
		if !sessionValid {
			return false, "session_expired"
		}
		// Re-check quarantine, revocation, expiry, and single-use consumption
		// after releasing the lock during external lookups (F1).
		if _, q := a.quarantineReasonLocked(req.Path); q {
			return false, "path_quarantined"
		}
		cur := a.grants[grantID]
		if cur == nil || cur.revoked {
			return false, "grant_revoked"
		}
		if !a.now().UTC().Before(cur.ExpiresAt) {
			return false, "grant_expired"
		}
		if req.Action == "publish" && cur.consumed {
			return false, "grant_replayed"
		}
		if cur.SubscriberSessionID != "" && len(cur.mediaSessionIDs) > 0 {
			if _, sameSession := cur.mediaSessionIDs[req.ID]; !sameSession {
				return false, "subscriber_grant_replayed"
			}
		}
		g = cur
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
				a.quarantineIfSessionActive(grantID, path, sid, "kick_failed")
				errs = append(errs, err)
				continue
			}
			a.mu.Lock()
			if cur := a.grants[grantID]; cur != nil {
				delete(cur.mediaSessionIDs, sid)
			}
			a.clearQuarantineEntryLocked(path, sid)
			a.mu.Unlock()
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
		grantID   string
		path      string
		sessionID string
	}
	var targets []kickTarget
	a.mu.Lock()
	for id, g := range a.grants {
		if match(g) && (!g.revoked || len(g.mediaSessionIDs) > 0) {
			g.revoked = true
			for sid := range g.mediaSessionIDs {
				targets = append(targets, kickTarget{grantID: id, path: g.Path, sessionID: sid})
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
			a.quarantineIfSessionActive(t.grantID, t.path, t.sessionID, "kick_failed")
			errs = append(errs, err)
			continue
		}
		a.mu.Lock()
		if g := a.grants[t.grantID]; g != nil {
			delete(g.mediaSessionIDs, t.sessionID)
		}
		a.clearQuarantineEntryLocked(t.path, t.sessionID)
		a.mu.Unlock()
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
			a.quarantine(sess.Path, "orphan:"+sess.ID, sess.ID, "orphan_kick_failed")
			errs = append(errs, err)
			continue
		}
		a.mu.Lock()
		a.clearQuarantineEntryLocked(sess.Path, "orphan:"+sess.ID)
		a.mu.Unlock()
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
	delete(a.quarantineReasons, path)
}

// IsQuarantined reports whether a path is currently quarantined.
func (a *MediaAuthAuthority) IsQuarantined(path string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.quarantineReasons[path]) > 0
}

func (a *MediaAuthAuthority) quarantineIfSessionActive(grantID, path, sessionID, reason string) {
	a.mu.Lock()
	g := a.grants[grantID]
	stillActive := false
	if g != nil {
		_, stillActive = g.mediaSessionIDs[sessionID]
	}
	recorded := false
	if stillActive {
		reasons := a.quarantineReasons[path]
		if reasons == nil {
			reasons = make(map[string]string)
			a.quarantineReasons[path] = reasons
		}
		if _, exists := reasons[sessionID]; !exists {
			reasons[sessionID] = reason
			recorded = true
		}
	}
	a.mu.Unlock()
	if recorded && a.cfg.OnQuarantine != nil {
		a.cfg.OnQuarantine(path, sessionID, reason)
	}
}

func (a *MediaAuthAuthority) quarantine(path, sessionKey, sessionID, reason string) {
	a.mu.Lock()
	reasons := a.quarantineReasons[path]
	if reasons == nil {
		reasons = make(map[string]string)
		a.quarantineReasons[path] = reasons
	}
	reasons[sessionKey] = reason
	a.mu.Unlock()
	if a.cfg.OnQuarantine != nil {
		a.cfg.OnQuarantine(path, sessionID, reason)
	}
}
