package gateway

import (
	"context"
	"math"
	"time"
)

// ActiveSessionRecord represents the authoritative gateway session row in PostgreSQL (Phase 2a).
// Rows are NEVER deleted so auth_epoch stays strictly monotonic across reconnects and revocations.
type ActiveSessionRecord struct {
	GatewayID             string
	SessionID             string
	CertFingerprintSHA256 string
	AuthEpoch             int64
	Subprotocol           string
	LeaseUntil            time.Time
	Tombstoned            bool // True when PostgreSQL lease_until is '-infinity' (F07)
	ConnectedAt           time.Time
	UpdatedAt             time.Time
}

// SessionRegistry defines the optional authoritative session & lease persistence interface
// implemented by both PostgresStore (migrations/006_gateway_active_sessions.sql) and MemoryStore.
type SessionRegistry interface {
	ReserveConnectionToken(ctx context.Context, tokenHash [32]byte, gatewayID, fingerprint string, credVer int64, reservedBy string, ttl time.Duration) error
	ReleaseConnectionTokenReservation(ctx context.Context, tokenHash [32]byte, reservedBy string) error
	ActivateSession(ctx context.Context, tokenHash [32]byte, rec ActiveSessionRecord, leaseTTL time.Duration) (ActiveSessionRecord, error)
	ExtendSessionLease(ctx context.Context, gatewayID, sessionID, fingerprint string, leaseTTL time.Duration) (ActiveSessionRecord, error)
	GetActiveSession(ctx context.Context, gatewayID string) (ActiveSessionRecord, error)
	FenceSession(ctx context.Context, gatewayID, sessionID string) error
	FenceGatewayCredentialSession(ctx context.Context, gatewayID, revokedFingerprint string) error
}

// AuthoritativeSessionValidator is an optional SessionRegistry extension that
// validates credential validity (state, not_before, not_after) AND session
// authority (session_id, cert_fingerprint, auth_epoch, not tombstoned, unexpired
// lease) atomically against the authoritative clock WITHOUT extending the lease (F01).
type AuthoritativeSessionValidator interface {
	ValidateSession(ctx context.Context, gatewayID, sessionID, fingerprint string, authEpoch int64) (ActiveSessionRecord, error)
}

var _ SessionRegistry = (*MemoryStore)(nil)
var _ AuthoritativeSessionValidator = (*MemoryStore)(nil)

type memReservation struct {
	by string
	at time.Time
}

func (m *MemoryStore) ensureSessionsLocked() {
	if m.sessions == nil {
		m.sessions = make(map[string]ActiveSessionRecord)
	}
	if m.reservations == nil {
		m.reservations = make(map[[32]byte]memReservation)
	}
}

func (m *MemoryStore) memNowLocked() time.Time {
	return time.Now().UTC()
}

func (m *MemoryStore) ReserveConnectionToken(_ context.Context, tokenHash [32]byte, gatewayID, fingerprint string, credVer int64, reservedBy string, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = DefaultTokenReservationTTL
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureSessionsLocked()
	now := m.memNowLocked()

	cred, ok := m.credentials[fingerprint]
	if !ok || cred.GatewayID != gatewayID || cred.CredentialVersion != credVer || cred.State != "active" || now.Before(cred.NotBefore) || !now.Before(cred.NotAfter) {
		return ErrUnauthorized
	}
	tok, ok := m.tokens[tokenHash]
	if !ok || tok.GatewayID != gatewayID || tok.CertFingerprintSHA256 != fingerprint || tok.CredentialVersion != credVer || tok.ConsumedAt != nil || !now.Before(tok.ExpiresAt) {
		return ErrUnauthorized
	}
	if res, exists := m.reservations[tokenHash]; exists && now.Sub(res.at) < ttl {
		return ErrUnauthorized
	}
	m.reservations[tokenHash] = memReservation{by: reservedBy, at: now}
	return nil
}

func (m *MemoryStore) ReleaseConnectionTokenReservation(_ context.Context, tokenHash [32]byte, reservedBy string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureSessionsLocked()
	if res, exists := m.reservations[tokenHash]; exists && res.by == reservedBy {
		delete(m.reservations, tokenHash)
	}
	return nil
}

