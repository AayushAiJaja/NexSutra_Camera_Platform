// Package gateway implements the Platform-side WP1-C v0.4 Legacy Gateway
// contract (/gateway/v1/enroll, /gateway/v1/connect, /gateway/admin/v1/*)
// with mandatory mTLS, session fencing, strict JSON framing, and fail-closed
// transactional audit events. It is strictly isolated from native /device/v1/*.
package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ProtocolVersion     = 1
	Subprotocol         = "nexsutra.gateway.v1"
	SANURIPrefix        = "urn:nexsutra:gateway:"
	MaxMessageBytes     = 16 * 1024
	MaxJSONDepth        = 16
	MaxConnectionTTL    = 60 * time.Second
	MaxPublishGrantTTL  = 120 * time.Second
	MaxBindingsPerPage  = 4
	MaxProfilesPerChild = 8
	MaxSupportedVers    = 8
	MaxSafeInteger      = int64(9007199254740991)

	CloseCodeFenced        = 4001
	CloseCodeRevoked       = 4002
	CloseCodeLeaseExpired  = 4003
	CloseCodeProtocolError = 4004
)

var (
	identifierPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
	sha256HexPattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	serialHexPattern  = regexp.MustCompile(`^[0-9a-fA-F]{1,64}$`)
)

// SafeIdentifier validates WP1-C identifier constraints.
func SafeIdentifier(s string) bool {
	return identifierPattern.MatchString(s)
}

// ValidSHA256Hex validates a 64-character lowercase hex SHA-256 digest.
func ValidSHA256Hex(s string) bool {
	return sha256HexPattern.MatchString(s)
}

// ValidSerialHex validates a certificate serial number in hex.
func ValidSerialHex(s string) bool {
	return serialHexPattern.MatchString(s)
}

// ExpectedSANURI returns the canonical mTLS SAN URI for a gateway ID.
func ExpectedSANURI(gatewayID string) string {
	return SANURIPrefix + gatewayID
}

// ErrInvalidJSON indicates a strict JSON decoding/framing violation.
var ErrInvalidJSON = errors.New("invalid JSON payload")

// DecodeStrictJSON enforces WP1-C wire hygiene:
//   - non-empty and <= maxBytes
//   - valid UTF-8
//   - max nesting depth <= MaxJSONDepth (16)
//   - no duplicate object keys (at any nesting depth)
//   - exactly one JSON object value (no trailing data)
//   - no unknown fields on dst
func DecodeStrictJSON(raw []byte, maxBytes int, dst any) error {
	if maxBytes <= 0 || maxBytes > MaxMessageBytes {
		maxBytes = MaxMessageBytes
	}
	if len(raw) == 0 || len(raw) > maxBytes {
		return ErrInvalidJSON
	}
	if !utf8.Valid(raw) {
		return ErrInvalidJSON
	}
	if err := validateStrictTokens(raw, MaxJSONDepth); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return ErrInvalidJSON
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return ErrInvalidJSON
	}
	return nil
}

