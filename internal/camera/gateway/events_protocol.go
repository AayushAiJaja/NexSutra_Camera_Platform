package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// SubprotocolV2 enables opt-in WP1-C v0.5 analytics_v1 messages after hello.
	SubprotocolV2 = "nexsutra.gateway.v2"

	// EnrollmentVersionV1 and EnrollmentVersionV2 are the contract-literal
	// enrollment tokens (§5.1) distinct from WebSocket Sec-WebSocket-Protocol names.
	EnrollmentVersionV1 = "v1"
	EnrollmentVersionV2 = "v2"

	MaxSnapshotBytes            = 262144 // 256 KiB hard cap
	MaxEventAge                 = 60 * time.Second
	DefaultUploadGrantTTL       = 30 * time.Second
	DefaultEventRetentionTTL    = 24 * time.Hour
	MaxConcurrentUploadAttempts = 2
	StagingOrphanThreshold      = 60 * time.Second
	SnapshotUploadRoute         = "/gateway/v1/events/snapshots"

	MinSnapshotWidth  = 16
	MaxSnapshotWidth  = 1920
	MinSnapshotHeight = 16
	MaxSnapshotHeight = 1080
)

// Closed WP1-C v0.5 error codes per NEX-LG-PHASE2-SECURITY-PROTOCOL-CONTRACT.md §5.3.
const (
	CodeAnalyticsDisabled   = "ANALYTICS_DISABLED"
	CodeStaleSession        = "STALE_SESSION"
	CodeLeaseExpired        = "LEASE_EXPIRED"
	CodeStaleBinding        = "STALE_BINDING"
	CodeQuotaExceeded       = "QUOTA_EXCEEDED"
	CodeGrantExpired        = "GRANT_EXPIRED"
	CodeGrantUsed           = "GRANT_USED"
	CodeGrantRevoked        = "GRANT_REVOKED"
	CodePayloadInvalid      = "PAYLOAD_INVALID"
	CodeIdempotencyConflict = "IDEMPOTENCY_CONFLICT"
	CodeTenantMismatch      = "TENANT_MISMATCH"
	CodeMaskPolicyInvalid   = "MASK_POLICY_INVALID"
	CodeMaskPolicyStale     = "MASK_POLICY_STALE"
	CodeUnsupportedVersion  = "UNSUPPORTED_VERSION"
	CodeForbidden           = "FORBIDDEN"
	CodeServiceUnavailable  = "SERVICE_UNAVAILABLE"
)

// Closed analytics event states.
const (
	EventStateMetadataSent     = "METADATA_SENT"
	EventStateGrantIssued      = "GRANT_ISSUED"
	EventStateUploadInProgress = "UPLOAD_IN_PROGRESS"
	EventStateStaged           = "STAGED"
	EventStateCommitted        = "COMMITTED"
	EventStateAvailable        = "AVAILABLE"
	EventStateRejected         = "REJECTED"
	EventStateCancelledRevoked = "CANCELLED_REVOKED"
	EventStateExpired          = "EXPIRED"
	EventStateDeleted          = "DELETED"
)

// Closed analytics audit event types (migrations/007_gateway_events.sql).
const (
	AuditAnalyticsPolicyUpdated      = "analytics.policy_updated"
	AuditAnalyticsUploadGrantIssued  = "analytics.upload_grant_issued"
	AuditAnalyticsSnapshotAccepted   = "analytics.snapshot_accepted"
	AuditAnalyticsSnapshotDenied     = "analytics.snapshot_denied"
	AuditAnalyticsSnapshotDeleted    = "analytics.snapshot_deleted"
	AuditAnalyticsInferenceCompleted = "analytics.inference_completed"
	AuditAnalyticsInferenceCancelled = "analytics.inference_cancelled"
)

// NormalizedRect defines a privacy mask or motion exclusion rectangle in [0, 1].
type NormalizedRect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

func (r NormalizedRect) Valid() bool {
	if math.IsNaN(r.X) || math.IsInf(r.X, 0) ||
		math.IsNaN(r.Y) || math.IsInf(r.Y, 0) ||
		math.IsNaN(r.W) || math.IsInf(r.W, 0) ||
		math.IsNaN(r.H) || math.IsInf(r.H, 0) {
		return false
	}
	if r.X < 0 || r.X > 1 || r.Y < 0 || r.Y > 1 {
		return false
	}
	if r.W <= 0 || r.H <= 0 || r.X+r.W > 1.0001 || r.Y+r.H > 1.0001 {
		return false
	}
	return true
}

