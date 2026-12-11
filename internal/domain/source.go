package domain

import (
	"errors"
	"strings"
	"time"
)

type SourceType string

const (
	SourceACS        SourceType = "ACS"
	SourceAccess     SourceType = "ACCESS"
	SourceBNG        SourceType = "BNG"
	SourceAAA        SourceType = "AAA"
	SourceDHCP       SourceType = "DHCP"
	SourceOSS        SourceType = "OSS_BSS"
	SourceProbe      SourceType = "SERVICE_PROBE"
	SourceTopology   SourceType = "TOPOLOGY_INVENTORY"
	SourceMonitoring SourceType = "MONITORING"
	SourceCamera     SourceType = "CAMERA"
	SourceOther      SourceType = "OTHER"
)

type SourceAvailability string

const (
	SourceAvailabilityAvailable   SourceAvailability = "AVAILABLE"
	SourceAvailabilityDegraded    SourceAvailability = "DEGRADED"
	SourceAvailabilityUnavailable SourceAvailability = "UNAVAILABLE"
	SourceAvailabilityRecovering  SourceAvailability = "RECOVERING"
	SourceAvailabilityUnknown     SourceAvailability = "UNKNOWN"
	SourceAvailabilityDisabled    SourceAvailability = "DISABLED"
)

// AdapterReference identifies implementation logic without conflating it with
// a configured SourceSystem deployment instance.
type AdapterReference struct {
	Type    string
	Version string
}

type SourceSystem struct {
	ID              SourceSystemID
	Name            string
	Type            SourceType
	Deployment      string
	Vendor          string
	Product         string
	SoftwareVersion string
	Adapter         AdapterReference
	Availability    SourceAvailability
	LastSuccessAt   *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (s SourceSystem) Validate() error {
	if err := s.ID.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(s.Name) == "" || s.Type == "" {
		return NewError(ErrorInvalid, "validate source system", "source system", errors.New("name and source type are required"))
	}
	if s.Availability != "" && !validSourceAvailability(s.Availability) {
		return NewError(ErrorInvalid, "validate source system", "source system", errors.New("invalid source availability"))
	}
	return nil
}

func validSourceAvailability(state SourceAvailability) bool {
	switch state {
	case SourceAvailabilityAvailable, SourceAvailabilityDegraded, SourceAvailabilityUnavailable,
		SourceAvailabilityRecovering, SourceAvailabilityUnknown, SourceAvailabilityDisabled:
		return true
	default:
		return false
	}
}

// SourceReference links normalized canonical evidence to its source without
// retaining credentials or requiring an unbounded raw-payload store.
type SourceReference struct {
	ID              SourceReferenceID
	SourceSystemID  SourceSystemID
	SourceLocalID   string
	Namespace       string
	SourceRecordID  string
	SourceFieldPath string
	SourceVersion   string
	SchemaReference string
	ObservedAt      *time.Time
	ReceivedAt      *time.Time
	RegisteredAt    *time.Time
}

func (r SourceReference) Validate() error {
	if err := r.ID.Validate(); err != nil {
		return err
	}
	if err := r.SourceSystemID.Validate(); err != nil {
		return err
	}
	// Source and receipt clocks can differ. Preserve both timestamps without
	// rewriting or rejecting a source observation because of clock skew.
	return nil
}

type Freshness string

const (
	FreshnessFresh   Freshness = "FRESH"
	FreshnessAging   Freshness = "AGING"
	FreshnessStale   Freshness = "STALE"
	FreshnessUnknown Freshness = "UNKNOWN"
)

// AssessFreshness derives temporal freshness without rewriting the source's
// observation timestamp. A missing timestamp or invalid policy is UNKNOWN.
func AssessFreshness(observedAt *time.Time, now time.Time, maxAge time.Duration) Freshness {
	if observedAt == nil || maxAge <= 0 {
		return FreshnessUnknown
	}
	age := now.Sub(*observedAt)
	if age < 0 {
		return FreshnessUnknown
	}
	if age <= maxAge/2 {
		return FreshnessFresh
	}
	if age <= maxAge {
		return FreshnessAging
	}
	return FreshnessStale
}

type DataAvailability string

const (
	DataAvailable     DataAvailability = "AVAILABLE"
	DataUnavailable   DataAvailability = "UNAVAILABLE"
	DataUnsupported   DataAvailability = "UNSUPPORTED"
	DataStale         DataAvailability = "STALE"
	DataUnknown       DataAvailability = "UNKNOWN"
	DataNotApplicable DataAvailability = "NOT_APPLICABLE"
	DataRestricted    DataAvailability = "PERMISSION_RESTRICTED"
)

type DataQuality string

const (
	QualityValid       DataQuality = "VALID"
	QualityIncomplete  DataQuality = "INCOMPLETE"
	QualityInvalid     DataQuality = "INVALID"
	QualityConflicting DataQuality = "CONFLICTING"
	QualityUnknown     DataQuality = "UNKNOWN"
)

type HealthState string

const (
	HealthHealthy   HealthState = "HEALTHY"
	HealthDegraded  HealthState = "DEGRADED"
	HealthUnhealthy HealthState = "UNHEALTHY"
	HealthUnknown   HealthState = "UNKNOWN"
)

type AdministrativeState string

const (
	AdminEnabled  AdministrativeState = "ENABLED"
	AdminDisabled AdministrativeState = "DISABLED"
	AdminUnknown  AdministrativeState = "UNKNOWN"
)

// LifecycleState describes entity lifecycle, not health or operational state.
type LifecycleState string

const (
	LifecycleActive  LifecycleState = "ACTIVE"
	LifecycleRetired LifecycleState = "RETIRED"
	LifecycleUnknown LifecycleState = "UNKNOWN"
)
