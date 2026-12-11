package domain

import (
	"errors"
	"strings"
	"time"
)

// Canonical IDs are opaque middleware identities. Source-local identifiers are
// represented separately by EntityIdentifier.
type SubscriberID string
type ServiceID string
type CPEID string
type CameraID string
type CameraProfileID string
type WiFiRadioID string
type WiFiClientID string
type ONUID string
type OLTID string
type PONID string
type AccessCircuitID string
type BNGID string
type SubscriberSessionID string
type AAAIdentityID string
type DHCPLeaseID string
type AAAAuthenticationEventID string
type AAAAccountingRecordID string
type IPAddressID string
type MetricID string
type AlarmID string
type EventID string
type DiagnosticRunID string
type DiagnosticFindingID string
type DiagnosticEvidenceID string
type RecommendedActionID string
type ProposedActionID string
type ActionExecutionID string
type SourceSystemID string
type SourceReferenceID string
type RelationshipID string
type DiscoveryRunID string
type CandidateMappingID string
type MappingProfileID string

func validCanonicalID(value string) bool { return strings.TrimSpace(value) != "" }

func (id SubscriberID) Validate() error        { return validateID(string(id), "subscriber") }
func (id ServiceID) Validate() error           { return validateID(string(id), "service") }
func (id CPEID) Validate() error               { return validateID(string(id), "cpe") }
func (id CameraID) Validate() error            { return validateID(string(id), "camera") }
func (id CameraProfileID) Validate() error     { return validateID(string(id), "camera profile") }
func (id WiFiRadioID) Validate() error         { return validateID(string(id), "wifi radio") }
func (id WiFiClientID) Validate() error        { return validateID(string(id), "wifi client") }
func (id ONUID) Validate() error               { return validateID(string(id), "onu") }
func (id OLTID) Validate() error               { return validateID(string(id), "olt") }
func (id PONID) Validate() error               { return validateID(string(id), "pon") }
func (id AccessCircuitID) Validate() error     { return validateID(string(id), "access circuit") }
func (id BNGID) Validate() error               { return validateID(string(id), "bng") }
func (id SubscriberSessionID) Validate() error { return validateID(string(id), "subscriber session") }
func (id AAAIdentityID) Validate() error       { return validateID(string(id), "aaa identity") }
func (id DHCPLeaseID) Validate() error         { return validateID(string(id), "dhcp lease") }
func (id AAAAuthenticationEventID) Validate() error {
	return validateID(string(id), "aaa authentication event")
}
func (id AAAAccountingRecordID) Validate() error {
	return validateID(string(id), "aaa accounting record")
}
func (id IPAddressID) Validate() error          { return validateID(string(id), "ip address") }
func (id MetricID) Validate() error             { return validateID(string(id), "metric") }
func (id AlarmID) Validate() error              { return validateID(string(id), "alarm") }
func (id EventID) Validate() error              { return validateID(string(id), "event") }
func (id DiagnosticRunID) Validate() error      { return validateID(string(id), "diagnostic run") }
func (id DiagnosticFindingID) Validate() error  { return validateID(string(id), "diagnostic finding") }
func (id DiagnosticEvidenceID) Validate() error { return validateID(string(id), "diagnostic evidence") }
func (id RecommendedActionID) Validate() error  { return validateID(string(id), "recommended action") }
func (id ProposedActionID) Validate() error     { return validateID(string(id), "proposed action") }
func (id ActionExecutionID) Validate() error    { return validateID(string(id), "action execution") }
func (id SourceSystemID) Validate() error       { return validateID(string(id), "source system") }
func (id SourceReferenceID) Validate() error    { return validateID(string(id), "source reference") }
func (id RelationshipID) Validate() error       { return validateID(string(id), "relationship") }
func (id DiscoveryRunID) Validate() error       { return validateID(string(id), "discovery run") }
func (id CandidateMappingID) Validate() error   { return validateID(string(id), "candidate mapping") }
func (id MappingProfileID) Validate() error     { return validateID(string(id), "mapping profile") }

func validateID(value, kind string) error {
	if !validCanonicalID(value) {
		return NewError(ErrorInvalid, "validate canonical identifier", kind, errors.New("identifier is empty"))
	}
	return nil
}

// EntityIdentifier is a source-scoped external identifier, not a canonical ID.
type EntityIdentifier struct {
	Value          string
	Type           string
	Namespace      string
	Issuer         string
	Role           string
	SourceSystemID SourceSystemID
	Deployment     string
	Validity       TimeInterval
	Source         *SourceReference
}

func (i EntityIdentifier) Validate() error {
	if strings.TrimSpace(i.Value) == "" || strings.TrimSpace(i.Type) == "" || strings.TrimSpace(i.Namespace) == "" {
		return NewError(ErrorInvalid, "validate entity identifier", "", errors.New("value, type, and namespace are required"))
	}
	if err := i.SourceSystemID.Validate(); err != nil {
		return err
	}
	return i.Validity.Validate()
}

type EntityType string

const (
	EntitySubscriber          EntityType = "SUBSCRIBER"
	EntityService             EntityType = "SERVICE"
	EntityCPE                 EntityType = "CPE"
	EntityCamera              EntityType = "CAMERA"
	EntityWiFiRadio           EntityType = "WIFI_RADIO"
	EntityWiFiClient          EntityType = "WIFI_CLIENT"
	EntityONU                 EntityType = "ONU"
	EntityOLT                 EntityType = "OLT"
	EntityPON                 EntityType = "PON"
	EntityAccessCircuit       EntityType = "ACCESS_CIRCUIT"
	EntityVLAN                EntityType = "VLAN"
	EntityBNG                 EntityType = "BNG"
	EntitySubscriberSession   EntityType = "SUBSCRIBER_SESSION"
	EntityAAAIdentity         EntityType = "AAA_IDENTITY"
	EntityDHCPLease           EntityType = "DHCP_LEASE"
	EntityAAAAccountingRecord EntityType = "AAA_ACCOUNTING_RECORD"
	EntityIPAddress           EntityType = "IP_ADDRESS"
)

type EntityRef struct {
	Type EntityType
	ID   string
}

func (r EntityRef) Validate() error {
	if r.Type == "" || !validCanonicalID(r.ID) {
		return NewError(ErrorInvalid, "validate entity reference", "", errors.New("entity type and canonical ID are required"))
	}
	return nil
}

type TimeInterval struct {
	From *time.Time
	To   *time.Time
}

func (i TimeInterval) Validate() error {
	if i.From != nil && i.To != nil && i.To.Before(*i.From) {
		return NewError(ErrorInvalid, "validate time interval", "", errors.New("end precedes start"))
	}
	return nil
}

func (i TimeInterval) Contains(at time.Time) bool {
	return (i.From == nil || !at.Before(*i.From)) && (i.To == nil || at.Before(*i.To))
}
