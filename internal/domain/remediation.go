package domain

import (
	"errors"
	"time"
)

type ActionType string

const (
	ActionRefreshCPEState      ActionType = "REFRESH_CPE_STATE"
	ActionRefreshONUState      ActionType = "REFRESH_ONU_STATE"
	ActionRefreshSessionState  ActionType = "REFRESH_SESSION_STATE"
	ActionRunReachabilityProbe ActionType = "RUN_REACHABILITY_PROBE"
	ActionRunDNSProbe          ActionType = "RUN_DNS_PROBE"
	ActionRunCPEDiagnostic     ActionType = "RUN_CPE_DIAGNOSTIC"
	ActionRebootCPE            ActionType = "REBOOT_CPE"
	ActionChangeWiFiChannel    ActionType = "CHANGE_WIFI_CHANNEL"
	ActionDisconnectSession    ActionType = "DISCONNECT_SUBSCRIBER_SESSION"
	ActionRestartSession       ActionType = "RESTART_SUBSCRIBER_SESSION"
	ActionRebootONU            ActionType = "REBOOT_ONU"
)

func (a ActionType) Valid() bool {
	switch a {
	case ActionRefreshCPEState, ActionRefreshONUState, ActionRefreshSessionState,
		ActionRunReachabilityProbe, ActionRunDNSProbe, ActionRunCPEDiagnostic,
		ActionRebootCPE, ActionChangeWiFiChannel, ActionDisconnectSession,
		ActionRestartSession, ActionRebootONU:
		return true
	default:
		return false
	}
}

func (a ActionType) StateChanging() bool {
	switch a {
	case ActionRebootCPE, ActionChangeWiFiChannel, ActionDisconnectSession, ActionRestartSession, ActionRebootONU:
		return true
	default:
		return false
	}
}

type ActionRisk string

const (
	RiskLow        ActionRisk = "LOW_RISK"
	RiskModerate   ActionRisk = "MODERATE_RISK"
	RiskHigh       ActionRisk = "HIGH_RISK"
	RiskRestricted ActionRisk = "CRITICAL_RESTRICTED"
	RiskUnknown    ActionRisk = "UNKNOWN"
)

type BlastRadius string

const (
	BlastRadiusClient         BlastRadius = "ONE_WIFI_CLIENT"
	BlastRadiusRadio          BlastRadius = "ONE_RADIO"
	BlastRadiusCPE            BlastRadius = "ONE_CPE"
	BlastRadiusService        BlastRadius = "ONE_SERVICE"
	BlastRadiusONU            BlastRadius = "ONE_ONU"
	BlastRadiusSession        BlastRadius = "ONE_SESSION"
	BlastRadiusPON            BlastRadius = "ONE_PON"
	BlastRadiusOLT            BlastRadius = "ONE_OLT"
	BlastRadiusMultiple       BlastRadius = "MANY_SERVICES"
	BlastRadiusInfrastructure BlastRadius = "INFRASTRUCTURE_WIDE"
	BlastRadiusUnknown        BlastRadius = "UNKNOWN"
)

type ActionTarget struct {
	Entity    EntityRef
	ServiceID *ServiceID
}

type ActionParameters struct {
	Band            WiFiBand
	Channel         *uint16
	ChannelWidthMHz *uint16
}

func (p ActionParameters) ValidateFor(action ActionType) error {
	if action == ActionChangeWiFiChannel {
		if p.Channel == nil || p.Band == "" || p.Band == WiFiBandUnknown {
			return NewError(ErrorInvalid, "validate action parameters", "proposed action", errors.New("Wi-Fi band and channel are required"))
		}
	}
	if action != ActionChangeWiFiChannel && (p.Channel != nil || p.ChannelWidthMHz != nil || p.Band != "") {
		return NewError(ErrorInvalid, "validate action parameters", "proposed action", errors.New("Wi-Fi parameters are not valid for this action"))
	}
	return nil
}

type RequestOrigin string

