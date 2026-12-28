package gateway

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
)

// ErrForbidden indicates an authenticated caller is denied access to a resource.
// Subscriber event endpoints map this to an opaque 404 NOT_FOUND per P2-SEC-08/P2-SEC-16.
var ErrForbidden = errors.New("forbidden")

// ErrUnavailable indicates an authorization backend dependency failure.
// Subscriber event endpoints map this to a sanitized 503 SERVICE_UNAVAILABLE.
var ErrUnavailable = errors.New("authorization unavailable")

func writeSubscriberAuthErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrForbidden):
		writeError(w, http.StatusNotFound, "NOT_FOUND")
	case errors.Is(err, ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, CodeServiceUnavailable)
	default:
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED")
	}
}

// SubscriberAuthorizer authenticates subscriber requests to /api/v1/cameras/{child_id}/events*.
// Returns the authoritative (tenantID, subscriberID) pair; never trusts caller-supplied tenant IDs.
type SubscriberAuthorizer interface {
	AuthorizeSubscriber(r *http.Request) (tenantID, subscriberID string, err error)
}

func writeEventErr(w http.ResponseWriter, err error) {
	var ee *EventError
	if errors.As(err, &ee) {
		writeError(w, ee.HTTPStatus, ee.Code)
		return
	}
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND")
		return
	}
	writeError(w, http.StatusServiceUnavailable, CodeServiceUnavailable)
}

