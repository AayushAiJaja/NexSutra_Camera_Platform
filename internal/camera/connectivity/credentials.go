package cameraconnectivity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
)

var (
	ErrCredentialNotFound      = errors.New("device credential not found")
	ErrCredentialConflict      = errors.New("device credential version conflict")
	ErrInvalidCredentialRecord = errors.New("persistent device credential record is invalid")
)

func (s *Server) activeProvision(ctx context.Context, deviceID string) (Provision, uint64, bool, error) {
	if s.credentialStore == nil {
		s.mu.RLock()
		p, ok := s.provisions[deviceID]
		s.mu.RUnlock()
		if !ok {
			return Provision{}, 0, false, nil
		}
		return p, p.credentialVersion, p.Revoked, nil
	}
	record, ok, err := s.credentialStore.Get(ctx, deviceID)
	if err != nil {
		return Provision{}, 0, false, err
	}
	if !ok {
		return Provision{}, 0, false, nil
	}
	if !validCredentialRecord(record) {
		return Provision{}, 0, false, ErrInvalidCredentialRecord
	}
	return provisionFromRecord(record), record.Version, record.RevokedAt != nil, nil
}

func credentialDeadline(p Provision) (time.Time, bool) {
	if p.ExpiresAt == "" {
		return time.Time{}, false
	}
	deadline, err := time.Parse(time.RFC3339, p.ExpiresAt)
	return deadline, err == nil
}

func (s *Server) issueCredential(w http.ResponseWriter, r *http.Request) {
	if !s.transportAllowed(r) {
		http.Error(w, "TLS required", http.StatusUpgradeRequired)
		return
	}
	if r.Header.Get("Origin") != "" {
		http.Error(w, "browser origins are not accepted", http.StatusForbidden)
		return
	}
	actor, reason, correlation, ok := s.authorizeAdmin(w, r)
	if !ok {
		return
	}
	deviceID := r.PathValue("deviceID")
	var req struct {
		CameraID        string   `json:"camera_id"`
		AllowedCommands []string `json:"allowed_commands"`
		ExpiresAt       *string  `json:"expires_at,omitempty"`
	}
	if !safeIdentifier(deviceID) || !decodeAdminJSON(w, r, &req) || !safeIdentifier(req.CameraID) || !validCommandAllowlist(req.AllowedCommands) {
		http.Error(w, "invalid credential issuance request", http.StatusBadRequest)
		return
	}
	expiresAt, err := parseRequestedExpiry(req.ExpiresAt)
	if err != nil {
		http.Error(w, "invalid credential expiry", http.StatusBadRequest)
		return
	}
	secret, hash, err := newDeviceSecret()
	if err != nil {
		http.Error(w, "credential generation unavailable", http.StatusInternalServerError)
		return
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	record := CredentialRecord{DeviceID: deviceID, CameraID: req.CameraID, CredentialHash: hash, ExpiresAt: expiresAt, AllowedCommands: append([]string(nil), req.AllowedCommands...), Version: 1}
	event := CredentialAuditEvent{ActorID: actor, DeviceID: deviceID, Action: "ISSUED", CredentialVersion: record.Version, ReasonCode: reason, CorrelationID: correlation, OccurredAt: time.Now().UTC()}
	if err := s.credentialStore.Create(r.Context(), record, event); err != nil {
		writeCredentialStoreError(w, err)
		return
	}
	s.installRecord(record)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"device_id": deviceID, "camera_id": req.CameraID, "credential": secret, "credential_version": record.Version, "expires_at": nullableTime(record.ExpiresAt)})
}

