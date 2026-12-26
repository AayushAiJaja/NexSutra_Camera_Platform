package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrNotFound         = errors.New("gateway resource not found")
	ErrStaleRevision    = errors.New("stale revision")
	ErrDuplicateBinding = errors.New("child_id is already actively bound")
	ErrConflict         = errors.New("state conflict")
	ErrUnauthorized     = errors.New("unauthorized")
	ErrAuditUnavailable = errors.New("audit store unavailable")
	ErrIdempotencyClash = errors.New("idempotency key reused with different request")
)

// AdminActor describes the authenticated Platform admin performing a mutation.
type AdminActor struct {
	ActorID  string
	Role     string
	TenantID string
}

// CredentialRecord is the persisted gateway mTLS certificate record.
type CredentialRecord struct {
	GatewayID             string
	TenantID              string
	SiteID                string
	CredentialVersion     int64
	CertFingerprintSHA256 string
	SerialNumber          string
	SANURI                string
	State                 string // "active" or "revoked"
	NotBefore             time.Time
	NotAfter              time.Time
	RevokedAt             *time.Time
}

// ConnectionTokenRecord stores only the SHA-256 hash of a single-use token.
type ConnectionTokenRecord struct {
	TokenHash             [32]byte
	GatewayID             string
	CertFingerprintSHA256 string
	CredentialVersion     int64
	ExpiresAt             time.Time
	ConsumedAt            *time.Time
}

// BindingRecord is the persisted gateway-to-child binding.
type BindingRecord struct {
	BindingID               string
	GatewayID               string
	TenantID                string
	SiteID                  string
	LocalSourceID           string
	ChildID                 string
	BindingRevision         int64
	State                   string // "active" or "revoked"
	Profiles                []ProfileBinding
	OperatorConfirmationRef string
	UpdatedAt               time.Time
}

func (b BindingRecord) ToResponse() BindingResponse {
	profiles := make([]ProfileBinding, len(b.Profiles))
	copy(profiles, b.Profiles)
	return BindingResponse{
		BindingID:       b.BindingID,
		GatewayID:       b.GatewayID,
		SiteID:          b.SiteID,
		LocalSourceID:   b.LocalSourceID,
		ChildID:         b.ChildID,
		BindingRevision: b.BindingRevision,
		State:           b.State,
		Profiles:        profiles,
		UpdatedAt:       FormatUTC(b.UpdatedAt),
	}
}

func (c CredentialRecord) ToResponse(certPEM string) CredentialResponse {
	return CredentialResponse{
		GatewayID:             c.GatewayID,
		CredentialVersion:     c.CredentialVersion,
		CertFingerprintSHA256: c.CertFingerprintSHA256,
		SerialNumber:          c.SerialNumber,
		SANURI:                c.SANURI,
		State:                 c.State,
		NotBefore:             FormatUTC(c.NotBefore),
		NotAfter:              FormatUTC(c.NotAfter),
		CertificatePEM:        certPEM,
	}
}

// IdempotencyRecord caches a completed admin mutation response.
type IdempotencyRecord struct {
	ActorID      string
	Operation    string
	Key          string
	RequestHash  [32]byte
	StatusCode   int
	ResponseBody []byte
	ExpiresAt    time.Time
}

// Store defines the durable gateway contract store. Every credential/binding
// mutation MUST persist its state change and AuditEvent atomically (fail closed
// with ErrAuditUnavailable if audit persistence fails).
type Store interface {
	// Credentials
	GetCredentialByFingerprint(ctx context.Context, fingerprint string) (CredentialRecord, error)
	IssueCredential(ctx context.Context, rec CredentialRecord, audit AuditEvent) (CredentialRecord, error)
	RotateCredential(ctx context.Context, gatewayID string, expectedVersion int64, next CredentialRecord, revokePrevious bool, audit AuditEvent) (CredentialRecord, error)
	RevokeCredential(ctx context.Context, gatewayID string, expectedVersion int64, fingerprint string, audit AuditEvent) (CredentialRecord, error)

	// Connection tokens (single-use, hashed)
	SaveConnectionToken(ctx context.Context, tok ConnectionTokenRecord) error
	ConsumeConnectionToken(ctx context.Context, tokenHash [32]byte, gatewayID, fingerprint string, credentialVersion int64, now time.Time) error

	// Bindings
	CreateBinding(ctx context.Context, rec BindingRecord, audit AuditEvent) (BindingRecord, error)
	UpdateBinding(ctx context.Context, bindingID string, expectedRevision int64, profiles []ProfileBinding, confirmRef string, audit AuditEvent) (BindingRecord, error)
	RevokeBinding(ctx context.Context, bindingID string, expectedRevision int64, reason string, audit AuditEvent) (BindingRecord, error)
	ListActiveBindings(ctx context.Context, gatewayID string) ([]BindingRecord, error)

	// Idempotency
	GetIdempotency(ctx context.Context, actorID, operation, key string) (IdempotencyRecord, bool, error)
	PutIdempotency(ctx context.Context, rec IdempotencyRecord) error
}