// handleSnapshotUpload implements POST /gateway/v1/events/snapshots (mTLS + Bearer <upload_grant>).
// Enforces the full two-phase acceptance pipeline from NEX-LG-PHASE2-SECURITY-PROTOCOL-CONTRACT.md §4:
//   Step 1: Pre-check + per-attempt immutable staging admission (max 2 concurrent) + JPEG validation
//   Step 2: TX1 serialized commit (all 6 conditions + post-lock clock) -> COMMITTED
//   Step 3: Idempotent copy staging_key -> final_key (strictly invisible while COMMITTED)
//   Step 4: TX2 serialized recheck -> AVAILABLE + transactional inference outbox
func (s *Server) handleSnapshotUpload(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		writeError(w, http.StatusBadRequest, CodePayloadInvalid)
		return
	}
	if r.Header.Get("Origin") != "" {
		writeError(w, http.StatusForbidden, CodeForbidden)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.EqualFold(mediaType, "image/jpeg") {
		writeError(w, http.StatusUnsupportedMediaType, CodePayloadInvalid)
		return
	}
	token := extractBearerHeader(r.Header.Get("Authorization"))
	if len(token) < 32 || len(token) > 4096 {
		writeError(w, http.StatusUnauthorized, CodeGrantRevoked)
		return
	}
	now := s.now().UTC()
	peer, ok := ExtractPeerIdentity(r.TLS, now)
	if !ok {
		writeError(w, http.StatusUnauthorized, CodeGrantRevoked)
		return
	}
	if s.cfg.EventStore == nil || s.cfg.SnapshotStore == nil {
		writeError(w, http.StatusServiceUnavailable, CodeServiceUnavailable)
		return
	}

	// Step 1: Atomic attempt admission.
	admission, err := s.cfg.EventStore.BeginUploadAttempt(r.Context(), hashToken(token), peer.GatewayID, peer.CertFingerprintSHA256)
	if err != nil {
		writeEventErr(w, err)
		return
	}

	// Bound read to admission.MaxBytes + 1 to detect oversized payloads cleanly.
	maxBytes := admission.MaxBytes
	if maxBytes <= 0 || maxBytes > MaxSnapshotBytes {
		maxBytes = MaxSnapshotBytes
	}
	body, readErr := io.ReadAll(io.LimitReader(r.Body, int64(maxBytes)+1))
	if readErr != nil {
		_ = s.cfg.EventStore.RejectUploadAttempt(r.Context(), admission.AttemptID, peer.GatewayID, CodePayloadInvalid)
		writeError(w, http.StatusBadRequest, CodePayloadInvalid)
		return
	}
	if len(body) > maxBytes {
		_ = s.cfg.EventStore.RejectUploadAttempt(r.Context(), admission.AttemptID, peer.GatewayID, CodePayloadInvalid)
		writeError(w, http.StatusRequestEntityTooLarge, CodePayloadInvalid)
		return
	}
	shaHex, jpegW, jpegH, valErr := ValidateJPEGWithDimensions(body, maxBytes)
	if valErr != nil {
		_ = s.cfg.EventStore.RejectUploadAttempt(r.Context(), admission.AttemptID, peer.GatewayID, CodePayloadInvalid)
		writeError(w, http.StatusBadRequest, CodePayloadInvalid)
		return
	}

	// Write to immutable per-attempt staging key (never visible to subscribers/inference).
	if err := s.cfg.SnapshotStore.PutImmutable(r.Context(), admission.StagingKey, body); err != nil {
		_ = s.cfg.EventStore.RejectUploadAttempt(r.Context(), admission.AttemptID, peer.GatewayID, CodeServiceUnavailable)
		writeError(w, http.StatusServiceUnavailable, CodeServiceUnavailable)
		return
	}

	// Step 2: Serialized TX1 commit (verifies parsed JPEG dimensions match event metadata).
	tx1, err := s.cfg.EventStore.CommitUploadTX1(r.Context(), admission.AttemptID, peer.GatewayID, peer.CertFingerprintSHA256, shaHex, len(body), jpegW, jpegH)
	if err != nil {
		reason := CodeServiceUnavailable
		var ee *EventError
		if errors.As(err, &ee) {
			reason = ee.Code
		}
		// Loser marks ONLY its own attempt REJECTED and deletes ONLY its own staging key (S02).
		_ = s.cfg.EventStore.RejectUploadAttempt(r.Context(), admission.AttemptID, peer.GatewayID, reason)
		_ = s.cfg.SnapshotStore.Delete(r.Context(), admission.StagingKey)
		writeEventErr(w, err)
		return
	}

	// Step 3: Idempotent promotion staging_key -> final_key outside DB locks.
	if err := s.cfg.SnapshotStore.CopyImmutable(r.Context(), tx1.StagingKey, tx1.FinalKey); err != nil {
		writeError(w, http.StatusServiceUnavailable, CodeServiceUnavailable)
		return
	}
	_ = s.cfg.SnapshotStore.Delete(r.Context(), tx1.StagingKey)

	// Step 4: Authoritative final recheck (COMMITTED -> AVAILABLE) + transactional outbox.
	if err := s.cfg.EventStore.PromoteUploadTX2(r.Context(), tx1.EventPK, tx1.AcceptedAttemptID, peer.GatewayID, peer.CertFingerprintSHA256); err != nil {
		// Only delete final_key on a confirmed terminal rejection; never delete
		// an object that a competing sweeper/worker promoted to AVAILABLE (R1).
		if isTerminalTX2Rejection(err) {
			_ = s.cfg.SnapshotStore.Delete(r.Context(), tx1.FinalKey)
		}
		writeEventErr(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"event_pk":   tx1.EventPK,
		"attempt_id": tx1.AcceptedAttemptID,
		"byte_size":  tx1.ByteSize,
		"sha256":     shaHex,
		"expires_at": FormatUTC(tx1.ExpiresAt),
		"state":      EventStateAvailable,
	})
}

func (s *Server) handleGetAnalyticsPolicy(w http.ResponseWriter, r *http.Request) {
	if _, err := s.cfg.AdminAuthorizer.Authorize(r); err != nil {
		writeError(w, http.StatusForbidden, CodeForbidden)
		return
	}
	bindingID := r.PathValue("binding_id")
	if !SafeIdentifier(bindingID) {
		writeError(w, http.StatusBadRequest, CodePayloadInvalid)
		return
	}
	pol, err := s.cfg.EventStore.GetAnalyticsPolicy(r.Context(), bindingID)
	if err != nil {
		writeEventErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pol)
}

