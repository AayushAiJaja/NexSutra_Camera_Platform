package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/time/rate"
)

// AdminAuthorizer authenticates Platform admin requests for /gateway/admin/v1/*.
type AdminAuthorizer interface {
	Authorize(r *http.Request) (AdminActor, error)
}

// MediaRevoker notifies the media plane when a gateway or child binding is revoked.
type MediaRevoker interface {
	RevokeGatewayMedia(ctx context.Context, gatewayID string) error
	RevokeChildMedia(ctx context.Context, gatewayID, childID string) error
}

// FingerprintMediaRevoker is an optional extension allowing revocation of only
// grants bound to a superseded/revoked certificate fingerprint.
type FingerprintMediaRevoker interface {
	RevokeCredentialMedia(ctx context.Context, gatewayID, certFingerprint string) error
}

// MediaGrantIssuer mints distinct, scoped, revocable publish and read grants
// for authorized admin stream-control requests.
type MediaGrantIssuer interface {
	IssuePublishGrant(gatewayID, certFingerprint, sessionID, childID string, bindingRevision int64, profileID, streamID string, ttl time.Duration) (MediaGrant, string, error)
	IssueReadGrant(gatewayID, childID string, bindingRevision int64, profileID, streamID string, ttl time.Duration) (MediaGrant, string, error)
}

// Config configures the WP1-C v0.4/v0.5 Gateway HTTP/WSS Server.
type Config struct {
	Store                Store
	EventStore           EventStore
	SnapshotStore        EventSnapshotStore
	SubscriberAuthorizer       SubscriberAuthorizer
	SeparateSubscriberMux      bool // When true, subscriber routes are served via SubscriberHandler() behind BFF middleware instead of Handler().
	// AnalyticsEnabled gates WP1-C v0.5 (nexsutra.gateway.v2 / analytics_v1).
	// Defaults to false so existing v0.4 behavior is 100% preserved.
	AnalyticsEnabled  bool
	CertSigner        *CertSigner
	AdminAuthorizer   AdminAuthorizer
	MediaRevoker      MediaRevoker
	MediaGrantIssuer  MediaGrantIssuer
	WHIPEndpointID    string
	Now               func() time.Time
	ConnectionTTL     time.Duration
	HeartbeatInterval time.Duration
	SessionLease      time.Duration
	MaxChildren       int
	IdempotencyTTL    time.Duration
	// ReconcileInterval bounds periodic reconciliation of local active sessions
	// against the authoritative SessionRegistry (F01). Defaults to 15s.
	ReconcileInterval time.Duration
	// OnSessionMessage is an optional observer for sanitized session telemetry
	// (gatewayID, sessionID, messageType). Never receives payloads or tokens.
	OnSessionMessage func(gatewayID, sessionID, msgType string)
}

type activeSession struct {
	sessionID         string
	gatewayID         string
	subprotocol       string
	authEpoch         int64
	credentialVersion int64
	certFingerprint   string
	conn              *websocket.Conn
	cancel            context.CancelFunc
	writeMu           sync.Mutex
	leaseUntil        time.Time
	mu                sync.Mutex
}

func (s *activeSession) writeJSON(ctx context.Context, env MessageEnvelope) error {
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.conn.Write(ctx, websocket.MessageText, raw)
}

func (s *activeSession) writeJSONV2(ctx context.Context, env MessageEnvelopeV2) error {
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.conn.Write(ctx, websocket.MessageText, raw)
}

func (s *activeSession) extendLease(now time.Time, lease time.Duration) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.leaseUntil = now.Add(lease)
	return lease
}

func (s *activeSession) leaseExpired(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !now.Before(s.leaseUntil)
}

// Server serves /gateway/v1/* (mTLS) and /gateway/admin/v1/* (admin auth).
type Server struct {
	cfg        Config
	now        func() time.Time
	mu         sync.Mutex
	sessions   map[string]*activeSession
	fenceEpoch map[string]int64 // monotonic per-gateway fence high-water mark (F02)

	// beforeLocalInstall is a test-only synchronization barrier invoked after
	// ActivateSession and before local socket registration (always nil in prod).
	beforeLocalInstall func(gatewayID string, authEpoch int64)

	gwEnrollLimiters  map[string]*rate.Limiter
	ipEnrollLimiters  map[string]*rate.Limiter
	gwConnectLimiters map[string]*rate.Limiter
}

