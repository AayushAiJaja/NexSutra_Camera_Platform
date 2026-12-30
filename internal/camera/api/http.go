// Package cameraapi owns the camera platform's canonical HTTP routes. It has
// no dependency on ISP inventory, telemetry, diagnostics, or adapter packages.
package cameraapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"isp_management_abstraction/internal/adapters"
	cameracatalog "isp_management_abstraction/internal/camera/catalog"
	"isp_management_abstraction/internal/camera/identity"
	"isp_management_abstraction/internal/camera/media"
	"isp_management_abstraction/internal/camera/ownership"
	"isp_management_abstraction/internal/domain"
)

type CameraService interface {
	List(context.Context) ([]domain.Camera, error)
	Get(context.Context, domain.CameraID) (domain.Camera, error)
	Profiles(context.Context, domain.CameraID) ([]domain.CameraProfile, error)
	Capabilities(context.Context, domain.CameraID) ([]domain.CameraCapability, error)
}
type MediaService interface {
	CreateAuthorized(context.Context, string, string, domain.CameraID, domain.CameraProfileID, media.PlaybackProtocol) (media.Session, error)
	CreateForSession(context.Context, string, string, string, domain.CameraID, domain.CameraProfileID, media.PlaybackProtocol) (media.Session, error)
	RenewForSession(context.Context, string, string, string, string, domain.CameraID) (media.RenewedCredential, error)
	Get(string) (media.Session, error)
	GetForSession(string, string) (media.Session, error)
	AuthorizeMediaMTXRead(context.Context, media.MediaMTXAuthRequest) (media.PlaybackGrant, error)
	RevokePrincipal(context.Context, string, string) error
	RevokeBFFSession(context.Context, string) error
	RevokeForSession(context.Context, string, string) error
	RevokeCamera(context.Context, domain.CameraID) error
	RevokePrincipalCamera(context.Context, string, string, domain.CameraID) error
	RevokeCredential(context.Context, string) error
	AllowsPublishPath(string) bool
}

// AccessRevocationPolicy is implemented by policies whose grants can be
// changed at runtime, allowing ownership revocation to deny new playback before
// active media sessions are terminated.
type AccessRevocationPolicy interface {
	RevokeCameraAccess(context.Context, string, string, domain.CameraID) error
}

// ControlService is the platform-facing, transport-neutral camera control
// boundary. Implementations may route to a simulator or an authenticated
// device connection; subscriber identity is deliberately not passed to it.
type ControlService = cameracatalog.ControlService

// AuthorizationPolicy is the camera platform's minimal access contract. It
// authorizes a verified principal/tenant tuple for a canonical camera and can
// report dependency failures so protected routes fail closed visibly.
type AuthorizationPolicy interface {
	AllowsCamera(context.Context, identity.Principal, domain.CameraID) (bool, error)
}

// OwnershipService is the narrow subscriber claim and self-release contract.
// Principal and tenant values come only from identity.PrincipalFromContext.
type OwnershipService interface {
	Claim(context.Context, string, []byte, string, string, string, string) (ownership.Owner, error)
	Revoke(context.Context, string, string, string, string, string, string) error
}

type AccessGrant struct {
	PrincipalID string
	TenantID    string
	CameraID    domain.CameraID
}

// ConfiguredAccessPolicy is an explicit allow-list policy suitable for
// deployment configuration and isolated development fixtures. A durable
// ownership source can implement AuthorizationPolicy without changing routes.
type ConfiguredAccessPolicy struct {
	mu     sync.RWMutex
	grants map[string]map[domain.CameraID]struct{}
}

func NewConfiguredAccessPolicy(grants []AccessGrant) (*ConfiguredAccessPolicy, error) {
	p := &ConfiguredAccessPolicy{grants: make(map[string]map[domain.CameraID]struct{})}
	tenantByCamera := make(map[domain.CameraID]string)
	for _, grant := range grants {
		if strings.TrimSpace(grant.PrincipalID) == "" || strings.TrimSpace(grant.TenantID) == "" || grant.CameraID.Validate() != nil {
			return nil, errors.New("camera access grant requires principal, tenant, and canonical camera identifiers")
		}
		if tenant, exists := tenantByCamera[grant.CameraID]; exists && tenant != grant.TenantID {
			return nil, errors.New("a camera cannot be granted across multiple tenants")
		}
		tenantByCamera[grant.CameraID] = grant.TenantID
		key := grant.PrincipalID + "\x00" + grant.TenantID
		if p.grants[key] == nil {
			p.grants[key] = make(map[domain.CameraID]struct{})
		}
		p.grants[key][grant.CameraID] = struct{}{}
	}
	return p, nil
}

