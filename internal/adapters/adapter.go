package adapters

import (
	"context"

	"isp_management_abstraction/internal/domain"
)

type Descriptor struct {
	Type    string
	Version string
	Sources []domain.SourceType
}

// AdapterIdentity is intentionally small: adapters and configured source
// deployments are distinct, and adapters may serve multiple SourceSystems.
type AdapterIdentity interface {
	Descriptor() Descriptor
}

type CapabilityProvider interface {
	Capabilities(context.Context, domain.SourceSystem, *domain.EntityRef) ([]domain.Capability, error)
}

type CPEReader interface {
	ReadCPE(context.Context, domain.SourceSystem, domain.CPEID) (domain.CPE, error)
}

// CameraReader exposes configured-camera reads without leaking transport or
// protocol representations to application services.
type CameraReader interface {
	ListCameras(context.Context) ([]domain.Camera, error)
	ReadCamera(context.Context, domain.CameraID) (domain.Camera, error)
	ReadCameraProfiles(context.Context, domain.CameraID) ([]domain.CameraProfile, error)
	ReadCameraCapabilities(context.Context, domain.CameraID) ([]domain.CameraCapability, error)
}

// CPEInventoryReader exposes a bounded canonical inventory read. Source DTOs
// remain inside the adapter implementation.
type CPEInventoryReader interface {
	ListCPEs(context.Context, domain.SourceSystem) ([]domain.CPE, error)
}

type WiFiReader interface {
	ReadWiFiRadio(context.Context, domain.SourceSystem, domain.WiFiRadioID) (domain.WiFiRadio, error)
	ReadWiFiClients(context.Context, domain.SourceSystem, domain.WiFiRadioID) ([]domain.WiFiClient, error)
}

type AccessReader interface {
	ListOLTs(context.Context, domain.SourceSystem) ([]domain.OLT, error)
	ReadOLT(context.Context, domain.SourceSystem, domain.OLTID) (domain.OLT, error)
	ListPONs(context.Context, domain.SourceSystem, domain.OLTID) ([]domain.PON, error)
	ReadONU(context.Context, domain.SourceSystem, domain.ONUID) (domain.ONU, error)
	ReadPON(context.Context, domain.SourceSystem, domain.PONID) (domain.PON, error)
	ListONUs(context.Context, domain.SourceSystem, domain.PONID) ([]domain.ONU, error)
	ReadONUMetrics(context.Context, domain.SourceSystem, domain.ONUID) ([]domain.Metric, error)
	ReadONUAlarms(context.Context, domain.SourceSystem, domain.ONUID) ([]domain.Alarm, error)
	ReadONUEvents(context.Context, domain.SourceSystem, domain.ONUID) ([]domain.Event, error)
	ReadONURelationships(context.Context, domain.SourceSystem, domain.ONUID) ([]domain.Relationship, error)
}

// BNGReader exposes bounded read-only BNG/session observations. It deliberately
// has no correlation or write operations.
type BNGReader interface {
	ListBNGs(context.Context, domain.SourceSystem) ([]domain.BNG, error)
	ReadBNG(context.Context, domain.SourceSystem, domain.BNGID) (domain.BNG, error)
	ListSessions(context.Context, domain.SourceSystem, domain.BNGID) ([]domain.SubscriberSession, error)
	ReadSession(context.Context, domain.SourceSystem, domain.SubscriberSessionID) (domain.SubscriberSession, error)
	ReadSessionAddresses(context.Context, domain.SourceSystem, domain.SubscriberSessionID) ([]domain.IPAddress, error)
	ReadSessionMetrics(context.Context, domain.SourceSystem, domain.SubscriberSessionID) ([]domain.Metric, error)
	ReadSessionEvents(context.Context, domain.SourceSystem, domain.SubscriberSessionID) ([]domain.Event, error)
}

// BNGSessionMetricBatchReader is an optional bounded collection optimization;
// adapters may emit canonical samples in one inventory walk when supported.
type BNGSessionMetricBatchReader interface {
	ReadBNGSessionMetrics(context.Context, domain.SourceSystem, domain.BNGID) ([]domain.Metric, error)
}

// AAAEvidenceReader reads independent authentication/accounting evidence.
type AAAEvidenceReader interface {
	ListAAAIdentities(context.Context, domain.SourceSystem) ([]domain.AAAIdentity, error)
	ListAAAAuthenticationEvidence(context.Context, domain.SourceSystem) ([]domain.AAAAuthenticationEvidence, error)
	ListAAAAccountingEvidence(context.Context, domain.SourceSystem) ([]domain.AAAAccountingEvidence, error)
	Capabilities(context.Context, domain.SourceSystem, *domain.EntityRef) ([]domain.Capability, error)
}

type AAAAccountingMetricReader interface {
	ReadAAAAccountingMetrics(context.Context, domain.SourceSystem) ([]domain.Metric, error)
}

// DHCPReader reads time-bounded lease/event evidence without correlation.
type DHCPReader interface {
	ListDHCPLeaseObservations(context.Context, domain.SourceSystem) ([]domain.DHCPLeaseObservation, error)
	ListDHCPEvents(context.Context, domain.SourceSystem) ([]domain.Event, error)
	Capabilities(context.Context, domain.SourceSystem, *domain.EntityRef) ([]domain.Capability, error)
}

type SessionReader interface {
	ReadSession(context.Context, domain.SourceSystem, domain.SubscriberSessionID) (domain.SubscriberSession, error)
}

type TelemetryReader interface {
	ReadMetrics(context.Context, domain.SourceSystem, domain.EntityRef, domain.TimeInterval) ([]domain.Metric, error)
}

// CPETelemetryReader returns one bounded read-only snapshot. Source-specific
// documents remain inside the adapter.
type CPETelemetryReader interface {
	ReadCPETelemetry(context.Context, domain.SourceSystem) ([]domain.CPE, []domain.Metric, []domain.Capability, error)
}

// ActionExecutor accepts only typed canonical operations. It does not perform
// policy or authorization; those responsibilities belong to remediation.
type ActionExecutor interface {
	ExecuteAction(context.Context, domain.SourceSystem, domain.ActionTarget, domain.ProposedAction) (domain.ActionExecution, error)
}