func NewServer(cfg Config) (*Server, error) {
	if cfg.Store == nil {
		return nil, errors.New("gateway store is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.ConnectionTTL <= 0 || cfg.ConnectionTTL > MaxConnectionTTL {
		cfg.ConnectionTTL = MaxConnectionTTL
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 15 * time.Second
	}
	if cfg.SessionLease <= cfg.HeartbeatInterval {
		cfg.SessionLease = 45 * time.Second
	}
	if cfg.MaxChildren <= 0 || cfg.MaxChildren > 1024 {
		cfg.MaxChildren = 64
	}
	if cfg.IdempotencyTTL <= 0 {
		cfg.IdempotencyTTL = 24 * time.Hour
	}
	if cfg.ReconcileInterval <= 0 {
		cfg.ReconcileInterval = 15 * time.Second
	}
	return &Server{
		cfg:               cfg,
		now:               cfg.Now,
		sessions:          make(map[string]*activeSession),
		fenceEpoch:        make(map[string]int64),
		gwEnrollLimiters:  make(map[string]*rate.Limiter),
		ipEnrollLimiters:  make(map[string]*rate.Limiter),
		gwConnectLimiters: make(map[string]*rate.Limiter),
	}, nil
}

// StartSessionAuthority starts cross-pod LISTEN/NOTIFY fencing (when backed by
// PostgresStore) and bounded periodic reconciliation of local sessions against
// the authoritative SessionRegistry (F01). The returned stop function cancels
// background loops and waits boundedly for release.
func (s *Server) StartSessionAuthority(ctx context.Context) func() {
	reg, ok := s.cfg.Store.(SessionRegistry)
	if !ok {
		return func() {}
	}
	authCtx, cancel := context.WithCancel(ctx)
	var listenerDone <-chan struct{}
	if fl, ok := s.cfg.Store.(interface {
		StartSessionFenceListenerWithReconnect(ctx context.Context, onFence func(gatewayID string, authEpoch int64), onReconnect func()) <-chan struct{}
	}); ok {
		listenerDone = fl.StartSessionFenceListenerWithReconnect(authCtx, s.HandleSessionFence, func() {
			rCtx, rCancel := context.WithTimeout(authCtx, 3*time.Second)
			s.ReconcileLocalSessions(rCtx)
			rCancel()
		})
	}
	reconcileDone := make(chan struct{})
	go func() {
		defer close(reconcileDone)
		ticker := time.NewTicker(s.cfg.ReconcileInterval)
		defer ticker.Stop()
		for {
			select {
			case <-authCtx.Done():
				return
			case <-ticker.C:
				rCtx, rCancel := context.WithTimeout(authCtx, 3*time.Second)
				s.ReconcileLocalSessions(rCtx)
				rCancel()
			}
		}
	}()
	_ = reg
	return func() {
		cancel()
		wait := func(ch <-chan struct{}) {
			if ch == nil {
				return
			}
			timer := time.NewTimer(3 * time.Second)
			defer timer.Stop()
			select {
			case <-ch:
			case <-timer.C:
			}
		}
		wait(listenerDone)
		wait(reconcileDone)
	}
}

// ReconcileLocalSessions validates every locally registered WebSocket session
// against the authoritative SessionRegistry and terminates any session that is
// missing, tombstoned, superseded, expired, or unreachable (fail-closed; F01).
func (s *Server) ReconcileLocalSessions(ctx context.Context) {
	reg, ok := s.cfg.Store.(SessionRegistry)
	if !ok {
		return
	}
	s.mu.Lock()
	snapshot := make([]*activeSession, 0, len(s.sessions))
	for _, sess := range s.sessions {
		snapshot = append(snapshot, sess)
	}
	s.mu.Unlock()

	for _, sess := range snapshot {
		if ctx.Err() != nil {
			return
		}
		if err := s.validateAuthoritativeSession(ctx, sess); err == nil {
			continue
		}
		var observedEpoch int64
		if cur, err := reg.GetActiveSession(ctx, sess.gatewayID); err == nil {
			observedEpoch = cur.AuthEpoch
		}
		s.mu.Lock()
		if observedEpoch > s.fenceEpoch[sess.gatewayID] {
			s.fenceEpoch[sess.gatewayID] = observedEpoch
		}
		if s.sessions[sess.gatewayID] == sess {
			delete(s.sessions, sess.gatewayID)
		} else {
			sess = nil
		}
		s.mu.Unlock()
		if sess != nil {
			go func(old *activeSession) {
				_ = old.conn.Close(websocket.StatusCode(CloseCodeFenced), "FENCED")
				old.cancel()
			}(sess)
		}
	}
}

// validateAuthoritativeSession verifies that sess AND its bound credential are
// currently valid, unexpired, non-tombstoned, and match the single authoritative
// epoch using AuthoritativeSessionValidator (no local-clock bypass; does NOT
// extend the session lease; fail-closed; F01).
func (s *Server) validateAuthoritativeSession(ctx context.Context, sess *activeSession) error {
	if validator, ok := s.cfg.Store.(AuthoritativeSessionValidator); ok {
		_, err := validator.ValidateSession(ctx, sess.gatewayID, sess.sessionID, sess.certFingerprint, sess.authEpoch)
		return err
	}
	reg, ok := s.cfg.Store.(SessionRegistry)
	if !ok {
		return nil
	}
	cur, err := reg.GetActiveSession(ctx, sess.gatewayID)
	if err != nil {
		return err
	}
	if cur.Tombstoned || cur.SessionID != sess.sessionID || cur.AuthEpoch != sess.authEpoch ||
		!constantTimeEqualString(cur.CertFingerprintSHA256, sess.certFingerprint) ||
		!s.now().UTC().Before(cur.LeaseUntil) {
		return ErrUnauthorized
	}
	return nil
}

// SubscriberHandler returns an http.Handler serving ONLY the subscriber event routes
// so callers can mount them behind the production BFF/OIDC session middleware.
func (s *Server) SubscriberHandler() http.Handler {
	mux := http.NewServeMux()
	if s.cfg.AnalyticsEnabled && s.cfg.EventStore != nil && s.cfg.SnapshotStore != nil && s.cfg.SubscriberAuthorizer != nil {
		mux.HandleFunc("GET /api/v1/cameras/{child_id}/events", s.handleListSubscriberEvents)
		mux.HandleFunc("GET /api/v1/cameras/{child_id}/events/{event_id}", s.handleGetSubscriberEvent)
		mux.HandleFunc("GET /api/v1/cameras/{child_id}/events/{event_id}/snapshot", s.handleGetSubscriberSnapshot)
	}
	return mux
}

// Handler returns the HTTP mux for /gateway/v1/* and (if configured) /gateway/admin/v1/*.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /gateway/v1/enroll", s.handleEnroll)
	mux.HandleFunc("GET /gateway/v1/connect", s.handleConnect)
	if s.cfg.AnalyticsEnabled && s.cfg.EventStore != nil && s.cfg.SnapshotStore != nil {
		mux.HandleFunc("POST "+SnapshotUploadRoute, s.handleSnapshotUpload)
		if s.cfg.SubscriberAuthorizer != nil && !s.cfg.SeparateSubscriberMux {
			mux.HandleFunc("GET /api/v1/cameras/{child_id}/events", s.handleListSubscriberEvents)
			mux.HandleFunc("GET /api/v1/cameras/{child_id}/events/{event_id}", s.handleGetSubscriberEvent)
			mux.HandleFunc("GET /api/v1/cameras/{child_id}/events/{event_id}/snapshot", s.handleGetSubscriberSnapshot)
		}
	}
	if s.cfg.AdminAuthorizer != nil {
		mux.HandleFunc("POST /gateway/admin/v1/bindings", s.handleCreateBinding)
		mux.HandleFunc("PUT /gateway/admin/v1/bindings/{binding_id}", s.handleUpdateBinding)
		mux.HandleFunc("DELETE /gateway/admin/v1/bindings/{binding_id}", s.handleRevokeBinding)
		if s.cfg.EventStore != nil {
			mux.HandleFunc("GET /gateway/admin/v1/bindings/{binding_id}/analytics-policy", s.handleGetAnalyticsPolicy)
			mux.HandleFunc("PUT /gateway/admin/v1/bindings/{binding_id}/analytics-policy", s.handlePutAnalyticsPolicy)
		}
		mux.HandleFunc("POST /gateway/admin/v1/gateways/{gateway_id}/credentials/issue", s.handleIssueCredential)
		mux.HandleFunc("POST /gateway/admin/v1/gateways/{gateway_id}/credentials/rotate", s.handleRotateCredential)
		mux.HandleFunc("POST /gateway/admin/v1/gateways/{gateway_id}/credentials/revoke", s.handleRevokeCredential)
		if s.cfg.MediaGrantIssuer != nil {
			mux.HandleFunc("POST /gateway/admin/v1/gateways/{gateway_id}/children/{child_id}/streams/start", s.handleStartStream)
			mux.HandleFunc("POST /gateway/admin/v1/gateways/{gateway_id}/children/{child_id}/streams/stop", s.handleStopStream)
			mux.HandleFunc("POST /gateway/admin/v1/gateways/{gateway_id}/children/{child_id}/read-grants", s.handleIssueReadGrant)
		}
	}
	return mux
}