func (p *ConfiguredAccessPolicy) AllowsCamera(_ context.Context, principal identity.Principal, cameraID domain.CameraID) (bool, error) {
	if p == nil || principal.ID == "" || principal.Tenant == "" || cameraID.Validate() != nil {
		return false, nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, ok := p.grants[principal.ID+"\x00"+principal.Tenant][cameraID]
	return ok, nil
}

func (p *ConfiguredAccessPolicy) RevokeCameraAccess(_ context.Context, principalID, tenantID string, cameraID domain.CameraID) error {
	if p == nil || strings.TrimSpace(principalID) == "" || strings.TrimSpace(tenantID) == "" || cameraID.Validate() != nil {
		return errors.New("principal, tenant, and canonical camera identifiers are required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key := principalID + "\x00" + tenantID
	delete(p.grants[key], cameraID)
	if len(p.grants[key]) == 0 {
		delete(p.grants, key)
	}
	return nil
}

type Handler struct {
	cameras         CameraService
	media           MediaService
	control         ControlService
	authorization   AuthorizationPolicy
	sessionMu       sync.Mutex
	sessionOwners   map[string]string
	mediaAuthSecret string
	mediaMTXAuth    MediaMTXAuthConfig
	ownership       OwnershipService
	claimMu         sync.Mutex
	claimAttempts   map[string]claimAttemptWindow
	ownershipAccess   sync.RWMutex
	gatewayReadGrants GatewayReadGrantIssuer
	routes            http.Handler
}

type claimAttemptWindow struct {
	started time.Time
	count   int
}

// MediaMTXAuthConfig holds credentials used only for the MediaMTX callback.
// API and publisher credentials are distinct from subscriber bearer grants.
type MediaMTXAuthConfig struct {
	CallbackSecret    string
	APIUsername       string
	APIPassword       string
	PublisherUsername string
	PublisherPassword string
}

func NewHandler(cameras CameraService, mediaService MediaService, control ControlService) *Handler {
	return NewHandlerWithAuthorization(cameras, mediaService, control, nil)
}

func NewHandlerWithAuthorization(cameras CameraService, mediaService MediaService, control ControlService, authorization AuthorizationPolicy) *Handler {
	return NewHandlerWithMediaMTXAuth(cameras, mediaService, control, authorization, "")
}

// NewHandlerWithMediaMTXAuth mounts the MediaMTX HTTP auth callback only when a
// deployment secret is configured. The callback intentionally does not depend
// on the subscriber's BFF cookie; MediaMTX authenticates with its own callback
// secret, then the presented grant is checked against the live camera policy.
func NewHandlerWithMediaMTXAuth(cameras CameraService, mediaService MediaService, control ControlService, authorization AuthorizationPolicy, callbackSecret string) *Handler {
	return NewHandlerWithMediaMTXAuthConfig(cameras, mediaService, control, authorization, MediaMTXAuthConfig{CallbackSecret: callbackSecret})
}

func NewHandlerWithMediaMTXAuthConfig(cameras CameraService, mediaService MediaService, control ControlService, authorization AuthorizationPolicy, authConfig MediaMTXAuthConfig) *Handler {
	return NewHandlerWithOwnership(cameras, mediaService, control, authorization, authConfig, nil)
}

func NewHandlerWithOwnership(cameras CameraService, mediaService MediaService, control ControlService, authorization AuthorizationPolicy, authConfig MediaMTXAuthConfig, ownershipService OwnershipService) *Handler {
	mux := http.NewServeMux()
	h := &Handler{cameras: cameras, media: mediaService, control: control, authorization: authorization, sessionOwners: make(map[string]string), mediaAuthSecret: authConfig.CallbackSecret, mediaMTXAuth: authConfig, ownership: ownershipService, claimAttempts: make(map[string]claimAttemptWindow)}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready\n"))
	})
	if cameras != nil {
		h.registerCameras(mux)
	}
	if ownershipService != nil {
		h.registerOwnership(mux)
	}
	mux.HandleFunc("POST /api/v1/cameras/{cameraId}/gateway-read-grants", h.handleCreateGatewayReadGrant)
	if mediaService != nil {
		h.registerMedia(mux)
		if authConfig.CallbackSecret != "" {
			mux.HandleFunc("POST /internal/media/authorize", h.authorizeMediaMTX)
		}
	}
	if control != nil && mediaService != nil {
		h.registerControl(mux)
	}
	h.routes = mux
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.routes.ServeHTTP(w, r) }

// RevokePrincipalMedia is the lifecycle seam for BFF logout. Identity wiring
// should call this after invalidating the server-side session.
func (h *Handler) RevokePrincipalMedia(ctx context.Context, principalID, tenantID string) error {
	if h.media == nil {
		return nil
	}
	return h.media.RevokePrincipal(ctx, principalID, tenantID)
}

// RevokeSessionMedia terminates grants bound to one authenticated browser
// session, without disrupting another session for the same subscriber.
func (h *Handler) RevokeSessionMedia(ctx context.Context, bffSessionID string) error {
	var firstErr error
	if h.media != nil {
		if err := h.media.RevokeBFFSession(ctx, bffSessionID); err != nil {
			firstErr = err
		}
	}
	if h.gatewayReadGrants != nil {
		if err := h.gatewayReadGrants.RevokeByBFFSession(ctx, bffSessionID); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// RevokeCameraMedia is the lifecycle seam for ownership revocation or camera
// decommission. The caller must update the authorization policy first.
func (h *Handler) RevokeCameraMedia(ctx context.Context, cameraID domain.CameraID) error {
	if h.media == nil {
		return nil
	}
	return h.media.RevokeCamera(ctx, cameraID)
}

// RevokeCameraAccess first removes authorization for new grants, then revokes
// matching issued credentials and terminates any attached MediaMTX sessions.
func (h *Handler) RevokeCameraAccess(ctx context.Context, principalID, tenantID string, cameraID domain.CameraID) error {
	policy, ok := h.authorization.(AccessRevocationPolicy)
	if !ok {
		return errors.New("configured camera authorization policy cannot revoke access dynamically")
	}
	if err := policy.RevokeCameraAccess(ctx, principalID, tenantID, cameraID); err != nil {
		return err
	}
	var errs []error
	if h.media != nil {
		if err := h.media.RevokePrincipalCamera(ctx, principalID, tenantID, cameraID); err != nil {
			errs = append(errs, err)
		}
	}
	if h.gatewayReadGrants != nil {
		if err := h.gatewayReadGrants.RevokeByPrincipalCamera(ctx, principalID, tenantID, string(cameraID)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (h *Handler) authorizeMediaMTX(w http.ResponseWriter, r *http.Request) {
	provided := r.URL.Query().Get("secret")
	if len(provided) != len(h.mediaAuthSecret) || subtle.ConstantTimeCompare([]byte(provided), []byte(h.mediaAuthSecret)) != 1 {
		apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "MediaMTX callback authentication failed")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var request media.MediaMTXAuthRequest
	if err := decodeMediaMTXRequest(r.Body, &request); err != nil {
		apiError(w, http.StatusBadRequest, "INVALID", "MediaMTX authorization request is invalid")
		return
	}
	switch request.Action {
	case "api":
		if !constantSecretEqual(request.User, h.mediaMTXAuth.APIUsername) || !constantSecretEqual(request.Password, h.mediaMTXAuth.APIPassword) {
			apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "MediaMTX API service authentication failed")
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	case "publish":
		if !constantSecretEqual(request.User, h.mediaMTXAuth.PublisherUsername) || !constantSecretEqual(request.Password, h.mediaMTXAuth.PublisherPassword) || !h.media.AllowsPublishPath(request.Path) {
			apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "MediaMTX publisher authentication failed")
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	case "read":
		// Subscriber bearer grants are accepted only for read over WebRTC.
	default:
		apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "MediaMTX action is not allowed")
		return
	}
	grant, err := h.media.AuthorizeMediaMTXRead(r.Context(), request)
	if err != nil {
		apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "playback credential is invalid or expired")
		return
	}
	principal := identity.Principal{ID: grant.PrincipalID, Tenant: grant.TenantID}
	allowed, policyErr := h.allows(r, principal, grant.CameraID)
	if policyErr != nil {
		apiError(w, http.StatusServiceUnavailable, "AUTHORIZATION_UNAVAILABLE", "camera authorization is temporarily unavailable")
		return
	}
	if !allowed {
		// Policy revocation invalidates the bearer immediately. RevokeCredential
		// also attempts to kick a session if MediaMTX supplied its session ID.
		if err := h.media.RevokeCredential(r.Context(), request.Token); err != nil {
			apiError(w, http.StatusServiceUnavailable, "MEDIA_TERMINATION_PENDING", "playback is denied but an active MediaMTX session could not be terminated")
			return
		}
		apiError(w, http.StatusForbidden, "FORBIDDEN", "playback grant is no longer authorized")
		return
	}
	w.WriteHeader(http.StatusOK)
}

func constantSecretEqual(provided, expected string) bool {
	return expected != "" && len(provided) == len(expected) && subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

func (h *Handler) registerCameras(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/cameras", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		limit, err := parseLimit(r.URL.Query().Get("limit"))
		if err != nil {
			apiError(w, 400, "INVALID", "limit must be between 1 and 100")
			return
		}
		after, err := parseCameraCursor(r.URL.Query().Get("cursor"))
		if err != nil {
			apiError(w, 400, "INVALID", "cursor is invalid")
			return
		}
		items, err := h.cameras.List(r.Context())
		partial := isPartial(err)
		if err != nil && !partial {
			cameraError(w, err)
			return
		}
		visible := make([]domain.Camera, 0, len(items))
		for _, item := range items {
			allowed, authErr := h.allows(r, principal, item.ID)
			if authErr != nil {
				apiError(w, http.StatusServiceUnavailable, "AUTHORIZATION_UNAVAILABLE", "camera authorization is temporarily unavailable")
				return
			}
			if allowed {
				visible = append(visible, item)
			}
		}
		items = visible
		sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
		start := 0
		for start < len(items) && after != "" && string(items[start].ID) <= after {
			start++
		}
		end := min(start+limit, len(items))
		responseItems := make([]cameraResponse, 0, end-start)
		for _, item := range items[start:end] {
			allowed, authErr := h.allows(r, principal, item.ID)
			if authErr != nil {
				apiError(w, http.StatusServiceUnavailable, "AUTHORIZATION_UNAVAILABLE", "camera authorization is temporarily unavailable")
				return
			}
			if allowed {
				responseItems = append(responseItems, toCamera(item))
			}
		}
		response := map[string]any{"items": responseItems}
		if partial {
			response["partial"] = true
			response["warnings"] = []string{"One or more configured camera sources are unavailable; this inventory may be incomplete."}
		}
		if end < len(items) && end > start {
			response["next_cursor"] = encodeCursor(string(items[end-1].ID))
		}
		writeJSON(w, http.StatusOK, response)
	})
	mux.HandleFunc("GET /api/v1/cameras/{cameraId}", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		id := domain.CameraID(r.PathValue("cameraId"))
		if id.Validate() != nil {
			apiError(w, 400, "INVALID", "canonical camera identifier is required")
			return
		}
		if !h.requireCamera(w, r, principal, id) {
			return
		}
		item, err := h.cameras.Get(r.Context(), id)
		if err != nil {
			cameraError(w, err)
			return
		}
		writeJSON(w, 200, toCamera(item))
	})
	mux.HandleFunc("GET /api/v1/cameras/{cameraId}/profiles", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		id := domain.CameraID(r.PathValue("cameraId"))
		if id.Validate() != nil {
			apiError(w, 400, "INVALID", "canonical camera identifier is required")
			return
		}
		if !h.requireCamera(w, r, principal, id) {
			return
		}
		items, err := h.cameras.Profiles(r.Context(), id)
		if err != nil {
			cameraError(w, err)
			return
		}
		out := make([]profileResponse, 0, len(items))
		for _, item := range items {
			out = append(out, toProfile(item))
		}
		writeJSON(w, 200, map[string]any{"items": out})
	})
	mux.HandleFunc("GET /api/v1/cameras/{cameraId}/capabilities", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		id := domain.CameraID(r.PathValue("cameraId"))
		if id.Validate() != nil {
			apiError(w, 400, "INVALID", "canonical camera identifier is required")
			return
		}
		if !h.requireCamera(w, r, principal, id) {
			return
		}
		items, err := h.cameras.Capabilities(r.Context(), id)
		if err != nil {
			cameraError(w, err)
			return
		}
		out := make([]capabilityResponse, 0, len(items))
		for _, item := range items {
			out = append(out, capabilityResponse{item.Feature, item.DeviceSupport, item.ReadSupport, item.Limitations, item.EvaluatedAt})
		}
		writeJSON(w, 200, map[string]any{"items": out})
	})
}

