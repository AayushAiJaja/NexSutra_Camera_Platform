package cameraapi

import (
	"context"
	"errors"
	"net/http"

	"isp_management_abstraction/internal/camera/identity"
	"isp_management_abstraction/internal/domain"
)

// GatewayReadGrantRequest identifies a gateway child camera stream requested by
// an authenticated subscriber BFF session.
type GatewayReadGrantRequest struct {
	GatewayID  string `json:"gateway_id"`
	ChildID    string `json:"child_id"`
	ProfileID  string `json:"profile_id"`
	StreamID   string `json:"stream_id"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
}

// GatewayReadGrantResponse returns a short-lived WHEP reader grant.
type GatewayReadGrantResponse struct {
	GrantID   string `json:"grant_id"`
	Token     string `json:"token"`
	Path      string `json:"path"`
	ExpiresAt string `json:"expires_at"`
}

// GatewayReadGrantError carries a safe HTTP status and error code.
type GatewayReadGrantError struct {
	Status int
	Code   string
}

func (e GatewayReadGrantError) Error() string {
	return e.Code
}

// GatewayReadGrantIssuer issues short-lived WHEP read grants scoped to a
// verified subscriber principal, tenant, camera, and BFF session after BFF
// authentication and camera ownership authorization have succeeded.
type GatewayReadGrantIssuer interface {
	IssueSubscriberReadGrant(ctx context.Context, tenantID, cameraID, principalID, bffSessionID string, req GatewayReadGrantRequest) (GatewayReadGrantResponse, error)
	RevokeGrant(ctx context.Context, grantID string) error
	RevokeByBFFSession(ctx context.Context, bffSessionID string) error
	RevokeByPrincipalCamera(ctx context.Context, principalID, tenantID, cameraID string) error
}

// SetGatewayReadGrantIssuer attaches an optional gateway read-grant issuer for
// POST /api/v1/cameras/{cameraId}/gateway-read-grants. Must be called before serving.
func (h *Handler) SetGatewayReadGrantIssuer(issuer GatewayReadGrantIssuer) {
	h.gatewayReadGrants = issuer
}

func (h *Handler) handleCreateGatewayReadGrant(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.requestPrincipal(w, r)
	if !ok {
		return
	}
	id := domain.CameraID(r.PathValue("cameraId"))
	if id.Validate() != nil {
		apiError(w, http.StatusBadRequest, "INVALID", "canonical camera identifier is required")
		return
	}
	if !h.requireCamera(w, r, principal, id) {
		return
	}
	bffSessionID, hasSession := identity.SessionIDFromContext(r.Context())
	if !hasSession {
		apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "verified BFF session is required")
		return
	}
	if h.gatewayReadGrants == nil {
		apiError(w, http.StatusServiceUnavailable, "UNAVAILABLE", "gateway read-grant issuer is not configured")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var body GatewayReadGrantRequest
	if err := decodeOne(r.Body, &body); err != nil {
		apiError(w, http.StatusBadRequest, "INVALID", "request body must contain gateway_id, child_id, profile_id, and stream_id")
		return
	}
	if body.GatewayID == "" || body.ChildID == "" || body.ProfileID == "" || body.StreamID == "" {
		apiError(w, http.StatusBadRequest, "INVALID", "request body must contain gateway_id, child_id, profile_id, and stream_id")
		return
	}
	// Fail closed: URL cameraId must match the requested gateway child stream.
	if body.ChildID != string(id) {
		apiError(w, http.StatusForbidden, "FORBIDDEN", "requested child_id does not match the authorized camera")
		return
	}

	h.ownershipAccess.RLock()
	defer h.ownershipAccess.RUnlock()

	grant, err := h.gatewayReadGrants.IssueSubscriberReadGrant(r.Context(), principal.Tenant, string(id), principal.ID, bffSessionID, body)
	if err != nil {
		var grantErr GatewayReadGrantError
		if errors.As(err, &grantErr) && grantErr.Status >= 400 && grantErr.Status < 600 {
			apiError(w, grantErr.Status, grantErr.Code, "gateway read grant request failed")
			return
		}
		apiError(w, http.StatusInternalServerError, "INTERNAL", "gateway read grant request failed")
		return
	}

	// Re-check authorization after issuance so a concurrent ownership release
	// revokes the newly issued grant and prevents returning its bearer token.
	stillAuthorized, policyErr := h.allows(r, principal, id)
	if policyErr != nil || !stillAuthorized {
		if revokeErr := h.gatewayReadGrants.RevokeGrant(r.Context(), grant.GrantID); revokeErr != nil {
			apiError(w, http.StatusServiceUnavailable, "MEDIA_TERMINATION_PENDING", "camera access is denied but the new read grant could not be revoked")
			return
		}
		if policyErr != nil {
			apiError(w, http.StatusServiceUnavailable, "AUTHORIZATION_UNAVAILABLE", "camera authorization is temporarily unavailable")
		} else {
			apiError(w, http.StatusForbidden, "FORBIDDEN", "principal is not authorized for this camera")
		}
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, grant)
}