func (s *Server) allowEnrollIP(r *http.Request) bool {
	ip := remoteIP(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	lim, ok := s.ipEnrollLimiters[ip]
	if !ok {
		// <= 30 req/min per source IP
		lim = rate.NewLimiter(rate.Every(2*time.Second), 30)
		s.ipEnrollLimiters[ip] = lim
	}
	return lim.Allow()
}

func (s *Server) allowEnrollGateway(gwID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	lim, ok := s.gwEnrollLimiters[gwID]
	if !ok {
		// <= 10 req/min per gateway identity
		lim = rate.NewLimiter(rate.Every(6*time.Second), 10)
		s.gwEnrollLimiters[gwID] = lim
	}
	return lim.Allow()
}

func (s *Server) allowConnectGateway(gwID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	lim, ok := s.gwConnectLimiters[gwID]
	if !ok {
		// <= 6 attempts/min per gateway identity
		lim = rate.NewLimiter(rate.Every(10*time.Second), 6)
		s.gwConnectLimiters[gwID] = lim
	}
	return lim.Allow()
}

// handleEnroll implements POST /gateway/v1/enroll with strict anti-enumeration:
//   1. Reject browser Origin header with 403 FORBIDDEN.
//   2. Per-IP rate limit (429 RATE_LIMITED).
//   3. Strict JSON schema decode (400 INVALID).
//   4. Constant-time mTLS cert / fingerprint / credential_version / gateway_id auth
//      BEFORE evaluating 403/409/426; any failure returns identical 401 UNAUTHORIZED.
//   5. Per-gateway rate limit (429 RATE_LIMITED).
//   6. Protocol version negotiation (426 UNSUPPORTED_VERSION; no downgrade).
//   7. Return 201 with single-use opaque connection token (<= 60s TTL).
func verifyActiveCredential(peer PeerIdentity, cred CredentialRecord, gwID string, now time.Time) bool {
	gwMatch := constantTimeEqualString(peer.GatewayID, gwID) && constantTimeEqualString(cred.GatewayID, gwID)
	sanMatch := constantTimeEqualString(cred.SANURI, ExpectedSANURI(gwID))
	fpMatch := constantTimeEqualString(cred.CertFingerprintSHA256, peer.CertFingerprintSHA256)
	active := cred.State == "active" && cred.RevokedAt == nil && !now.Before(cred.NotBefore) && !now.After(cred.NotAfter)
	return gwMatch && sanMatch && fpMatch && active
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	if r.Header.Get("Origin") != "" {
		writeError(w, http.StatusForbidden, "FORBIDDEN")
		return
	}
	if !s.allowEnrollIP(r) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	var req EnrollmentRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil || !req.ValidateStructure() {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}

	now := s.now().UTC()
	peer, ok := ExtractPeerIdentity(r.TLS, now)
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	cred, err := s.cfg.Store.GetCredentialByFingerprint(r.Context(), peer.CertFingerprintSHA256)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "AUTHORITY_UNAVAILABLE")
		return
	}
	// Constant-time identity checks; identical 401 for any failure.
	verMatch := cred.CredentialVersion == req.CredentialVersion
	if !verifyActiveCredential(peer, cred, req.GatewayID, now) || !verMatch {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}

	if !s.allowEnrollGateway(req.GatewayID) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
		return
	}
	selectedVersion, ok := req.NegotiatedEnrollmentVersion(s.cfg.AnalyticsEnabled)
	if !ok {
		writeError(w, http.StatusUpgradeRequired, "UNSUPPORTED_VERSION")
		return
	}

	token, err := generateOpaqueToken()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "AUTHORITY_UNAVAILABLE")
		return
	}
	expiresAt := now.Add(s.cfg.ConnectionTTL)
	if err := s.cfg.Store.SaveConnectionToken(r.Context(), ConnectionTokenRecord{
		TokenHash:             hashToken(token),
		GatewayID:             cred.GatewayID,
		CertFingerprintSHA256: peer.CertFingerprintSHA256,
		CredentialVersion:     cred.CredentialVersion,
		ExpiresAt:             expiresAt,
	}); err != nil {
		writeError(w, http.StatusServiceUnavailable, "AUTHORITY_UNAVAILABLE")
		return
	}
	writeJSON(w, http.StatusCreated, EnrollmentSuccess{
		GatewayID:       cred.GatewayID,
		SelectedVersion: selectedVersion,
		ConnectionToken: token,
		ExpiresAt:       FormatUTC(expiresAt),
	})
}

