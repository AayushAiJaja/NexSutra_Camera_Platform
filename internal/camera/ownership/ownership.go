// Package ownership defines the camera ownership and one-time claiming contract.
// It contains no database or transport dependencies.
package ownership

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"isp_management_abstraction/internal/camera/identity"
	"isp_management_abstraction/internal/domain"
)

var (
	// ErrClaimUnavailable intentionally does not distinguish an unknown camera,
	// spent claim, or incorrect secret. Callers should return one generic result.
	ErrClaimUnavailable     = errors.New("camera claim is unavailable")
	ErrOwnershipConflict    = errors.New("camera ownership conflict")
	ErrNotOwned             = errors.New("camera is not owned by this principal")
	ErrInvalidClaimSecret   = errors.New("camera claim secret must contain 32 bytes")
	ErrInvalidEncodedSecret = errors.New("camera claim secret encoding is invalid")
)

type State string

const (
	StateEligible State = "ELIGIBLE"
	StateClaimed  State = "CLAIMED"
	StateRevoked  State = "REVOKED"
)

// Owner is the durable subscriber and tenant association for a claimed camera.
type Owner struct {
	CameraID     string
	TenantID     string
	SubscriberID string
	ClaimedAt    time.Time
}

// Record exposes ownership state without exposing the stored claim digest.
type Record struct {
	CameraID  string
	State     State
	Owner     *Owner
	CreatedAt time.Time
	UpdatedAt time.Time
	RevokedAt *time.Time
}

// Provisioning contains only the digest of a factory-created claim secret.
// The plaintext secret is generated and returned once by the caller.
type Provisioning struct {
	CameraID        string
	TenantID        string
	ClaimSecretHash [32]byte
	ActorID         string
	ReasonCode      string
	CorrelationID   string
	OccurredAt      time.Time
}

// NewClaimSecret creates a unique 256-bit secret. Return the encoded value to
// the trusted provisioning caller exactly once; persist only the digest.
func NewClaimSecret() (encoded string, digest [32]byte, err error) {
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return "", [32]byte{}, err
	}
	digest = sha256.Sum256(secret[:])
	return base64.RawURLEncoding.EncodeToString(secret[:]), digest, nil
}

// ParseClaimSecret decodes the unpadded URL-safe representation returned by
// NewClaimSecret. Callers should avoid logging either this value or the bytes.
func ParseClaimSecret(encoded string) ([]byte, error) {
	secret, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(secret) != 32 {
		return nil, ErrInvalidEncodedSecret
	}
	return secret, nil
}

// Store is the vendor-independent persistence contract used by API and policy
// adapters. Implementations must fail closed on uncertain database results.
type Store interface {
	Provision(context.Context, Provisioning) error
	Claim(context.Context, string, []byte, string, string, string, string) (Owner, error)
	Get(context.Context, string) (Record, bool, error)
	ListOwned(context.Context, string, string) ([]string, error)
	AllowsCamera(context.Context, string, string, string) (bool, error)
	Revoke(context.Context, string, string, string, string, string, string) error
}

// Authorizer is the secure camera API ownership-policy contract. Errors must
// be treated as denial by callers.
type Authorizer interface {
	AllowsCamera(context.Context, identity.Principal, domain.CameraID) (bool, error)
}

// Policy adapts durable ownership storage to the API authorization contract.
type Policy struct{ store Store }

func NewPolicy(store Store) (*Policy, error) {
	if store == nil {
		return nil, errors.New("camera ownership store is required")
	}
	return &Policy{store: store}, nil
}

func (p *Policy) AllowsCamera(ctx context.Context, principal identity.Principal, cameraID domain.CameraID) (bool, error) {
	if p == nil || p.store == nil || principal.ID == "" || principal.Tenant == "" || cameraID == "" {
		return false, nil
	}
	return p.store.AllowsCamera(ctx, principal.Tenant, principal.ID, string(cameraID))
}

// HashClaimSecret hashes an exactly 256-bit factory-generated claim secret.
// This digest is separate from device credential material and must never be
// used to authenticate device connections.
func HashClaimSecret(secret []byte) ([32]byte, error) {
	if len(secret) != 32 {
		return [32]byte{}, ErrInvalidClaimSecret
	}
	return sha256.Sum256(secret), nil
}