func (h *Handler) registerOwnership(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/cameras/{cameraId}/claim", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		cameraID := domain.CameraID(r.PathValue("cameraId"))
		if cameraID.Validate() != nil {
			apiError(w, http.StatusBadRequest, "INVALID", "canonical camera identifier is required")
			return
		}
		if !h.claimAttemptAllowed(principal) {
			apiError(w, http.StatusTooManyRequests, "CLAIM_RATE_LIMITED", "camera claim attempts are temporarily limited")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var body struct {
			ClaimSecret string `json:"claim_secret"`
		}
		if decodeOne(r.Body, &body) != nil {
			apiError(w, http.StatusNotFound, "CLAIM_UNAVAILABLE", "camera cannot be claimed with the supplied proof")
			return
		}
		secret, err := ownership.ParseClaimSecret(body.ClaimSecret)
		if err != nil {
			apiError(w, http.StatusNotFound, "CLAIM_UNAVAILABLE", "camera cannot be claimed with the supplied proof")
			return
		}
		correlationID, err := newCommandRequestID()
		if err != nil {
			apiError(w, http.StatusInternalServerError, "INTERNAL", "camera claim could not be initialized")
			return
		}
		claimed, err := h.ownership.Claim(r.Context(), string(cameraID), secret, principal.Tenant, principal.ID, principal.ID, correlationID)
		if err != nil {
			if errors.Is(err, ownership.ErrClaimUnavailable) {
				apiError(w, http.StatusNotFound, "CLAIM_UNAVAILABLE", "camera cannot be claimed with the supplied proof")
				return
			}
			apiError(w, http.StatusServiceUnavailable, "OWNERSHIP_UNAVAILABLE", "camera ownership service is temporarily unavailable")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusCreated, map[string]any{"camera_id": claimed.CameraID, "ownership": "CLAIMED"})
	})
	mux.HandleFunc("DELETE /api/v1/cameras/{cameraId}/ownership", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		cameraID := domain.CameraID(r.PathValue("cameraId"))
		if cameraID.Validate() != nil {
			apiError(w, http.StatusBadRequest, "INVALID", "canonical camera identifier is required")
			return
		}
		correlationID, err := newCommandRequestID()
		if err != nil {
			apiError(w, http.StatusInternalServerError, "INTERNAL", "ownership release could not be initialized")
			return
		}
		h.ownershipAccess.Lock()
		defer h.ownershipAccess.Unlock()
		if err := h.ownership.Revoke(r.Context(), string(cameraID), principal.Tenant, principal.ID, principal.ID, "SUBSCRIBER_RELEASE", correlationID); err != nil {
			if errors.Is(err, ownership.ErrNotOwned) {
				apiError(w, http.StatusNotFound, "NOT_FOUND", "camera ownership was not found")
				return
			}
			apiError(w, http.StatusServiceUnavailable, "OWNERSHIP_UNAVAILABLE", "camera ownership could not be released")
			return
		}
		var revokeErr error
		if h.media != nil {
			if err := h.media.RevokeCamera(r.Context(), cameraID); err != nil {
				revokeErr = err
			}
		}
		if h.gatewayReadGrants != nil {
			if err := h.gatewayReadGrants.RevokeByPrincipalCamera(r.Context(), principal.ID, principal.Tenant, string(cameraID)); err != nil && revokeErr == nil {
				revokeErr = err
			}
		}
		if revokeErr != nil {
			apiError(w, http.StatusServiceUnavailable, "MEDIA_TERMINATION_PENDING", "ownership is revoked but active playback termination is pending")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func (h *Handler) claimAttemptAllowed(principal identity.Principal) bool {
	h.claimMu.Lock()
	defer h.claimMu.Unlock()
	key := principal.Tenant + "\x00" + principal.ID
	now := time.Now()
	window, exists := h.claimAttempts[key]
	if exists && now.Sub(window.started) >= 10*time.Minute {
		delete(h.claimAttempts, key)
		exists = false
	}
	if !exists {
		if len(h.claimAttempts) >= 4096 {
			for candidate, existing := range h.claimAttempts {
				if now.Sub(existing.started) >= 10*time.Minute {
					delete(h.claimAttempts, candidate)
				}
			}
			if len(h.claimAttempts) >= 4096 {
				return false
			}
		}
		window = claimAttemptWindow{started: now}
	}
	if window.count >= 5 {
		h.claimAttempts[key] = window
		return false
	}
	window.count++
	h.claimAttempts[key] = window
	return true
}

func (h *Handler) registerMedia(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/demo-subscribers/{subscriberId}/cameras", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		if strings.TrimSpace(r.PathValue("subscriberId")) != principal.Subject {
			apiError(w, http.StatusForbidden, "FORBIDDEN", "requested subscriber does not match the authenticated principal")
			return
		}
		limit, err := parseLimit(r.URL.Query().Get("limit"))
		if err != nil {
			apiError(w, 400, "INVALID", "limit must be between 1 and 100")
			return
		}
		after, err := parseCameraCursor(r.URL.Query().Get("cursor"))
		if err != nil {
			apiError(w, 400, "INVALID", "cursor is invalid")
			return
		}
		items, err := h.cameras.List(r.Context())
		partial := isPartial(err)
		if err != nil && !partial {
			mediaError(w, err)
			return
		}
		filtered := make([]domain.Camera, 0, len(items))
		for _, item := range items {
			allowed, authErr := h.allows(r, principal, item.ID)
			if authErr != nil {
				apiError(w, http.StatusServiceUnavailable, "AUTHORIZATION_UNAVAILABLE", "camera authorization is temporarily unavailable")
				return
			}
			if allowed {
				filtered = append(filtered, item)
			}
		}
		sort.Slice(filtered, func(i, j int) bool { return filtered[i].ID < filtered[j].ID })
		start := 0
		for start < len(filtered) && after != "" && string(filtered[start].ID) <= after {
			start++
		}
		end := min(start+limit, len(filtered))
		out := make([]map[string]any, 0, end-start)
		for _, item := range filtered[start:end] {
			out = append(out, map[string]any{"camera": toCamera(item), "assignment_type": "AUTHORIZED"})
		}
		response := map[string]any{"items": out}
		if partial {
			response["partial"] = true
			response["warnings"] = []string{"One or more configured cameras are unavailable; available authorized cameras are shown."}
		}
		if end < len(filtered) && end > start {
			response["next_cursor"] = encodeCursor(string(filtered[end-1].ID))
		}
		writeJSON(w, 200, response)
	})
	mux.HandleFunc("POST /api/v1/cameras/{cameraId}/media-sessions", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		id := domain.CameraID(r.PathValue("cameraId"))
		if id.Validate() != nil {
			apiError(w, 400, "INVALID", "canonical camera identifier is required")
			return
		}
		if !h.requireCamera(w, r, principal, id) {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var body struct {
			Subscriber string                 `json:"demo_subscriber_id,omitempty"`
			Profile    domain.CameraProfileID `json:"profile_id"`
			Protocol   media.PlaybackProtocol `json:"preferred_protocol"`
		}
		if err := decodeOne(r.Body, &body); err != nil {
			apiError(w, 400, "INVALID", "request body must contain profile_id and optional preferred_protocol")
			return
		}
		if body.Subscriber != "" && strings.TrimSpace(body.Subscriber) != principal.Subject {
			apiError(w, http.StatusForbidden, "FORBIDDEN", "requested subscriber does not match the authenticated session")
			return
		}
		h.ownershipAccess.RLock()
		defer h.ownershipAccess.RUnlock()
		bffSessionID, hasSession := identity.SessionIDFromContext(r.Context())
		if !hasSession {
			apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "verified BFF session is required")
			return
		}
		session, err := h.media.CreateForSession(r.Context(), bffSessionID, principal.ID, principal.Tenant, id, body.Profile, body.Protocol)
		if err != nil {
			mediaError(w, err)
			return
		}
		// Ownership can be revoked after the initial route check. Recheck after
		// issuing the in-memory grant so a concurrent release either observes
		// and revokes this grant or this request discards it before returning it.
		stillAuthorized, policyErr := h.allows(r, principal, id)
		if policyErr != nil || !stillAuthorized {
			if revokeErr := h.media.RevokeCredential(r.Context(), session.MediaCredential); revokeErr != nil {
				apiError(w, http.StatusServiceUnavailable, "MEDIA_TERMINATION_PENDING", "camera access is denied but the new media grant could not be fully revoked")
				return
			}
			if policyErr != nil {
				apiError(w, http.StatusServiceUnavailable, "AUTHORIZATION_UNAVAILABLE", "camera authorization is temporarily unavailable")
			} else {
				apiError(w, http.StatusForbidden, "FORBIDDEN", "principal is not authorized for this camera")
			}
			return
		}
		h.sessionMu.Lock()
		h.sessionOwners[session.ID] = principal.ID + "\x00" + principal.Tenant
		h.sessionMu.Unlock()
		// This response contains a short-lived bearer credential; do not let
		// browsers or intermediary caches retain it.
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusCreated, session)
	})
	mux.HandleFunc("POST /api/v1/media-sessions/{sessionId}/renew", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		bffSessionID, hasSession := identity.SessionIDFromContext(r.Context())
		if !hasSession {
			apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "verified BFF session is required")
			return
		}
		item, err := h.media.Get(r.PathValue("sessionId"))
		if err != nil {
			mediaError(w, err)
			return
		}
		h.sessionMu.Lock()
		owner, exists := h.sessionOwners[item.ID]
		h.sessionMu.Unlock()
		if !exists || owner != principal.ID+"\x00"+principal.Tenant {
			apiError(w, http.StatusNotFound, "NOT_FOUND", "media session was not found")
			return
		}
		h.ownershipAccess.RLock()
		defer h.ownershipAccess.RUnlock()
		allowed, policyErr := h.allows(r, principal, item.CameraID)
		if policyErr != nil {
			apiError(w, http.StatusServiceUnavailable, "AUTHORIZATION_UNAVAILABLE", "camera authorization is temporarily unavailable")
			return
		}
		if !allowed {
			if revokeErr := h.media.RevokeForSession(r.Context(), item.ID, bffSessionID); revokeErr != nil {
				apiError(w, http.StatusServiceUnavailable, "MEDIA_TERMINATION_PENDING", "camera access is denied but active playback termination is pending")
				return
			}
			apiError(w, http.StatusForbidden, "FORBIDDEN", "principal is not authorized for this camera")
			return
		}
		credential, err := h.media.RenewForSession(r.Context(), item.ID, bffSessionID, principal.ID, principal.Tenant, item.CameraID)
		if err != nil {
			mediaError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, credential)
	})
	mux.HandleFunc("DELETE /api/v1/media-sessions/{sessionId}", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		bffSessionID, hasSession := identity.SessionIDFromContext(r.Context())
		if !hasSession {
			apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "verified BFF session is required")
			return
		}
		item, err := h.media.Get(r.PathValue("sessionId"))
		if err != nil {
			mediaError(w, err)
			return
		}
		h.sessionMu.Lock()
		owner, exists := h.sessionOwners[item.ID]
		h.sessionMu.Unlock()
		if !exists || owner != principal.ID+"\x00"+principal.Tenant {
			apiError(w, http.StatusNotFound, "NOT_FOUND", "media session was not found")
			return
		}
		if !h.requireCamera(w, r, principal, item.CameraID) {
			return
		}
		if err := h.media.RevokeForSession(r.Context(), item.ID, bffSessionID); err != nil {
			apiError(w, http.StatusForbidden, "FORBIDDEN", "media session cannot be stopped by this BFF session")
			return
		}
		h.sessionMu.Lock()
		delete(h.sessionOwners, item.ID)
		h.sessionMu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/v1/media-sessions/{sessionId}", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		bffSessionID, hasSession := identity.SessionIDFromContext(r.Context())
		if !hasSession {
			apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "verified BFF session is required")
			return
		}
		item, err := h.media.GetForSession(r.PathValue("sessionId"), bffSessionID)
		if err != nil {
			mediaError(w, err)
			return
		}
		if !h.requireCamera(w, r, principal, item.CameraID) {
			return
		}
		h.sessionMu.Lock()
		owner, exists := h.sessionOwners[item.ID]
		if exists && !time.Now().Before(item.ExpiresAt) {
			delete(h.sessionOwners, item.ID)
			exists = false
		}
		h.sessionMu.Unlock()
		if !exists || owner != principal.ID+"\x00"+principal.Tenant {
			apiError(w, http.StatusNotFound, "NOT_FOUND", "media session was not found")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, item)
	})
}

