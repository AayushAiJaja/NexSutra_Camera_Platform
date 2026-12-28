package gateway

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// EventError carries a closed WP1-C v0.5 error code and HTTP status.
// Terminal is true ONLY when PromoteUploadTX2 has committed a terminal state
// transition (CANCELLED_REVOKED / EXPIRED) and it is safe to delete owned objects.
type EventError struct {
	Code       string
	HTTPStatus int
	Terminal   bool
}

func (e *EventError) Error() string { return e.Code }

func newEventErr(status int, code string) error {
	return &EventError{Code: code, HTTPStatus: status}
}

func newTerminalEventErr(err error) error {
	var ee *EventError
	if errors.As(err, &ee) {
		return &EventError{Code: ee.Code, HTTPStatus: ee.HTTPStatus, Terminal: true}
	}
	return &EventError{Code: CodeServiceUnavailable, HTTPStatus: http.StatusConflict, Terminal: true}
}

func isTerminalTX2Rejection(err error) bool {
	var ee *EventError
	return errors.As(err, &ee) && ee.Terminal
}

// AnalyticsPolicyRecord represents a binding_id-scoped analytics & privacy policy.
type AnalyticsPolicyRecord struct {
	BindingID         string           `json:"binding_id"`
	GatewayID         string           `json:"gateway_id"`
	ChildID           string           `json:"child_id"`
	TenantID          string           `json:"tenant_id"`
	BindingRevision   int64            `json:"binding_revision"`
	AnalyticsEnabled  bool             `json:"analytics_enabled"`
	MaskPolicyVersion int64            `json:"mask_policy_version"`
	MaskRegions       []NormalizedRect `json:"mask_regions"`
	ExclusionRegions  []NormalizedRect `json:"exclusion_regions"`
	CooldownSeconds   int              `json:"cooldown_seconds"`
	UpdatedAt         time.Time        `json:"updated_at"`
}

// CameraEntitlementRecord grants an individual subscriber access to a binding_id (S01).
type CameraEntitlementRecord struct {
	SubscriberID string
	BindingID    string
	TenantID     string
	SiteID       string
	ChildID      string
	Scope        string // "viewer" | "owner"
	GrantedAt    time.Time
	RevokedAt    *time.Time
}