// handleConnect implements GET /gateway/v1/connect (mTLS WSS, subprotocol nexsutra.gateway.v1).
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	if r.Header.Get("Origin") != "" {
		writeError(w, http.StatusForbidden, "FORBIDDEN")
		return
	}
	token := extractBearerHeader(r.Header.Get("Authorization"))
	if len(token) < 32 || len(token) > 4096 {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	now := s.now().UTC()
	peer, ok := ExtractPeerIdentity(r.TLS, now)
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	cred, err := s.cfg.Store.GetCredentialByFingerprint(r.Context(), peer.CertFingerprintSHA256)
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnauthorized) {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
			return
		}
		// Database unavailability MUST return 503, never 401 (F07).
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE")
		return
	}
	if !verifyActiveCredential(peer, cred, peer.GatewayID, now) {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	if !s.allowConnectGateway(peer.GatewayID) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
		return
	}
	negotiatedSubproto := ""
	if s.cfg.AnalyticsEnabled && hasSubprotocol(r, SubprotocolV2) {
		negotiatedSubproto = SubprotocolV2
	} else if hasSubprotocol(r, Subprotocol) {
		negotiatedSubproto = Subprotocol
	} else {
		writeError(w, http.StatusUpgradeRequired, "UNSUPPORTED_VERSION")
		return
	}
	tokHash := hashToken(token)
	sessID := newID("sess")
	reg, hasSessionReg := s.cfg.Store.(SessionRegistry)
	if hasSessionReg {
		// Step 1 (S04/F07): Reserve token WITHOUT touching gateway_active_sessions or prior session.
		if err := reg.ReserveConnectionToken(r.Context(), tokHash, peer.GatewayID, peer.CertFingerprintSHA256, cred.CredentialVersion, sessID, DefaultTokenReservationTTL); err != nil {
			if errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrNotFound) {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
				return
			}
			writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE")
			return
		}
	} else {
		if err := s.cfg.Store.ConsumeConnectionToken(r.Context(), tokHash, peer.GatewayID, peer.CertFingerprintSHA256, cred.CredentialVersion, now); err != nil {
			if errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrNotFound) {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
				return
			}
			writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE")
			return
		}
	}

	// Step 2 (S04): Upgrade BEFORE fencing any healthy prior session.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols: []string{negotiatedSubproto},
	})
	if err != nil {
		if hasSessionReg {
			relCtx, relCancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = reg.ReleaseConnectionTokenReservation(relCtx, tokHash, sessID)
			relCancel()
		}
		return
	}
	conn.SetReadLimit(MaxMessageBytes)

	sessionCtx, cancel := context.WithCancel(r.Context())
	defer cancel()
	var authEpoch int64
	if hasSessionReg {
		// Step 3 (S04): Atomically consume reserved token, bump monotonic auth_epoch,
		// and activate session ONLY after websocket.Accept succeeded.
		active, err := reg.ActivateSession(r.Context(), tokHash, ActiveSessionRecord{
			GatewayID:             peer.GatewayID,
			SessionID:             sessID,
			CertFingerprintSHA256: peer.CertFingerprintSHA256,
			Subprotocol:           negotiatedSubproto,
		}, s.cfg.SessionLease)
		if err != nil {
			_ = conn.Close(websocket.StatusCode(CloseCodeFenced), "FENCED")
			return
		}
		now = active.ConnectedAt
		authEpoch = active.AuthEpoch
	}

	sess := &activeSession{
		sessionID:         sessID,
		gatewayID:         peer.GatewayID,
		subprotocol:       negotiatedSubproto,
		authEpoch:         authEpoch,
		credentialVersion: cred.CredentialVersion,
		certFingerprint:   peer.CertFingerprintSHA256,
		conn:              conn,
		cancel:            cancel,
		leaseUntil:        now.Add(s.cfg.SessionLease),
	}

	if s.beforeLocalInstall != nil {
		s.beforeLocalInstall(peer.GatewayID, authEpoch)
	}

	// Authoritative pre-install revalidation (F02): even if a cross-pod fencing
	// notification was delayed, missed, or unavailable, verify session + credential
	// authority before installing the local socket or sending hello/snapshot.
	if hasSessionReg {
		if err := s.validateAuthoritativeSession(sessionCtx, sess); err != nil {
			_ = conn.Close(websocket.StatusCode(CloseCodeFenced), "FENCED")
			return
		}
	}

	// Epoch- and watermark-aware local socket installation (F02): never allow an
	// older activation to overwrite or terminate a newer authorized session, or to
	// register after a higher-epoch fence notification arrived while the map was empty.
	s.mu.Lock()
	prior := s.sessions[peer.GatewayID]
	if (hasSessionReg && s.fenceEpoch[peer.GatewayID] > sess.authEpoch) || (prior != nil && prior.authEpoch > sess.authEpoch) {
		s.mu.Unlock()
		_ = conn.Close(websocket.StatusCode(CloseCodeFenced), "FENCED")
		return
	}
	if hasSessionReg && sess.authEpoch > s.fenceEpoch[peer.GatewayID] {
		s.fenceEpoch[peer.GatewayID] = sess.authEpoch
	}
	s.sessions[peer.GatewayID] = sess
	s.mu.Unlock()
	if prior != nil {
		go func(p *activeSession) {
			_ = p.conn.Close(websocket.StatusCode(CloseCodeFenced), "FENCED")
			p.cancel()
		}(prior)
	}

	defer func() {
		if hasSessionReg {
			fCtx, fCancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = reg.FenceSession(fCtx, peer.GatewayID, sess.sessionID)
			fCancel()
		}
		s.mu.Lock()
		if s.sessions[peer.GatewayID] == sess {
			delete(s.sessions, peer.GatewayID)
		}
		s.mu.Unlock()
		_ = conn.Close(websocket.StatusNormalClosure, "closed")
	}()

	// Re-check authority right before transmitting hello (F01/F02).
	if hasSessionReg {
		if err := s.validateAuthoritativeSession(sessionCtx, sess); err != nil {
			_ = conn.Close(websocket.StatusCode(CloseCodeFenced), "FENCED")
			return
		}
	}

	// Send hello before any commands or snapshots.
	helloPayload, _ := json.Marshal(map[string]any{
		"heartbeat_interval_s": int(s.cfg.HeartbeatInterval.Seconds()),
		"session_lease_s":      int(s.cfg.SessionLease.Seconds()),
		"max_children":         s.cfg.MaxChildren,
	})
	if err := sess.writeJSON(sessionCtx, MessageEnvelope{
		Version:   ProtocolVersion,
		Type:      "hello",
		GatewayID: sess.gatewayID,
		SessionID: sess.sessionID,
		Timestamp: FormatUTC(s.now()),
		Payload:   helloPayload,
	}); err != nil {
		return
	}

	// Send authoritative binding snapshot (empty snapshot clears all bindings).
	bindings, err := s.cfg.Store.ListActiveBindings(sessionCtx, sess.gatewayID)
	if err != nil {
		return
	}
	if err := s.sendBindingSnapshot(sessionCtx, sess, bindings); err != nil {
		return
	}
	// R5: Reconcile current analytics policies to newly connected v2 sessions.
	if sess.subprotocol == SubprotocolV2 && s.cfg.AnalyticsEnabled && s.cfg.EventStore != nil {
		for _, b := range bindings {
			if pol, pErr := s.cfg.EventStore.GetAnalyticsPolicy(sessionCtx, b.BindingID); pErr == nil {
				_ = s.sendAnalyticsPolicyToSession(sessionCtx, sess, pol)
			}
		}
	}

	// Inbound control frame limiter: 32 msg/s sustained, 64 burst.
	msgLimiter := rate.NewLimiter(rate.Limit(32), 64)
	for {
		if sess.leaseExpired(s.now()) {
			_ = conn.Close(websocket.StatusCode(CloseCodeLeaseExpired), "LEASE_EXPIRED")
			return
		}
		readCtx, readCancel := context.WithTimeout(sessionCtx, s.cfg.SessionLease)
		msgType, raw, err := conn.Read(readCtx)
		readCancel()
		if err != nil {
			if errors.Is(readCtx.Err(), context.DeadlineExceeded) {
				_ = conn.Close(websocket.StatusCode(CloseCodeLeaseExpired), "LEASE_EXPIRED")
			}
			return
		}
		if msgType != websocket.MessageText || !msgLimiter.Allow() {
			_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
			return
		}
		// For nexsutra.gateway.v2 sessions, dispatch v2 envelopes ("version": "v2")
		// for analytics_v1 messages while keeping v1 control messages unchanged (§5.1).
		if sess.subprotocol == SubprotocolV2 && s.cfg.AnalyticsEnabled && s.cfg.EventStore != nil {
			var probe struct {
				Version json.RawMessage `json:"version"`
				Type    string          `json:"type"`
			}
			if json.Unmarshal(raw, &probe) == nil && string(probe.Version) == `"v2"` {
				var envV2 MessageEnvelopeV2
				if err := DecodeStrictJSON(raw, MaxMessageBytes, &envV2); err != nil || !envV2.ValidateCommon() || envV2.GatewayID != sess.gatewayID || envV2.SessionID != sess.sessionID {
					_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
					return
				}
				switch envV2.Type {
				case "child_motion_event":
					var payload ChildMotionEventPayload
					if err := DecodeStrictJSON(envV2.Payload, MaxMessageBytes, &payload); err != nil {
						_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
						return
					}
					ack, err := s.cfg.EventStore.IssueMotionEventGrant(sessionCtx, sess.gatewayID, sess.certFingerprint, sess.sessionID, sess.authEpoch, payload)
					if err != nil {
						ack = ChildMotionEventAckPayload{EventID: payload.EventID, Status: "REJECTED", ReasonCode: CodeServiceUnavailable}
					}
					ackRaw, _ := json.Marshal(ack)
					if err := sess.writeJSONV2(sessionCtx, MessageEnvelopeV2{
						Version:   EnrollmentVersionV2,
						Type:      "child_motion_event_ack",
						GatewayID: sess.gatewayID,
						SessionID: sess.sessionID,
						Timestamp: FormatUTC(s.now()),
						Payload:   ackRaw,
					}); err != nil {
						return
					}
					continue
				case "event_status_request":
					var payload EventStatusRequestPayload
					if err := DecodeStrictJSON(envV2.Payload, MaxMessageBytes, &payload); err != nil {
						_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
						return
					}
					resp, err := s.cfg.EventStore.GetEventStatus(sessionCtx, sess.gatewayID, sess.certFingerprint, sess.sessionID, sess.authEpoch, payload)
					if err != nil {
						resp = EventStatusResponsePayload{EventID: payload.EventID, State: EventStateRejected, ReasonCode: CodeServiceUnavailable}
					}
					respRaw, _ := json.Marshal(resp)
					if err := sess.writeJSONV2(sessionCtx, MessageEnvelopeV2{
						Version:   EnrollmentVersionV2,
						Type:      "event_status_response",
						GatewayID: sess.gatewayID,
						SessionID: sess.sessionID,
						Timestamp: FormatUTC(s.now()),
						Payload:   respRaw,
					}); err != nil {
						return
					}
					continue
				case "analytics_policy_ack":
					var payload AnalyticsPolicyAckPayload
					if err := DecodeStrictJSON(envV2.Payload, MaxMessageBytes, &payload); err != nil || !payload.Validate() {
						_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
						return
					}
					if s.cfg.OnSessionMessage != nil {
						s.cfg.OnSessionMessage(sess.gatewayID, sess.sessionID, envV2.Type)
					}
					continue
				default:
					_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
					return
				}
			}
		}
		var env MessageEnvelope
		if err := DecodeStrictJSON(raw, MaxMessageBytes, &env); err != nil || !env.ValidateCommon() {
			_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
			return
		}
		if env.GatewayID != sess.gatewayID || env.SessionID != sess.sessionID {
			_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
			return
		}
		switch env.Type {
		case "heartbeat":
			var hb struct {
				BootID string `json:"boot_id"`
				Seq    int64  `json:"seq"`
			}
			if err := DecodeStrictJSON(env.Payload, MaxMessageBytes, &hb); err != nil || !SafeIdentifier(hb.BootID) || hb.Seq < 0 {
				_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
				return
			}
			// Authoritative lease extension via SessionRegistry (F01): NEVER fall back
			// to local-only extension if DB rejects or is unavailable. Emit heartbeat
			// telemetry ONLY after authoritative validation succeeds.
			var rem time.Duration
			if hasSessionReg {
				active, err := reg.ExtendSessionLease(sessionCtx, sess.gatewayID, sess.sessionID, sess.certFingerprint, s.cfg.SessionLease)
				if err != nil {
					code := CloseCodeFenced
					reason := "FENCED"
					if errors.Is(err, ErrUnauthorized) {
						code = CloseCodeLeaseExpired
						reason = "LEASE_EXPIRED"
					}
					_ = conn.Close(websocket.StatusCode(code), reason)
					return
				}
				rem = time.Until(active.LeaseUntil)
				if rem < 0 {
					rem = 0
				}
				sess.mu.Lock()
				sess.leaseUntil = active.LeaseUntil
				sess.mu.Unlock()
			} else {
				rem = sess.extendLease(s.now(), s.cfg.SessionLease)
			}
			if s.cfg.OnSessionMessage != nil {
				s.cfg.OnSessionMessage(sess.gatewayID, sess.sessionID, "heartbeat")
			}
			ackPayload, _ := json.Marshal(map[string]any{
				"seq":                hb.Seq,
				"lease_remaining_ms": rem.Milliseconds(),
			})
			if err := sess.writeJSON(sessionCtx, MessageEnvelope{
				Version:   ProtocolVersion,
				Type:      "heartbeat_ack",
				GatewayID: sess.gatewayID,
				SessionID: sess.sessionID,
				Timestamp: FormatUTC(s.now()),
				Payload:   ackPayload,
			}); err != nil {
				return
			}
			if s.cfg.OnSessionMessage != nil {
				s.cfg.OnSessionMessage(sess.gatewayID, sess.sessionID, "heartbeat_ack")
			}
		case "snapshot_applied", "snapshot_rejected", "child_observation", "command_ack", "command_result":
			if hasSessionReg {
				if err := s.validateAuthoritativeSession(sessionCtx, sess); err != nil {
					_ = conn.Close(websocket.StatusCode(CloseCodeFenced), "FENCED")
					return
				}
			}
			if s.cfg.OnSessionMessage != nil {
				s.cfg.OnSessionMessage(sess.gatewayID, sess.sessionID, env.Type)
			}
		case "child_motion_event":
			if sess.subprotocol != SubprotocolV2 || !s.cfg.AnalyticsEnabled || s.cfg.EventStore == nil {
				_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
				return
			}
			var payload ChildMotionEventPayload
			if err := DecodeStrictJSON(env.Payload, MaxMessageBytes, &payload); err != nil {
				_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
				return
			}
			ack, err := s.cfg.EventStore.IssueMotionEventGrant(sessionCtx, sess.gatewayID, sess.certFingerprint, sess.sessionID, sess.authEpoch, payload)
			if err != nil {
				ack = ChildMotionEventAckPayload{EventID: payload.EventID, Status: "REJECTED", ReasonCode: CodeServiceUnavailable}
			}
			ackRaw, _ := json.Marshal(ack)
			if err := sess.writeJSON(sessionCtx, MessageEnvelope{
				Version:   ProtocolVersion,
				Type:      "child_motion_event_ack",
				GatewayID: sess.gatewayID,
				SessionID: sess.sessionID,
				Timestamp: FormatUTC(s.now()),
				Payload:   ackRaw,
			}); err != nil {
				return
			}
		case "event_status_request":
			if sess.subprotocol != SubprotocolV2 || !s.cfg.AnalyticsEnabled || s.cfg.EventStore == nil {
				_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
				return
			}
			var payload EventStatusRequestPayload
			if err := DecodeStrictJSON(env.Payload, MaxMessageBytes, &payload); err != nil {
				_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
				return
			}
			resp, err := s.cfg.EventStore.GetEventStatus(sessionCtx, sess.gatewayID, sess.certFingerprint, sess.sessionID, sess.authEpoch, payload)
			if err != nil {
				resp = EventStatusResponsePayload{EventID: payload.EventID, State: EventStateRejected, ReasonCode: CodeServiceUnavailable}
			}
			respRaw, _ := json.Marshal(resp)
			if err := sess.writeJSON(sessionCtx, MessageEnvelope{
				Version:   ProtocolVersion,
				Type:      "event_status_response",
				GatewayID: sess.gatewayID,
				SessionID: sess.sessionID,
				Timestamp: FormatUTC(s.now()),
				Payload:   respRaw,
			}); err != nil {
				return
			}
		case "analytics_policy_ack":
			if sess.subprotocol != SubprotocolV2 || !s.cfg.AnalyticsEnabled || s.cfg.EventStore == nil {
				_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
				return
			}
			var payload AnalyticsPolicyAckPayload
			if err := DecodeStrictJSON(env.Payload, MaxMessageBytes, &payload); err != nil || !payload.Validate() {
				_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
				return
			}
			if s.cfg.OnSessionMessage != nil {
				s.cfg.OnSessionMessage(sess.gatewayID, sess.sessionID, env.Type)
			}
		default:
			// Server->gateway types received from gateway are protocol violations.
			_ = conn.Close(websocket.StatusCode(CloseCodeProtocolError), "PROTOCOL_ERROR")
			return
		}
	}
}