func (h *Handler) registerControl(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/demo-subscribers/{subscriberId}/cameras/{cameraId}/runtime", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		camera := domain.CameraID(r.PathValue("cameraId"))
		if camera.Validate() != nil {
			apiError(w, 400, "INVALID", "demo subscriber and canonical camera identifiers are required")
			return
		}
		if !h.requirePathPrincipal(w, strings.TrimSpace(r.PathValue("subscriberId")), principal) || !h.requireCamera(w, r, principal, camera) {
			return
		}
		status, err := h.control.Status(r.Context(), string(camera))
		if err != nil {
			apiError(w, 503, "CAMERA_RUNTIME_UNAVAILABLE", "camera runtime status is unavailable")
			return
		}
		writeJSON(w, 200, status)
	})
	mux.HandleFunc("POST /api/v1/demo-subscribers/{subscriberId}/cameras/{cameraId}/commands", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := h.requestPrincipal(w, r)
		if !ok {
			return
		}
		camera := domain.CameraID(r.PathValue("cameraId"))
		if camera.Validate() != nil {
			apiError(w, 400, "INVALID", "demo subscriber and canonical camera identifiers are required")
			return
		}
		if !h.requirePathPrincipal(w, strings.TrimSpace(r.PathValue("subscriberId")), principal) || !h.requireCamera(w, r, principal, camera) {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var body struct {
			Command   string `json:"command"`
			RequestID string `json:"request_id,omitempty"`
		}
		if decodeOne(r.Body, &body) != nil {
			apiError(w, 400, "INVALID", "a supported camera command is required")
			return
		}
		if !supportedCommand(body.Command) {
			apiError(w, 400, "UNSUPPORTED", "camera command is not supported")
			return
		}
		requestID := strings.TrimSpace(body.RequestID)
		if requestID == "" {
			generatedID, err := newCommandRequestID()
			if err != nil {
				apiError(w, http.StatusInternalServerError, "INTERNAL", "camera command could not be initialized")
				return
			}
			requestID = generatedID
		} else if !validControlRequestID(requestID) {
			apiError(w, http.StatusBadRequest, "INVALID", "camera command request ID is invalid")
			return
		}
		// Recheck immediately before the side effect. As with any remote device
		// command, an operation already dispatched when ownership is released
		// cannot be recalled by the ownership transaction.
		h.ownershipAccess.RLock()
		defer h.ownershipAccess.RUnlock()
		if !h.requireCamera(w, r, principal, camera) {
			return
		}
		result, err := h.control.Command(r.Context(), string(camera), body.Command, requestID)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				apiError(w, http.StatusGatewayTimeout, "CAMERA_COMMAND_TIMEOUT", "camera command did not complete before its deadline")
				return
			}
			if errors.Is(err, context.Canceled) {
				apiError(w, http.StatusRequestTimeout, "CAMERA_COMMAND_CANCELED", "camera command was canceled")
				return
			}
			apiError(w, 503, "CAMERA_COMMAND_UNAVAILABLE", "camera command could not be completed")
			return
		}
		writeJSON(w, 200, result)
	})
}