// ChildMotionEventPayload is sent by v2 gateways over WSS (type: "child_motion_event").
type ChildMotionEventPayload struct {
	EventID           string  `json:"event_id"`
	ChildID           string  `json:"child_id"`
	BindingRevision   int64   `json:"binding_revision"`
	MaskPolicyVersion int64   `json:"mask_policy_version"`
	CapturedAt        string  `json:"captured_at"`
	MotionScore       float64 `json:"motion_score"`
	SnapshotBytes     int     `json:"snapshot_bytes"`
	SnapshotSHA256    string  `json:"snapshot_sha256"`
	Width             int     `json:"width"`
	Height            int     `json:"height"`
}

func (p ChildMotionEventPayload) Validate() (time.Time, error) {
	if !SafeIdentifier(p.EventID) || len(p.EventID) > 64 {
		return time.Time{}, errors.New(CodePayloadInvalid)
	}
	if !SafeIdentifier(p.ChildID) || len(p.ChildID) > 64 {
		return time.Time{}, errors.New(CodePayloadInvalid)
	}
	if p.BindingRevision < 1 || p.MaskPolicyVersion < 1 {
		return time.Time{}, errors.New(CodePayloadInvalid)
	}
	if p.MotionScore < 0 || p.MotionScore > 1 {
		return time.Time{}, errors.New(CodePayloadInvalid)
	}
	if p.SnapshotBytes < 1 || p.SnapshotBytes > MaxSnapshotBytes {
		return time.Time{}, errors.New(CodePayloadInvalid)
	}
	if !ValidSHA256Hex(p.SnapshotSHA256) {
		return time.Time{}, errors.New(CodePayloadInvalid)
	}
	if p.Width < MinSnapshotWidth || p.Width > MaxSnapshotWidth || p.Height < MinSnapshotHeight || p.Height > MaxSnapshotHeight {
		return time.Time{}, errors.New(CodePayloadInvalid)
	}
	ts, err := time.Parse(time.RFC3339Nano, p.CapturedAt)
	if err != nil {
		return time.Time{}, errors.New(CodePayloadInvalid)
	}
	return ts.UTC(), nil
}