// RevokedFingerprintsRotator is an optional Store extension that returns the
// exact certificate fingerprints revoked by an atomic RotateCredential
// transaction so local WS cleanup and media revocation target only those
// revoked credentials (F04, R01).
type RevokedFingerprintsRotator interface {
	RotateCredentialWithRevoked(ctx context.Context, gatewayID string, expectedVersion int64, next CredentialRecord, revokePrevious bool, audit AuditEvent) (CredentialRecord, []string, error)
}

var _ RevokedFingerprintsRotator = (*MemoryStore)(nil)

func newID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func hashToken(token string) [32]byte {
	return sha256.Sum256([]byte(token))
}

// MemoryStore is an in-memory transactional Store for unit/race/adversarial tests.
type MemoryStore struct {
	mu           sync.Mutex
	credentials  map[string]CredentialRecord // keyed by cert fingerprint
	gwVersions   map[string]int64            // latest credential_version per gateway
	tokens       map[[32]byte]ConnectionTokenRecord
	bindings     map[string]BindingRecord // keyed by binding_id
	activeChild   map[string]string        // child_id -> binding_id
	idempotency   map[string]IdempotencyRecord
	sessions      map[string]ActiveSessionRecord
	reservations  map[[32]byte]memReservation
	auditEvents   []AuditEvent
	failNextAudit bool
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		credentials: make(map[string]CredentialRecord),
		gwVersions:  make(map[string]int64),
		tokens:      make(map[[32]byte]ConnectionTokenRecord),
		bindings:    make(map[string]BindingRecord),
		activeChild: make(map[string]string),
		idempotency: make(map[string]IdempotencyRecord),
	}
}

// SetFailNextAudit injects an audit persistence failure for fail-closed tests.
func (m *MemoryStore) SetFailNextAudit(fail bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failNextAudit = fail
}

// AuditEvents returns a snapshot copy of committed audit events.
func (m *MemoryStore) AuditEvents() []AuditEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AuditEvent, len(m.auditEvents))
	copy(out, m.auditEvents)
	return out
}

func (m *MemoryStore) GetCredentialByFingerprint(_ context.Context, fingerprint string) (CredentialRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.credentials[fingerprint]
	if !ok {
		return CredentialRecord{}, ErrNotFound
	}
	return rec, nil
}

func (m *MemoryStore) IssueCredential(_ context.Context, rec CredentialRecord, audit AuditEvent) (CredentialRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failNextAudit {
		m.failNextAudit = false
		return CredentialRecord{}, ErrAuditUnavailable
	}
	if _, exists := m.credentials[rec.CertFingerprintSHA256]; exists {
		return CredentialRecord{}, ErrConflict
	}
	cur := m.gwVersions[rec.GatewayID]
	if cur > 0 {
		for _, c := range m.credentials {
			if c.GatewayID == rec.GatewayID && c.CredentialVersion == cur {
				if audit.TenantID != "" && c.TenantID != audit.TenantID {
					return CredentialRecord{}, ErrNotFound
				}
				break
			}
		}
		// Initial issue requires no existing version unless reprovisioning;
		// bump monotonically if reprovisioning.
		rec.CredentialVersion = cur + 1
	} else if rec.CredentialVersion < 1 {
		rec.CredentialVersion = 1
	}
	audit.OldRevision = cur
	audit.NewRevision = rec.CredentialVersion
	if audit.SiteID == "" {
		audit.SiteID = rec.SiteID
	}
	m.credentials[rec.CertFingerprintSHA256] = rec
	m.gwVersions[rec.GatewayID] = rec.CredentialVersion
	m.auditEvents = append(m.auditEvents, audit)
	return rec, nil
}

func (m *MemoryStore) RotateCredential(ctx context.Context, gatewayID string, expectedVersion int64, next CredentialRecord, revokePrevious bool, audit AuditEvent) (CredentialRecord, error) {
	rec, _, err := m.RotateCredentialWithRevoked(ctx, gatewayID, expectedVersion, next, revokePrevious, audit)
	return rec, err
}