func newCommandRequestID() (string, error) {
	var id [18]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(id[:]), nil
}

func validControlRequestID(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

func (h *Handler) requestPrincipal(w http.ResponseWriter, r *http.Request) (identity.Principal, bool) {
	principal, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "a valid camera platform session is required")
		return identity.Principal{}, false
	}
	if h.authorization == nil {
		apiError(w, http.StatusForbidden, "FORBIDDEN", "camera authorization policy is not configured")
		return identity.Principal{}, false
	}
	return principal, true
}

func (h *Handler) allows(r *http.Request, principal identity.Principal, cameraID domain.CameraID) (bool, error) {
	if h.authorization == nil {
		return false, nil
	}
	return h.authorization.AllowsCamera(r.Context(), principal, cameraID)
}

func (h *Handler) requireCamera(w http.ResponseWriter, r *http.Request, principal identity.Principal, cameraID domain.CameraID) bool {
	allowed, err := h.allows(r, principal, cameraID)
	if err != nil {
		apiError(w, http.StatusServiceUnavailable, "AUTHORIZATION_UNAVAILABLE", "camera authorization is temporarily unavailable")
		return false
	}
	if !allowed {
		apiError(w, http.StatusForbidden, "FORBIDDEN", "principal is not authorized for this camera")
		return false
	}
	return true
}