func (s *Server) sendAnalyticsPolicyToSession(ctx context.Context, sess *activeSession, pol AnalyticsPolicyRecord) error {
	if sess == nil || sess.subprotocol != SubprotocolV2 {
		return nil
	}
	payload, err := json.Marshal(AnalyticsPolicyUpdatePayload{
		ChildID:           pol.ChildID,
		BindingRevision:   pol.BindingRevision,
		AnalyticsEnabled:  pol.AnalyticsEnabled,
		MaskPolicyVersion: pol.MaskPolicyVersion,
		CooldownSeconds:   pol.CooldownSeconds,
		MaskRegions:       nonNilRects(pol.MaskRegions),
		ExclusionRegions:  nonNilRects(pol.ExclusionRegions),
	})
	if err != nil {
		return err
	}
	return sess.writeJSONV2(ctx, MessageEnvelopeV2{
		Version:   EnrollmentVersionV2,
		Type:      "analytics_policy_update",
		GatewayID: sess.gatewayID,
		SessionID: sess.sessionID,
		Timestamp: FormatUTC(s.now()),
		Payload:   payload,
	})
}

func (s *Server) pushAnalyticsPolicyUpdate(ctx context.Context, pol AnalyticsPolicyRecord) {
	s.mu.Lock()
	sess := s.sessions[pol.GatewayID]
	s.mu.Unlock()
	if sess == nil || sess.subprotocol != SubprotocolV2 {
		return
	}
	_ = s.sendAnalyticsPolicyToSession(ctx, sess, pol)
}