const (
	OriginSupportAgent RequestOrigin = "SUPPORT_AGENT"
	OriginOperations   RequestOrigin = "OPERATIONS_ENGINEER"
	OriginSubscriber   RequestOrigin = "SUBSCRIBER_SELF_SERVICE"
	OriginVoiceAgent   RequestOrigin = "VOICE_AGENT"
	OriginAIAssisted   RequestOrigin = "AI_ASSISTED_WORKFLOW"
	OriginAutomation   RequestOrigin = "AUTOMATED_POLICY"
	OriginScheduled    RequestOrigin = "SCHEDULED"
	OriginAPIClient    RequestOrigin = "API_CLIENT"
)

type Actor struct {
	ID                    string
	Type                  string
	Role                  string
	Deployment            string
	AuthenticationContext string
}

type ControlDisposition string

const (
	DispositionNotEvaluated     ControlDisposition = "NOT_EVALUATED"
	DispositionAllowed          ControlDisposition = "ALLOWED"
	DispositionDenied           ControlDisposition = "DENIED"
	DispositionApprovalRequired ControlDisposition = "APPROVAL_REQUIRED"
	DispositionPending          ControlDisposition = "PENDING"
)

type ActionDecision struct {
	Capability    ControlDisposition
	Policy        ControlDisposition
	Authorization ControlDisposition
	Reason        string
	DecidedAt     *time.Time
}

type ProposedAction struct {
	ID                  ProposedActionID
	Type                ActionType
	Target              ActionTarget
	Parameters          ActionParameters
	FindingID           *DiagnosticFindingID
	RecommendedActionID *RecommendedActionID
	Requester           Actor
	Origin              RequestOrigin
	Reason              string
	RequestedAt         time.Time
	ExpiresAt           *time.Time
	Risk                ActionRisk
	ExpectedBlastRadius BlastRadius
	IdempotencyKey      string
	Decision            ActionDecision
	State               ProposalState
	CreatedAt           time.Time
}

type ProposalState string

const (
	ProposalProposed             ProposalState = "PROPOSED"
	ProposalPendingAuthorization ProposalState = "PENDING_AUTHORIZATION"
	ProposalAuthorized           ProposalState = "AUTHORIZED"
	ProposalRejected             ProposalState = "REJECTED"
	ProposalExpired              ProposalState = "EXPIRED"
	ProposalCancelled            ProposalState = "CANCELLED"
)

func (p ProposedAction) Validate() error {
	if err := p.ID.Validate(); err != nil {
		return err
	}
	if !p.Type.Valid() {
		return NewError(ErrorInvalid, "validate proposed action", "proposed action", errors.New("action type is not in the typed action catalog"))
	}
	if err := p.Target.Entity.Validate(); err != nil {
		return err
	}
	if p.Target.ServiceID != nil {
		if err := p.Target.ServiceID.Validate(); err != nil {
			return err
		}
	}
	expectedTarget := map[ActionType]EntityType{
		ActionRefreshCPEState: EntityCPE, ActionRefreshONUState: EntityONU,
		ActionRefreshSessionState: EntitySubscriberSession, ActionRunCPEDiagnostic: EntityCPE,
		ActionRebootCPE: EntityCPE, ActionChangeWiFiChannel: EntityWiFiRadio,
		ActionDisconnectSession: EntitySubscriberSession, ActionRestartSession: EntitySubscriberSession,
		ActionRebootONU: EntityONU,
	}
	if expected, constrained := expectedTarget[p.Type]; constrained && p.Target.Entity.Type != expected {
		return NewError(ErrorInvalid, "validate proposed action", "proposed action", errors.New("canonical target type does not match action type"))
	}
	if err := p.Parameters.ValidateFor(p.Type); err != nil {
		return err
	}
	if p.ExpiresAt != nil && p.ExpiresAt.Before(p.RequestedAt) {
		return NewError(ErrorInvalid, "validate proposed action", "proposed action", errors.New("expiry precedes request"))
	}
	return nil
}