func (s *Server) handlePutAnalyticsPolicy(w http.ResponseWriter, r *http.Request) {
	actor, err := s.cfg.AdminAuthorizer.Authorize(r)
	if err != nil {
		writeError(w, http.StatusForbidden, CodeForbidden)
		return
	}
	bindingID := r.PathValue("binding_id")
	if !SafeIdentifier(bindingID) {
		writeError(w, http.StatusBadRequest, CodePayloadInvalid)
		return
	}
	body, err := readBoundedBody(r, MaxMessageBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, CodePayloadInvalid)
		return
	}
	var req struct {
		AnalyticsEnabled bool             `json:"analytics_enabled"`
		CooldownSeconds  int              `json:"cooldown_seconds"`
		MaskRegions      []NormalizedRect `json:"mask_regions"`
		ExclusionRegions []NormalizedRect `json:"exclusion_regions"`
	}
	if err := DecodeStrictJSON(body, MaxMessageBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, CodePayloadInvalid)
		return
	}
	pol, err := s.cfg.EventStore.UpdateAnalyticsPolicy(r.Context(), AnalyticsPolicyRecord{
		BindingID:        bindingID,
		AnalyticsEnabled: req.AnalyticsEnabled,
		CooldownSeconds:  req.CooldownSeconds,
		MaskRegions:      req.MaskRegions,
		ExclusionRegions: req.ExclusionRegions,
	}, actor.ActorID)
	if err != nil {
		writeEventErr(w, err)
		return
	}
	// R5: Best-effort immediate push to connected v2 session for this gateway.
	s.pushAnalyticsPolicyUpdate(r.Context(), pol)
	writeJSON(w, http.StatusOK, pol)
}

func (s *Server) handleListSubscriberEvents(w http.ResponseWriter, r *http.Request) {
	tenantID, subscriberID, err := s.cfg.SubscriberAuthorizer.AuthorizeSubscriber(r)
	if err != nil {
		writeSubscriberAuthErr(w, err)
		return
	}
	childID := r.PathValue("child_id")
	if !SafeIdentifier(childID) {
		writeError(w, http.StatusBadRequest, CodePayloadInvalid)
		return
	}
	events, err := s.cfg.EventStore.ListSubscriberEvents(r.Context(), tenantID, subscriberID, childID, 50)
	if err != nil {
		writeEventErr(w, err)
		return
	}
	if events == nil {
		events = []SubscriberEventView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *Server) handleGetSubscriberEvent(w http.ResponseWriter, r *http.Request) {
	tenantID, subscriberID, err := s.cfg.SubscriberAuthorizer.AuthorizeSubscriber(r)
	if err != nil {
		writeSubscriberAuthErr(w, err)
		return
	}
	childID := r.PathValue("child_id")
	eventID := r.PathValue("event_id")
	if !SafeIdentifier(childID) || !SafeIdentifier(eventID) {
		writeError(w, http.StatusBadRequest, CodePayloadInvalid)
		return
	}
	ev, err := s.cfg.EventStore.GetSubscriberEvent(r.Context(), tenantID, subscriberID, childID, eventID)
	if err != nil {
		writeEventErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (s *Server) handleGetSubscriberSnapshot(w http.ResponseWriter, r *http.Request) {
	tenantID, subscriberID, err := s.cfg.SubscriberAuthorizer.AuthorizeSubscriber(r)
	if err != nil {
		writeSubscriberAuthErr(w, err)
		return
	}
	childID := r.PathValue("child_id")
	eventID := r.PathValue("event_id")
	if !SafeIdentifier(childID) || !SafeIdentifier(eventID) {
		writeError(w, http.StatusBadRequest, CodePayloadInvalid)
		return
	}
	key, err := s.cfg.EventStore.GetSubscriberSnapshotKey(r.Context(), tenantID, subscriberID, childID, eventID)
	if err != nil {
		writeEventErr(w, err)
		return
	}
	data, err := s.cfg.SnapshotStore.Get(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND")
		return
	}
	// R1 / P2-SEC-16: Re-authorize live ownership AND the exact event/object key immediately
	// before committing 200 JPEG headers so revocation during blocking storage read fails closed.
	t2, s2, authErr := s.cfg.SubscriberAuthorizer.AuthorizeSubscriber(r)
	if authErr != nil {
		writeSubscriberAuthErr(w, authErr)
		return
	}
	if t2 != tenantID || s2 != subscriberID {
		writeError(w, http.StatusNotFound, "NOT_FOUND")
		return
	}
	key2, err := s.cfg.EventStore.GetSubscriberSnapshotKey(r.Context(), tenantID, subscriberID, childID, eventID)
	if err != nil {
		writeEventErr(w, err)
		return
	}
	if key2 != key {
		writeError(w, http.StatusNotFound, "NOT_FOUND")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