func (s *Server) issueClaimSecret(w http.ResponseWriter, r *http.Request) {
	if !s.transportAllowed(r) {
		http.Error(w, "TLS required", http.StatusUpgradeRequired)
		return
	}
	if r.Header.Get("Origin") != "" {
		http.Error(w, "browser origins are not accepted", http.StatusForbidden)
		return
	}
	actor, reason, correlation, ok := s.authorizeAdmin(w, r)
	if !ok {
		return
	}
	deviceID := r.PathValue("deviceID")
	if !safeIdentifier(deviceID) || s.claimProvisioner == nil {
		http.Error(w, "camera claim provisioning is unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		TenantID string `json:"tenant_id"`
	}
	if !decodeAdminJSON(w, r, &req) || !safeIdentifier(req.TenantID) {
		http.Error(w, "a trusted tenant assignment is required", http.StatusBadRequest)
		return
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	record, found, err := s.credentialStore.Get(r.Context(), deviceID)
	if err != nil {
		http.Error(w, "camera claim provisioning is unavailable", http.StatusServiceUnavailable)
		return
	}
	if !found || !validCredentialRecord(record) || record.RevokedAt != nil || !credentialActive(provisionFromRecord(record)) {
		http.Error(w, "camera claim provisioning is unavailable", http.StatusServiceUnavailable)
		return
	}
	secret, err := s.claimProvisioner.IssueCameraClaimSecret(r.Context(), record.CameraID, req.TenantID, actor, reason, correlation)
	if err != nil || len(secret) < 40 {
		http.Error(w, "camera claim provisioning is unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"device_id": deviceID, "camera_id": record.CameraID, "claim_secret": secret})
}

func (s *Server) rotateCredential(w http.ResponseWriter, r *http.Request) {
	if !s.transportAllowed(r) {
		http.Error(w, "TLS required", http.StatusUpgradeRequired)
		return
	}
	if r.Header.Get("Origin") != "" {
		http.Error(w, "browser origins are not accepted", http.StatusForbidden)
		return
	}
	actor, reason, correlation, ok := s.authorizeAdmin(w, r)
	if !ok {
		return
	}
	deviceID := r.PathValue("deviceID")
	var req struct {
		ExpiresAt *string `json:"expires_at,omitempty"`
	}
	if !safeIdentifier(deviceID) || !decodeAdminJSON(w, r, &req) {
		http.Error(w, "invalid credential rotation request", http.StatusBadRequest)
		return
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	current, found, err := s.credentialStore.Get(r.Context(), deviceID)
	if err != nil {
		writeCredentialStoreError(w, err)
		return
	}
	if !found || !validCredentialRecord(current) {
		http.Error(w, "device credential not found", http.StatusNotFound)
		return
	}
	expiresAt := current.ExpiresAt
	if req.ExpiresAt != nil {
		expiresAt, err = parseRequestedExpiry(req.ExpiresAt)
		if err != nil {
			http.Error(w, "invalid credential expiry", http.StatusBadRequest)
			return
		}
	}
	secret, hash, err := newDeviceSecret()
	if err != nil {
		http.Error(w, "credential generation unavailable", http.StatusInternalServerError)
		return
	}
	action := "ROTATED"
	if current.RevokedAt != nil {
		action = "REACTIVATED"
	}
	event := CredentialAuditEvent{ActorID: actor, DeviceID: deviceID, Action: action, CredentialVersion: current.Version + 1, ReasonCode: reason, CorrelationID: correlation, OccurredAt: time.Now().UTC()}
	record, err := s.credentialStore.Rotate(r.Context(), deviceID, current.Version, hash, expiresAt, event)
	if err != nil {
		writeCredentialStoreError(w, err)
		return
	}
	if !validCredentialRecord(record) || record.Version != current.Version+1 || record.CredentialHash != hash || record.RevokedAt != nil {
		http.Error(w, "credential service returned an invalid rotation result", http.StatusServiceUnavailable)
		return
	}
	s.installRecord(record)
	s.invalidateDeviceState(deviceID, "device credential rotated")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"device_id": deviceID, "credential": secret, "credential_version": record.Version, "expires_at": nullableTime(record.ExpiresAt)})
}

func (s *Server) revokeCredential(w http.ResponseWriter, r *http.Request) {
	if !s.transportAllowed(r) {
		http.Error(w, "TLS required", http.StatusUpgradeRequired)
		return
	}
	if r.Header.Get("Origin") != "" {
		http.Error(w, "browser origins are not accepted", http.StatusForbidden)
		return
	}
	actor, reason, correlation, ok := s.authorizeAdmin(w, r)
	if !ok {
		return
	}
	deviceID := r.PathValue("deviceID")
	if !safeIdentifier(deviceID) {
		http.Error(w, "invalid device identity", http.StatusBadRequest)
		return
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	current, found, err := s.credentialStore.Get(r.Context(), deviceID)
	if err != nil {
		writeCredentialStoreError(w, err)
		return
	}
	if !found || !validCredentialRecord(current) {
		http.Error(w, "device credential not found", http.StatusNotFound)
		return
	}
	if current.RevokedAt != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	event := CredentialAuditEvent{ActorID: actor, DeviceID: deviceID, Action: "REVOKED", CredentialVersion: current.Version + 1, ReasonCode: reason, CorrelationID: correlation, OccurredAt: time.Now().UTC()}
	record, err := s.credentialStore.Revoke(r.Context(), deviceID, current.Version, event)
	if err != nil {
		writeCredentialStoreError(w, err)
		return
	}
	if !validCredentialRecord(record) || record.Version != current.Version+1 || record.RevokedAt == nil {
		http.Error(w, "credential service returned an invalid revocation result", http.StatusServiceUnavailable)
		return
	}
	s.installRecord(record)
	s.invalidateDeviceState(deviceID, "device credential revoked")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) authorizeAdmin(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
	if s.adminAuthorizer == nil {
		http.Error(w, "operator authorization required", http.StatusForbidden)
		return "", "", "", false
	}
	actor, err := s.adminAuthorizer.AuthorizeDeviceCredentialAdmin(r.Context(), r)
	actor = strings.TrimSpace(actor)
	if err != nil || actor == "" || len(actor) > 128 {
		http.Error(w, "operator authorization required", http.StatusForbidden)
		return "", "", "", false
	}
	reason := strings.TrimSpace(r.Header.Get("X-Reason-Code"))
	if !validCredentialReason(reason) {
		http.Error(w, "X-Reason-Code must be COMPROMISED, TRANSFERRED, DECOMMISSIONED, or ADMINISTRATIVE", http.StatusBadRequest)
		return "", "", "", false
	}
	correlation := strings.TrimSpace(r.Header.Get("X-Correlation-ID"))
	if correlation == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			http.Error(w, "credential service unavailable", http.StatusInternalServerError)
			return "", "", "", false
		}
		correlation = base64.RawURLEncoding.EncodeToString(b)
	} else if !safeIdentifier(correlation) {
		http.Error(w, "invalid X-Correlation-ID", http.StatusBadRequest)
		return "", "", "", false
	}
	return actor, reason, correlation, true
}

func validCredentialReason(reason string) bool {
	switch reason {
	case "COMPROMISED", "TRANSFERRED", "DECOMMISSIONED", "ADMINISTRATIVE":
		return true
	default:
		return false
	}
}

func decodeAdminJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil {
		return false
	}
	var extra any
	return d.Decode(&extra) == io.EOF
}

func validCommandAllowlist(commands []string) bool {
	if len(commands) == 0 || len(commands) > 5 {
		return false
	}
	seen := map[string]bool{}
	for _, command := range commands {
		if !supportedCommand(command) || seen[command] {
			return false
		}
		seen[command] = true
	}
	return true
}

func parseRequestedExpiry(raw *string) (time.Time, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return time.Time{}, nil
	}
	value, err := time.Parse(time.RFC3339, *raw)
	if err != nil || !value.After(time.Now()) {
		return time.Time{}, errors.New("expiry must be a future RFC3339 timestamp")
	}
	return value.UTC(), nil
}

