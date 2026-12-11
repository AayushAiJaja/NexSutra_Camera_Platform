package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"isp_management_abstraction/internal/domain"
	"isp_management_abstraction/internal/repository"
)

type TelemetryRepository struct{ pool *pgxpool.Pool }

func NewTelemetryRepository(pool *pgxpool.Pool) *TelemetryRepository {
	return &TelemetryRepository{pool: pool}
}

func (r *TelemetryRepository) AppendMetrics(ctx context.Context, metrics []domain.Metric) error {
	for _, m := range metrics {
		if err := m.Validate(); err != nil {
			return err
		}
		dimensions, err := json.Marshal(m.Dimensions)
		if err != nil {
			return err
		}
		sources, err := json.Marshal(m.Sources)
		if err != nil {
			return err
		}
		_, err = r.pool.Exec(ctx, `INSERT INTO metric_observations(metric_id,metric_name,metric_kind,subject_type,subject_id,value_number,value_text,value_boolean,unit,observed_at,received_at,availability,freshness,quality,dimensions,sources)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) ON CONFLICT(metric_id) DO NOTHING`, m.ID, m.Name, m.Kind, m.Subject.Type, m.Subject.ID, m.Value.Number, m.Value.Text, m.Value.Boolean, m.Unit, m.ObservedAt, m.ReceivedAt, m.Availability, m.Freshness, m.Quality, dimensions, sources)
		if err != nil {
			return fmt.Errorf("append canonical metric: %w", err)
		}
	}
	return nil
}

func (r *TelemetryRepository) ListMetricPage(ctx context.Context, subject domain.EntityRef, name string, interval domain.TimeInterval, limit int, after *repository.MetricCursor) ([]domain.Metric, *repository.MetricCursor, error) {
	if err := subject.Validate(); err != nil {
		return nil, nil, err
	}
	if err := interval.Validate(); err != nil {
		return nil, nil, err
	}
	if interval.From == nil || interval.To == nil || !interval.To.After(*interval.From) || limit < 1 || limit > 100 {
		return nil, nil, errors.New("bounded metric interval and limit 1..100 are required")
	}
	var afterTime *time.Time
	var afterID *domain.MetricID
	if after != nil {
		afterTime = &after.ObservedAt
		afterID = &after.ID
	}
	rows, err := r.pool.Query(ctx, `SELECT metric_id,metric_name,metric_kind,subject_type,subject_id,value_number,value_text,value_boolean,unit,observed_at,received_at,availability,freshness,quality,dimensions,sources
	FROM metric_observations WHERE subject_type=$1 AND subject_id=$2 AND ($3='' OR metric_name=$3) AND observed_at >= $4 AND observed_at <= $5
	AND ($6::timestamptz IS NULL OR (observed_at,metric_id)<($6,$7)) ORDER BY observed_at DESC,metric_id DESC LIMIT $8`, subject.Type, subject.ID, name, *interval.From, *interval.To, afterTime, afterID, limit+1)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var result []domain.Metric
	for rows.Next() {
		var m domain.Metric
		var number *float64
		var text *string
		var boolean *bool
		var dimensions, sources []byte
		if err := rows.Scan(&m.ID, &m.Name, &m.Kind, &m.Subject.Type, &m.Subject.ID, &number, &text, &boolean, &m.Unit, &m.ObservedAt, &m.ReceivedAt, &m.Availability, &m.Freshness, &m.Quality, &dimensions, &sources); err != nil {
			return nil, nil, err
		}
		m.Value = domain.MetricValue{Number: number, Text: text, Boolean: boolean}
		if len(dimensions) > 0 {
			if err := json.Unmarshal(dimensions, &m.Dimensions); err != nil {
				return nil, nil, err
			}
		}
		if len(sources) > 0 {
			if err := json.Unmarshal(sources, &m.Sources); err != nil {
				return nil, nil, err
			}
		}
		result = append(result, m)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var next *repository.MetricCursor
	if len(result) > limit {
		last := result[limit-1]
		next = &repository.MetricCursor{ObservedAt: last.ObservedAt, ID: last.ID}
		result = result[:limit]
	}
	return result, next, nil
}
func (r *TelemetryRepository) DeleteMetricsBefore(ctx context.Context, before time.Time) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM metric_observations WHERE observed_at < $1`, before)
	return err
}
