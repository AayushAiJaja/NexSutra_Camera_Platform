// Package media issues short-lived browser playback grants. It never proxies
// media bytes and keeps MediaMTX path configuration outside canonical Camera.
package media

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

	"isp_management_abstraction/internal/domain"
)

type CameraCatalog interface {
	List(context.Context) ([]domain.Camera, error)
	Get(context.Context, domain.CameraID) (domain.Camera, error)
	Profiles(context.Context, domain.CameraID) ([]domain.CameraProfile, error)
}

type Mapping struct {
	ProfileID              domain.CameraProfileID
	CameraID               domain.CameraID
	Path                   string
	SourceLabel            string
	AllowedDemoSubscribers []string
	AudioEnabled           bool
}

type PlaybackProtocol string

const PlaybackWebRTC PlaybackProtocol = "WEBRTC"

const (
	maxSessionLifetime   = time.Hour
	maxActiveSessions    = 10000
	mediaMTXListPageSize = 100
)

var mediaMTXUUIDPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Session struct {
	ID               string                 `json:"session_id"`
	CameraID         domain.CameraID        `json:"camera_id"`
	ProfileID        domain.CameraProfileID `json:"profile_id"`
	Protocol         PlaybackProtocol       `json:"protocol"`
	Status           string                 `json:"status"`
	MediaSourceLabel string                 `json:"media_source_label,omitempty"`
	PlaybackURL      string                 `json:"playback_url"`
	MediaCredential  string                 `json:"media_credential,omitempty"`
	CreatedAt        time.Time              `json:"created_at"`
	ExpiresAt        time.Time              `json:"expires_at"`
}

// PlaybackGrant is the authorization context bound to a short-lived bearer
// credential. It contains subscriber identity only; device publishing secrets
// are never part of this type.
type PlaybackGrant struct {
	SessionID    string
	BFFSessionID string
	PrincipalID  string
	TenantID     string
	CameraID     domain.CameraID
	ProfileID    domain.CameraProfileID
	Path         string
	ExpiresAt    time.Time
}

// MediaMTXAuthRequest matches the fields used by MediaMTX's HTTP auth callback.
type MediaMTXAuthRequest struct {
	Action   string `json:"action"`
	Path     string `json:"path"`
	Protocol string `json:"protocol"`
	ID       string `json:"id"`
	Token    string `json:"token"`
	User     string `json:"user"`
	Password string `json:"password"`
}

type mediaGrant struct {
	PlaybackGrant
	tokenHash            [32]byte
	credentialGeneration uint64
	revoked              bool
	mediaSessions        map[string]struct{}
}

// SessionTerminator lets deployment wiring connect grant revocation to the
// MediaMTX v3 WebRTC session kick API without coupling this package to a client.
type SessionTerminator interface {
	KickWebRTCSession(context.Context, string) error
}

type DemoCamera struct {
	Camera         domain.Camera `json:"camera"`
	AssignmentType string        `json:"assignment_type"`
}

type Service struct {
	catalog      CameraCatalog
	baseURL      *url.URL
	ttl          time.Duration
	mappings     map[domain.CameraID]map[domain.CameraProfileID]Mapping
	bySubscriber map[string]map[domain.CameraID]map[domain.CameraProfileID]struct{}
	mu           sync.Mutex
	sessions     map[string]Session
	grants       map[string]*mediaGrant
	grantByHash  map[[32]byte]string
	pendingKicks map[string]struct{}
	terminator   SessionTerminator
	expiryTimers map[string]*time.Timer
	now          func() time.Time
}