func (s *Server) sendBindingSnapshot(ctx context.Context, sess *activeSession, bindings []BindingRecord) error {
	if err := s.validateAuthoritativeSession(ctx, sess); err != nil {
		return err
	}
	snapshotID := newID("snap")
	type entry struct {
		LocalSourceID   string           `json:"local_source_id"`
		ChildID         string           `json:"child_id"`
		BindingRevision int64            `json:"binding_revision"`
		Profiles        []ProfileBinding `json:"profiles"`
	}
	pages := 1
	if len(bindings) > 0 {
		pages = (len(bindings) + MaxBindingsPerPage - 1) / MaxBindingsPerPage
	}
	for page := 0; page < pages; page++ {
		start := page * MaxBindingsPerPage
		end := start + MaxBindingsPerPage
		if end > len(bindings) {
			end = len(bindings)
		}
		entries := make([]entry, 0, max(0, end-start))
		for i := start; i < end; i++ {
			entries = append(entries, entry{
				LocalSourceID:   bindings[i].LocalSourceID,
				ChildID:         bindings[i].ChildID,
				BindingRevision: bindings[i].BindingRevision,
				Profiles:        bindings[i].Profiles,
			})
		}
		payload, _ := json.Marshal(map[string]any{
			"snapshot_id":   snapshotID,
			"page":          page,
			"page_count":    pages,
			"final":         page == pages-1,
			"expires_in_ms": 60000,
			"entries":       entries,
		})
		if err := sess.writeJSON(ctx, MessageEnvelope{
			Version:   ProtocolVersion,
			Type:      "binding_snapshot",
			GatewayID: sess.gatewayID,
			SessionID: sess.sessionID,
			Timestamp: FormatUTC(s.now()),
			Payload:   payload,
		}); err != nil {
			return err
		}
	}
	return nil
}

// RevokeGatewaySession sends revoke_gateway and closes the active WSS with 4002 REVOKED.
func (s *Server) RevokeGatewaySession(ctx context.Context, gatewayID, reason string) {
	s.mu.Lock()
	sess := s.sessions[gatewayID]
	delete(s.sessions, gatewayID)
	s.mu.Unlock()
	if sess != nil {
		payload, _ := json.Marshal(map[string]string{"reason": reason})
		_ = sess.writeJSON(ctx, MessageEnvelope{
			Version:   ProtocolVersion,
			Type:      "revoke_gateway",
			GatewayID: gatewayID,
			SessionID: sess.sessionID,
			Timestamp: FormatUTC(s.now()),
			Payload:   payload,
		})
		go func(s *activeSession) {
			_ = s.conn.Close(websocket.StatusCode(CloseCodeRevoked), "REVOKED")
			s.cancel()
		}(sess)
	}
	if s.cfg.MediaRevoker != nil {
		_ = s.cfg.MediaRevoker.RevokeGatewayMedia(ctx, gatewayID)
	}
}

// RevokeChildSession notifies an active gateway session to stop one child.
func (s *Server) RevokeChildSession(ctx context.Context, gatewayID, childID string, bindingRevision int64, reason string) {
	s.mu.Lock()
	sess := s.sessions[gatewayID]
	s.mu.Unlock()
	if sess != nil && s.validateAuthoritativeSession(ctx, sess) == nil {
		payload, _ := json.Marshal(map[string]string{"reason": reason})
		_ = sess.writeJSON(ctx, MessageEnvelope{
			Version:         ProtocolVersion,
			Type:            "revoke_child",
			GatewayID:       gatewayID,
			SessionID:       sess.sessionID,
			Timestamp:       FormatUTC(s.now()),
			ChildID:         childID,
			BindingRevision: bindingRevision,
			Payload:         payload,
		})
	}
	if s.cfg.MediaRevoker != nil {
		_ = s.cfg.MediaRevoker.RevokeChildMedia(ctx, gatewayID, childID)
	}
}