func validateStrictTokens(raw []byte, maxDepth int) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	type frame struct {
		isObject bool
		seenKeys map[string]struct{}
		wantKey  bool
	}
	var stack []frame
	topSeen := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ErrInvalidJSON
		}
		if len(stack) == 0 {
			if topSeen {
				return ErrInvalidJSON
			}
			delim, ok := tok.(json.Delim)
			if !ok || delim != '{' {
				return ErrInvalidJSON
			}
			topSeen = true
			stack = append(stack, frame{isObject: true, seenKeys: make(map[string]struct{}), wantKey: true})
			continue
		}
		cur := &stack[len(stack)-1]
		if delim, ok := tok.(json.Delim); ok {
			switch delim {
			case '{':
				if cur.isObject && cur.wantKey {
					return ErrInvalidJSON
				}
				if len(stack)+1 > maxDepth {
					return ErrInvalidJSON
				}
				if cur.isObject {
					cur.wantKey = true
				}
				stack = append(stack, frame{isObject: true, seenKeys: make(map[string]struct{}), wantKey: true})
			case '[':
				if cur.isObject && cur.wantKey {
					return ErrInvalidJSON
				}
				if len(stack)+1 > maxDepth {
					return ErrInvalidJSON
				}
				if cur.isObject {
					cur.wantKey = true
				}
				stack = append(stack, frame{isObject: false})
			case '}':
				if !cur.isObject || !cur.wantKey {
					return ErrInvalidJSON
				}
				stack = stack[:len(stack)-1]
			case ']':
				if cur.isObject {
					return ErrInvalidJSON
				}
				stack = stack[:len(stack)-1]
			default:
				return ErrInvalidJSON
			}
			continue
		}
		if cur.isObject {
			if cur.wantKey {
				key, ok := tok.(string)
				if !ok {
					return ErrInvalidJSON
				}
				if _, dup := cur.seenKeys[key]; dup {
					return ErrInvalidJSON
				}
				cur.seenKeys[key] = struct{}{}
				cur.wantKey = false
			} else {
				cur.wantKey = true
			}
		}
	}
	if !topSeen || len(stack) != 0 {
		return ErrInvalidJSON
	}
	return nil
}

// EnrollmentRequest matches gateway-v1-enrollment.schema.json.
type EnrollmentRequest struct {
	GatewayID         string   `json:"gateway_id"`
	CredentialVersion int64    `json:"credential_version"`
	SupportedVersions []string `json:"supported_versions"`
}

func (r EnrollmentRequest) ValidateStructure() bool {
	if !SafeIdentifier(r.GatewayID) || r.CredentialVersion < 1 || r.CredentialVersion > MaxSafeInteger {
		return false
	}
	if len(r.SupportedVersions) < 1 || len(r.SupportedVersions) > MaxSupportedVers {
		return false
	}
	seen := make(map[string]struct{}, len(r.SupportedVersions))
	for _, v := range r.SupportedVersions {
		if !SafeIdentifier(v) {
			return false
		}
		if _, dup := seen[v]; dup {
			return false
		}
		seen[v] = struct{}{}
	}
	return true
}

func (r EnrollmentRequest) SupportsV1() bool {
	for _, v := range r.SupportedVersions {
		if v == Subprotocol {
			return true
		}
	}
	return false
}

// EnrollmentSuccess matches gateway-v1-enrollment.schema.json.
type EnrollmentSuccess struct {
	GatewayID       string `json:"gateway_id"`
	SelectedVersion string `json:"selected_version"`
	ConnectionToken string `json:"connection_token"`
	ExpiresAt       string `json:"expires_at"`
}

// WireErrorBody matches enrollmentError / adminError schema.
type WireErrorBody struct {
	Error WireErrorCode `json:"error"`
}

type WireErrorCode struct {
	Code string `json:"code"`
}

// MessageEnvelope matches the exact common fields of gateway-v1-message.schema.json
// and NexSutra_Legacy_Gateway/internal/cloud/parser.go.
type MessageEnvelope struct {
	Version         int             `json:"version"`
	Type            string          `json:"type"`
	GatewayID       string          `json:"gateway_id"`
	SessionID       string          `json:"session_id"`
	Timestamp       string          `json:"timestamp"`
	ChildID         string          `json:"child_id,omitempty"`
	BindingRevision int64           `json:"binding_revision,omitempty"`
	RequestID       string          `json:"request_id,omitempty"`
	Command         string          `json:"command,omitempty"`
	Deadline        string          `json:"deadline,omitempty"`
	Payload         json.RawMessage `json:"payload"`
}

func (m MessageEnvelope) ValidateCommon() bool {
	if m.Version != ProtocolVersion || !SafeIdentifier(m.Type) || !SafeIdentifier(m.GatewayID) || !SafeIdentifier(m.SessionID) {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, m.Timestamp); err != nil || !strings.HasSuffix(m.Timestamp, "Z") {
		return false
	}
	return len(m.Payload) > 0
}