// RequestPayloadHash computes the canonical deterministic SHA-256 hex digest of a
// child_motion_event request for idempotency conflict detection.
func (p ChildMotionEventPayload) RequestPayloadHash() string {
	canonical, _ := json.Marshal(struct {
		ChildID           string `json:"child_id"`
		BindingRevision   int64  `json:"binding_revision"`
		MaskPolicyVersion int64  `json:"mask_policy_version"`
		SnapshotBytes     int    `json:"snapshot_bytes"`
		SnapshotSHA256    string `json:"snapshot_sha256"`
		Width             int    `json:"width"`
		Height            int    `json:"height"`
	}{
		ChildID:           p.ChildID,
		BindingRevision:   p.BindingRevision,
		MaskPolicyVersion: p.MaskPolicyVersion,
		SnapshotBytes:     p.SnapshotBytes,
		SnapshotSHA256:    p.SnapshotSHA256,
		Width:             p.Width,
		Height:            p.Height,
	})
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// ChildMotionEventAckPayload is returned by the platform over WSS (type: "child_motion_event_ack").
type ChildMotionEventAckPayload struct {
	EventID     string `json:"event_id"`
	Status      string `json:"status"` // "GRANT_ISSUED" | "REJECTED"
	ExpiresAt   string `json:"expires_at,omitempty"`
	GrantID     string `json:"grant_id,omitempty"`
	UploadGrant string `json:"upload_grant,omitempty"`
	UploadURL   string `json:"upload_url,omitempty"`
	MaxBytes    int    `json:"max_bytes,omitempty"`
	ReasonCode  string `json:"reason_code,omitempty"`
}

// EventStatusRequestPayload is sent by v2 gateways on ambiguous upload responses.
type EventStatusRequestPayload struct {
	EventID                 string `json:"event_id"`
	ChildID                 string `json:"child_id"`
	BindingRevision         int64  `json:"binding_revision"`
	RequestReplacementGrant bool   `json:"request_replacement_grant,omitempty"`
}

func (p EventStatusRequestPayload) Validate() bool {
	return SafeIdentifier(p.EventID) && len(p.EventID) <= 64 &&
		SafeIdentifier(p.ChildID) && len(p.ChildID) <= 64 &&
		p.BindingRevision >= 1
}

// EventStatusResponsePayload returns the authoritative event state (and optional replacement grant).
type EventStatusResponsePayload struct {
	EventID     string `json:"event_id"`
	State       string `json:"state"`
	ReasonCode  string `json:"reason_code,omitempty"`
	GrantID     string `json:"grant_id,omitempty"`
	UploadGrant string `json:"upload_grant,omitempty"`
	UploadURL   string `json:"upload_url,omitempty"`
	MaxBytes    int    `json:"max_bytes,omitempty"`
	ExpiresAt   string `json:"expires_at,omitempty"`
}

// AnalyticsPolicyUpdatePayload is pushed by the platform to v2 gateways.
type AnalyticsPolicyUpdatePayload struct {
	ChildID           string           `json:"child_id"`
	BindingRevision   int64            `json:"binding_revision"`
	AnalyticsEnabled  bool             `json:"analytics_enabled"`
	MaskPolicyVersion int64            `json:"mask_policy_version"`
	CooldownSeconds   int              `json:"cooldown_seconds"`
	MaskRegions       []NormalizedRect `json:"mask_regions"`
	ExclusionRegions  []NormalizedRect `json:"exclusion_regions"`
}

// AnalyticsPolicyAckPayload is returned by v2 gateways after applying a policy update.
type AnalyticsPolicyAckPayload struct {
	ChildID           string `json:"child_id"`
	BindingRevision   int64  `json:"binding_revision"`
	MaskPolicyVersion int64  `json:"mask_policy_version"`
	Applied           bool   `json:"applied"`
	DegradedReason    string `json:"degraded_reason,omitempty"`
}

func (p AnalyticsPolicyAckPayload) Validate() bool {
	if !SafeIdentifier(p.ChildID) || p.BindingRevision < 1 || p.MaskPolicyVersion < 1 {
		return false
	}
	switch p.DegradedReason {
	case "", "mask_policy_invalid", "idr_interval_degraded", "resource_suspended":
		return true
	default:
		return false
	}
}

// MessageEnvelopeV2 is the strict WP1-C v0.5 envelope (contract §5.1) used for
// analytics_v1 messages on nexsutra.gateway.v2 sessions after v1 hello.
type MessageEnvelopeV2 struct {
	Version   string          `json:"version"`
	Type      string          `json:"type"`
	GatewayID string          `json:"gateway_id"`
	SessionID string          `json:"session_id"`
	Timestamp string          `json:"timestamp"`
	Payload   json.RawMessage `json:"payload"`
}

func (e MessageEnvelopeV2) ValidateCommon() bool {
	if e.Version != EnrollmentVersionV2 || !SafeIdentifier(e.Type) || !SafeIdentifier(e.GatewayID) || !SafeIdentifier(e.SessionID) {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, e.Timestamp); err != nil {
		return false
	}
	return len(e.Payload) > 0
}

// SupportsV2 returns true if the enrollment request advertises v2 ("v2" or subprotocol).
func (r EnrollmentRequest) SupportsV2() bool {
	for _, v := range r.SupportedVersions {
		if v == EnrollmentVersionV2 || v == SubprotocolV2 {
			return true
		}
	}
	return false
}

// NegotiatedEnrollmentVersion selects the enrollment selected_version per §5.1
// while remaining backward compatible with v0.4 clients advertising nexsutra.gateway.v1.
func (r EnrollmentRequest) NegotiatedEnrollmentVersion(analyticsEnabled bool) (string, bool) {
	if analyticsEnabled {
		for _, v := range r.SupportedVersions {
			if v == EnrollmentVersionV2 {
				return EnrollmentVersionV2, true
			}
		}
		for _, v := range r.SupportedVersions {
			if v == SubprotocolV2 {
				return SubprotocolV2, true
			}
		}
	}
	for _, v := range r.SupportedVersions {
		if v == Subprotocol {
			return Subprotocol, true
		}
	}
	for _, v := range r.SupportedVersions {
		if v == EnrollmentVersionV1 {
			return EnrollmentVersionV1, true
		}
	}
	return "", false
}

// ParseJPEGDimensions extracts width and height from a JPEG stream's SOF segment.
// It rejects truncated headers, missing SOF markers, and dimensions outside
// [MinSnapshotWidth..MaxSnapshotWidth] x [MinSnapshotHeight..MaxSnapshotHeight].
func ParseJPEGDimensions(data []byte) (int, int, error) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 0, 0, errors.New(CodePayloadInvalid)
	}
	i := 2
	for i < len(data) {
		if data[i] != 0xFF {
			return 0, 0, errors.New(CodePayloadInvalid)
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			return 0, 0, errors.New(CodePayloadInvalid)
		}
		marker := data[i]
		i++
		// Standalone markers without length field.
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		// EOI or SOS before finding SOF.
		if marker == 0xD9 || marker == 0xDA {
			return 0, 0, errors.New(CodePayloadInvalid)
		}
		if i+2 > len(data) {
			return 0, 0, errors.New(CodePayloadInvalid)
		}
		segLen := int(data[i])<<8 | int(data[i+1])
		if segLen < 2 || i+segLen > len(data) {
			return 0, 0, errors.New(CodePayloadInvalid)
		}
		// SOF0..SOF15 except DHT (C4), JPG (C8), DAC (CC).
		if marker >= 0xC0 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC {
			// Minimum SOF header: length(2) + precision(1) + height(2) + width(2) + numComponents(1) = 8 bytes.
			if segLen < 8 || i+8 > len(data) {
				return 0, 0, errors.New(CodePayloadInvalid)
			}
			height := int(data[i+3])<<8 | int(data[i+4])
			width := int(data[i+5])<<8 | int(data[i+6])
			numComponents := int(data[i+7])
			if numComponents < 1 || segLen != 8+3*numComponents {
				return 0, 0, errors.New(CodePayloadInvalid)
			}
			if width < MinSnapshotWidth || width > MaxSnapshotWidth || height < MinSnapshotHeight || height > MaxSnapshotHeight {
				return 0, 0, errors.New(CodePayloadInvalid)
			}
			return width, height, nil
		}
		i += segLen
	}
	return 0, 0, errors.New(CodePayloadInvalid)
}

