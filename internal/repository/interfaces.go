package repository

import (
	"context"
	"time"

	"isp_management_abstraction/internal/domain"
)

type SubscriberRepository interface {
	GetSubscriber(context.Context, domain.SubscriberID) (domain.Subscriber, error)
}

type ServiceRepository interface {
	GetService(context.Context, domain.ServiceID) (domain.Service, error)
	ListServicesBySubscriber(context.Context, domain.SubscriberID) ([]domain.Service, error)
}

type SourceSystemRepository interface {
	GetSourceSystem(context.Context, domain.SourceSystemID) (domain.SourceSystem, error)
}

type RelationshipRepository interface {
	ListRelationships(context.Context, domain.EntityRef, time.Time) ([]domain.Relationship, error)
}

type TelemetryRepository interface {
	AppendMetrics(context.Context, []domain.Metric) error
	AppendEvent(context.Context, domain.Event) error
	UpsertAlarm(context.Context, domain.Alarm) error
}

type MetricRepository interface {
	AppendMetrics(context.Context, []domain.Metric) error
	ListMetricPage(context.Context, domain.EntityRef, string, domain.TimeInterval, int, *MetricCursor) ([]domain.Metric, *MetricCursor, error)
	DeleteMetricsBefore(context.Context, time.Time) error
}

type MetricCursor struct {
	ObservedAt time.Time
	ID         domain.MetricID
}

type DiagnosticRepository interface {
	SaveDiagnosticRun(context.Context, domain.DiagnosticRun) error
	GetDiagnosticRun(context.Context, domain.DiagnosticRunID) (domain.DiagnosticRun, error)
}

type ActionRepository interface {
	SaveProposedAction(context.Context, domain.ProposedAction) error
	SaveActionExecution(context.Context, domain.ActionExecution) error
	GetProposedAction(context.Context, domain.ProposedActionID) (domain.ProposedAction, error)
	GetActionExecution(context.Context, domain.ActionExecutionID) (domain.ActionExecution, error)
}
