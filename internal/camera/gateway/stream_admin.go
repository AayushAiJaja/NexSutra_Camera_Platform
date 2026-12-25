package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

const (
	defaultWHIPEndpointID = "whip-edge"
	defaultGrantTTL       = 120 * time.Second
)

// StreamControlRequest matches POST .../streams/start and .../streams/stop.
type StreamControlRequest struct {
	ProfileID  string `json:"profile_id"`
	StreamID   string `json:"stream_id"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
}

func (r StreamControlRequest) validate() (time.Duration, bool) {
	if !SafeIdentifier(r.ProfileID) || !SafeIdentifier(r.StreamID) {
		return 0, false
	}
	if r.TTLSeconds < 0 || r.TTLSeconds > int(MaxPublishGrantTTL.Seconds()) {
		return 0, false
	}
	ttl := defaultGrantTTL
	if r.TTLSeconds > 0 {
		ttl = time.Duration(r.TTLSeconds) * time.Second
	}
	return ttl, true
}

// StartStreamResponse returns non-secret stream metadata. The publish grant
// token is sent exclusively over the authenticated mTLS WSS gateway session.
type StartStreamResponse struct {
	GatewayID       string `json:"gateway_id"`
	ChildID         string `json:"child_id"`
	BindingRevision int64  `json:"binding_revision"`
	ProfileID       string `json:"profile_id"`
	StreamID        string `json:"stream_id"`
	GrantID         string `json:"grant_id"`
	Path            string `json:"path"`
	ExpiresAt       string `json:"expires_at"`
}

// ReadGrantResponse returns an independent, scoped WHEP reader grant.
type ReadGrantResponse struct {
	GrantID   string `json:"grant_id"`
	Token     string `json:"token"`
	Path      string `json:"path"`
	ExpiresAt string `json:"expires_at"`
}

func (s *Server) findActiveBinding(ctx context.Context, tenantID, gatewayID, childID, profileID string) (BindingRecord, int, string) {
	bindings, err := s.cfg.Store.ListActiveBindings(ctx, gatewayID)
	if err != nil {
		return BindingRecord{}, http.StatusServiceUnavailable, "AUDIT_UNAVAILABLE"
	}
	for _, b := range bindings {
		if b.ChildID != childID || b.TenantID != tenantID {
			continue
		}
		for _, p := range b.Profiles {
			if p.ProfileID == profileID {
				return b, 0, ""
			}
		}
	}
	return BindingRecord{}, http.StatusNotFound, "NOT_FOUND"
}

func (s *Server) handleStartStream(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.authAdmin(w, r)
	if !ok {
		return
	}
	gatewayID := r.PathValue("gateway_id")
	childID := r.PathValue("child_id")
	if !SafeIdentifier(gatewayID) || !SafeIdentifier(childID) {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	var req StreamControlRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	ttl, valid := req.validate()
	if !valid {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}

	binding, errStatus, errCode := s.findActiveBinding(r.Context(), actor.TenantID, gatewayID, childID, req.ProfileID)
	if errStatus != 0 {
		writeError(w, errStatus, errCode)
		return
	}

	s.mu.Lock()
	sess := s.sessions[gatewayID]
	s.mu.Unlock()
	if sess == nil {
		writeError(w, http.StatusConflict, "CONFLICT")
		return
	}

	endpointID := strings.TrimSpace(s.cfg.WHIPEndpointID)
	if endpointID == "" {
		endpointID = defaultWHIPEndpointID
	}

	grant, pubTok, err := s.cfg.MediaGrantIssuer.IssuePublishGrant(
		gatewayID, sess.certFingerprint, sess.sessionID,
		childID, binding.BindingRevision, req.ProfileID, req.StreamID, ttl,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL")
		return
	}

	now := s.now().UTC()
	payload, err := json.Marshal(map[string]any{
		"profile_id": req.ProfileID,
		"stream_id":  req.StreamID,
		"publish_grant": map[string]any{
			"grant_id":    grant.GrantID,
			"token":       pubTok,
			"endpoint_id": endpointID,
			"expires_at":  FormatUTC(grant.ExpiresAt),
		},
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL")
		return
	}
	env := MessageEnvelope{
		Version:         ProtocolVersion,
		Type:            "command",
		GatewayID:       gatewayID,
		SessionID:       sess.sessionID,
		Timestamp:       FormatUTC(now),
		ChildID:         childID,
		BindingRevision: binding.BindingRevision,
		RequestID:       newID("req"),
		Deadline:        FormatUTC(now.Add(15 * time.Second)),
		Command:         "start_stream",
		Payload:         payload,
	}
	if err := sess.writeJSON(r.Context(), env); err != nil {
		if s.cfg.MediaRevoker != nil {
			_ = s.cfg.MediaRevoker.RevokeChildMedia(r.Context(), gatewayID, childID)
		}
		writeError(w, http.StatusConflict, "CONFLICT")
		return
	}

	writeJSON(w, http.StatusAccepted, StartStreamResponse{
		GatewayID:       gatewayID,
		ChildID:         childID,
		BindingRevision: binding.BindingRevision,
		ProfileID:       req.ProfileID,
		StreamID:        req.StreamID,
		GrantID:         grant.GrantID,
		Path:            grant.Path,
		ExpiresAt:       FormatUTC(grant.ExpiresAt),
	})
}

func (s *Server) handleStopStream(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.authAdmin(w, r)
	if !ok {
		return
	}
	gatewayID := r.PathValue("gateway_id")
	childID := r.PathValue("child_id")
	if !SafeIdentifier(gatewayID) || !SafeIdentifier(childID) {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	var req StreamControlRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	if _, valid := req.validate(); !valid {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}

	binding, errStatus, errCode := s.findActiveBinding(r.Context(), actor.TenantID, gatewayID, childID, req.ProfileID)
	if errStatus != 0 {
		writeError(w, errStatus, errCode)
		return
	}

	s.mu.Lock()
	sess := s.sessions[gatewayID]
	s.mu.Unlock()
	if sess == nil {
		writeError(w, http.StatusConflict, "CONFLICT")
		return
	}

	now := s.now().UTC()
	payload, _ := json.Marshal(map[string]any{"stream_id": req.StreamID})
	env := MessageEnvelope{
		Version:         ProtocolVersion,
		Type:            "command",
		GatewayID:       gatewayID,
		SessionID:       sess.sessionID,
		Timestamp:       FormatUTC(now),
		ChildID:         childID,
		BindingRevision: binding.BindingRevision,
		RequestID:       newID("req"),
		Deadline:        FormatUTC(now.Add(15 * time.Second)),
		Command:         "stop_stream",
		Payload:         payload,
	}
	writeErr := sess.writeJSON(r.Context(), env)
	if s.cfg.MediaRevoker != nil {
		_ = s.cfg.MediaRevoker.RevokeChildMedia(r.Context(), gatewayID, childID)
	}
	if writeErr != nil {
		writeError(w, http.StatusConflict, "CONFLICT")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"gateway_id": gatewayID,
		"child_id":   childID,
		"stream_id":  req.StreamID,
		"status":     "stop_dispatched",
	})
}

func (s *Server) handleIssueReadGrant(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.authAdmin(w, r)
	if !ok {
		return
	}
	gatewayID := r.PathValue("gateway_id")
	childID := r.PathValue("child_id")
	if !SafeIdentifier(gatewayID) || !SafeIdentifier(childID) {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	var req StreamControlRequest
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}
	ttl, valid := req.validate()
	if !valid {
		writeError(w, http.StatusBadRequest, "INVALID")
		return
	}

	binding, errStatus, errCode := s.findActiveBinding(r.Context(), actor.TenantID, gatewayID, childID, req.ProfileID)
	if errStatus != 0 {
		writeError(w, errStatus, errCode)
		return
	}

	grant, readTok, err := s.cfg.MediaGrantIssuer.IssueReadGrant(
		gatewayID, childID, binding.BindingRevision, req.ProfileID, req.StreamID, ttl,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, ReadGrantResponse{
		GrantID:   grant.GrantID,
		Token:     readTok,
		Path:      grant.Path,
		ExpiresAt: FormatUTC(grant.ExpiresAt),
	})
}