type ExecutionState string

const (
	ExecutionProposed     ExecutionState = "PROPOSED"
	ExecutionPendingAuth  ExecutionState = "PENDING_AUTHORIZATION"
	ExecutionAuthorized   ExecutionState = "AUTHORIZED"
	ExecutionPrecondition ExecutionState = "PRECONDITION_CHECK"
	ExecutionSubmitting   ExecutionState = "SUBMITTING"
	ExecutionSubmitted    ExecutionState = "SUBMITTED"
	ExecutionAccepted     ExecutionState = "ACCEPTED"
	ExecutionRunning      ExecutionState = "RUNNING"
	ExecutionSucceeded    ExecutionState = "SUCCEEDED"
	ExecutionFailed       ExecutionState = "FAILED"
	ExecutionTimedOut     ExecutionState = "TIMED_OUT"
	ExecutionUnknown      ExecutionState = "UNKNOWN"
	ExecutionRejected     ExecutionState = "REJECTED"
	ExecutionExpired      ExecutionState = "EXPIRED"
	ExecutionCancelled    ExecutionState = "CANCELLED"
)

type VerificationState string

const (
	VerificationNotStarted   VerificationState = "NOT_VERIFIED"
	VerificationInProgress   VerificationState = "VERIFYING"
	VerificationSuccess      VerificationState = "VERIFIED_SUCCESS"
	VerificationFailure      VerificationState = "VERIFIED_FAILURE"
	VerificationInconclusive VerificationState = "INCONCLUSIVE"
)

type ActionAttempt struct {
	Number      uint32
	StartedAt   time.Time
	CompletedAt *time.Time
	State       ExecutionState
	ErrorCode   ErrorCode
}

type ActionExecution struct {
	ID                   ActionExecutionID
	ProposedActionID     ProposedActionID
	Target               ActionTarget
	State                ExecutionState
	Verification         VerificationState
	SourceSystemID       SourceSystemID
	Adapter              AdapterReference
	SubmittedAt          *time.Time
	AcceptedAt           *time.Time
	CompletedAt          *time.Time
	ExternalReference    string
	NormalizedResult     string
	ErrorCode            ErrorCode
	Attempts             []ActionAttempt
	VerificationEvidence []EvidenceRef
	PostDiagnosticRunID  *DiagnosticRunID
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

func (e ActionExecution) Validate() error {
	if err := e.ID.Validate(); err != nil {
		return err
	}
	if err := e.ProposedActionID.Validate(); err != nil {
		return err
	}
	if err := e.Target.Entity.Validate(); err != nil {
		return err
	}
	if !validExecutionState(e.State) {
		return NewError(ErrorInvalid, "validate action execution", "action execution", errors.New("invalid execution state"))
	}
	if !validVerificationState(e.Verification) {
		return NewError(ErrorInvalid, "validate action execution", "action execution", errors.New("invalid verification state"))
	}
	if e.SourceSystemID != "" {
		if err := e.SourceSystemID.Validate(); err != nil {
			return err
		}
	}
	if e.PostDiagnosticRunID != nil {
		if err := e.PostDiagnosticRunID.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func validExecutionState(state ExecutionState) bool {
	switch state {
	case ExecutionProposed, ExecutionPendingAuth, ExecutionAuthorized, ExecutionPrecondition,
		ExecutionSubmitting, ExecutionSubmitted, ExecutionAccepted, ExecutionRunning,
		ExecutionSucceeded, ExecutionFailed, ExecutionTimedOut, ExecutionUnknown,
		ExecutionRejected, ExecutionExpired, ExecutionCancelled:
		return true
	default:
		return false
	}
}

func validVerificationState(state VerificationState) bool {
	switch state {
	case VerificationNotStarted, VerificationInProgress, VerificationSuccess, VerificationFailure, VerificationInconclusive:
		return true
	default:
		return false
	}
}