func (m *MemoryStore) ActivateSession(_ context.Context, tokenHash [32]byte, rec ActiveSessionRecord, leaseTTL time.Duration) (ActiveSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureSessionsLocked()
	now := m.memNowLocked()

	cred, ok := m.credentials[rec.CertFingerprintSHA256]
	if !ok || cred.GatewayID != rec.GatewayID || cred.State != "active" || now.Before(cred.NotBefore) || !now.Before(cred.NotAfter) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	tok, ok := m.tokens[tokenHash]
	if !ok || tok.GatewayID != rec.GatewayID || tok.CertFingerprintSHA256 != rec.CertFingerprintSHA256 || tok.ConsumedAt != nil || !now.Before(tok.ExpiresAt) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	res, ok := m.reservations[tokenHash]
	if !ok || res.by != rec.SessionID || !res.at.After(now.Add(-DefaultTokenReservationTTL)) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	tok.ConsumedAt = &now
	m.tokens[tokenHash] = tok
	delete(m.reservations, tokenHash)

	epoch := int64(1)
	if prev, exists := m.sessions[rec.GatewayID]; exists && prev.AuthEpoch < math.MaxInt64 {
		epoch = prev.AuthEpoch + 1
	}
	subproto := rec.Subprotocol
	if subproto == "" {
		subproto = Subprotocol
	}
	out := ActiveSessionRecord{
		GatewayID:             rec.GatewayID,
		SessionID:             rec.SessionID,
		CertFingerprintSHA256: rec.CertFingerprintSHA256,
		AuthEpoch:             epoch,
		Subprotocol:           subproto,
		LeaseUntil:            now.Add(leaseTTL),
		ConnectedAt:           now,
		UpdatedAt:             now,
	}
	m.sessions[rec.GatewayID] = out
	return out, nil
}

func (m *MemoryStore) ExtendSessionLease(_ context.Context, gatewayID, sessionID, fingerprint string, leaseTTL time.Duration) (ActiveSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureSessionsLocked()
	now := m.memNowLocked()

	cred, ok := m.credentials[fingerprint]
	if !ok || cred.GatewayID != gatewayID || cred.State != "active" || now.Before(cred.NotBefore) || !now.Before(cred.NotAfter) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	cur, ok := m.sessions[gatewayID]
	if !ok || cur.Tombstoned || cur.SessionID != sessionID || cur.CertFingerprintSHA256 != fingerprint || !now.Before(cur.LeaseUntil) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	cur.LeaseUntil = now.Add(leaseTTL)
	cur.UpdatedAt = now
	m.sessions[gatewayID] = cur
	return cur, nil
}

func (m *MemoryStore) ValidateSession(_ context.Context, gatewayID, sessionID, fingerprint string, authEpoch int64) (ActiveSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureSessionsLocked()
	now := m.memNowLocked()

	cred, ok := m.credentials[fingerprint]
	if !ok || cred.GatewayID != gatewayID || cred.State != "active" || now.Before(cred.NotBefore) || !now.Before(cred.NotAfter) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	cur, ok := m.sessions[gatewayID]
	if !ok || cur.Tombstoned || cur.SessionID != sessionID || cur.AuthEpoch != authEpoch || cur.CertFingerprintSHA256 != fingerprint || !now.Before(cur.LeaseUntil) {
		return ActiveSessionRecord{}, ErrUnauthorized
	}
	return cur, nil
}

func (m *MemoryStore) GetActiveSession(_ context.Context, gatewayID string) (ActiveSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureSessionsLocked()
	cur, ok := m.sessions[gatewayID]
	if !ok {
		return ActiveSessionRecord{}, ErrNotFound
	}
	return cur, nil
}

func (m *MemoryStore) FenceSession(_ context.Context, gatewayID, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureSessionsLocked()
	if cur, ok := m.sessions[gatewayID]; ok && cur.SessionID == sessionID {
		cur.LeaseUntil = time.Time{} // Tombstone — row NEVER deleted
		cur.Tombstoned = true
		cur.UpdatedAt = m.memNowLocked()
		m.sessions[gatewayID] = cur
	}
	return nil
}

func (m *MemoryStore) FenceGatewayCredentialSession(_ context.Context, gatewayID, revokedFingerprint string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureSessionsLocked()
	if cur, ok := m.sessions[gatewayID]; ok && cur.CertFingerprintSHA256 == revokedFingerprint {
		if cur.AuthEpoch < math.MaxInt64 {
			cur.AuthEpoch++
		}
		cur.LeaseUntil = time.Time{} // Tombstone — row NEVER deleted
		cur.Tombstoned = true
		cur.UpdatedAt = m.memNowLocked()
		m.sessions[gatewayID] = cur
	}
	return nil
}