func newDeviceSecret() (string, [32]byte, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", [32]byte{}, err
	}
	secret := base64.RawURLEncoding.EncodeToString(bytes)
	return secret, sha256.Sum256([]byte(secret)), nil
}

func (s *Server) installRecord(record CredentialRecord) {
	p := provisionFromRecord(record)
	s.mu.Lock()
	s.provisions[record.DeviceID] = p
	s.mu.Unlock()
}

func (s *Server) invalidateDeviceState(deviceID, closeReason string) {
	s.mu.Lock()
	for hash, item := range s.tickets {
		if item.deviceID == deviceID {
			delete(s.tickets, hash)
		}
	}
	ds := s.sessions[deviceID]
	delete(s.sessions, deviceID)
	s.mu.Unlock()
	if ds != nil {
		ds.cancel()
		_ = ds.conn.Close(websocket.StatusPolicyViolation, closeReason)
		s.remove(ds)
	}
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value.UTC()
}

func writeCredentialStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrCredentialConflict):
		http.Error(w, "credential state changed; retry with current state", http.StatusConflict)
	case errors.Is(err, ErrCredentialNotFound):
		http.Error(w, "device credential not found", http.StatusNotFound)
	default:
		http.Error(w, "device credential service unavailable", http.StatusServiceUnavailable)
	}
}