func NewService(catalog CameraCatalog, baseURL string, ttl time.Duration, mappings []Mapping) (*Service, error) {
	if catalog == nil {
		return nil, errors.New("camera catalog is required")
	}
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("MediaMTX WebRTC base URL must be an absolute HTTP(S) URL without credentials, query, or fragment")
	}
	if ttl <= 0 || ttl > maxSessionLifetime {
		return nil, errors.New("media session TTL must be positive and no more than one hour")
	}
	s := &Service{catalog: catalog, baseURL: parsed, ttl: ttl, mappings: make(map[domain.CameraID]map[domain.CameraProfileID]Mapping), bySubscriber: make(map[string]map[domain.CameraID]map[domain.CameraProfileID]struct{}), sessions: make(map[string]Session), grants: make(map[string]*mediaGrant), grantByHash: make(map[[32]byte]string), pendingKicks: make(map[string]struct{}), expiryTimers: make(map[string]*time.Timer), now: func() time.Time { return time.Now().UTC() }}
	pathOwners := make(map[string]domain.CameraID, len(mappings))
	for _, mapping := range mappings {
		if err := mapping.CameraID.Validate(); err != nil || !safePath(mapping.Path) {
			return nil, errors.New("media mappings require a canonical camera ID and safe path")
		}
		if mapping.ProfileID != "" {
			if err := mapping.ProfileID.Validate(); err != nil {
				return nil, errors.New("media mapping profile ID is invalid")
			}
		}
		if owner, exists := pathOwners[mapping.Path]; exists && owner != mapping.CameraID {
			return nil, errors.New("MediaMTX paths must not be shared across different cameras")
		}
		pathOwners[mapping.Path] = mapping.CameraID
		if s.mappings[mapping.CameraID] == nil {
			s.mappings[mapping.CameraID] = make(map[domain.CameraProfileID]Mapping)
		}
		if _, exists := s.mappings[mapping.CameraID][mapping.ProfileID]; exists {
			return nil, errors.New("media mapping camera/profile pairs must be unique")
		}
		mapping.AllowedDemoSubscribers = append([]string(nil), mapping.AllowedDemoSubscribers...)
		s.mappings[mapping.CameraID][mapping.ProfileID] = mapping
		for _, subscriber := range mapping.AllowedDemoSubscribers {
			subscriber = strings.TrimSpace(subscriber)
			if subscriber == "" {
				return nil, errors.New("demo subscriber ID must not be empty")
			}
			if s.bySubscriber[subscriber] == nil {
				s.bySubscriber[subscriber] = make(map[domain.CameraID]map[domain.CameraProfileID]struct{})
			}
			if s.bySubscriber[subscriber][mapping.CameraID] == nil {
				s.bySubscriber[subscriber][mapping.CameraID] = make(map[domain.CameraProfileID]struct{})
			}
			s.bySubscriber[subscriber][mapping.CameraID][mapping.ProfileID] = struct{}{}
		}
	}
	return s, nil
}

func safePath(path string) bool {
	if path == "" || path == "." || path == ".." {
		return false
	}
	for _, r := range path {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '_' && r != '-' && r != '.' {
			return false
		}
	}
	return true
}

