-- Phase 3: Durable normalized AI detections inheriting parent event expires_at.
-- Additive only: migrations/005–007 are untouched.

CREATE TABLE IF NOT EXISTS gateway_event_detections (
    detection_id     BIGSERIAL PRIMARY KEY,
    event_pk         BIGINT NOT NULL REFERENCES gateway_motion_events(event_pk) ON DELETE CASCADE,
    label            TEXT NOT NULL CHECK (label IN ('person', 'vehicle', 'package', 'motion')),
    confidence       DOUBLE PRECISION NOT NULL CHECK (confidence >= 0 AND confidence <= 1),
    bbox_x           DOUBLE PRECISION NOT NULL CHECK (bbox_x >= 0 AND bbox_x <= 1),
    bbox_y           DOUBLE PRECISION NOT NULL CHECK (bbox_y >= 0 AND bbox_y <= 1),
    bbox_w           DOUBLE PRECISION NOT NULL CHECK (bbox_w > 0 AND bbox_w <= 1),
    bbox_h           DOUBLE PRECISION NOT NULL CHECK (bbox_h > 0 AND bbox_h <= 1),
    reference_width  INT NOT NULL CHECK (reference_width >= 16 AND reference_width <= 1920),
    reference_height INT NOT NULL CHECK (reference_height >= 16 AND reference_height <= 1080),
    coordinate_space TEXT NOT NULL CHECK (coordinate_space = 'redacted_snapshot'),
    expires_at       TIMESTAMPTZ NOT NULL, -- strictly inherited from parent event
    created_at       TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS gateway_event_detections_event_idx
    ON gateway_event_detections (event_pk);

CREATE INDEX IF NOT EXISTS gateway_event_detections_expiry_idx
    ON gateway_event_detections (expires_at);