// ProfileBinding matches gateway-admin-v1-binding.schema.json.
type ProfileBinding struct {
	LocalProfileID string `json:"local_profile_id"`
	ProfileID      string `json:"profile_id"`
}

// CreateBindingRequest matches POST /gateway/admin/v1/bindings.
type CreateBindingRequest struct {
	GatewayID               string           `json:"gateway_id"`
	SiteID                  string           `json:"site_id"`
	LocalSourceID           string           `json:"local_source_id"`
	ChildID                 string           `json:"child_id"`
	Profiles                []ProfileBinding `json:"profiles"`
	OperatorConfirmationRef string           `json:"operator_confirmation_ref"`
}

func (r CreateBindingRequest) Validate() bool {
	return SafeIdentifier(r.GatewayID) &&
		SafeIdentifier(r.SiteID) &&
		SafeIdentifier(r.LocalSourceID) &&
		SafeIdentifier(r.ChildID) &&
		SafeIdentifier(r.OperatorConfirmationRef) &&
		validProfiles(r.Profiles)
}

// UpdateBindingRequest matches PUT /gateway/admin/v1/bindings/{binding_id}.
type UpdateBindingRequest struct {
	ExpectedBindingRevision int64            `json:"expected_binding_revision"`
	Profiles                []ProfileBinding `json:"profiles"`
	OperatorConfirmationRef string           `json:"operator_confirmation_ref"`
}

func (r UpdateBindingRequest) Validate() bool {
	return r.ExpectedBindingRevision >= 1 &&
		r.ExpectedBindingRevision <= MaxSafeInteger &&
		SafeIdentifier(r.OperatorConfirmationRef) &&
		validProfiles(r.Profiles)
}

// RevokeBindingRequest matches DELETE /gateway/admin/v1/bindings/{binding_id}.
type RevokeBindingRequest struct {
	ExpectedBindingRevision int64  `json:"expected_binding_revision"`
	Reason                  string `json:"reason"`
}

func (r RevokeBindingRequest) Validate() bool {
	if r.ExpectedBindingRevision < 1 || r.ExpectedBindingRevision > MaxSafeInteger {
		return false
	}
	switch r.Reason {
	case "revoked", "rebound", "disabled":
		return true
	}
	return false
}

// BindingResponse matches gateway-admin-v1-binding.schema.json.
type BindingResponse struct {
	BindingID       string           `json:"binding_id"`
	GatewayID       string           `json:"gateway_id"`
	SiteID          string           `json:"site_id"`
	LocalSourceID   string           `json:"local_source_id"`
	ChildID         string           `json:"child_id"`
	BindingRevision int64            `json:"binding_revision"`
	State           string           `json:"state"`
	Profiles        []ProfileBinding `json:"profiles"`
	UpdatedAt       string           `json:"updated_at"`
}

func validProfiles(profiles []ProfileBinding) bool {
	if len(profiles) < 1 || len(profiles) > MaxProfilesPerChild {
		return false
	}
	seenLocal := make(map[string]struct{}, len(profiles))
	seenCanon := make(map[string]struct{}, len(profiles))
	for _, p := range profiles {
		if !SafeIdentifier(p.LocalProfileID) || !SafeIdentifier(p.ProfileID) {
			return false
		}
		if _, dup := seenLocal[p.LocalProfileID]; dup {
			return false
		}
		if _, dup := seenCanon[p.ProfileID]; dup {
			return false
		}
		seenLocal[p.LocalProfileID] = struct{}{}
		seenCanon[p.ProfileID] = struct{}{}
	}
	return true
}

// IssueCredentialRequest matches POST /gateway/admin/v1/gateways/{gateway_id}/credentials/issue.
type IssueCredentialRequest struct {
	CSRPEM       string `json:"csr_pem"`
	ValidityDays int    `json:"validity_days"`
	Reason       string `json:"reason"`
}

