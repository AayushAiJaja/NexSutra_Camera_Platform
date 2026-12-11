package domain

import (
	"errors"
	"time"
)

type CapabilityState string

const (
	CapabilitySupported                CapabilityState = "SUPPORTED"
	CapabilityUnsupported              CapabilityState = "UNSUPPORTED"
	CapabilityTemporarilyUnavailable   CapabilityState = "TEMPORARILY_UNAVAILABLE"
	CapabilityUnknown                  CapabilityState = "UNKNOWN"
	CapabilitySupportedWithLimitations CapabilityState = "SUPPORTED_WITH_LIMITATIONS"
)

type CapabilityScope string

// CapabilityOperation names a typed operation that an adapter can perform or
// expose. Read operations are separate from state-changing action types.
type CapabilityOperation string

const (
	CapabilityReadCPEState             CapabilityOperation = "READ_CPE_STATE"
	CapabilityReadCPEIdentity          CapabilityOperation = "READ_CPE_IDENTITY"
	CapabilityReadCPEMetrics           CapabilityOperation = "READ_CPE_METRICS"
	CapabilityReadWANState             CapabilityOperation = "READ_WAN_STATE"
	CapabilityReadWANMetrics           CapabilityOperation = "READ_WAN_METRICS"
	CapabilityReadWiFiRadios           CapabilityOperation = "READ_WIFI_RADIOS"
	CapabilityReadWiFiClients          CapabilityOperation = "READ_WIFI_CLIENTS"
	CapabilityReadOLTInventory         CapabilityOperation = "READ_OLT_INVENTORY"
	CapabilityReadPONInventory         CapabilityOperation = "READ_PON_INVENTORY"
	CapabilityReadONUInventory         CapabilityOperation = "READ_ONU_INVENTORY"
	CapabilityReadONUOptics            CapabilityOperation = "READ_ONU_OPTICS"
	CapabilityReadONUTrafficCounters   CapabilityOperation = "READ_ONU_TRAFFIC_COUNTERS"
	CapabilityReadONUAlarms            CapabilityOperation = "READ_ONU_ALARMS"
	CapabilityReadBNGInventory         CapabilityOperation = "READ_BNG_INVENTORY"
	CapabilityReadSubscriberSessions   CapabilityOperation = "READ_SUBSCRIBER_SESSIONS"
	CapabilityReadSessionIPAddress     CapabilityOperation = "READ_SESSION_IP_ADDRESS"
	CapabilityReadSessionIdentifiers   CapabilityOperation = "READ_SESSION_ACCESS_IDENTIFIERS"
	CapabilityReadSessionCounters      CapabilityOperation = "READ_SESSION_TRAFFIC_COUNTERS"
	CapabilityReadSessionEvents        CapabilityOperation = "READ_SESSION_EVENTS"
	CapabilityReadAAAIdentities        CapabilityOperation = "READ_AAA_IDENTITIES"
	CapabilityReadAuthenticationEvents CapabilityOperation = "READ_AUTHENTICATION_EVENTS"
	CapabilityReadAccountingRecords    CapabilityOperation = "READ_ACCOUNTING_RECORDS"
	CapabilityReadAccountingCounters   CapabilityOperation = "READ_ACCOUNTING_COUNTERS"
	CapabilityReadDHCPLeases           CapabilityOperation = "READ_DHCP_LEASES"
	CapabilityReadDHCPRelayIdentifiers CapabilityOperation = "READ_DHCP_RELAY_IDENTIFIERS"
	CapabilityReadDHCPEvents           CapabilityOperation = "READ_DHCP_EVENTS"
)

const (
	CapabilityStatic     CapabilityScope = "STATIC"
	CapabilityConfigured CapabilityScope = "CONFIGURED"
	CapabilityEffective  CapabilityScope = "EFFECTIVE"
)

type Capability struct {
	Operation      CapabilityOperation
	State          CapabilityState
	Scope          CapabilityScope
	SourceSystemID SourceSystemID
	Target         *EntityRef
	Limitations    []string
	EvaluatedAt    *time.Time
	Sources        []SourceReference
}

func (c Capability) Validate() error {
	if !c.Operation.Valid() {
		return NewError(ErrorInvalid, "validate capability", "capability", errors.New("known typed operation is required"))
	}
	switch c.State {
	case CapabilitySupported, CapabilityUnsupported, CapabilityTemporarilyUnavailable, CapabilityUnknown, CapabilitySupportedWithLimitations:
	default:
		return NewError(ErrorInvalid, "validate capability", "capability", errors.New("invalid capability state"))
	}
	if c.Scope != "" && c.Scope != CapabilityStatic && c.Scope != CapabilityConfigured && c.Scope != CapabilityEffective {
		return NewError(ErrorInvalid, "validate capability", "capability", errors.New("invalid capability scope"))
	}
	if c.SourceSystemID != "" {
		return c.SourceSystemID.Validate()
	}
	return nil
}

func (o CapabilityOperation) Valid() bool {
	if ActionType(o).Valid() {
		return true
	}
	switch o {
	case CapabilityReadCPEState, CapabilityReadCPEIdentity, CapabilityReadCPEMetrics, CapabilityReadWANState, CapabilityReadWANMetrics, CapabilityReadWiFiRadios, CapabilityReadWiFiClients,
		CapabilityReadOLTInventory, CapabilityReadPONInventory, CapabilityReadONUInventory, CapabilityReadONUOptics, CapabilityReadONUTrafficCounters, CapabilityReadONUAlarms,
		CapabilityReadBNGInventory, CapabilityReadSubscriberSessions, CapabilityReadSessionIPAddress, CapabilityReadSessionIdentifiers, CapabilityReadSessionCounters, CapabilityReadSessionEvents,
		CapabilityReadAAAIdentities, CapabilityReadAuthenticationEvents, CapabilityReadAccountingRecords, CapabilityReadAccountingCounters, CapabilityReadDHCPLeases, CapabilityReadDHCPRelayIdentifiers, CapabilityReadDHCPEvents:
		return true
	default:
		return false
	}
}
