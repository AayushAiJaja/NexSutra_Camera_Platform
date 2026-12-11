CREATE TABLE IF NOT EXISTS metric_observations (
    metric_id text PRIMARY KEY,
    metric_name text NOT NULL,
    metric_kind text NOT NULL,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    value_number double precision,
    value_text text,
    value_boolean boolean,
    unit text NOT NULL DEFAULT '',
    observed_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL,
    availability text NOT NULL,
    freshness text NOT NULL,
    quality text NOT NULL,
    dimensions jsonb NOT NULL DEFAULT '{}'::jsonb,
    sources jsonb NOT NULL DEFAULT '[]'::jsonb,
    CHECK (num_nonnulls(value_number, value_text, value_boolean) = 1)
);
CREATE INDEX IF NOT EXISTS metric_observations_entity_metric_time_idx
    ON metric_observations (subject_type, subject_id, metric_name, observed_at DESC, metric_id DESC);
CREATE INDEX IF NOT EXISTS metric_observations_retention_idx
    ON metric_observations (observed_at);