func (h *Handler) requirePathPrincipal(w http.ResponseWriter, pathPrincipal string, principal identity.Principal) bool {
	if pathPrincipal != principal.Subject {
		apiError(w, http.StatusForbidden, "FORBIDDEN", "requested subscriber does not match the authenticated principal")
		return false
	}
	return true
}

type sourceResponse struct {
	SourceSystemID string `json:"source_system_id"`
}
type cameraResponse struct {
	ID           string                       `json:"camera_id"`
	Type         string                       `json:"type"`
	DisplayName  string                       `json:"display_name,omitempty"`
	Manufacturer string                       `json:"manufacturer,omitempty"`
	Model        string                       `json:"model,omitempty"`
	Serial       string                       `json:"serial_number,omitempty"`
	Firmware     string                       `json:"firmware_version,omitempty"`
	HardwareID   string                       `json:"hardware_id,omitempty"`
	Management   domain.CameraManagementState `json:"management_state"`
	Availability domain.DataAvailability      `json:"data_availability"`
	LastObserved *time.Time                   `json:"last_observed_at,omitempty"`
	Source       sourceResponse               `json:"source"`
}
type resolutionResponse struct {
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}
type profileResponse struct {
	ID         string              `json:"camera_profile_id"`
	CameraID   string              `json:"camera_id"`
	Name       string              `json:"name,omitempty"`
	Encoding   string              `json:"video_encoding,omitempty"`
	Resolution *resolutionResponse `json:"resolution,omitempty"`
	FPS        *float64            `json:"frame_rate_fps,omitempty"`
}
type capabilityResponse struct {
	Feature       domain.CameraFeature   `json:"feature"`
	DeviceSupport domain.CapabilityState `json:"device_support"`
	ReadSupport   domain.CapabilityState `json:"middleware_read_support"`
	Limitations   []string               `json:"limitations,omitempty"`
	EvaluatedAt   time.Time              `json:"evaluated_at"`
}

