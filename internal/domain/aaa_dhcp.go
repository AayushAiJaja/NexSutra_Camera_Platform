package domain

import (
	"errors"
	"net/netip"
	"time"
)

type AuthenticationResult string

const (
	AuthenticationSuccess AuthenticationResult = "SUCCESS"
	AuthenticationFailure AuthenticationResult = "FAILURE"
	AuthenticationUnknown AuthenticationResult = "UNKNOWN"
)

// AAAAuthenticationEvidence is one source-observed authentication outcome.
// AAA identity remains separate from Subscriber identity.
type AAAAuthenticationEvidence struct {
	ID               AAAAuthenticationEventID
	IdentityID       AAAIdentityID
	Result           AuthenticationResult
	Reason           string
	NASIdentifier    string
	NASAddress       *netip.Addr
	NASPort          string
	CallingStationID string
	CalledStationID  string
	OccurredAt       time.Time
	ReceivedAt       time.Time
	Availability     DataAvailability
	Freshness        Freshness
	Sources          []SourceReference
}

func (e AAAAuthenticationEvidence) Validate() error {
	if err := e.ID.Validate(); err != nil {
		return err
	}
	if e.IdentityID != "" {
		if err := e.IdentityID.Validate(); err != nil {
			return err
		}
	}
	switch e.Result {
	case AuthenticationSuccess, AuthenticationFailure, AuthenticationUnknown:
	default:
		return NewError(ErrorInvalid, "validate AAA authentication evidence", "", errors.New("invalid authentication result"))
	}
	if e.OccurredAt.IsZero() || e.ReceivedAt.IsZero() {
		return NewError(ErrorInvalid, "validate AAA authentication evidence", "", errors.New("event and receipt times are required"))
	}
	if e.NASAddress != nil && !e.NASAddress.IsValid() {
		return NewError(ErrorInvalid, "validate AAA authentication evidence", "", errors.New("NAS address is invalid"))
	}
	return nil
}

type AccountingStatus string

const (
	AccountingStart   AccountingStatus = "START"
	AccountingInterim AccountingStatus = "INTERIM_UPDATE"
	AccountingStop    AccountingStatus = "STOP"
	AccountingUnknown AccountingStatus = "UNKNOWN"
)

// AAAAccountingEvidence is independent RADIUS/AAA accounting evidence. Its
// session reference is not a SubscriberSessionID and does not create a link.
type AAAAccountingEvidence struct {
	ID                         AAAAccountingRecordID
	IdentityID                 AAAIdentityID
	AccountingSessionReference string
	Status                     AccountingStatus
	NASIdentifier              string
	NASAddress                 *netip.Addr
	NASPort                    string
	CallingStationID           string
	CalledStationID            string
	FramedAddresses            []netip.Addr
	FramedPrefix               *netip.Prefix
	StartedAt                  *time.Time
	EventAt                    time.Time
	ReceivedAt                 time.Time
	InputOctets                *uint64
	OutputOctets               *uint64
	InputPackets               *uint64
	OutputPackets              *uint64
	TerminationCause           string
	Availability               DataAvailability
	Freshness                  Freshness
	Sources                    []SourceReference
}

func (e AAAAccountingEvidence) Validate() error {
	if err := e.ID.Validate(); err != nil {
		return err
	}
	if e.IdentityID != "" {
		if err := e.IdentityID.Validate(); err != nil {
			return err
		}
	}
	switch e.Status {
	case AccountingStart, AccountingInterim, AccountingStop, AccountingUnknown:
	default:
		return NewError(ErrorInvalid, "validate AAA accounting evidence", "", errors.New("invalid accounting status"))
	}
	if e.EventAt.IsZero() || e.ReceivedAt.IsZero() {
		return NewError(ErrorInvalid, "validate AAA accounting evidence", "", errors.New("event and receipt times are required"))
	}
	if e.StartedAt != nil && e.EventAt.Before(*e.StartedAt) && e.Status != AccountingInterim {
		return NewError(ErrorInvalid, "validate AAA accounting evidence", "", errors.New("accounting event precedes session start"))
	}
	if e.NASAddress != nil && !e.NASAddress.IsValid() {
		return NewError(ErrorInvalid, "validate AAA accounting evidence", "", errors.New("NAS address is invalid"))
	}
	for _, addr := range e.FramedAddresses {
		if !addr.IsValid() {
			return NewError(ErrorInvalid, "validate AAA accounting evidence", "", errors.New("framed address is invalid"))
		}
	}
	if e.FramedPrefix != nil && !e.FramedPrefix.IsValid() {
		return NewError(ErrorInvalid, "validate AAA accounting evidence", "", errors.New("framed prefix is invalid"))
	}
	return nil
}

// DHCPLeaseObservation carries one canonical lease and its assigned address,
// observed time and independent source freshness without a Subscriber link.
type DHCPLeaseObservation struct {
	Lease            DHCPLease
	Address          *IPAddress
	Hostname         string
	ServerIdentifier string
	ObservedAt       time.Time
	ReceivedAt       time.Time
	Availability     DataAvailability
	Freshness        Freshness
}

func (o DHCPLeaseObservation) Validate() error {
	if err := o.Lease.Validate(); err != nil {
		return err
	}
	if o.Address != nil {
		if err := o.Address.Validate(); err != nil {
			return err
		}
	}
	if o.ObservedAt.IsZero() || o.ReceivedAt.IsZero() {
		return NewError(ErrorInvalid, "validate DHCP lease observation", "", errors.New("observation and receipt times are required"))
	}
	if o.Lease.StartedAt != nil && o.Lease.ExpiresAt != nil && o.Lease.ExpiresAt.Before(*o.Lease.StartedAt) {
		return NewError(ErrorInvalid, "validate DHCP lease observation", "", errors.New("lease expiry precedes start"))
	}
	return nil
}
