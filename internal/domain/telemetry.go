package domain

import (
	"errors"
	"math"
	"time"
)

type MetricValue struct {
	Number  *float64
	Text    *string
	Boolean *bool
}

func (v MetricValue) Validate() error {
	count := 0
	if v.Number != nil {
		count++
	}
	if v.Text != nil {
		count++
	}
	if v.Boolean != nil {
		count++
	}
	if count != 1 {
		return NewError(ErrorInvalid, "validate metric value", "metric", errors.New("exactly one typed value is required"))
	}
	if v.Number != nil && (math.IsNaN(*v.Number) || math.IsInf(*v.Number, 0)) {
		return NewError(ErrorInvalid, "validate metric value", "metric", errors.New("numeric value must be finite"))
	}
	return nil
}

type Metric struct {
	ID           MetricID
	Name         string
	Kind         MetricKind
	Subject      EntityRef
	Value        MetricValue
	Unit         string
	ObservedAt   time.Time
	ReceivedAt   time.Time
	Availability DataAvailability
	Freshness    Freshness
	Quality      DataQuality
	Sources      []SourceReference
	Dimensions   map[string]string
}

type MetricKind string

const (
	MetricGauge   MetricKind = "GAUGE"
	MetricCounter MetricKind = "COUNTER"
	MetricState   MetricKind = "STATE"
)

func (m Metric) Validate() error {
	if err := m.ID.Validate(); err != nil {
		return err
	}
	if m.Name == "" {
		return NewError(ErrorInvalid, "validate metric", "metric", errors.New("canonical metric name is required"))
	}
	if m.Kind != MetricGauge && m.Kind != MetricCounter && m.Kind != MetricState {
		return NewError(ErrorInvalid, "validate metric", "metric", errors.New("valid metric kind is required"))
	}
	if err := m.Subject.Validate(); err != nil {
		return err
	}
	if err := m.Value.Validate(); err != nil {
		return err
	}
	// Source clock skew is preserved: observed and received time are distinct.
	return nil
}

type Event struct {
	ID         EventID
	Type       string
	Subject    EntityRef
	OccurredAt time.Time
	ReceivedAt time.Time
	Category   string
	Severity   string
	Related    []EntityRef
	Sources    []SourceReference
}

func (e Event) Validate() error {
	if err := e.ID.Validate(); err != nil {
		return err
	}
	if e.Type == "" {
		return NewError(ErrorInvalid, "validate event", "event", errors.New("event type is required"))
	}
	return e.Subject.Validate()
}

type AlarmState string

const (
	AlarmActive  AlarmState = "ACTIVE"
	AlarmCleared AlarmState = "CLEARED"
	AlarmUnknown AlarmState = "UNKNOWN"
)

type Alarm struct {
	ID        AlarmID
	Type      string
	Subject   EntityRef
	Severity  string
	State     AlarmState
	RaisedAt  time.Time
	ClearedAt *time.Time
	Sources   []SourceReference
	Evidence  []EvidenceRef
}

func (a Alarm) Validate() error {
	if err := a.ID.Validate(); err != nil {
		return err
	}
	if a.Type == "" {
		return NewError(ErrorInvalid, "validate alarm", "alarm", errors.New("alarm type is required"))
	}
	if err := a.Subject.Validate(); err != nil {
		return err
	}
	if a.ClearedAt != nil && a.ClearedAt.Before(a.RaisedAt) {
		return NewError(ErrorInvalid, "validate alarm", "alarm", errors.New("alarm cleared before raised"))
	}
	return nil
}

type TelemetrySnapshot struct {
	Entity       EntityRef
	AsOf         time.Time
	Availability DataAvailability
	Metrics      []Metric
	Events       []Event
	Alarms       []Alarm
}