// ListForDemoSubscriber returns only cameras explicitly assigned in lab config.
// The assignment is explicitly demo configuration, not discovered ownership.
func (s *Service) ListForDemoSubscriber(ctx context.Context, subscriberID string) ([]DemoCamera, error) {
	allowed := s.bySubscriber[strings.TrimSpace(subscriberID)]
	if len(allowed) == 0 {
		return []DemoCamera{}, nil
	}
	ids := make([]domain.CameraID, 0, len(allowed))
	for id := range allowed {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	result := make([]DemoCamera, 0, len(ids))
	var unavailable int
	for _, id := range ids {
		camera, err := s.catalog.Get(ctx, id)
		if err != nil {
			unavailable++
			continue
		}
		result = append(result, DemoCamera{Camera: camera, AssignmentType: "DEMO_CONFIGURED"})
	}
	if unavailable > 0 {
		if len(result) == 0 {
			return nil, domain.NewError(domain.ErrorUnavailable, "list demo cameras", "camera inventory", errors.New("configured cameras are unavailable"))
		}
		return result, domain.NewError(domain.ErrorPartial, "list demo cameras", "camera inventory", errors.New("one or more configured cameras are unavailable"))
	}
	return result, nil
}

// AllowsDemoSubscriber reports only the explicit lab playback assignment. It
// is not a production identity or authorization system.
func (s *Service) AllowsDemoSubscriber(subscriberID string, cameraID domain.CameraID) bool {
	return len(s.bySubscriber[strings.TrimSpace(subscriberID)][cameraID]) > 0
}

func (s *Service) Create(ctx context.Context, subscriberID string, cameraID domain.CameraID, profileID domain.CameraProfileID, preferred PlaybackProtocol) (Session, error) {
	if strings.TrimSpace(subscriberID) == "" {
		return Session{}, domain.NewError(domain.ErrorPermission, "authorize demo media session", "camera", errors.New("demo subscriber context is required"))
	}
	if _, mapped := s.mappings[cameraID]; !mapped {
		return Session{}, domain.NewError(domain.ErrorUnavailable, "resolve camera media", "camera", errors.New("camera has no configured media source"))
	}
	allowedProfiles := s.bySubscriber[strings.TrimSpace(subscriberID)][cameraID]
	if len(allowedProfiles) == 0 {
		return Session{}, domain.NewError(domain.ErrorPermission, "authorize demo media session", "camera", errors.New("camera is not assigned to this demo subscriber"))
	}
	return s.create(ctx, "demo:"+strings.TrimSpace(subscriberID), "development", cameraID, profileID, preferred, allowedProfiles, "")
}

// CreateAuthorized creates a media session after the caller's camera access
// policy has authorized the verified principal and tenant. It deliberately
// does not consult lab-only demo subscriber assignments.
func (s *Service) CreateAuthorized(ctx context.Context, principalID, tenantID string, cameraID domain.CameraID, profileID domain.CameraProfileID, preferred PlaybackProtocol) (Session, error) {
	return s.createAuthorized(ctx, "", principalID, tenantID, cameraID, profileID, preferred)
}

// CreateForSession creates a grant bound to one verified BFF session. Logout
// can then revoke only that browser session's grants, while owner revocation
// remains scoped to the camera policy.
func (s *Service) CreateForSession(ctx context.Context, bffSessionID, principalID, tenantID string, cameraID domain.CameraID, profileID domain.CameraProfileID, preferred PlaybackProtocol) (Session, error) {
	if strings.TrimSpace(bffSessionID) == "" {
		return Session{}, domain.NewError(domain.ErrorPermission, "create playback grant", "BFF session", errors.New("verified BFF session is required"))
	}
	return s.createAuthorized(ctx, bffSessionID, principalID, tenantID, cameraID, profileID, preferred)
}

func (s *Service) createAuthorized(ctx context.Context, bffSessionID, principalID, tenantID string, cameraID domain.CameraID, profileID domain.CameraProfileID, preferred PlaybackProtocol) (Session, error) {
	if strings.TrimSpace(principalID) == "" || strings.TrimSpace(tenantID) == "" {
		return Session{}, domain.NewError(domain.ErrorPermission, "create playback grant", "principal", errors.New("verified principal and tenant are required"))
	}
	return s.create(ctx, principalID, tenantID, cameraID, profileID, preferred, nil, bffSessionID)
}

func (s *Service) create(ctx context.Context, principalID, tenantID string, cameraID domain.CameraID, profileID domain.CameraProfileID, preferred PlaybackProtocol, allowedProfiles map[domain.CameraProfileID]struct{}, bffSessionID string) (Session, error) {
	profileMappings, mappedCamera := s.mappings[cameraID]
	if !mappedCamera {
		return Session{}, domain.NewError(domain.ErrorUnavailable, "resolve camera media", "camera", errors.New("camera has no configured media source"))
	}
	if preferred != "" && preferred != PlaybackWebRTC {
		return Session{}, domain.NewError(domain.ErrorUnsupported, "create media session", "camera", errors.New("only WEBRTC playback is configured"))
	}
	if err := profileID.Validate(); err != nil {
		return Session{}, err
	}
	camera, err := s.catalog.Get(ctx, cameraID)
	if err != nil {
		return Session{}, err
	}
	profiles, err := s.catalog.Profiles(ctx, cameraID)
	if err != nil {
		return Session{}, err
	}
	validProfile := false
	for _, profile := range profiles {
		if profile.ID == profileID && profile.CameraID == camera.ID {
			validProfile = true
			break
		}
	}
	if !validProfile {
		return Session{}, domain.NewError(domain.ErrorInvalid, "create media session", "camera profile", errors.New("profile is not available for the canonical camera"))
	}
	mapping, mapped := profileMappings[profileID]
	if !mapped {
		mapping, mapped = profileMappings[""]
	}
	if !mapped {
		return Session{}, domain.NewError(domain.ErrorUnavailable, "resolve camera media", "camera", errors.New("camera profile has no configured media source"))
	}
	_, exactProfileAllowed := allowedProfiles[profileID]
	_, allProfilesAllowed := allowedProfiles[""]
	if allowedProfiles != nil && !exactProfileAllowed && !allProfilesAllowed {
		return Session{}, domain.NewError(domain.ErrorPermission, "authorize demo media session", "camera", errors.New("camera profile is not assigned to this demo subscriber"))
	}
	idBytes := make([]byte, 24)
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(idBytes); err != nil {
		return Session{}, errors.New("generate media session identifier")
	}
	if _, err := rand.Read(tokenBytes); err != nil {
		return Session{}, errors.New("generate playback credential")
	}
	id := base64.RawURLEncoding.EncodeToString(idBytes)
	credential := base64.RawURLEncoding.EncodeToString(tokenBytes)
	now := s.now().UTC()
	playbackURL := *s.baseURL
	playbackURL.Path = strings.TrimRight(playbackURL.Path, "/") + "/" + url.PathEscape(mapping.Path)
	query := playbackURL.Query()
	query.Set("autoplay", strconv.FormatBool(!mapping.AudioEnabled))
	query.Set("muted", strconv.FormatBool(!mapping.AudioEnabled))
	query.Set("playsInline", "true")
	playbackURL.RawQuery = query.Encode()
	session := Session{ID: id, CameraID: cameraID, ProfileID: profileID, Protocol: PlaybackWebRTC, Status: "ISSUED", MediaSourceLabel: mapping.SourceLabel, PlaybackURL: playbackURL.String(), MediaCredential: credential, CreatedAt: now, ExpiresAt: now.Add(s.ttl)}
	grant := &mediaGrant{PlaybackGrant: PlaybackGrant{SessionID: id, BFFSessionID: bffSessionID, PrincipalID: principalID, TenantID: tenantID, CameraID: cameraID, ProfileID: profileID, Path: mapping.Path, ExpiresAt: session.ExpiresAt}, tokenHash: sha256.Sum256([]byte(credential)), mediaSessions: make(map[string]struct{})}
	s.mu.Lock()
	var expiredIDs []string
	for id, existing := range s.sessions {
		if !now.Before(existing.ExpiresAt) {
			expiredIDs = append(expiredIDs, s.revokeLocked(id)...)
		}
	}
	if len(s.sessions) >= maxActiveSessions {
		s.mu.Unlock()
		return Session{}, domain.NewError(domain.ErrorUnavailable, "create media session", "media session", errors.New("active media session limit reached"))
	}
	storedSession := session
	storedSession.MediaCredential = ""
	s.sessions[session.ID] = storedSession
	s.grants[session.ID] = grant
	s.grantByHash[grant.tokenHash] = session.ID
	s.scheduleExpiryLocked(session.ID, session.ExpiresAt)
	terminator := s.terminator
	s.mu.Unlock()
	if err := s.kick(ctx, terminator, expiredIDs); err != nil {
		return Session{}, domain.NewError(domain.ErrorUnavailable, "terminate expired playback", "media session", err)
	}
	return session, nil
}

// RenewedCredential is a one-time replacement bearer for the same authorized
// WHEP resource. Renewal extends only the current lease and never recreates an
// expired or revoked grant.
type RenewedCredential struct {
	Credential string    `json:"media_credential"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// RenewForSession atomically rotates a grant credential and its short lease
// without creating another MediaMTX reader. The caller must re-check the BFF
// session and current camera policy before calling this method.
func (s *Service) RenewForSession(ctx context.Context, sessionID, bffSessionID, principalID, tenantID string, cameraID domain.CameraID) (RenewedCredential, error) {
	if err := ctx.Err(); err != nil {
		return RenewedCredential{}, err
	}
	if sessionID == "" || bffSessionID == "" || principalID == "" || tenantID == "" || cameraID.Validate() != nil {
		return RenewedCredential{}, errors.New("verified session and camera scope are required")
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return RenewedCredential{}, errors.New("generate renewed playback credential")
	}
	credential := base64.RawURLEncoding.EncodeToString(tokenBytes)
	newHash := sha256.Sum256([]byte(credential))
	now := s.now().UTC()
	s.mu.Lock()
	grant := s.grants[sessionID]
	stored, exists := s.sessions[sessionID]
	if grant == nil || !exists || grant.revoked || grant.BFFSessionID != bffSessionID || grant.PrincipalID != principalID || grant.TenantID != tenantID || grant.CameraID != cameraID || !now.Before(grant.ExpiresAt) || !now.Before(stored.ExpiresAt) {
		var ids []string
		terminator := s.terminator
		if grant != nil && (!now.Before(grant.ExpiresAt) || !now.Before(stored.ExpiresAt)) {
			ids = s.revokeLocked(sessionID)
		}
		s.mu.Unlock()
		_ = s.kick(ctx, terminator, ids)
		return RenewedCredential{}, errors.New("playback grant is expired, revoked, or belongs to another session")
	}
	if len(grant.mediaSessions) != 1 {
		s.mu.Unlock()
		return RenewedCredential{}, errors.New("playback grant has no unique active WHEP reader")
	}
	newExpiry := now.Add(s.ttl)
	if timer := s.expiryTimers[sessionID]; timer != nil {
		timer.Stop()
	}
	delete(s.grantByHash, grant.tokenHash)
	grant.tokenHash = newHash
	grant.credentialGeneration++
	grant.ExpiresAt = newExpiry
	s.grantByHash[newHash] = sessionID
	stored.ExpiresAt = newExpiry
	s.sessions[sessionID] = stored
	s.scheduleExpiryLocked(sessionID, newExpiry)
	s.mu.Unlock()
	return RenewedCredential{Credential: credential, ExpiresAt: newExpiry}, nil
}

func (s *Service) scheduleExpiryLocked(sessionID string, expiresAt time.Time) {
	generation := uint64(0)
	if grant := s.grants[sessionID]; grant != nil {
		generation = grant.credentialGeneration
	}
	s.expiryTimers[sessionID] = time.AfterFunc(time.Until(expiresAt), func() { s.expireGrantGeneration(sessionID, generation) })
}

// Get returns only an active in-memory API media session.
func (s *Service) Get(sessionID string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[sessionID]
	if !ok {
		return Session{}, domain.NewError(domain.ErrorNotFound, "read media session", "media session", nil)
	}
	if !s.now().Before(session.ExpiresAt) {
		s.revokeLocked(sessionID)
		return Session{}, domain.NewError(domain.ErrorStale, "read media session", "media session", errors.New("media session expired"))
	}
	return session, nil
}

// GetForSession returns non-secret metadata only when the grant belongs to the
// caller's BFF session. Bearers are returned only by initial creation and
// successful renewal, both through no-store responses.
func (s *Service) GetForSession(sessionID, bffSessionID string) (Session, error) {
	if sessionID == "" || bffSessionID == "" {
		return Session{}, domain.NewError(domain.ErrorNotFound, "read media session", "media session", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	session, exists := s.sessions[sessionID]
	grant := s.grants[sessionID]
	if !exists || grant == nil || grant.revoked || grant.BFFSessionID != bffSessionID {
		return Session{}, domain.NewError(domain.ErrorNotFound, "read media session", "media session", nil)
	}
	if !s.now().Before(session.ExpiresAt) {
		s.revokeLocked(sessionID)
		return Session{}, domain.NewError(domain.ErrorStale, "read media session", "media session", errors.New("media session expired"))
	}
	session.MediaCredential = ""
	return session, nil
}

// AuthorizeMediaMTXRead validates one MediaMTX external-auth request and binds
// the resulting MediaMTX session ID to the grant for later termination.
func (s *Service) AuthorizeMediaMTXRead(ctx context.Context, request MediaMTXAuthRequest) (PlaybackGrant, error) {
	if err := ctx.Err(); err != nil {
		return PlaybackGrant{}, err
	}
	if request.Action != "read" || request.Protocol != "webrtc" || request.Token == "" || !safePath(request.Path) || !validMediaMTXUUID(request.ID) {
		return PlaybackGrant{}, errors.New("unsupported or incomplete MediaMTX auth request")
	}
	hash := sha256.Sum256([]byte(request.Token))
	s.mu.Lock()
	sessionID, ok := s.grantByHash[hash]
	if !ok {
		s.mu.Unlock()
		return PlaybackGrant{}, errors.New("invalid playback credential")
	}
	grant := s.grants[sessionID]
	if grant == nil || grant.revoked || subtle.ConstantTimeCompare(grant.tokenHash[:], hash[:]) != 1 || grant.Path != request.Path || !s.now().Before(grant.ExpiresAt) {
		var ids []string
		var terminator SessionTerminator
		if grant != nil && !s.now().Before(grant.ExpiresAt) {
			ids = s.revokeLocked(sessionID)
			terminator = s.terminator
		}
		s.mu.Unlock()
		_ = s.kick(ctx, terminator, ids)
		return PlaybackGrant{}, errors.New("playback grant is expired, revoked, or scoped to another path")
	}
	if len(grant.mediaSessions) > 0 {
		if _, sameReader := grant.mediaSessions[request.ID]; !sameReader {
			s.mu.Unlock()
			return PlaybackGrant{}, errors.New("playback grant is already bound to another WHEP reader")
		}
	} else {
		grant.mediaSessions[request.ID] = struct{}{}
	}
	result := grant.PlaybackGrant
	s.mu.Unlock()
	return result, nil
}

// RevokeCredential immediately invalidates a bearer credential and kicks any
// attached WebRTC sessions when a terminator has been wired by the application.
func (s *Service) RevokeCredential(ctx context.Context, credential string) error {
	if credential == "" {
		return errors.New("playback credential is required")
	}
	hash := sha256.Sum256([]byte(credential))
	s.mu.Lock()
	id, ok := s.grantByHash[hash]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	ids := s.revokeLocked(id)
	terminator := s.terminator
	s.mu.Unlock()
	return s.kick(ctx, terminator, ids)
}

// RevokePrincipal invalidates every grant belonging to a verified principal
// and tenant, suitable for BFF logout/session invalidation hooks.
func (s *Service) RevokePrincipal(ctx context.Context, principalID, tenantID string) error {
	return s.revokeMatching(ctx, func(g *mediaGrant) bool { return g.PrincipalID == principalID && g.TenantID == tenantID })
}

// RevokeBFFSession terminates only grants created by one BFF session.
func (s *Service) RevokeBFFSession(ctx context.Context, bffSessionID string) error {
	if strings.TrimSpace(bffSessionID) == "" {
		return errors.New("BFF session identifier is required")
	}
	return s.revokeMatching(ctx, func(g *mediaGrant) bool { return g.BFFSessionID == bffSessionID })
}

// RevokeForSession releases one media grant only when it belongs to the
// authenticated BFF session. It is used for an explicit viewer stop.
func (s *Service) RevokeForSession(ctx context.Context, sessionID, bffSessionID string) error {
	if sessionID == "" || bffSessionID == "" {
		return errors.New("media and BFF session identifiers are required")
	}
	s.mu.Lock()
	grant := s.grants[sessionID]
	if grant == nil {
		s.mu.Unlock()
		return nil
	}
	if grant.BFFSessionID != bffSessionID {
		s.mu.Unlock()
		return errors.New("media grant belongs to another BFF session")
	}
	ids := s.revokeLocked(sessionID)
	terminator := s.terminator
	s.mu.Unlock()
	return s.kick(ctx, terminator, ids)
}

// RevokeCamera invalidates every playback grant scoped to a camera, suitable
// for ownership revocation and camera decommission hooks.
func (s *Service) RevokeCamera(ctx context.Context, cameraID domain.CameraID) error {
	return s.revokeMatching(ctx, func(g *mediaGrant) bool { return g.CameraID == cameraID })
}

// RevokePrincipalCamera invalidates only one subscriber's grant for a camera,
// leaving other authorized viewers and tenants untouched.
func (s *Service) RevokePrincipalCamera(ctx context.Context, principalID, tenantID string, cameraID domain.CameraID) error {
	return s.revokeMatching(ctx, func(g *mediaGrant) bool {
		return g.PrincipalID == principalID && g.TenantID == tenantID && g.CameraID == cameraID
	})
}

func (s *Service) revokeMatching(ctx context.Context, match func(*mediaGrant) bool) error {
	s.mu.Lock()
	var ids []string
	for id, grant := range s.grants {
		if match(grant) {
			ids = append(ids, s.revokeLocked(id)...)
		}
	}
	terminator := s.terminator
	s.mu.Unlock()
	return s.kick(ctx, terminator, ids)
}

func (s *Service) revokeLocked(sessionID string) []string {
	if timer := s.expiryTimers[sessionID]; timer != nil {
		timer.Stop()
		delete(s.expiryTimers, sessionID)
	}
	grant := s.grants[sessionID]
	if grant == nil {
		delete(s.sessions, sessionID)
		return nil
	}
	grant.revoked = true
	delete(s.grantByHash, grant.tokenHash)
	delete(s.grants, sessionID)
	delete(s.sessions, sessionID)
	ids := make([]string, 0, len(grant.mediaSessions))
	for id := range grant.mediaSessions {
		ids = append(ids, id)
		s.pendingKicks[id] = struct{}{}
	}
	return ids
}

func (s *Service) expireGrant(sessionID string) { s.expireGrantGeneration(sessionID, 0) }

func (s *Service) expireGrantGeneration(sessionID string, generation uint64) {
	s.mu.Lock()
	session, ok := s.sessions[sessionID]
	grant := s.grants[sessionID]
	if !ok || grant == nil || grant.credentialGeneration != generation {
		s.mu.Unlock()
		return
	}
	if s.now().Before(session.ExpiresAt) {
		// Timer deadlines use the wall clock while grant timestamps are stored
		// in UTC. If the system clock moves backward after scheduling, the timer
		// can fire before the grant's wall-clock expiry. Reschedule so the grant
		// still receives an expiry callback instead of remaining live indefinitely.
		s.scheduleExpiryLocked(sessionID, session.ExpiresAt)
		s.mu.Unlock()
		return
	}
	ids := s.revokeLocked(sessionID)
	terminator := s.terminator
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.kick(ctx, terminator, ids)
}

// RunMaintenance retries session kicks that failed during expiry, logout, or
// ownership revocation. It exits when the owning camera server shuts down.
func (s *Service) RunMaintenance(ctx context.Context, interval time.Duration) {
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
			kickCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = s.RetryPendingKicks(kickCtx)
			cancel()
		}
	}
}

func (s *Service) kick(ctx context.Context, terminator SessionTerminator, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if terminator == nil {
		return errors.New("active MediaMTX session termination is not configured")
	}
	var failures []string
	for _, id := range ids {
		if err := terminator.KickWebRTCSession(ctx, id); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", id, err))
		} else {
			s.mu.Lock()
			delete(s.pendingKicks, id)
			s.mu.Unlock()
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("one or more MediaMTX sessions could not be terminated: %s", strings.Join(failures, "; "))
	}
	return nil
}

// SetSessionTerminator wires the MediaMTX v3 WebRTC kick API implementation.
func (s *Service) SetSessionTerminator(terminator SessionTerminator) {
	s.mu.Lock()
	s.terminator = terminator
	s.mu.Unlock()
}

// HTTPWebRTCSessionKicker calls MediaMTX's supported session termination API.
type HTTPWebRTCSessionKicker struct {
	baseURL  *url.URL
	username string
	password string
	client   *http.Client
}

func NewHTTPWebRTCSessionKicker(apiBaseURL, username, password string, client *http.Client) (*HTTPWebRTCSessionKicker, error) {
	u, err := url.Parse(strings.TrimSpace(apiBaseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("MediaMTX API base URL must be absolute HTTP(S) without credentials, query, or fragment")
	}
	if strings.TrimSpace(username) == "" || password == "" {
		return nil, errors.New("MediaMTX API service username and password are required")
	}
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	return &HTTPWebRTCSessionKicker{baseURL: u, username: username, password: password, client: client}, nil
}

func (k *HTTPWebRTCSessionKicker) KickWebRTCSession(ctx context.Context, sessionID string) error {
	if !validMediaMTXUUID(sessionID) {
		return errors.New("invalid MediaMTX WebRTC session ID")
	}
	u := *k.baseURL
	u.Path = strings.TrimRight(u.Path, "/") + "/v3/webrtcsessions/kick/" + url.PathEscape(sessionID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(k.username, k.password)
	resp, err := k.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("MediaMTX kick API returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// ReconcileProtectedWebRTCSessions fails closed after a platform restart by
// terminating every MediaMTX WebRTC session on a configured protected camera
// path. MediaMTX's list API does not expose a grant identifier, so existing
// sessions cannot be proven to belong to a still-valid grant. Publishing and
// sessions on paths outside protectedPaths are left untouched.
func (k *HTTPWebRTCSessionKicker) ReconcileProtectedWebRTCSessions(ctx context.Context, protectedPaths []string) error {
	paths := make(map[string]struct{}, len(protectedPaths))
	for _, path := range protectedPaths {
		if !safePath(path) {
			return fmt.Errorf("invalid protected MediaMTX path %q", path)
		}
		paths[path] = struct{}{}
	}
	if len(paths) == 0 {
		return nil
	}
	const (
		reconcileTimeout = 15 * time.Second
		maxKickRounds    = 3
		verifyDelay      = 100 * time.Millisecond
	)
	reconcileCtx, cancel := context.WithTimeout(ctx, reconcileTimeout)
	defer cancel()
	for round := 0; round <= maxKickRounds; round++ {
		staleIDs, err := k.protectedNonPublishSessionIDs(reconcileCtx, paths)
		if err != nil {
			return err
		}
		if len(staleIDs) == 0 {
			return nil
		}
		if round == maxKickRounds {
			return fmt.Errorf("MediaMTX still reports %d protected non-publish sessions after reconciliation", len(staleIDs))
		}
		for _, id := range staleIDs {
			if err := k.KickWebRTCSession(reconcileCtx, id); err != nil {
				return fmt.Errorf("terminate stale MediaMTX WebRTC session %s: %w", id, err)
			}
		}
		timer := time.NewTimer(verifyDelay)
		select {
		case <-reconcileCtx.Done():
			timer.Stop()
			return reconcileCtx.Err()
		case <-timer.C:
		}
	}
	return errors.New("MediaMTX WebRTC session reconciliation exceeded retry limit")
}

type mediaMTXWebRTCSession struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	State string `json:"state"`
}

type mediaMTXWebRTCSessionPage struct {
	ItemCount int                     `json:"itemCount"`
	PageCount int                     `json:"pageCount"`
	Items     []mediaMTXWebRTCSession `json:"items"`
}

func (k *HTTPWebRTCSessionKicker) protectedNonPublishSessionIDs(ctx context.Context, paths map[string]struct{}) ([]string, error) {
	const maxPages = 10000
	var allItems []mediaMTXWebRTCSession
	var expectedItemCount = -1
	var pageCount = -1
	for page := 0; page < maxPages; page++ {
		payload, err := k.listWebRTCSessionPage(ctx, page)
		if err != nil {
			return nil, err
		}
		if payload.PageCount < 0 || payload.PageCount > maxPages || page >= max(1, payload.PageCount) {
			return nil, fmt.Errorf("invalid MediaMTX WebRTC session pagination: page %d of %d", page, payload.PageCount)
		}
		if page == 0 {
			pageCount = payload.PageCount
			expectedItemCount = payload.ItemCount
		} else if payload.PageCount != pageCount || payload.ItemCount != expectedItemCount {
			return nil, errors.New("MediaMTX WebRTC session pagination changed during enumeration")
		}
		for _, item := range payload.Items {
			if !validMediaMTXUUID(item.ID) || !safePath(item.Path) || item.State == "" {
				return nil, errors.New("MediaMTX returned an invalid WebRTC session record")
			}
			allItems = append(allItems, item)
		}
		if page+1 >= max(1, pageCount) {
			break
		}
	}
	if pageCount < 0 || len(allItems) != expectedItemCount {
		return nil, fmt.Errorf("MediaMTX WebRTC session item count mismatch: reported %d, enumerated %d", expectedItemCount, len(allItems))
	}
	expectedPages := 0
	if expectedItemCount > 0 {
		expectedPages = (expectedItemCount + mediaMTXListPageSize - 1) / mediaMTXListPageSize
	}
	if pageCount != expectedPages && !(expectedItemCount == 0 && pageCount == 1) {
		return nil, fmt.Errorf("MediaMTX WebRTC session page count mismatch: reported %d, expected %d", pageCount, expectedPages)
	}
	seenIDs := make(map[string]struct{}, len(allItems))
	var staleIDs []string
	for _, item := range allItems {
		if _, duplicate := seenIDs[item.ID]; duplicate {
			return nil, errors.New("MediaMTX returned a duplicate WebRTC session ID")
		}
		seenIDs[item.ID] = struct{}{}
		if _, protected := paths[item.Path]; protected && item.State != "publish" {
			staleIDs = append(staleIDs, item.ID)
		}
	}
	return staleIDs, nil
}

func (k *HTTPWebRTCSessionKicker) listWebRTCSessionPage(ctx context.Context, page int) (mediaMTXWebRTCSessionPage, error) {
	u := *k.baseURL
	u.Path = strings.TrimRight(u.Path, "/") + "/v3/webrtcsessions/list"
	query := u.Query()
	query.Set("page", strconv.Itoa(page))
	query.Set("itemsPerPage", strconv.Itoa(mediaMTXListPageSize))
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return mediaMTXWebRTCSessionPage{}, err
	}
	req.SetBasicAuth(k.username, k.password)
	resp, err := k.client.Do(req)
	if err != nil {
		return mediaMTXWebRTCSessionPage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mediaMTXWebRTCSessionPage{}, fmt.Errorf("MediaMTX WebRTC session list API returned HTTP %d", resp.StatusCode)
	}
	const maxListResponseBytes = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxListResponseBytes+1))
	if err != nil {
		return mediaMTXWebRTCSessionPage{}, fmt.Errorf("read MediaMTX WebRTC session list: %w", err)
	}
	if len(body) > maxListResponseBytes {
		return mediaMTXWebRTCSessionPage{}, errors.New("MediaMTX WebRTC session list response exceeds size limit")
	}
	var payload mediaMTXWebRTCSessionPage
	if err := json.Unmarshal(body, &payload); err != nil {
		return mediaMTXWebRTCSessionPage{}, fmt.Errorf("decode MediaMTX WebRTC session list: %w", err)
	}
	if payload.ItemCount < 0 || payload.PageCount < 0 || payload.Items == nil || len(payload.Items) > mediaMTXListPageSize || payload.ItemCount < len(payload.Items) {
		return mediaMTXWebRTCSessionPage{}, errors.New("MediaMTX returned invalid WebRTC session list shape")
	}
	return payload, nil
}

func validMediaMTXUUID(value string) bool { return mediaMTXUUIDPattern.MatchString(value) }

func (s *Service) ActiveGrantCount() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.grants) }

// ProtectedPaths returns the unique configured MediaMTX paths controlled by
// this service. Callers use this exact set for startup session reconciliation.
func (s *Service) ProtectedPaths() []string {
	paths := make(map[string]struct{})
	for _, profiles := range s.mappings {
		for _, mapping := range profiles {
			paths[mapping.Path] = struct{}{}
		}
	}
	result := make([]string, 0, len(paths))
	for path := range paths {
		result = append(result, path)
	}
	sort.Strings(result)
	return result
}

// AllowsPublishPath limits the separate publisher credential to paths owned by
// configured camera media mappings. Subscriber grants never authorize publish.
func (s *Service) AllowsPublishPath(path string) bool {
	if !safePath(path) {
		return false
	}
	for _, profiles := range s.mappings {
		for _, mapping := range profiles {
			if mapping.Path == path {
				return true
			}
		}
	}
	return false
}

// PendingTerminationIDs reports MediaMTX session IDs whose termination failed
// or has not yet been wired. Call RetryPendingKicks after restoring the API.
func (s *Service) PendingTerminationIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.pendingKicks))
	for id := range s.pendingKicks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (s *Service) RetryPendingKicks(ctx context.Context) error {
	s.mu.Lock()
	ids := make([]string, 0, len(s.pendingKicks))
	for id := range s.pendingKicks {
		ids = append(ids, id)
	}
	terminator := s.terminator
	s.mu.Unlock()
	return s.kick(ctx, terminator, ids)
}