func (m *MemoryStore) RotateCredentialWithRevoked(_ context.Context, gatewayID string, expectedVersion int64, next CredentialRecord, revokePrevious bool, audit AuditEvent) (CredentialRecord, []string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	curVer, ok := m.gwVersions[gatewayID]
	if !ok {
		return CredentialRecord{}, nil, ErrNotFound
	}
	if curVer != expectedVersion {
		return CredentialRecord{}, nil, ErrStaleRevision
	}
	var existingTenant, existingSite string
	for _, c := range m.credentials {
		if c.GatewayID == gatewayID && c.CredentialVersion == curVer {
			existingTenant = c.TenantID
			existingSite = c.SiteID
			break
		}
	}
	if existingTenant != "" && audit.TenantID != "" && existingTenant != audit.TenantID {
		return CredentialRecord{}, nil, ErrNotFound
	}
	if _, exists := m.credentials[next.CertFingerprintSHA256]; exists {
		return CredentialRecord{}, nil, ErrConflict
	}
	if m.failNextAudit {
		m.failNextAudit = false
		return CredentialRecord{}, nil, ErrAuditUnavailable
	}
	now := time.Now().UTC()
	var revokedFPs []string
	if revokePrevious {
		for fp, c := range m.credentials {
			if c.GatewayID == gatewayID && c.State == "active" {
				c.State = "revoked"
				t := now
				c.RevokedAt = &t
				m.credentials[fp] = c
				revokedFPs = append(revokedFPs, fp)
			}
		}
		sort.Strings(revokedFPs)
		for h, tok := range m.tokens {
			if tok.GatewayID == gatewayID && tok.ConsumedAt == nil {
				t := now
				tok.ConsumedAt = &t
				m.tokens[h] = tok
			}
		}
		if cur, ok := m.sessions[gatewayID]; ok {
			for _, rfp := range revokedFPs {
				if cur.CertFingerprintSHA256 == rfp {
					cur.AuthEpoch++
					cur.LeaseUntil = time.Time{}
					cur.Tombstoned = true
					cur.UpdatedAt = now
					m.sessions[gatewayID] = cur
					break
				}
			}
		}
	}
	next.CredentialVersion = curVer + 1
	next.State = "active"
	next.RevokedAt = nil
	if existingSite != "" {
		next.SiteID = existingSite
		audit.SiteID = existingSite
	}
	if existingTenant != "" {
		next.TenantID = existingTenant
		audit.TenantID = existingTenant
	}
	m.credentials[next.CertFingerprintSHA256] = next
	m.gwVersions[gatewayID] = next.CredentialVersion
	audit.OldRevision = curVer
	audit.NewRevision = next.CredentialVersion
	m.auditEvents = append(m.auditEvents, audit)
	return next, revokedFPs, nil
}

func (m *MemoryStore) RevokeCredential(_ context.Context, gatewayID string, expectedVersion int64, fingerprint string, audit AuditEvent) (CredentialRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.credentials[fingerprint]
	if !ok || rec.GatewayID != gatewayID || (audit.TenantID != "" && rec.TenantID != audit.TenantID) {
		return CredentialRecord{}, ErrNotFound
	}
	if rec.CredentialVersion != expectedVersion {
		return CredentialRecord{}, ErrStaleRevision
	}
	if m.failNextAudit {
		m.failNextAudit = false
		return CredentialRecord{}, ErrAuditUnavailable
	}
	now := time.Now().UTC()
	rec.State = "revoked"
	rec.RevokedAt = &now
	m.credentials[fingerprint] = rec
	for h, tok := range m.tokens {
		if tok.GatewayID == gatewayID && tok.CertFingerprintSHA256 == fingerprint && tok.ConsumedAt == nil {
			t := now
			tok.ConsumedAt = &t
			m.tokens[h] = tok
		}
	}
	if cur, ok := m.sessions[gatewayID]; ok && cur.CertFingerprintSHA256 == fingerprint {
		cur.AuthEpoch++
		cur.LeaseUntil = time.Time{}
		cur.Tombstoned = true
		cur.UpdatedAt = now
		m.sessions[gatewayID] = cur
	}
	audit.TenantID = rec.TenantID
	audit.SiteID = rec.SiteID
	audit.GatewayID = rec.GatewayID
	audit.OldRevision = rec.CredentialVersion
	audit.NewRevision = rec.CredentialVersion
	m.auditEvents = append(m.auditEvents, audit)
	return rec, nil
}

func (m *MemoryStore) SaveConnectionToken(_ context.Context, tok ConnectionTokenRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[tok.TokenHash] = tok
	return nil
}

func (m *MemoryStore) ConsumeConnectionToken(_ context.Context, tokenHash [32]byte, gatewayID, fingerprint string, credentialVersion int64, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tok, ok := m.tokens[tokenHash]
	if !ok || tok.ConsumedAt != nil || !now.Before(tok.ExpiresAt) {
		return ErrUnauthorized
	}
	if tok.GatewayID != gatewayID || tok.CertFingerprintSHA256 != fingerprint || tok.CredentialVersion != credentialVersion {
		return ErrUnauthorized
	}
	t := now.UTC()
	tok.ConsumedAt = &t
	m.tokens[tokenHash] = tok
	return nil
}