func toCamera(c domain.Camera) cameraResponse {
	source := ""
	if len(c.Sources) > 0 {
		source = string(c.Sources[0].SourceSystemID)
	}
	return cameraResponse{string(c.ID), "CAMERA", c.DisplayName, c.Manufacturer, c.Model, c.SerialNumber, c.Firmware, c.HardwareID, c.Status.ManagementState, c.Status.Availability, c.Status.LastObservedAt, sourceResponse{source}}
}
func toProfile(p domain.CameraProfile) profileResponse {
	r := profileResponse{ID: string(p.ID), CameraID: string(p.CameraID), Name: p.Name, Encoding: p.VideoEncoding, FPS: p.FrameRate}
	if p.Resolution != nil {
		r.Resolution = &resolutionResponse{p.Resolution.Width, p.Resolution.Height}
	}
	return r
}
func parseLimit(raw string) (int, error) {
	if raw == "" {
		return 50, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 100 {
		return 0, errors.New("limit")
	}
	return n, nil
}
func parseCameraCursor(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	value, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || domain.CameraID(string(value)).Validate() != nil {
		return "", errors.New("cursor")
	}
	return string(value), nil
}
func encodeCursor(value string) string { return base64.RawURLEncoding.EncodeToString([]byte(value)) }
func isPartial(err error) bool {
	var de *domain.DomainError
	return errors.As(err, &de) && de.Code == domain.ErrorPartial
}
func supportedCommand(v string) bool {
	switch v {
	case "get_status", "get_capabilities", "start_stream", "stop_stream", "ping":
		return true
	}
	return false
}
func decodeOne(reader io.Reader, target any) error {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if !errors.Is(decoder.Decode(&extra), io.EOF) {
		return errors.New("multiple JSON values")
	}
	return nil
}

// MediaMTX can add callback fields as its auth payload evolves; decode only the
// stable authorization fields while still requiring one complete JSON object.
func decodeMediaMTXRequest(reader io.Reader, target any) error {
	decoder := json.NewDecoder(reader)
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if !errors.Is(decoder.Decode(&extra), io.EOF) {
		return errors.New("multiple JSON values")
	}
	return nil
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func apiError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func cameraError(w http.ResponseWriter, err error) {
	var ae *adapters.AdapterError
	if errors.As(err, &ae) {
		switch ae.Category {
		case adapters.ErrorNotFound:
			apiError(w, 404, "NOT_FOUND", "canonical camera was not found")
		case adapters.ErrorUnsupported:
			apiError(w, 501, "UNSUPPORTED", "requested camera read is unsupported")
		case adapters.ErrorAuthentication:
			apiError(w, 503, "SOURCE_AUTHENTICATION_FAILED", "camera management credentials were rejected")
		case adapters.ErrorAuthorization:
			apiError(w, 503, "SOURCE_PERMISSION_DENIED", "camera management source denied the read")
		case adapters.ErrorInvalidResponse:
			apiError(w, 502, "INVALID_SOURCE_RESPONSE", "camera management source returned an invalid response")
		default:
			apiError(w, 503, "SOURCE_UNAVAILABLE", "camera management source is temporarily unavailable")
		}
		return
	}
	var de *domain.DomainError
	if errors.As(err, &de) && de.Code == domain.ErrorNotFound {
		apiError(w, 404, "NOT_FOUND", "canonical camera was not found")
		return
	}
	apiError(w, 503, "SOURCE_UNAVAILABLE", "camera data could not be read")
}
func mediaError(w http.ResponseWriter, err error) {
	var ae *adapters.AdapterError
	if errors.As(err, &ae) {
		switch ae.Category {
		case adapters.ErrorNotFound:
			apiError(w, 404, "NOT_FOUND", "canonical camera was not found")
		case adapters.ErrorUnsupported:
			apiError(w, 501, "UNSUPPORTED", "camera media profile read is unsupported")
		default:
			apiError(w, 503, "CAMERA_UNAVAILABLE", "camera management state could not be validated")
		}
		return
	}
	var de *domain.DomainError
	if errors.As(err, &de) {
		switch de.Code {
		case domain.ErrorNotFound:
			apiError(w, 404, "NOT_FOUND", "media session or canonical camera was not found")
		case domain.ErrorPermission:
			apiError(w, 403, "FORBIDDEN", "camera is not assigned to this demo subscriber")
		case domain.ErrorUnsupported:
			apiError(w, 400, "UNSUPPORTED", "requested playback protocol is not available")
		case domain.ErrorInvalid:
			apiError(w, 400, "INVALID", "requested camera profile is invalid")
		case domain.ErrorStale:
			apiError(w, 410, "EXPIRED", "media session has expired")
		case domain.ErrorUnavailable:
			apiError(w, 503, "MEDIA_UNAVAILABLE", "camera media source is not configured")
		default:
			apiError(w, 503, "MEDIA_UNAVAILABLE", "camera playback access could not be created")
		}
		return
	}
	apiError(w, 503, "MEDIA_UNAVAILABLE", "camera playback access could not be created")
}

// WithCORS enforces explicit origins; an empty allowlist is same-origin only.
func WithCORS(next http.Handler, origins []string) http.Handler {
	allowed := map[string]bool{}
	for _, origin := range origins {
		if origin != "" && origin != "*" {
			allowed[strings.TrimSpace(origin)] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !allowed[origin] {
				http.Error(w, "origin not allowed", 403)
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type, X-CSRF-Token")
		}
		if r.Method == http.MethodOptions {
			if origin == "" {
				http.Error(w, "origin required", 403)
				return
			}
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}