// ValidateJPEGBody enforces hard size bounds, JPEG SOI/EOI framing, and valid SOF dimensions.
func ValidateJPEGBody(data []byte, maxBytes int) (string, error) {
	shaHex, _, _, err := ValidateJPEGWithDimensions(data, maxBytes)
	return shaHex, err
}

// ValidateJPEGWithDimensions enforces hard size bounds, SOI/EOI framing, and SOF dimension bounds.
func ValidateJPEGWithDimensions(data []byte, maxBytes int) (string, int, int, error) {
	if maxBytes <= 0 || maxBytes > MaxSnapshotBytes {
		maxBytes = MaxSnapshotBytes
	}
	if len(data) < 4 || len(data) > maxBytes {
		return "", 0, 0, errors.New(CodePayloadInvalid)
	}
	// JPEG SOI (FF D8) and EOI (FF D9) markers.
	if data[0] != 0xFF || data[1] != 0xD8 {
		return "", 0, 0, errors.New(CodePayloadInvalid)
	}
	if data[len(data)-2] != 0xFF || data[len(data)-1] != 0xD9 {
		return "", 0, 0, errors.New(CodePayloadInvalid)
	}
	width, height, err := ParseJPEGDimensions(data)
	if err != nil {
		return "", 0, 0, err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), width, height, nil
}

// StagingObjectKey returns the canonical immutable staging key (S02).
func StagingObjectKey(eventPK int64, attemptID string) string {
	return fmt.Sprintf("staging/%d/%s.jpg", eventPK, attemptID)
}

// FinalObjectKey returns the canonical immutable final key (S02).
func FinalObjectKey(eventPK int64, acceptedAttemptID string) string {
	return fmt.Sprintf("final/%d/%s.jpg", eventPK, acceptedAttemptID)
}

func validObjectKey(key string) bool {
	if key == "" || strings.Contains(key, "..") || strings.ContainsAny(key, "\\\x00?#") || strings.HasPrefix(key, "/") {
		return false
	}
	return strings.HasPrefix(key, "staging/") || strings.HasPrefix(key, "final/")
}
