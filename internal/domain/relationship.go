package domain

import (
	"errors"
	"time"
)

type RelationshipAuthority string

const (
	AuthorityAuthoritative RelationshipAuthority = "AUTHORITATIVE"
	AuthorityDeclared      RelationshipAuthority = "DECLARED"
	AuthorityObserved      RelationshipAuthority = "OBSERVED"
	AuthorityInferred      RelationshipAuthority = "INFERRED"
)

type Confidence string

const (
	ConfidenceHigh    Confidence = "HIGH"
	ConfidenceMedium  Confidence = "MEDIUM"
	ConfidenceLow     Confidence = "LOW"
	ConfidenceUnknown Confidence = "UNKNOWN"
)

type RelationshipState string

const (
	RelationshipResolved    RelationshipState = "RESOLVED"
	RelationshipPartial     RelationshipState = "PARTIAL"
	RelationshipAmbiguous   RelationshipState = "AMBIGUOUS"
	RelationshipConflicting RelationshipState = "CONFLICTING"
	RelationshipStale       RelationshipState = "STALE"
	RelationshipUnresolved  RelationshipState = "UNRESOLVED"
)

type EvidenceRef struct {
	Type EntityType
	ID   string
}

func (r EvidenceRef) Validate() error {
	if r.Type == "" || !validCanonicalID(r.ID) {
		return NewError(ErrorInvalid, "validate evidence reference", "evidence", errors.New("evidence type and ID are required"))
	}
	return nil
}

type Relationship struct {
	ID         RelationshipID
	Type       string
	From       EntityRef
	To         EntityRef
	Authority  RelationshipAuthority
	Confidence Confidence
	State      RelationshipState
	ObservedAt *time.Time
	Validity   TimeInterval
	Sources    []SourceReference
	Evidence   []EvidenceRef
}

func (r Relationship) Validate() error {
	if err := r.ID.Validate(); err != nil {
		return err
	}
	if r.Type == "" {
		return NewError(ErrorInvalid, "validate relationship", "relationship", errors.New("relationship type is required"))
	}
	if err := r.From.Validate(); err != nil {
		return err
	}
	if err := r.To.Validate(); err != nil {
		return err
	}
	switch r.Authority {
	case AuthorityAuthoritative, AuthorityDeclared, AuthorityObserved, AuthorityInferred:
	default:
		return NewError(ErrorInvalid, "validate relationship", "relationship", errors.New("relationship authority is required and must be recognized"))
	}
	if r.Confidence != "" && r.Confidence != ConfidenceHigh && r.Confidence != ConfidenceMedium && r.Confidence != ConfidenceLow && r.Confidence != ConfidenceUnknown {
		return NewError(ErrorInvalid, "validate relationship", "relationship", errors.New("invalid confidence"))
	}
	if r.State != "" && r.State != RelationshipResolved && r.State != RelationshipPartial && r.State != RelationshipAmbiguous && r.State != RelationshipConflicting && r.State != RelationshipStale && r.State != RelationshipUnresolved {
		return NewError(ErrorInvalid, "validate relationship", "relationship", errors.New("invalid relationship state"))
	}
	return r.Validity.Validate()
}

type ServiceTopology struct {
	ServiceID     ServiceID
	AsOf          time.Time
	State         RelationshipState
	Relationships []Relationship
	Entities      []EntityRef
	Warnings      []string
}

func (t ServiceTopology) Validate() error {
	if err := t.ServiceID.Validate(); err != nil {
		return err
	}
	for _, relationship := range t.Relationships {
		if err := relationship.Validate(); err != nil {
			return err
		}
	}
	return nil
}