// MotionEventRecord represents a row in gateway_motion_events.
type MotionEventRecord struct {
	EventPK            int64
	GatewayID          string
	ChildID            string
	BindingID          string
	TenantID           string
	SiteID             string
	BindingRevision    int64
	EventID            string
	RequestPayloadHash string
	SessionID          string
	AuthEpoch          int64
	MaskPolicyVersion  int64
	MotionScore        float64
	Width              int
	Height             int
	State              string
	ReasonCode         string
	CapturedAt         time.Time
	ExpiresAt          time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// UploadGrantRecord represents a row in gateway_snapshot_upload_grants.
type UploadGrantRecord struct {
	GrantID               string
	EventPK               int64
	GatewayID             string
	CertFingerprintSHA256 string
	SessionID             string
	AuthEpoch             int64
	ChildID               string
	BindingID             string
	BindingRevision       int64
	MaskPolicyVersion     int64
	TokenHash             [32]byte
	MaxBytes              int
	ExpiresAt             time.Time
	ConsumedAt            *time.Time
	AcceptedAttemptID     string
	RevokedAt             *time.Time
	RevokeReason          string
	CreatedAt             time.Time
}

// UploadAttemptRecord represents a row in gateway_upload_attempts (S02).
type UploadAttemptRecord struct {
	AttemptID  string
	EventPK    int64
	GrantID    string
	StagingKey string
	SHA256Hex  string
	ByteSize   int
	State      string // STAGING | ACCEPTED | REJECTED | ORPHANED | DELETED
	ReasonCode string
	DeletedAt  *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// SnapshotObjectRecord represents a row in gateway_snapshot_objects.
type SnapshotObjectRecord struct {
	EventPK           int64
	AcceptedAttemptID string
	FinalKey          string
	SHA256Hex         string
	ByteSize          int
	Width             int
	Height            int
	State             string // COMMITTED | AVAILABLE | EXPIRED | DELETED
	ExpiresAt         time.Time
	DeletedAt         *time.Time
	PromotedAt        *time.Time
	UpdatedAt         time.Time
}

// InferenceOutboxRecord represents a row in gateway_inference_outbox.
type InferenceOutboxRecord struct {
	OutboxID  int64
	EventPK   int64
	TenantID  string
	State     string // PENDING | DISPATCHED | COMPLETED | CANCELLED_REVOKED | FAILED | EXPIRED
	Attempts  int
	ExpiresAt time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// AnalyticsAuditRecord represents an append-only row in gateway_analytics_audit_events.
// Strictly sanitized: never contains raw images, JPEG bytes, credentials, bearer tokens, or query strings.
type AnalyticsAuditRecord struct {
	AuditID           int64
	EventType         string
	GatewayID         string
	ChildID           string
	TenantID          string
	ActorID           string
	EventPK           int64
	BindingRevision   int64
	MaskPolicyVersion int64
	ReasonCode        string
	ByteSize          int
	CreatedAt         time.Time
}

// SubscriberEventView is the safe external projection returned to entitled subscribers.
type SubscriberEventView struct {
	EventPK     int64       `json:"event_pk"`
	EventID     string      `json:"event_id"`
	ChildID     string      `json:"child_id"`
	MotionScore float64     `json:"motion_score"`
	Width       int         `json:"width"`
	Height      int         `json:"height"`
	CapturedAt  time.Time   `json:"captured_at"`
	ExpiresAt   time.Time   `json:"expires_at"`
	Detections  []Detection `json:"detections,omitempty"`
}

// UploadAdmission is returned by BeginUploadAttempt (Step 1).
type UploadAdmission struct {
	AttemptID  string
	EventPK    int64
	GrantID    string
	GatewayID  string
	StagingKey string
	MaxBytes   int
}

// CommitTX1Result is returned by CommitUploadTX1 (Step 2).
type CommitTX1Result struct {
	EventPK           int64
	AcceptedAttemptID string
	FinalKey          string
	StagingKey        string
	ByteSize          int
	ExpiresAt         time.Time
}

// SweepResult summarizes expired/orphan cleanup and crash recovery performed by SweepExpiredAndOrphans.
type SweepResult struct {
	OrphanedAttempts int
	RecoveredObjects int
	DeletedObjects   int
}

// EventStore defines the authoritative Phase 2b persistence & authorization contract.
type EventStore interface {
	GetAnalyticsPolicy(ctx context.Context, bindingID string) (AnalyticsPolicyRecord, error)
	UpdateAnalyticsPolicy(ctx context.Context, policy AnalyticsPolicyRecord, actorID string) (AnalyticsPolicyRecord, error)
	GrantCameraEntitlement(ctx context.Context, ent CameraEntitlementRecord) error
	RevokeCameraEntitlement(ctx context.Context, subscriberID, bindingID string) error

	IssueMotionEventGrant(ctx context.Context, gatewayID, fingerprint, sessionID string, authEpoch int64, req ChildMotionEventPayload) (ChildMotionEventAckPayload, error)
	GetEventStatus(ctx context.Context, gatewayID, fingerprint, sessionID string, authEpoch int64, req EventStatusRequestPayload) (EventStatusResponsePayload, error)

	// Two-phase upload acceptance (S02, S03).
	BeginUploadAttempt(ctx context.Context, tokenHash [32]byte, gatewayID, fingerprint string) (UploadAdmission, error)
	CommitUploadTX1(ctx context.Context, attemptID, gatewayID, fingerprint, sha256Hex string, byteSize, width, height int) (CommitTX1Result, error)
	RejectUploadAttempt(ctx context.Context, attemptID, gatewayID, reasonCode string) error
	PromoteUploadTX2(ctx context.Context, eventPK int64, attemptID, gatewayID, fingerprint string) error

	// Subscriber-scoped reads (S01).
	ListSubscriberEvents(ctx context.Context, tenantID, subscriberID, childID string, limit int) ([]SubscriberEventView, error)
	GetSubscriberEvent(ctx context.Context, tenantID, subscriberID, childID, eventID string) (SubscriberEventView, error)
	GetSubscriberSnapshotKey(ctx context.Context, tenantID, subscriberID, childID, eventID string) (string, error)

	// Maintenance sweeper.
	SweepExpiredAndOrphans(ctx context.Context, snapshots EventSnapshotStore) (SweepResult, error)
}

func generateUploadGrantToken() (string, [32]byte, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", [32]byte{}, err
	}
	tok := base64.RawURLEncoding.EncodeToString(raw[:])
	return tok, hashToken(tok), nil
}

// MemoryEventStore is a single-mutex serialized reference implementation of EventStore
// wired directly to a MemoryStore (sharing credentials, active sessions, and bindings)
// so all Phase 2b concurrency/security invariants can be tested deterministically with -race.
type MemoryEventStore struct {
	base         *MemoryStore
	nowFunc      func() time.Time
	grantTTL     time.Duration
	retentionTTL time.Duration

	mu           sync.Mutex
	nextEventPK  int64
	nextOutboxID int64
	nextAuditID  int64

	policies     map[string]AnalyticsPolicyRecord   // binding_id -> policy
	entitlements map[string]CameraEntitlementRecord // subscriber_id|binding_id -> ent
	events       map[int64]MotionEventRecord        // event_pk -> event
	eventByKey   map[string]int64                   // gw|child|rev|event_id -> event_pk
	grants       map[string]UploadGrantRecord       // grant_id -> grant
	grantByHash  map[[32]byte]string                // token_hash -> grant_id
	attempts     map[string]UploadAttemptRecord     // attempt_id -> attempt
	snapshots    map[int64]SnapshotObjectRecord     // event_pk -> snapshot
	outbox       map[int64]InferenceOutboxRecord    // event_pk -> outbox
	detections   map[int64][]Detection              // event_pk -> detections (inherit expires_at)
	audits       []AnalyticsAuditRecord
}

func NewMemoryEventStore(base *MemoryStore) *MemoryEventStore {
	return &MemoryEventStore{
		base:         base,
		nowFunc:      func() time.Time { return time.Now().UTC() },
		grantTTL:     DefaultUploadGrantTTL,
		retentionTTL: DefaultEventRetentionTTL,
		policies:     make(map[string]AnalyticsPolicyRecord),
		entitlements: make(map[string]CameraEntitlementRecord),
		events:       make(map[int64]MotionEventRecord),
		eventByKey:   make(map[string]int64),
		grants:       make(map[string]UploadGrantRecord),
		grantByHash:  make(map[[32]byte]string),
		attempts:     make(map[string]UploadAttemptRecord),
		snapshots:    make(map[int64]SnapshotObjectRecord),
		outbox:       make(map[int64]InferenceOutboxRecord),
		detections:   make(map[int64][]Detection),
	}
}

// SetClock overrides the authoritative clock for deterministic expiry tests.
func (m *MemoryEventStore) SetClock(fn func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nowFunc = fn
}

// OutboxCount returns the number of inference outbox rows (test inspection helper).
func (m *MemoryEventStore) OutboxCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.outbox)
}

// Audits returns a copy of all sanitized audit records (test inspection helper).
func (m *MemoryEventStore) Audits() []AnalyticsAuditRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AnalyticsAuditRecord, len(m.audits))
	copy(out, m.audits)
	return out
}

// EventState returns the state of an event by PK (test inspection helper).
func (m *MemoryEventStore) EventState(eventPK int64) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ev, ok := m.events[eventPK]
	if !ok {
		return "", false
	}
	return ev.State, true
}