func (s *Server) authAdmin(w http.ResponseWriter, r *http.Request) (AdminActor, string, bool) {
	actor, err := s.cfg.AdminAuthorizer.Authorize(r)
	if err != nil || !SafeIdentifier(actor.ActorID) || !SafeIdentifier(actor.TenantID) {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return AdminActor{}, "", false
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !SafeIdentifier(key) {
		writeError(w, http.StatusBadRequest, "INVALID")
		return AdminActor{}, "", false
	}
	return actor, key, true
}

func (s *Server) handleCreateBinding(w http.ResponseWriter, r *http.Request) {
	actor, idem, ok := s.authAdmin(w, r)
	if !ok {
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	if replayed := s.checkIdempotency(w, r, actor.ActorID, "create_binding", idem, body); replayed {
		return
	}
	var req CreateBindingRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil || !req.Validate() {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	now := s.now().UTC()
	bindingID := newID("bind")
	audit := AuditEvent{
		EventID:     newID("evt"),
		EventType:   "binding.approved",
		OccurredAt:  FormatUTC(now),
		ActorID:     actor.ActorID,
		ActorRole:   actor.Role,
		TenantID:    actor.TenantID,
		SiteID:      req.SiteID,
		GatewayID:   req.GatewayID,
		ChildID:     req.ChildID,
		BindingID:   bindingID,
		OldRevision: 0,
		NewRevision: 1,
		Outcome:     "succeeded",
		ReasonCode:  req.OperatorConfirmationRef,
	}
	rec, err := s.cfg.Store.CreateBinding(r.Context(), BindingRecord{
		BindingID:               bindingID,
		GatewayID:               req.GatewayID,
		TenantID:                actor.TenantID,
		SiteID:                  req.SiteID,
		LocalSourceID:           req.LocalSourceID,
		ChildID:                 req.ChildID,
		Profiles:                req.Profiles,
		OperatorConfirmationRef: req.OperatorConfirmationRef,
		UpdatedAt:               now,
	}, audit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.respondWithIdempotency(w, r, actor.ActorID, "create_binding", idem, body, http.StatusCreated, rec.ToResponse())
}

func (s *Server) handleUpdateBinding(w http.ResponseWriter, r *http.Request) {
	actor, idem, ok := s.authAdmin(w, r)
	if !ok {
		return
	}
	bindingID := r.PathValue("binding_id")
	if !SafeIdentifier(bindingID) {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	if replayed := s.checkIdempotency(w, r, actor.ActorID, "update_binding", idem, body); replayed {
		return
	}
	var req UpdateBindingRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil || !req.Validate() {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	now := s.now().UTC()
	audit := AuditEvent{
		EventID:    newID("evt"),
		EventType:  "binding.rebound",
		OccurredAt: FormatUTC(now),
		ActorID:    actor.ActorID,
		ActorRole:  actor.Role,
		TenantID:   actor.TenantID,
		BindingID:  bindingID,
		Outcome:    "succeeded",
		ReasonCode: req.OperatorConfirmationRef,
	}
	rec, err := s.cfg.Store.UpdateBinding(r.Context(), bindingID, req.ExpectedBindingRevision, req.Profiles, req.OperatorConfirmationRef, audit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.respondWithIdempotency(w, r, actor.ActorID, "update_binding", idem, body, http.StatusOK, rec.ToResponse())
}

func (s *Server) handleRevokeBinding(w http.ResponseWriter, r *http.Request) {
	actor, idem, ok := s.authAdmin(w, r)
	if !ok {
		return
	}
	bindingID := r.PathValue("binding_id")
	if !SafeIdentifier(bindingID) {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	if replayed := s.checkIdempotency(w, r, actor.ActorID, "revoke_binding", idem, body); replayed {
		return
	}
	var req RevokeBindingRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil || !req.Validate() {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	now := s.now().UTC()
	audit := AuditEvent{
		EventID:    newID("evt"),
		EventType:  "binding.revoked",
		OccurredAt: FormatUTC(now),
		ActorID:    actor.ActorID,
		ActorRole:  actor.Role,
		TenantID:   actor.TenantID,
		BindingID:  bindingID,
		Outcome:    "succeeded",
		ReasonCode: req.Reason,
	}
	rec, err := s.cfg.Store.RevokeBinding(r.Context(), bindingID, req.ExpectedBindingRevision, req.Reason, audit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.RevokeChildSession(r.Context(), rec.GatewayID, rec.ChildID, rec.BindingRevision, req.Reason)
	s.respondWithIdempotency(w, r, actor.ActorID, "revoke_binding", idem, body, http.StatusOK, rec.ToResponse())
}

func (s *Server) handleIssueCredential(w http.ResponseWriter, r *http.Request) {
	actor, idem, ok := s.authAdmin(w, r)
	if !ok {
		return
	}
	if s.cfg.CertSigner == nil {
		writeError(w, http.StatusServiceUnavailable, "AUDIT_UNAVAILABLE")
		return
	}
	gatewayID := r.PathValue("gateway_id")
	if !SafeIdentifier(gatewayID) {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	if replayed := s.checkIdempotency(w, r, actor.ActorID, "issue_credential", idem, body); replayed {
		return
	}
	var req IssueCredentialRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil || !req.Validate() {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	now := s.now().UTC()
	signed, err := s.cfg.CertSigner.SignGatewayCSR(gatewayID, req.CSRPEM, req.ValidityDays, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	audit := AuditEvent{
		EventID:               newID("evt"),
		EventType:             "gateway_credential.issued",
		OccurredAt:            FormatUTC(now),
		ActorID:               actor.ActorID,
		ActorRole:             actor.Role,
		TenantID:              actor.TenantID,
		SiteID:                "site-default",
		GatewayID:             gatewayID,
		CertFingerprintSHA256: signed.CertFingerprintSHA256,
		Outcome:               "succeeded",
		ReasonCode:            req.Reason,
	}
	rec, err := s.cfg.Store.IssueCredential(r.Context(), CredentialRecord{
		GatewayID:             gatewayID,
		TenantID:              actor.TenantID,
		SiteID:                "site-default",
		CertFingerprintSHA256: signed.CertFingerprintSHA256,
		SerialNumber:          signed.SerialNumber,
		SANURI:                signed.SANURI,
		State:                 "active",
		NotBefore:             signed.NotBefore,
		NotAfter:              signed.NotAfter,
	}, audit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.respondWithIdempotency(w, r, actor.ActorID, "issue_credential", idem, body, http.StatusCreated, rec.ToResponse(signed.CertPEM))
}

func (s *Server) handleRotateCredential(w http.ResponseWriter, r *http.Request) {
	actor, idem, ok := s.authAdmin(w, r)
	if !ok {
		return
	}
	if s.cfg.CertSigner == nil {
		writeError(w, http.StatusServiceUnavailable, "AUDIT_UNAVAILABLE")
		return
	}
	gatewayID := r.PathValue("gateway_id")
	if !SafeIdentifier(gatewayID) {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	if replayed := s.checkIdempotency(w, r, actor.ActorID, "rotate_credential", idem, body); replayed {
		return
	}
	var req RotateCredentialRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil || !req.Validate() {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	now := s.now().UTC()
	signed, err := s.cfg.CertSigner.SignGatewayCSR(gatewayID, req.CSRPEM, req.ValidityDays, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	audit := AuditEvent{
		EventID:               newID("evt"),
		EventType:             "gateway_credential.rotated",
		OccurredAt:            FormatUTC(now),
		ActorID:               actor.ActorID,
		ActorRole:             actor.Role,
		TenantID:              actor.TenantID,
		SiteID:                "site-default",
		GatewayID:             gatewayID,
		CertFingerprintSHA256: signed.CertFingerprintSHA256,
		Outcome:               "succeeded",
		ReasonCode:            req.Reason,
	}
	nextCred := CredentialRecord{
		GatewayID:             gatewayID,
		TenantID:              actor.TenantID,
		SiteID:                "site-default",
		CertFingerprintSHA256: signed.CertFingerprintSHA256,
		SerialNumber:          signed.SerialNumber,
		SANURI:                signed.SANURI,
		State:                 "active",
		NotBefore:             signed.NotBefore,
		NotAfter:              signed.NotAfter,
	}
	var (
		rec        CredentialRecord
		revokedFPs []string
	)
	if rot, ok := s.cfg.Store.(RevokedFingerprintsRotator); ok {
		rec, revokedFPs, err = rot.RotateCredentialWithRevoked(r.Context(), gatewayID, req.ExpectedCredentialVersion, nextCred, req.RevokePreviousImmediately, audit)
	} else {
		rec, err = s.cfg.Store.RotateCredential(r.Context(), gatewayID, req.ExpectedCredentialVersion, nextCred, req.RevokePreviousImmediately, audit)
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if req.RevokePreviousImmediately {
		// DB session fencing for revoked credentials is atomic inside RotateCredential (F03/F04).
		// Local WS cleanup and media revocation target ONLY the exact fingerprints
		// revoked by this committed transaction — never fingerprint inequality (F04, R01).
		for _, rfp := range revokedFPs {
			s.cleanupRevokedCredential(r.Context(), gatewayID, rfp, "rotated")
		}
	}
	s.respondWithIdempotency(w, r, actor.ActorID, "rotate_credential", idem, body, http.StatusOK, rec.ToResponse(signed.CertPEM))
}

// HandleSessionFence records the monotonic per-gateway fence watermark and
// terminates a local transport socket when a remote pod fences gatewayID at
// authEpoch (PG LISTEN/NOTIFY handler; F01/F02).
func (s *Server) HandleSessionFence(gatewayID string, authEpoch int64) {
	s.mu.Lock()
	if authEpoch > s.fenceEpoch[gatewayID] {
		s.fenceEpoch[gatewayID] = authEpoch
	}
	sess := s.sessions[gatewayID]
	if sess != nil && sess.authEpoch < authEpoch {
		delete(s.sessions, gatewayID)
	} else {
		sess = nil
	}
	s.mu.Unlock()
	if sess != nil {
		go func(old *activeSession) {
			_ = old.conn.Close(websocket.StatusCode(CloseCodeFenced), "FENCED")
			old.cancel()
		}(sess)
	}
}

// RevokeGatewayCredentialSession performs post-commit local transport cleanup
// and scoped media revocation for a credential fingerprint that has already
// been atomically revoked in Store (F03, F04, R01).
func (s *Server) RevokeGatewayCredentialSession(ctx context.Context, gatewayID, fingerprint, reason string) {
	s.cleanupRevokedCredential(ctx, gatewayID, fingerprint, reason)
}

func (s *Server) cleanupRevokedCredential(ctx context.Context, gatewayID, fingerprint, reason string) {
	s.mu.Lock()
	sess := s.sessions[gatewayID]
	matchesSession := sess != nil && (fingerprint == "" || constantTimeEqualString(sess.certFingerprint, fingerprint))
	if matchesSession {
		delete(s.sessions, gatewayID)
	}
	s.mu.Unlock()
	if matchesSession {
		go func(old *activeSession) {
			payload, _ := json.Marshal(map[string]string{"reason": reason})
			wCtx, wCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = old.writeJSON(wCtx, MessageEnvelope{
				Version:   ProtocolVersion,
				Type:      "revoke_gateway",
				GatewayID: gatewayID,
				SessionID: old.sessionID,
				Timestamp: FormatUTC(s.now()),
				Payload:   payload,
			})
			wCancel()
			_ = old.conn.Close(websocket.StatusCode(CloseCodeRevoked), "REVOKED")
			old.cancel()
		}(sess)
	}
	if s.cfg.MediaRevoker != nil {
		if fpRevoker, ok := s.cfg.MediaRevoker.(FingerprintMediaRevoker); ok && fingerprint != "" {
			_ = fpRevoker.RevokeCredentialMedia(ctx, gatewayID, fingerprint)
			return
		}
		if matchesSession || sess == nil {
			_ = s.cfg.MediaRevoker.RevokeGatewayMedia(ctx, gatewayID)
		}
	}
}

func (s *Server) handleRevokeCredential(w http.ResponseWriter, r *http.Request) {
	actor, idem, ok := s.authAdmin(w, r)
	if !ok {
		return
	}
	gatewayID := r.PathValue("gateway_id")
	if !SafeIdentifier(gatewayID) {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	if replayed := s.checkIdempotency(w, r, actor.ActorID, "revoke_credential", idem, body); replayed {
		return
	}
	var req RevokeCredentialRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil || !req.Validate() {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	now := s.now().UTC()
	audit := AuditEvent{
		EventID:               newID("evt"),
		EventType:             "gateway_credential.revoked",
		OccurredAt:            FormatUTC(now),
		ActorID:               actor.ActorID,
		ActorRole:             actor.Role,
		TenantID:              actor.TenantID,
		SiteID:                "site-default",
		GatewayID:             gatewayID,
		CertFingerprintSHA256: req.CertFingerprintSHA256,
		Outcome:               "succeeded",
		ReasonCode:            req.Reason,
	}
	rec, err := s.cfg.Store.RevokeCredential(r.Context(), gatewayID, req.ExpectedCredentialVersion, req.CertFingerprintSHA256, audit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.RevokeGatewayCredentialSession(r.Context(), gatewayID, req.CertFingerprintSHA256, "revoked")
	s.respondWithIdempotency(w, r, actor.ActorID, "revoke_credential", idem, body, http.StatusOK, rec.ToResponse(""))
}

func (s *Server) checkIdempotency(w http.ResponseWriter, r *http.Request, actorID, op, key string, body []byte) bool {
	rec, ok, err := s.cfg.Store.GetIdempotency(r.Context(), actorID, op, key)
	if err != nil || !ok {
		return false
	}
	sum := sha256.Sum256(body)
	if rec.RequestHash != sum {
		writeError(w, http.StatusConflict, "CONFLICT")
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(rec.StatusCode)
	_, _ = w.Write(rec.ResponseBody)
	return true
}

func (s *Server) respondWithIdempotency(w http.ResponseWriter, r *http.Request, actorID, op, key string, reqBody []byte, status int, resp any) {
	raw, err := json.Marshal(resp)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL")
		return
	}
	_ = s.cfg.Store.PutIdempotency(r.Context(), IdempotencyRecord{
		ActorID:      actorID,
		Operation:    op,
		Key:          key,
		RequestHash:  sha256.Sum256(reqBody),
		StatusCode:   status,
		ResponseBody: raw,
		ExpiresAt:    s.now().UTC().Add(s.cfg.IdempotencyTTL),
	})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND")
	case errors.Is(err, ErrDuplicateBinding):
		writeError(w, http.StatusConflict, "DUPLICATE_BINDING")
	case errors.Is(err, ErrStaleRevision):
		writeError(w, http.StatusConflict, "STALE_REVISION")
	case errors.Is(err, ErrConflict):
		writeError(w, http.StatusConflict, "CONFLICT")
	case errors.Is(err, ErrAuditUnavailable):
		writeError(w, http.StatusServiceUnavailable, "AUDIT_UNAVAILABLE")
	default:
		writeError(w, http.StatusServiceUnavailable, "AUDIT_UNAVAILABLE")
	}
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, WireErrorBody{Error: WireErrorCode{Code: code}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func readBoundedBody(r *http.Request, limit int64) ([]byte, error) {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, ErrInvalidJSON
	}
	return data, nil
}

func generateOpaqueToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func extractBearerHeader(h string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(h, prefix) {
		return ""
	}
	tok := strings.TrimSpace(strings.TrimPrefix(h, prefix))
	if strings.ContainsAny(tok, " \t\r\n") {
		return ""
	}
	return tok
}

func hasSubprotocol(r *http.Request, target string) bool {
	for _, hdr := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, part := range strings.Split(hdr, ",") {
			if strings.TrimSpace(part) == target {
				return true
			}
		}
	}
	return false
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
