package domain

import (
	"errors"
	"net/netip"
	"strings"
	"time"
)

type Subscriber struct {
	ID          SubscriberID
	DisplayName string
	Reference   string
	State       LifecycleState
	Identifiers []EntityIdentifier
	Sources     []SourceReference
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (s Subscriber) Validate() error { return s.ID.Validate() }

type Service struct {
	ID               ServiceID
	SubscriberID     SubscriberID
	ServiceType      string
	ProductReference string
	State            LifecycleState
	Administrative   AdministrativeState
	Operational      string
	Health           HealthState
	Identifiers      []EntityIdentifier
	Sources          []SourceReference
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (s Service) Validate() error {
	if err := s.ID.Validate(); err != nil {
		return err
	}
	return s.SubscriberID.Validate()
}

type CPEManagementState string

const (
	CPEManagementUnknown     CPEManagementState = "UNKNOWN"
	CPEManagementReachable   CPEManagementState = "REACHABLE"
	CPEManagementUnreachable CPEManagementState = "UNREACHABLE"
)

type CPE struct {
	ID             CPEID
	Manufacturer   string
	Model          string
	Firmware       string
	State          LifecycleState
	Management     CPEManagementState
	Availability   DataAvailability
	UptimeSeconds  *uint64
	LastContactAt  *time.Time
	WANOperational string
	Health         HealthState
	Identifiers    []EntityIdentifier
	Sources        []SourceReference
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (c CPE) Validate() error { return c.ID.Validate() }

// Camera is an independently managed home-device entity. Management
// reachability says nothing about video-stream health or subscriber ownership.
type CameraManagementState string

const (
	CameraManagementUnknown     CameraManagementState = "UNKNOWN"
	CameraManagementAvailable   CameraManagementState = "AVAILABLE"
	CameraManagementUnavailable CameraManagementState = "UNAVAILABLE"
)

type CameraStatus struct {
	ManagementState CameraManagementState
	Availability    DataAvailability
	LastObservedAt  *time.Time
}

type Camera struct {
	ID           CameraID
	DisplayName  string
	Manufacturer string
	Model        string
	SerialNumber string
	Firmware     string
	HardwareID   string
	Status       CameraStatus
	Identifiers  []EntityIdentifier
	Sources      []SourceReference
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (c Camera) Validate() error {
	if err := c.ID.Validate(); err != nil {
		return err
	}
	switch c.Status.ManagementState {
	case "", CameraManagementUnknown, CameraManagementAvailable, CameraManagementUnavailable:
	default:
		return NewError(ErrorInvalid, "validate camera", "camera", errors.New("invalid management state"))
	}
	if c.Status.Availability != "" {
		switch c.Status.Availability {
		case DataAvailable, DataUnavailable, DataUnknown, DataRestricted, DataStale, DataUnsupported:
		default:
			return NewError(ErrorInvalid, "validate camera", "camera", errors.New("invalid data availability"))
		}
	}
	for _, identifier := range c.Identifiers {
		if err := identifier.Validate(); err != nil {
			return err
		}
	}
	for _, source := range c.Sources {
		if err := source.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type CameraFeature string

const (
	CameraFeatureDeviceManagement CameraFeature = "DEVICE_MANAGEMENT"
	CameraFeatureMedia            CameraFeature = "MEDIA"
	CameraFeaturePTZ              CameraFeature = "PTZ"
	CameraFeatureEvents           CameraFeature = "EVENTS"
	CameraFeatureImaging          CameraFeature = "IMAGING"
)

// CameraCapability keeps device-reported support distinct from the
// middleware's implemented read support. Neither field is authorization.
type CameraCapability struct {
	CameraID      CameraID
	Feature       CameraFeature
	DeviceSupport CapabilityState
	ReadSupport   CapabilityState
	Limitations   []string
	EvaluatedAt   time.Time
	Sources       []SourceReference
}

func (c CameraCapability) Validate() error {
	if err := c.CameraID.Validate(); err != nil {
		return err
	}
	switch c.Feature {
	case CameraFeatureDeviceManagement, CameraFeatureMedia, CameraFeaturePTZ, CameraFeatureEvents, CameraFeatureImaging:
	default:
		return NewError(ErrorInvalid, "validate camera capability", "camera capability", errors.New("invalid camera feature"))
	}
	if !validCapabilityState(c.DeviceSupport) || !validCapabilityState(c.ReadSupport) {
		return NewError(ErrorInvalid, "validate camera capability", "camera capability", errors.New("invalid support state"))
	}
	return nil
}

func validCapabilityState(state CapabilityState) bool {
	switch state {
	case CapabilitySupported, CapabilityUnsupported, CapabilityTemporarilyUnavailable, CapabilityUnknown, CapabilitySupportedWithLimitations:
		return true
	default:
		return false
	}
}

type CameraResolution struct {
	Width  uint32
	Height uint32
}

type CameraProfile struct {
	ID            CameraProfileID
	CameraID      CameraID
	Name          string
	VideoEncoding string
	Resolution    *CameraResolution
	FrameRate     *float64
	Identifiers   []EntityIdentifier
	Sources       []SourceReference
}

func (p CameraProfile) Validate() error {
	if err := p.ID.Validate(); err != nil {
		return err
	}
	if err := p.CameraID.Validate(); err != nil {
		return err
	}
	for _, identifier := range p.Identifiers {
		if err := identifier.Validate(); err != nil {
			return err
		}
	}
	for _, source := range p.Sources {
		if err := source.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type WiFiBand string

const (
	WiFiBandUnknown WiFiBand = "UNKNOWN"
	WiFiBand2GHz    WiFiBand = "2.4_GHZ"
	WiFiBand5GHz    WiFiBand = "5_GHZ"
	WiFiBand6GHz    WiFiBand = "6_GHZ"
)

type WiFiRadio struct {
	ID              WiFiRadioID
	CPEID           CPEID
	Band            WiFiBand
	SSIDReference   string
	Channel         *uint16
	ChannelWidthMHz *uint16
	Administrative  AdministrativeState
	Operational     string
	Availability    DataAvailability
	Health          HealthState
	Sources         []SourceReference
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (r WiFiRadio) Validate() error {
	if err := r.ID.Validate(); err != nil {
		return err
	}
	return r.CPEID.Validate()
}

type WiFiClient struct {
	ID           WiFiClientID
	RadioID      WiFiRadioID
	ObservedMAC  string
	Hostname     string
	Association  string
	RSSIDbm      *float64
	PHYRateBPS   *uint64
	RetryRate    *float64
	FirstSeenAt  *time.Time
	LastSeenAt   *time.Time
	Availability DataAvailability
	Sources      []SourceReference
}

func (c WiFiClient) Validate() error {
	if err := c.ID.Validate(); err != nil {
		return err
	}
	if err := c.RadioID.Validate(); err != nil {
		return err
	}
	if c.FirstSeenAt != nil && c.LastSeenAt != nil && c.LastSeenAt.Before(*c.FirstSeenAt) {
		return NewError(ErrorInvalid, "validate wifi client", "wifi client", errors.New("last seen precedes first seen"))
	}
	return nil
}

type AccessOperationalState string

const (
	AccessStateUnknown AccessOperationalState = "UNKNOWN"
	AccessStateUp      AccessOperationalState = "UP"
	AccessStateDown    AccessOperationalState = "DOWN"
)

type ONURegistrationState string

const (
	ONURegistrationUnknown      ONURegistrationState = "UNKNOWN"
	ONURegistrationDiscovered   ONURegistrationState = "DISCOVERED"
	ONURegistrationProvisioning ONURegistrationState = "PROVISIONING"
	ONURegistrationRegistered   ONURegistrationState = "REGISTERED"
	ONURegistrationUnregistered ONURegistrationState = "UNREGISTERED"
)

type OLT struct {
	ID              OLTID
	Name            string
	Manufacturer    string
	Model           string
	SerialNumber    string
	SoftwareVersion string
	State           LifecycleState
	Administrative  AdministrativeState
	Operational     AccessOperationalState
	Availability    DataAvailability
	LastObservedAt  *time.Time
	Identifiers     []EntityIdentifier
	Sources         []SourceReference
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (o OLT) Validate() error { return o.ID.Validate() }

type ONU struct {
	ID              ONUID
	Manufacturer    string
	Model           string
	Serial          string
	Firmware        string
	HardwareVersion string
	Registration    ONURegistrationState
	Operational     AccessOperationalState
	Administrative  AdministrativeState
	Availability    DataAvailability
	Health          HealthState
	UptimeSeconds   *uint64
	LastSeenAt      *time.Time
	Identifiers     []EntityIdentifier
	Sources         []SourceReference
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (o ONU) Validate() error { return o.ID.Validate() }

type PON struct {
	ID                 PONID
	OLTID              OLTID
	LocalPath          string
	Technology         string
	Administrative     AdministrativeState
	Operational        AccessOperationalState
	Availability       DataAvailability
	ONUCount           *uint32
	ConfiguredCapacity *uint32
	Sources            []SourceReference
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (p PON) Validate() error {
	if err := p.ID.Validate(); err != nil {
		return err
	}
	return p.OLTID.Validate()
}

type VLANRole string

const (
	VLANRoleUnknown  VLANRole = "UNKNOWN"
	VLANRoleCustomer VLANRole = "C_VLAN"
	VLANRoleService  VLANRole = "S_VLAN"
)

// VLANContext captures tag values together with their topology context. It is
// not a subscriber or AccessCircuit identifier.
type VLANContext struct {
	Tag       uint16
	Role      VLANRole
	Interface string
	Domain    string
}

func (v VLANContext) Validate() error {
	if v.Tag == 0 || v.Tag > 4094 {
		return NewError(ErrorInvalid, "validate vlan context", "vlan", errors.New("tag must be in the usable VLAN range"))
	}
	return nil
}

type AccessCircuit struct {
	ID          AccessCircuitID
	Name        string
	Context     []VLANContext
	Identifiers []EntityIdentifier
	Sources     []SourceReference
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (a AccessCircuit) Validate() error {
	if err := a.ID.Validate(); err != nil {
		return err
	}
	for _, tag := range a.Context {
		if err := tag.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type BNG struct {
	ID             BNGID
	Name           string
	Vendor         string
	Model          string
	Software       string
	Administrative AdministrativeState
	Operational    AccessOperationalState
	Availability   DataAvailability
	Freshness      Freshness
	LastObservedAt *time.Time
	Identifiers    []EntityIdentifier
	Sources        []SourceReference
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (b BNG) Validate() error { return b.ID.Validate() }

type SessionProtocol string

const (
	SessionPPPoE           SessionProtocol = "PPPOE"
	SessionIPoE            SessionProtocol = "IPOE"
	SessionOther           SessionProtocol = "OTHER"
	SessionUnknownProtocol SessionProtocol = "UNKNOWN"
)

type SessionState string

const (
	SessionEstablishing SessionState = "ESTABLISHING"
	SessionActive       SessionState = "ACTIVE"
	SessionTerminating  SessionState = "TERMINATING"
	SessionTerminated   SessionState = "TERMINATED"
	SessionUnknown      SessionState = "UNKNOWN"
)

type SubscriberSession struct {
	ID                SubscriberSessionID
	Protocol          SessionProtocol
	State             SessionState
	ServiceID         ServiceID
	BNGID             BNGID
	StartedAt         *time.Time
	EndedAt           *time.Time
	LastObservedAt    *time.Time
	AAAIdentityID     *AAAIdentityID
	DHCPLeaseID       *DHCPLeaseID
	IPAddressIDs      []IPAddressID
	AccessCircuitID   *AccessCircuitID
	AccessInterface   string
	VLANs             []VLANContext
	TerminationReason string
	Identifiers       []EntityIdentifier
	Sources           []SourceReference
	Availability      DataAvailability
	Freshness         Freshness
}

func (s SubscriberSession) Validate() error {
	if err := s.ID.Validate(); err != nil {
		return err
	}
	if s.Protocol != SessionPPPoE && s.Protocol != SessionIPoE && s.Protocol != SessionOther && s.Protocol != SessionUnknownProtocol {
		return NewError(ErrorInvalid, "validate subscriber session", "subscriber session", errors.New("unsupported session protocol"))
	}
	// A source-observed session may remain uncorrelated until deterministic
	// correlation resolves its Service. An absent ServiceID is meaningful.
	if s.ServiceID != "" {
		if err := s.ServiceID.Validate(); err != nil {
			return err
		}
	}
	if s.BNGID != "" {
		if err := s.BNGID.Validate(); err != nil {
			return err
		}
	}
	if s.StartedAt != nil && s.EndedAt != nil && s.EndedAt.Before(*s.StartedAt) {
		return NewError(ErrorInvalid, "validate subscriber session", "subscriber session", errors.New("session end precedes start"))
	}
	if s.State != SessionEstablishing && s.State != SessionActive && s.State != SessionTerminating && s.State != SessionTerminated && s.State != SessionUnknown {
		return NewError(ErrorInvalid, "validate subscriber session", "subscriber session", errors.New("unsupported session state"))
	}
	for _, vlan := range s.VLANs {
		if err := vlan.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type AAAIdentity struct {
	ID             AAAIdentityID
	Identity       string
	Realm          string
	Issuer         string
	SourceSystemID SourceSystemID
	Identifiers    []EntityIdentifier
	Sources        []SourceReference
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (a AAAIdentity) Validate() error {
	if err := a.ID.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(a.Identity) == "" {
		return NewError(ErrorInvalid, "validate aaa identity", "aaa identity", errors.New("identity is required"))
	}
	if a.SourceSystemID != "" {
		return a.SourceSystemID.Validate()
	}
	return nil
}

type DHCPLeaseState string

const (
	DHCPLeaseActive   DHCPLeaseState = "ACTIVE"
	DHCPLeaseExpired  DHCPLeaseState = "EXPIRED"
	DHCPLeaseReleased DHCPLeaseState = "RELEASED"
	DHCPLeaseDeclined DHCPLeaseState = "DECLINED"
	DHCPLeaseUnknown  DHCPLeaseState = "UNKNOWN"
)

type DHCPLease struct {
	ID              DHCPLeaseID
	State           DHCPLeaseState
	ClientID        string
	MACAddress      string
	IPAddressID     IPAddressID
	StartedAt       *time.Time
	RenewedAt       *time.Time
	ExpiresAt       *time.Time
	Relay           string
	CircuitID       string
	RemoteID        string
	AccessCircuitID *AccessCircuitID
	SourceSystemID  SourceSystemID
	Sources         []SourceReference
}

func (l DHCPLease) Validate() error {
	if err := l.ID.Validate(); err != nil {
		return err
	}
	if l.IPAddressID != "" {
		if err := l.IPAddressID.Validate(); err != nil {
			return err
		}
	}
	if l.SourceSystemID != "" {
		if err := l.SourceSystemID.Validate(); err != nil {
			return err
		}
	}
	if l.StartedAt != nil && l.ExpiresAt != nil && l.ExpiresAt.Before(*l.StartedAt) {
		return NewError(ErrorInvalid, "validate dhcp lease", "dhcp lease", errors.New("expiry precedes lease start"))
	}
	switch l.State {
	case "", DHCPLeaseActive, DHCPLeaseExpired, DHCPLeaseReleased, DHCPLeaseDeclined, DHCPLeaseUnknown:
	default:
		return NewError(ErrorInvalid, "validate dhcp lease", "dhcp lease", errors.New("invalid lease state"))
	}
	return nil
}

type IPAddress struct {
	ID         IPAddressID
	Address    netip.Addr
	Prefix     *netip.Prefix
	Context    string
	Sources    []SourceReference
	ObservedAt *time.Time
}

func (a IPAddress) Validate() error {
	if err := a.ID.Validate(); err != nil {
		return err
	}
	if !a.Address.IsValid() {
		return NewError(ErrorInvalid, "validate ip address", "ip address", errors.New("address is invalid"))
	}
	if a.Prefix != nil && (!a.Prefix.IsValid() || !a.Prefix.Addr().IsValid()) {
		return NewError(ErrorInvalid, "validate ip address", "ip address", errors.New("prefix is invalid"))
	}
	return nil
}