func (m *MemoryEventStore) now() time.Time {
	return m.nowFunc().UTC()
}

func (m *MemoryEventStore) appendAuditLocked(a AnalyticsAuditRecord) {
	m.nextAuditID++
	a.AuditID = m.nextAuditID
	a.CreatedAt = m.now()
	m.audits = append(m.audits, a)
}

func entKey(subscriberID, bindingID string) string { return subscriberID + "\x00" + bindingID }
func evKey(gwID, childID string, rev int64, eventID string) string {
	return gwID + "\x00" + childID + "\x00" + strconv.FormatInt(rev, 10) + "\x00" + eventID
}

func (m *MemoryEventStore) getActiveBindingLocked(bindingID string) (BindingRecord, bool) {
	m.base.mu.Lock()
	defer m.base.mu.Unlock()
	b, ok := m.base.bindings[bindingID]
	if !ok || b.State != "active" {
		return BindingRecord{}, false
	}
	return b, true
}

func (m *MemoryEventStore) findActiveBindingForChildLocked(gwID, childID string) (BindingRecord, bool) {
	m.base.mu.Lock()
	defer m.base.mu.Unlock()
	for _, b := range m.base.bindings {
		if b.GatewayID == gwID && b.ChildID == childID && b.State == "active" {
			return b, true
		}
	}
	return BindingRecord{}, false
}

func (m *MemoryEventStore) verifyCredAndSessionLocked(gwID, fp, sessionID string, authEpoch int64, now time.Time) error {
	m.base.mu.Lock()
	defer m.base.mu.Unlock()
	cred, ok := m.base.credentials[fp]
	if !ok || cred.GatewayID != gwID || cred.State != "active" || now.Before(cred.NotBefore) || !now.Before(cred.NotAfter) {
		return newEventErr(http.StatusUnauthorized, CodeGrantRevoked)
	}
	sess, ok := m.base.sessions[gwID]
	if !ok || sess.Tombstoned || sess.SessionID != sessionID || sess.AuthEpoch != authEpoch || sess.CertFingerprintSHA256 != fp {
		return newEventErr(http.StatusConflict, CodeStaleSession)
	}
	if !now.Before(sess.LeaseUntil) {
		return newEventErr(http.StatusConflict, CodeLeaseExpired)
	}
	return nil
}

func (m *MemoryEventStore) GetAnalyticsPolicy(_ context.Context, bindingID string) (AnalyticsPolicyRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.policies[bindingID]
	if !ok {
		return AnalyticsPolicyRecord{}, ErrNotFound
	}
	return p, nil
}

func (m *MemoryEventStore) UpdateAnalyticsPolicy(_ context.Context, req AnalyticsPolicyRecord, actorID string) (AnalyticsPolicyRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.getActiveBindingLocked(req.BindingID)
	if !ok {
		return AnalyticsPolicyRecord{}, ErrNotFound
	}
	if req.CooldownSeconds == 0 {
		req.CooldownSeconds = 10
	}
	if req.CooldownSeconds < 5 || req.CooldownSeconds > 300 {
		return AnalyticsPolicyRecord{}, newEventErr(http.StatusBadRequest, CodePayloadInvalid)
	}
	for _, r := range req.MaskRegions {
		if !r.Valid() {
			return AnalyticsPolicyRecord{}, newEventErr(http.StatusBadRequest, CodeMaskPolicyInvalid)
		}
	}
	for _, r := range req.ExclusionRegions {
		if !r.Valid() {
			return AnalyticsPolicyRecord{}, newEventErr(http.StatusBadRequest, CodeMaskPolicyInvalid)
		}
	}
	now := m.now()
	ver := int64(1)
	if prev, exists := m.policies[req.BindingID]; exists {
		ver = prev.MaskPolicyVersion + 1
	}
	out := AnalyticsPolicyRecord{
		BindingID:         b.BindingID,
		GatewayID:         b.GatewayID,
		ChildID:           b.ChildID,
		TenantID:          b.TenantID,
		BindingRevision:   b.BindingRevision,
		AnalyticsEnabled:  req.AnalyticsEnabled,
		MaskPolicyVersion: ver,
		MaskRegions:       append([]NormalizedRect(nil), req.MaskRegions...),
		ExclusionRegions:  append([]NormalizedRect(nil), req.ExclusionRegions...),
		CooldownSeconds:   req.CooldownSeconds,
		UpdatedAt:         now,
	}
	m.policies[b.BindingID] = out

	// Revoke all unconsumed grants under superseded policy version or disabled analytics.
	reason := CodeMaskPolicyStale
	if !out.AnalyticsEnabled {
		reason = CodeAnalyticsDisabled
	}
	for id, g := range m.grants {
		if g.BindingID == b.BindingID && g.ConsumedAt == nil && g.RevokedAt == nil {
			t := now
			g.RevokedAt = &t
			g.RevokeReason = reason
			m.grants[id] = g
		}
	}
	m.appendAuditLocked(AnalyticsAuditRecord{
		EventType:         AuditAnalyticsPolicyUpdated,
		GatewayID:         b.GatewayID,
		ChildID:           b.ChildID,
		TenantID:          b.TenantID,
		ActorID:           actorID,
		BindingRevision:   b.BindingRevision,
		MaskPolicyVersion: out.MaskPolicyVersion,
	})
	return out, nil
}

func (m *MemoryEventStore) GrantCameraEntitlement(_ context.Context, ent CameraEntitlementRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.getActiveBindingLocked(ent.BindingID)
	if !ok {
		return ErrNotFound
	}
	if ent.Scope == "" {
		ent.Scope = "viewer"
	}
	ent.TenantID = b.TenantID
	ent.SiteID = b.SiteID
	ent.ChildID = b.ChildID
	ent.GrantedAt = m.now()
	ent.RevokedAt = nil
	m.entitlements[entKey(ent.SubscriberID, ent.BindingID)] = ent
	return nil
}

