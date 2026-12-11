package domain

import (
	"errors"
	"time"
)

type DiagnosticDomain string

const (
	DiagnosticHomeWiFi        DiagnosticDomain = "HOME_WIFI"
	DiagnosticACSCPE          DiagnosticDomain = "ACS_CPE"
	DiagnosticOLTONUAccess    DiagnosticDomain = "OLT_ONU_ACCESS"
	DiagnosticBNGAAASession   DiagnosticDomain = "BNG_AAA_SESSION"
	DiagnosticInternetService DiagnosticDomain = "INTERNET_SERVICE"
)

func (d DiagnosticDomain) Valid() bool {
	switch d {
	case DiagnosticHomeWiFi, DiagnosticACSCPE, DiagnosticOLTONUAccess, DiagnosticBNGAAASession, DiagnosticInternetService:
		return true
	default:
		return false
	}
}

type DiagnosticRunStatus string

const (
	DiagnosticRunPending      DiagnosticRunStatus = "PENDING"
	DiagnosticRunCompleted    DiagnosticRunStatus = "COMPLETED"
	DiagnosticRunPartial      DiagnosticRunStatus = "PARTIAL"
	DiagnosticRunInconclusive DiagnosticRunStatus = "INCONCLUSIVE"
	DiagnosticRunFailed       DiagnosticRunStatus = "FAILED"
)

type DiagnosticTrigger string

const (
	TriggerSupportRequest DiagnosticTrigger = "SUPPORT_REQUEST"
	TriggerSubscriber     DiagnosticTrigger = "SUBSCRIBER_SELF_DIAGNOSTIC"
	TriggerAlarm          DiagnosticTrigger = "AUTOMATED_ALARM"
	TriggerScheduled      DiagnosticTrigger = "SCHEDULED"
	TriggerAPI            DiagnosticTrigger = "API_REQUEST"
	TriggerPostAction     DiagnosticTrigger = "POST_REMEDIATION"
)

type Severity string

const (
	SeverityInfo     Severity = "INFO"
	SeverityWarning  Severity = "WARNING"
	SeverityMinor    Severity = "MINOR"
	SeverityMajor    Severity = "MAJOR"
	SeverityCritical Severity = "CRITICAL"
)

type FindingState string

const (
	FindingActive       FindingState = "ACTIVE"
	FindingCleared      FindingState = "CLEARED"
	FindingHistorical   FindingState = "HISTORICAL"
	FindingInconclusive FindingState = "INCONCLUSIVE"
	FindingUnknown      FindingState = "UNKNOWN"
	FindingSuppressed   FindingState = "SUPPRESSED"
)

type CausalRelation string

const (
	CausalCausedBy       CausalRelation = "CAUSED_BY"
	CausalAssociatedWith CausalRelation = "ASSOCIATED_WITH"
	CausalContributedTo  CausalRelation = "CONTRIBUTED_TO"
	CausalPrecededBy     CausalRelation = "PRECEDED_BY"
	CausalCorrelatedTime CausalRelation = "CORRELATED_IN_TIME_WITH"
)

type FindingRelation struct {
	FindingID DiagnosticFindingID
	Relation  CausalRelation
}

type DiagnosticRun struct {
	ID                 DiagnosticRunID
	ServiceID          ServiceID
	RequestedAt        time.Time
	StartedAt          *time.Time
	CompletedAt        *time.Time
	RequestedTime      *time.Time
	EvidenceWindow     TimeInterval
	Trigger            DiagnosticTrigger
	ComplaintContext   string
	Topology           ServiceTopology
	RulesetVersion     string
	ConfigurationRef   string
	Status             DiagnosticRunStatus
	SourceAvailability map[SourceSystemID]DataAvailability
	Findings           []DiagnosticFinding
	UnresolvedDomains  []DiagnosticDomain
	Sources            []SourceReference
}

func (r DiagnosticRun) Validate() error {
	if err := r.ID.Validate(); err != nil {
		return err
	}
	if err := r.ServiceID.Validate(); err != nil {
		return err
	}
	if err := r.EvidenceWindow.Validate(); err != nil {
		return err
	}
	if r.StartedAt != nil && r.CompletedAt != nil && r.CompletedAt.Before(*r.StartedAt) {
		return NewError(ErrorInvalid, "validate diagnostic run", "diagnostic run", errors.New("completion precedes start"))
	}
	for _, domain := range r.UnresolvedDomains {
		if !domain.Valid() {
			return NewError(ErrorInvalid, "validate diagnostic run", "diagnostic run", errors.New("invalid diagnostic domain"))
		}
	}
	return nil
}

type DiagnosticFinding struct {
	ID                    DiagnosticFindingID
	RunID                 DiagnosticRunID
	ServiceID             ServiceID
	RuleID                string
	RuleVersion           string
	Type                  string
	Domain                DiagnosticDomain
	AffectedEntity        *EntityRef
	Severity              Severity
	Confidence            Confidence
	State                 FindingState
	Summary               string
	SupportingEvidence    []DiagnosticEvidenceID
	ContradictingEvidence []DiagnosticEvidenceID
	MissingEvidence       []string
	TemporalContext       TimeInterval
	RecommendedActions    []RecommendedAction
	RelatedFindings       []FindingRelation
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

func (f DiagnosticFinding) Validate() error {
	if err := f.ID.Validate(); err != nil {
		return err
	}
	if err := f.RunID.Validate(); err != nil {
		return err
	}
	if err := f.ServiceID.Validate(); err != nil {
		return err
	}
	if !f.Domain.Valid() {
		return NewError(ErrorInvalid, "validate finding", "diagnostic finding", errors.New("invalid diagnostic domain"))
	}
	if err := f.TemporalContext.Validate(); err != nil {
		return err
	}
	if f.AffectedEntity != nil {
		return f.AffectedEntity.Validate()
	}
	return nil
}

type DiagnosticEvidence struct {
	ID          DiagnosticEvidenceID
	FindingID   DiagnosticFindingID
	Reference   EvidenceRef
	Role        string
	Explanation string
	Window      TimeInterval
	Correlation *Relationship
	Sources     []SourceReference
}

func (e DiagnosticEvidence) Validate() error {
	if err := e.ID.Validate(); err != nil {
		return err
	}
	if err := e.FindingID.Validate(); err != nil {
		return err
	}
	if err := e.Reference.Validate(); err != nil {
		return err
	}
	if err := e.Window.Validate(); err != nil {
		return err
	}
	if e.Correlation != nil {
		return e.Correlation.Validate()
	}
	return nil
}

type RecommendedAction struct {
	ID             RecommendedActionID
	Type           ActionType
	Target         EntityRef
	Reason         string
	FindingID      *DiagnosticFindingID
	Risk           ActionRisk
	Kind           RecommendedActionKind
	CapabilityHint CapabilityState
	HumanGuidance  string
}

type RecommendedActionKind string

const (
	RecommendationNetwork     RecommendedActionKind = "NETWORK_ACTION"
	RecommendationSubscriber  RecommendedActionKind = "SUBSCRIBER_GUIDANCE"
	RecommendationOperational RecommendedActionKind = "OPERATIONAL_WORK"
)

func (a RecommendedAction) Validate() error {
	if err := a.ID.Validate(); err != nil {
		return err
	}
	if !a.Type.Valid() {
		return NewError(ErrorInvalid, "validate recommended action", "recommended action", errors.New("action type is not in the typed action catalog"))
	}
	if err := a.Target.Validate(); err != nil {
		return err
	}
	return nil
}