func (m *MemoryStore) CreateBinding(_ context.Context, rec BindingRecord, audit AuditEvent) (BindingRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur := m.gwVersions[rec.GatewayID]; cur > 0 && audit.TenantID != "" {
		for _, c := range m.credentials {
			if c.GatewayID == rec.GatewayID && c.CredentialVersion == cur && c.TenantID != audit.TenantID {
				return BindingRecord{}, ErrNotFound
			}
		}
	}
	if _, exists := m.activeChild[rec.ChildID]; exists {
		return BindingRecord{}, ErrDuplicateBinding
	}
	if m.failNextAudit {
		m.failNextAudit = false
		return BindingRecord{}, ErrAuditUnavailable
	}
	rec.State = "active"
	rec.BindingRevision = 1
	m.bindings[rec.BindingID] = rec
	m.activeChild[rec.ChildID] = rec.BindingID
	audit.OldRevision = 0
	audit.NewRevision = 1
	m.auditEvents = append(m.auditEvents, audit)
	return rec, nil
}

func (m *MemoryStore) UpdateBinding(_ context.Context, bindingID string, expectedRevision int64, profiles []ProfileBinding, confirmRef string, audit AuditEvent) (BindingRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.bindings[bindingID]
	if !ok || (audit.TenantID != "" && rec.TenantID != audit.TenantID) {
		return BindingRecord{}, ErrNotFound
	}
	if rec.State != "active" {
		return BindingRecord{}, ErrConflict
	}
	if rec.BindingRevision != expectedRevision {
		return BindingRecord{}, ErrStaleRevision
	}
	if m.failNextAudit {
		m.failNextAudit = false
		return BindingRecord{}, ErrAuditUnavailable
	}
	oldRev := rec.BindingRevision
	rec.BindingRevision = oldRev + 1
	rec.Profiles = make([]ProfileBinding, len(profiles))
	copy(rec.Profiles, profiles)
	rec.OperatorConfirmationRef = confirmRef
	rec.UpdatedAt = time.Now().UTC()
	m.bindings[bindingID] = rec
	audit.TenantID = rec.TenantID
	audit.SiteID = rec.SiteID
	audit.GatewayID = rec.GatewayID
	audit.ChildID = rec.ChildID
	audit.OldRevision = oldRev
	audit.NewRevision = rec.BindingRevision
	m.auditEvents = append(m.auditEvents, audit)
	return rec, nil
}

func (m *MemoryStore) RevokeBinding(_ context.Context, bindingID string, expectedRevision int64, reason string, audit AuditEvent) (BindingRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.bindings[bindingID]
	if !ok || (audit.TenantID != "" && rec.TenantID != audit.TenantID) {
		return BindingRecord{}, ErrNotFound
	}
	if rec.BindingRevision != expectedRevision {
		return BindingRecord{}, ErrStaleRevision
	}
	if m.failNextAudit {
		m.failNextAudit = false
		return BindingRecord{}, ErrAuditUnavailable
	}
	oldRev := rec.BindingRevision
	rec.BindingRevision = oldRev + 1
	rec.State = "revoked"
	rec.UpdatedAt = time.Now().UTC()
	m.bindings[bindingID] = rec
	if m.activeChild[rec.ChildID] == bindingID {
		delete(m.activeChild, rec.ChildID)
	}
	audit.TenantID = rec.TenantID
	audit.SiteID = rec.SiteID
	audit.GatewayID = rec.GatewayID
	audit.ChildID = rec.ChildID
	audit.OldRevision = oldRev
	audit.NewRevision = rec.BindingRevision
	audit.ReasonCode = reason
	m.auditEvents = append(m.auditEvents, audit)
	return rec, nil
}

func (m *MemoryStore) ListActiveBindings(_ context.Context, gatewayID string) ([]BindingRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []BindingRecord
	for _, b := range m.bindings {
		if b.GatewayID == gatewayID && b.State == "active" {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ChildID < out[j].ChildID })
	return out, nil
}

func idemKey(actorID, op, key string) string { return actorID + "\x00" + op + "\x00" + key }

func (m *MemoryStore) GetIdempotency(_ context.Context, actorID, operation, key string) (IdempotencyRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.idempotency[idemKey(actorID, operation, key)]
	if !ok || time.Now().After(rec.ExpiresAt) {
		return IdempotencyRecord{}, false, nil
	}
	return rec, true, nil
}

func (m *MemoryStore) PutIdempotency(_ context.Context, rec IdempotencyRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.idempotency[idemKey(rec.ActorID, rec.Operation, rec.Key)] = rec
	return nil
}