func (m *MemoryEventStore) RevokeCameraEntitlement(_ context.Context, subscriberID, bindingID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := entKey(subscriberID, bindingID)
	ent, ok := m.entitlements[k]
	if !ok {
		return ErrNotFound
	}
	now := m.now()
	ent.RevokedAt = &now
	m.entitlements[k] = ent
	return nil
}

func (m *MemoryEventStore) IssueMotionEventGrant(_ context.Context, gwID, fp, sessionID string, authEpoch int64, req ChildMotionEventPayload) (ChildMotionEventAckPayload, error) {
	capturedAt, err := req.Validate()
	if err != nil {
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: CodePayloadInvalid}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if err := m.verifyCredAndSessionLocked(gwID, fp, sessionID, authEpoch, now); err != nil {
		var ee *EventError
		errors.As(err, &ee)
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: ee.Code}, nil
	}
	b, ok := m.findActiveBindingForChildLocked(gwID, req.ChildID)
	if !ok || b.BindingRevision != req.BindingRevision {
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: CodeStaleBinding}, nil
	}
	pol, ok := m.policies[b.BindingID]
	if !ok || !pol.AnalyticsEnabled {
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: CodeAnalyticsDisabled}, nil
	}
	if pol.MaskPolicyVersion != req.MaskPolicyVersion {
		return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: CodeMaskPolicyStale}, nil
	}

	payloadHash := req.RequestPayloadHash()
	ek := evKey(gwID, req.ChildID, req.BindingRevision, req.EventID)
	if existingPK, exists := m.eventByKey[ek]; exists {
		ev := m.events[existingPK]
		if ev.RequestPayloadHash != payloadHash {
			return ChildMotionEventAckPayload{EventID: req.EventID, Status: "REJECTED", ReasonCode: CodeIdempotencyConflict}, nil
		}
		return ChildMotionEventAckPayload{
			EventID:   ev.EventID,
			Status:    ev.State,
			ExpiresAt: FormatUTC(ev.ExpiresAt),
		}, nil
	}

	m.nextEventPK++
	pk := m.nextEventPK
	eventExpires := now.Add(m.retentionTTL)
	ev := MotionEventRecord{
		EventPK:            pk,
		GatewayID:          gwID,
		ChildID:            req.ChildID,
		BindingID:          b.BindingID,
		TenantID:           b.TenantID, // authoritative binding only
		SiteID:             b.SiteID,   // authoritative binding only
		BindingRevision:    b.BindingRevision,
		EventID:            req.EventID,
		RequestPayloadHash: payloadHash,
		SessionID:          sessionID,
		AuthEpoch:          authEpoch,
		MaskPolicyVersion:  pol.MaskPolicyVersion,
		MotionScore:        req.MotionScore,
		Width:              req.Width,
		Height:             req.Height,
		State:              EventStateGrantIssued,
		CapturedAt:         capturedAt,
		ExpiresAt:          eventExpires,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	m.events[pk] = ev
	m.eventByKey[ek] = pk

	grantTok, tokHash, err := generateUploadGrantToken()
	if err != nil {
		return ChildMotionEventAckPayload{}, err
	}
	grantID := newID("gr")
	grantExpires := now.Add(m.grantTTL)
	m.grants[grantID] = UploadGrantRecord{
		GrantID:               grantID,
		EventPK:               pk,
		GatewayID:             gwID,
		CertFingerprintSHA256: fp,
		SessionID:             sessionID,
		AuthEpoch:             authEpoch,
		ChildID:               req.ChildID,
		BindingID:             b.BindingID,
		BindingRevision:       b.BindingRevision,
		MaskPolicyVersion:     pol.MaskPolicyVersion,
		TokenHash:             tokHash,
		MaxBytes:              req.SnapshotBytes,
		ExpiresAt:             grantExpires,
		CreatedAt:             now,
	}
	m.grantByHash[tokHash] = grantID
	m.appendAuditLocked(AnalyticsAuditRecord{
		EventType:         AuditAnalyticsUploadGrantIssued,
		GatewayID:         gwID,
		ChildID:           req.ChildID,
		TenantID:          b.TenantID,
		EventPK:           pk,
		BindingRevision:   b.BindingRevision,
		MaskPolicyVersion: pol.MaskPolicyVersion,
		ByteSize:          req.SnapshotBytes,
	})
	return ChildMotionEventAckPayload{
		EventID:     req.EventID,
		Status:      EventStateGrantIssued,
		ExpiresAt:   FormatUTC(grantExpires),
		GrantID:     grantID,
		UploadGrant: grantTok,
		UploadURL:   SnapshotUploadRoute,
		MaxBytes:    req.SnapshotBytes,
	}, nil
}