func (r IssueCredentialRequest) Validate() bool {
	if r.ValidityDays < 1 || r.ValidityDays > 365 {
		return false
	}
	if r.Reason != "initial_provision" && r.Reason != "reprovision" {
		return false
	}
	return validCSRPEMEnvelope(r.CSRPEM)
}

// RotateCredentialRequest matches POST /gateway/admin/v1/gateways/{gateway_id}/credentials/rotate.
type RotateCredentialRequest struct {
	ExpectedCredentialVersion int64  `json:"expected_credential_version"`
	CSRPEM                    string `json:"csr_pem"`
	ValidityDays              int    `json:"validity_days"`
	RevokePreviousImmediately bool   `json:"revoke_previous_immediately"`
	Reason                    string `json:"reason"`
}

func (r RotateCredentialRequest) Validate() bool {
	if r.ExpectedCredentialVersion < 1 || r.ExpectedCredentialVersion > MaxSafeInteger {
		return false
	}
	if r.ValidityDays < 1 || r.ValidityDays > 365 {
		return false
	}
	switch r.Reason {
	case "scheduled_rotation", "compromised", "operator_requested":
	default:
		return false
	}
	return validCSRPEMEnvelope(r.CSRPEM)
}

// RevokeCredentialRequest matches POST /gateway/admin/v1/gateways/{gateway_id}/credentials/revoke.
type RevokeCredentialRequest struct {
	ExpectedCredentialVersion int64  `json:"expected_credential_version"`
	CertFingerprintSHA256     string `json:"cert_fingerprint_sha256"`
	Reason                    string `json:"reason"`
}

func (r RevokeCredentialRequest) Validate() bool {
	if r.ExpectedCredentialVersion < 1 || r.ExpectedCredentialVersion > MaxSafeInteger {
		return false
	}
	if !ValidSHA256Hex(r.CertFingerprintSHA256) {
		return false
	}
	switch r.Reason {
	case "revoked", "compromised", "decommissioned", "rotated":
		return true
	}
	return false
}

// CredentialResponse matches gateway-admin-v1-credential.schema.json.
type CredentialResponse struct {
	GatewayID             string `json:"gateway_id"`
	CredentialVersion     int64  `json:"credential_version"`
	CertFingerprintSHA256 string `json:"cert_fingerprint_sha256"`
	SerialNumber          string `json:"serial_number"`
	SANURI                string `json:"san_uri"`
	State                 string `json:"state"`
	NotBefore             string `json:"not_before"`
	NotAfter              string `json:"not_after"`
	CertificatePEM        string `json:"certificate_pem,omitempty"`
}

// AuditEvent matches gateway-admin-v1-audit.schema.json.
type AuditEvent struct {
	EventID               string `json:"event_id"`
	EventType             string `json:"event_type"`
	OccurredAt            string `json:"occurred_at"`
	ActorID               string `json:"actor_id"`
	ActorRole             string `json:"actor_role"`
	TenantID              string `json:"tenant_id"`
	SiteID                string `json:"site_id"`
	GatewayID             string `json:"gateway_id"`
	ChildID               string `json:"child_id,omitempty"`
	BindingID             string `json:"binding_id,omitempty"`
	OldRevision           int64  `json:"old_revision"`
	NewRevision           int64  `json:"new_revision"`
	CertFingerprintSHA256 string `json:"cert_fingerprint_sha256,omitempty"`
	Outcome               string `json:"outcome"`
	ReasonCode            string `json:"reason_code,omitempty"`
}

func validCSRPEMEnvelope(pemStr string) bool {
	if len(pemStr) < 64 || len(pemStr) > 8192 {
		return false
	}
	trimmed := strings.TrimRight(pemStr, "\n")
	return strings.HasPrefix(trimmed, "-----BEGIN CERTIFICATE REQUEST-----") &&
		strings.HasSuffix(trimmed, "-----END CERTIFICATE REQUEST-----")
}

// FormatUTC formats a timestamp in RFC3339Nano UTC ending in Z.
func FormatUTC(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}