func (m *MemoryEventStore) GetEventStatus(_ context.Context, gwID, fp, sessionID string, authEpoch int64, req EventStatusRequestPayload) (EventStatusResponsePayload, error) {
	if !req.Validate() {
		return EventStatusResponsePayload{EventID: req.EventID, State: EventStateRejected, ReasonCode: CodePayloadInvalid}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if err := m.verifyCredAndSessionLocked(gwID, fp, sessionID, authEpoch, now); err != nil {
		var ee *EventError
		errors.As(err, &ee)
		return EventStatusResponsePayload{EventID: req.EventID, State: EventStateRejected, ReasonCode: ee.Code}, nil
	}
	pk, exists := m.eventByKey[evKey(gwID, req.ChildID, req.BindingRevision, req.EventID)]
	if !exists {
		return EventStatusResponsePayload{}, ErrNotFound
	}
	ev := m.events[pk]
	resp := EventStatusResponsePayload{EventID: ev.EventID, State: ev.State, ReasonCode: ev.ReasonCode}
	if ev.State != EventStateGrantIssued {
		return resp, nil
	}
	b, ok := m.getActiveBindingLocked(ev.BindingID)
	if !ok || b.BindingRevision != ev.BindingRevision {
		resp.ReasonCode = CodeStaleBinding
		return resp, nil
	}
	pol, ok := m.policies[ev.BindingID]
	if !ok || !pol.AnalyticsEnabled {
		resp.ReasonCode = CodeAnalyticsDisabled
		return resp, nil
	}
	if pol.MaskPolicyVersion != ev.MaskPolicyVersion {
		resp.ReasonCode = CodeMaskPolicyStale
		return resp, nil
	}
	if now.Sub(ev.CreatedAt) >= MaxEventAge {
		resp.ReasonCode = CodeGrantExpired
		return resp, nil
	}
	var validGrantID string
	var validGrantExp time.Time
	var expiredUnrevokedIDs []string
	for id, g := range m.grants {
		if g.EventPK != pk {
			continue
		}
		if g.ConsumedAt != nil {
			resp.ReasonCode = CodeGrantUsed
			return resp, nil
		}
		if g.RevokedAt == nil {
			if now.Before(g.ExpiresAt) {
				validGrantID = id
				validGrantExp = g.ExpiresAt
			} else {
				expiredUnrevokedIDs = append(expiredUnrevokedIDs, id)
			}
		}
	}
	// GR01 / GR02: Return still-valid unconsumed grant metadata without replacing it.
	if validGrantID != "" {
		resp.GrantID = validGrantID
		resp.ExpiresAt = FormatUTC(validGrantExp)
		return resp, nil
	}
	// F02: Do not classify missing or all-revoked grants as ordinary expiration,
	// and never mint a replacement grant without an eligible expired predecessor.
	if len(expiredUnrevokedIDs) == 0 {
		resp.ReasonCode = CodeGrantRevoked
		return resp, nil
	}
	if !req.RequestReplacementGrant {
		resp.ReasonCode = CodeGrantExpired
		return resp, nil
	}
	// Revoke only expired unconsumed grants before issuing replacement (GR03).
	for _, id := range expiredUnrevokedIDs {
		g := m.grants[id]
		t := now
		g.RevokedAt = &t
		g.RevokeReason = CodeGrantExpired
		m.grants[id] = g
	}
	grantTok, tokHash, err := generateUploadGrantToken()
	if err != nil {
		return EventStatusResponsePayload{}, err
	}
	grantID := newID("gr")
	grantExpires := now.Add(m.grantTTL)
	m.grants[grantID] = UploadGrantRecord{
		GrantID:               grantID,
		EventPK:               pk,
		GatewayID:             gwID,
		CertFingerprintSHA256: fp,
		SessionID:             sessionID,
		AuthEpoch:             authEpoch,
		ChildID:               ev.ChildID,
		BindingID:             b.BindingID,
		BindingRevision:       b.BindingRevision,
		MaskPolicyVersion:     pol.MaskPolicyVersion,
		TokenHash:             tokHash,
		MaxBytes:              MaxSnapshotBytes,
		ExpiresAt:             grantExpires,
		CreatedAt:             now,
	}
	m.grantByHash[tokHash] = grantID
	resp.GrantID = grantID
	resp.UploadGrant = grantTok
	resp.UploadURL = SnapshotUploadRoute
	resp.MaxBytes = MaxSnapshotBytes
	resp.ExpiresAt = FormatUTC(grantExpires)
	return resp, nil
}

func (m *MemoryEventStore) BeginUploadAttempt(_ context.Context, tokenHash [32]byte, gwID, fp string) (UploadAdmission, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	grantID, ok := m.grantByHash[tokenHash]
	if !ok {
		return UploadAdmission{}, newEventErr(http.StatusUnauthorized, CodeGrantRevoked)
	}
	g := m.grants[grantID]
	if g.GatewayID != gwID || g.CertFingerprintSHA256 != fp {
		return UploadAdmission{}, newEventErr(http.StatusUnauthorized, CodeGrantRevoked)
	}
	if g.ConsumedAt != nil {
		return UploadAdmission{}, newEventErr(http.StatusConflict, CodeGrantUsed)
	}
	if g.RevokedAt != nil {
		return UploadAdmission{}, newEventErr(http.StatusForbidden, CodeGrantRevoked)
	}
	if !now.Before(g.ExpiresAt) {
		return UploadAdmission{}, newEventErr(http.StatusUnauthorized, CodeGrantExpired)
	}
	ev, ok := m.events[g.EventPK]
	if !ok || !now.Before(ev.ExpiresAt) {
		return UploadAdmission{}, newEventErr(http.StatusConflict, CodeGrantExpired)
	}
	if err := m.verifyCredAndSessionLocked(gwID, fp, g.SessionID, g.AuthEpoch, now); err != nil {
		return UploadAdmission{}, err
	}
	// Enforce max_concurrent_attempts_per_event = 2 (S02).
	activeCount := 0
	for _, att := range m.attempts {
		if att.EventPK == g.EventPK && att.State == "STAGING" {
			activeCount++
		}
	}
	if activeCount >= MaxConcurrentUploadAttempts {
		return UploadAdmission{}, newEventErr(http.StatusTooManyRequests, CodeQuotaExceeded)
	}
	attemptID := newID("att")
	stagingKey := StagingObjectKey(g.EventPK, attemptID)
	m.attempts[attemptID] = UploadAttemptRecord{
		AttemptID:  attemptID,
		EventPK:    g.EventPK,
		GrantID:    g.GrantID,
		StagingKey: stagingKey,
		State:      "STAGING",
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	return UploadAdmission{
		AttemptID:  attemptID,
		EventPK:    g.EventPK,
		GrantID:    g.GrantID,
		GatewayID:  gwID,
		StagingKey: stagingKey,
		MaxBytes:   g.MaxBytes,
	}, nil
}

func (m *MemoryEventStore) checkSixConditionsLocked(g UploadGrantRecord, ev MotionEventRecord, fp string, now time.Time) error {
	if err := m.verifyCredAndSessionLocked(g.GatewayID, fp, g.SessionID, g.AuthEpoch, now); err != nil {
		return err
	}
	b, ok := m.getActiveBindingLocked(g.BindingID)
	if !ok || b.BindingRevision != g.BindingRevision || b.TenantID != ev.TenantID {
		return newEventErr(http.StatusConflict, CodeStaleBinding)
	}
	pol, ok := m.policies[g.BindingID]
	if !ok || !pol.AnalyticsEnabled || pol.TenantID != ev.TenantID || pol.BindingRevision != g.BindingRevision {
		return newEventErr(http.StatusForbidden, CodeAnalyticsDisabled)
	}
	if pol.MaskPolicyVersion != g.MaskPolicyVersion {
		return newEventErr(http.StatusConflict, CodeMaskPolicyStale)
	}
	if !now.Before(ev.ExpiresAt) {
		return newEventErr(http.StatusConflict, CodeGrantExpired)
	}
	return nil
}

func (m *MemoryEventStore) CommitUploadTX1(_ context.Context, attemptID, gwID, fp, sha256Hex string, byteSize, width, height int) (CommitTX1Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	att, ok := m.attempts[attemptID]
	if !ok || att.State != "STAGING" {
		return CommitTX1Result{}, newEventErr(http.StatusConflict, CodeGrantUsed)
	}
	g, ok := m.grants[att.GrantID]
	if !ok || g.GatewayID != gwID || g.CertFingerprintSHA256 != fp {
		return CommitTX1Result{}, newEventErr(http.StatusUnauthorized, CodeGrantRevoked)
	}
	ev := m.events[g.EventPK]
	if g.ConsumedAt != nil {
		return CommitTX1Result{}, newEventErr(http.StatusConflict, CodeGrantUsed)
	}
	if g.RevokedAt != nil {
		return CommitTX1Result{}, newEventErr(http.StatusForbidden, CodeGrantRevoked)
	}
	if !now.Before(g.ExpiresAt) {
		return CommitTX1Result{}, newEventErr(http.StatusUnauthorized, CodeGrantExpired)
	}
	if byteSize <= 0 || byteSize > g.MaxBytes {
		return CommitTX1Result{}, newEventErr(http.StatusRequestEntityTooLarge, CodePayloadInvalid)
	}
	if ev.Width != width || ev.Height != height {
		return CommitTX1Result{}, newEventErr(http.StatusBadRequest, CodePayloadInvalid)
	}
	if err := m.checkSixConditionsLocked(g, ev, fp, now); err != nil {
		return CommitTX1Result{}, err
	}

	// Winner commits TX1.
	t := now
	g.ConsumedAt = &t
	g.AcceptedAttemptID = attemptID
	m.grants[g.GrantID] = g

	att.State = "ACCEPTED"
	att.SHA256Hex = sha256Hex
	att.ByteSize = byteSize
	att.UpdatedAt = now
	m.attempts[attemptID] = att

	finalKey := FinalObjectKey(ev.EventPK, attemptID)
	m.snapshots[ev.EventPK] = SnapshotObjectRecord{
		EventPK:           ev.EventPK,
		AcceptedAttemptID: attemptID,
		FinalKey:          finalKey,
		SHA256Hex:         sha256Hex,
		ByteSize:          byteSize,
		Width:             ev.Width,
		Height:            ev.Height,
		State:             EventStateCommitted,
		ExpiresAt:         ev.ExpiresAt,
		UpdatedAt:         now,
	}
	ev.State = EventStateCommitted
	ev.UpdatedAt = now
	m.events[ev.EventPK] = ev

	return CommitTX1Result{
		EventPK:           ev.EventPK,
		AcceptedAttemptID: attemptID,
		FinalKey:          finalKey,
		StagingKey:        att.StagingKey,
		ByteSize:          byteSize,
		ExpiresAt:         ev.ExpiresAt,
	}, nil
}

func (m *MemoryEventStore) RejectUploadAttempt(_ context.Context, attemptID, gwID, reasonCode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	att, ok := m.attempts[attemptID]
	if !ok || att.State == "ACCEPTED" {
		return nil
	}
	now := m.now()
	att.State = "REJECTED"
	att.ReasonCode = reasonCode
	att.UpdatedAt = now
	m.attempts[attemptID] = att
	ev := m.events[att.EventPK]
	m.appendAuditLocked(AnalyticsAuditRecord{
		EventType:         AuditAnalyticsSnapshotDenied,
		GatewayID:         gwID,
		ChildID:           ev.ChildID,
		TenantID:          ev.TenantID,
		EventPK:           ev.EventPK,
		BindingRevision:   ev.BindingRevision,
		MaskPolicyVersion: ev.MaskPolicyVersion,
		ReasonCode:        reasonCode,
	})
	return nil
}

func (m *MemoryEventStore) PromoteUploadTX2(_ context.Context, eventPK int64, attemptID, gwID, fp string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	snap, ok := m.snapshots[eventPK]
	if !ok || snap.AcceptedAttemptID != attemptID || snap.State != EventStateCommitted {
		return newEventErr(http.StatusConflict, CodeGrantUsed)
	}
	ev := m.events[eventPK]
	att := m.attempts[attemptID]
	g := m.grants[att.GrantID]
	// TX2 rechecks all six conditions + event.expires_at (grant expiry no longer applies after TX1 consume).
	if err := m.checkSixConditionsLocked(g, ev, fp, now); err != nil {
		if !now.Before(ev.ExpiresAt) {
			ev.State = EventStateExpired
			snap.State = EventStateExpired
		} else {
			ev.State = EventStateCancelledRevoked
			snap.State = EventStateExpired
		}
		var ee *EventError
		if errors.As(err, &ee) {
			ev.ReasonCode = ee.Code
		}
		ev.UpdatedAt = now
		snap.UpdatedAt = now
		m.events[eventPK] = ev
		m.snapshots[eventPK] = snap
		m.appendAuditLocked(AnalyticsAuditRecord{
			EventType:         AuditAnalyticsSnapshotDenied,
			GatewayID:         gwID,
			ChildID:           ev.ChildID,
			TenantID:          ev.TenantID,
			EventPK:           ev.EventPK,
			BindingRevision:   ev.BindingRevision,
			MaskPolicyVersion: ev.MaskPolicyVersion,
			ReasonCode:        ev.ReasonCode,
		})
		return newTerminalEventErr(err)
	}

	// Transition COMMITTED -> AVAILABLE and enqueue outbox atomically.
	t := now
	snap.State = EventStateAvailable
	snap.PromotedAt = &t
	snap.UpdatedAt = now
	m.snapshots[eventPK] = snap

	ev.State = EventStateAvailable
	ev.UpdatedAt = now
	m.events[eventPK] = ev

	if _, exists := m.outbox[eventPK]; !exists {
		m.nextOutboxID++
		m.outbox[eventPK] = InferenceOutboxRecord{
			OutboxID:  m.nextOutboxID,
			EventPK:   eventPK,
			TenantID:  ev.TenantID,
			State:     "PENDING",
			ExpiresAt: ev.ExpiresAt,
			CreatedAt: now,
			UpdatedAt: now,
		}
	}
	m.appendAuditLocked(AnalyticsAuditRecord{
		EventType:         AuditAnalyticsSnapshotAccepted,
		GatewayID:         gwID,
		ChildID:           ev.ChildID,
		TenantID:          ev.TenantID,
		EventPK:           ev.EventPK,
		BindingRevision:   ev.BindingRevision,
		MaskPolicyVersion: ev.MaskPolicyVersion,
		ByteSize:          snap.ByteSize,
	})
	return nil
}

func (m *MemoryEventStore) subscriberEntitledLocked(tenantID, subscriberID, bindingID string) bool {
	ent, ok := m.entitlements[entKey(subscriberID, bindingID)]
	return ok && ent.RevokedAt == nil && ent.TenantID == tenantID
}

func (m *MemoryEventStore) ListSubscriberEvents(_ context.Context, tenantID, subscriberID, childID string, limit int) ([]SubscriberEventView, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Decision B + P2-SEC-16: Match PostgresEventStore — authorize by active
	// entitlement on the binding (regardless of binding state, matching detail/snapshot).
	hasEntitlement := false
	for _, ent := range m.entitlements {
		if ent.SubscriberID == subscriberID && ent.TenantID == tenantID && ent.RevokedAt == nil {
			m.base.mu.Lock()
			b, ok := m.base.bindings[ent.BindingID]
			m.base.mu.Unlock()
			if ok && b.ChildID == childID && b.TenantID == tenantID {
				hasEntitlement = true
				break
			}
		}
	}
	if !hasEntitlement {
		return nil, ErrNotFound
	}
	now := m.now()
	var out []SubscriberEventView
	for pk, snap := range m.snapshots {
		ev := m.events[pk]
		if ev.ChildID != childID || ev.TenantID != tenantID {
			continue
		}
		if snap.State != EventStateAvailable || ev.State != EventStateAvailable || snap.DeletedAt != nil || !now.Before(snap.ExpiresAt) {
			continue
		}
		if !m.subscriberEntitledLocked(tenantID, subscriberID, ev.BindingID) {
			continue
		}
		out = append(out, SubscriberEventView{
			EventPK:     ev.EventPK,
			EventID:     ev.EventID,
			ChildID:     ev.ChildID,
			MotionScore: ev.MotionScore,
			Width:       ev.Width,
			Height:      ev.Height,
			CapturedAt:  ev.CapturedAt,
			ExpiresAt:   snap.ExpiresAt,
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryEventStore) GetSubscriberEvent(_ context.Context, tenantID, subscriberID, childID, eventID string) (SubscriberEventView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	// R-001: Match PostgresEventStore semantics — filter eligibility & entitlement first,
	// then deterministically pick the newest event (binding_revision DESC, captured_at DESC, event_pk DESC).
	var bestPK int64
	var bestEv MotionEventRecord
	var bestSnap SnapshotObjectRecord
	found := false
	for pk, snap := range m.snapshots {
		ev := m.events[pk]
		if ev.ChildID != childID || ev.EventID != eventID || ev.TenantID != tenantID {
			continue
		}
		if snap.State != EventStateAvailable || ev.State != EventStateAvailable || snap.DeletedAt != nil || !now.Before(snap.ExpiresAt) {
			continue
		}
		if !m.subscriberEntitledLocked(tenantID, subscriberID, ev.BindingID) {
			continue
		}
		if !found ||
			ev.BindingRevision > bestEv.BindingRevision ||
			(ev.BindingRevision == bestEv.BindingRevision && ev.CapturedAt.After(bestEv.CapturedAt)) ||
			(ev.BindingRevision == bestEv.BindingRevision && ev.CapturedAt.Equal(bestEv.CapturedAt) && ev.EventPK > bestPK) {
			bestPK = pk
			bestEv = ev
			bestSnap = snap
			found = true
		}
	}
	if !found {
		return SubscriberEventView{}, ErrNotFound
	}
	return SubscriberEventView{
		EventPK:     bestEv.EventPK,
		EventID:     bestEv.EventID,
		ChildID:     bestEv.ChildID,
		MotionScore: bestEv.MotionScore,
		Width:       bestEv.Width,
		Height:      bestEv.Height,
		CapturedAt:  bestEv.CapturedAt,
		ExpiresAt:   bestSnap.ExpiresAt,
		Detections:  append([]Detection(nil), m.detections[bestPK]...),
	}, nil
}

func (m *MemoryEventStore) GetSubscriberSnapshotKey(_ context.Context, tenantID, subscriberID, childID, eventID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	// R03: Match GetSubscriberEvent and PostgresEventStore deterministic selection.
	var bestPK int64
	var bestEv MotionEventRecord
	var bestKey string
	found := false
	for pk, snap := range m.snapshots {
		ev := m.events[pk]
		if ev.ChildID != childID || ev.EventID != eventID || ev.TenantID != tenantID {
			continue
		}
		if snap.State != EventStateAvailable || ev.State != EventStateAvailable || snap.DeletedAt != nil || snap.FinalKey == "" || !now.Before(snap.ExpiresAt) {
			continue
		}
		if !m.subscriberEntitledLocked(tenantID, subscriberID, ev.BindingID) {
			continue
		}
		if !found ||
			ev.BindingRevision > bestEv.BindingRevision ||
			(ev.BindingRevision == bestEv.BindingRevision && ev.CapturedAt.After(bestEv.CapturedAt)) ||
			(ev.BindingRevision == bestEv.BindingRevision && ev.CapturedAt.Equal(bestEv.CapturedAt) && ev.EventPK > bestPK) {
			bestPK = pk
			bestEv = ev
			bestKey = snap.FinalKey
			found = true
		}
	}
	if !found {
		return "", ErrNotFound
	}
	return bestKey, nil
}

func (m *MemoryEventStore) SweepExpiredAndOrphans(ctx context.Context, store EventSnapshotStore) (SweepResult, error) {
	m.mu.Lock()
	now := m.now()
	var orphanKeys []struct{ id, key string }
	for id, att := range m.attempts {
		if att.State == "STAGING" && now.Sub(att.CreatedAt) >= StagingOrphanThreshold {
			att.State = "ORPHANED"
			att.UpdatedAt = now
			m.attempts[id] = att
			orphanKeys = append(orphanKeys, struct{ id, key string }{id: id, key: att.StagingKey})
		}
	}
	var committedSnaps []struct {
		pk         int64
		attemptID  string
		stagingKey string
		finalKey   string
		gwID       string
		fp         string
	}
	var expiredSnaps []struct {
		pk       int64
		finalKey string
		gwID     string
		childID  string
		tenantID string
	}
	for pk, snap := range m.snapshots {
		if snap.DeletedAt != nil {
			continue
		}
		if !now.Before(snap.ExpiresAt) || snap.State == EventStateExpired {
			ev := m.events[pk]
			expiredSnaps = append(expiredSnaps, struct {
				pk       int64
				finalKey string
				gwID     string
				childID  string
				tenantID string
			}{pk: pk, finalKey: snap.FinalKey, gwID: ev.GatewayID, childID: ev.ChildID, tenantID: ev.TenantID})
		} else if snap.State == EventStateCommitted {
			ev := m.events[pk]
			att := m.attempts[snap.AcceptedAttemptID]
			g := m.grants[att.GrantID]
			committedSnaps = append(committedSnaps, struct {
				pk         int64
				attemptID  string
				stagingKey string
				finalKey   string
				gwID       string
				fp         string
			}{
				pk:         pk,
				attemptID:  snap.AcceptedAttemptID,
				stagingKey: att.StagingKey,
				finalKey:   snap.FinalKey,
				gwID:       ev.GatewayID,
				fp:         g.CertFingerprintSHA256,
			})
		}
	}
	m.mu.Unlock()

	var res SweepResult
	for _, c := range committedSnaps {
		// R3 crash recovery: idempotently finish staging -> final promotion, then run TX2.
		if c.stagingKey != "" && c.finalKey != "" {
			if _, err := store.Get(ctx, c.finalKey); err != nil {
				if err := store.CopyImmutable(ctx, c.stagingKey, c.finalKey); err != nil {
					continue
				}
			}
		}
		if err := m.PromoteUploadTX2(ctx, c.pk, c.attemptID, c.gwID, c.fp); err != nil {
			// Delete owned keys ONLY after a confirmed terminal state transition.
			// Preserve objects on transient errors or competing promotion races (R1).
			if isTerminalTX2Rejection(err) {
				if c.finalKey != "" {
					_ = store.Delete(ctx, c.finalKey)
				}
				if c.stagingKey != "" {
					_ = store.Delete(ctx, c.stagingKey)
				}
			}
			continue
		}
		if c.stagingKey != "" {
			_ = store.Delete(ctx, c.stagingKey)
		}
		res.RecoveredObjects++
	}
	for _, o := range orphanKeys {
		if err := store.Delete(ctx, o.key); err == nil {
			m.mu.Lock()
			if att, ok := m.attempts[o.id]; ok {
				t := m.now()
				att.State = "DELETED"
				att.DeletedAt = &t
				att.UpdatedAt = t
				m.attempts[o.id] = att
			}
			m.mu.Unlock()
			res.OrphanedAttempts++
		}
	}
	for _, s := range expiredSnaps {
		// deleted_at is set ONLY after object-store delete succeeds.
		if err := store.Delete(ctx, s.finalKey); err == nil {
			m.mu.Lock()
			if snap, ok := m.snapshots[s.pk]; ok {
				t := m.now()
				snap.State = EventStateDeleted
				snap.DeletedAt = &t
				snap.UpdatedAt = t
				m.snapshots[s.pk] = snap
			}
			if ev, ok := m.events[s.pk]; ok {
				ev.State = EventStateDeleted
				ev.UpdatedAt = m.now()
				m.events[s.pk] = ev
			}
			// F01: Physically remove expired detections from memory store as well.
			delete(m.detections, s.pk)
			m.appendAuditLocked(AnalyticsAuditRecord{
				EventType: AuditAnalyticsSnapshotDeleted,
				GatewayID: s.gwID,
				ChildID:   s.childID,
				TenantID:  s.tenantID,
				EventPK:   s.pk,
			})
			m.mu.Unlock()
			res.DeletedObjects++
		}
	}
	return res, nil
}
