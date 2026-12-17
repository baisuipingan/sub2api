-- Additive V2 service health projection. The original diagnostic rollups and
-- operator thresholds remain available. No key material or request bodies here.
ALTER TABLE channel_monitor_v2_config
    ADD COLUMN IF NOT EXISTS incident_policy jsonb NOT NULL DEFAULT '{}';

CREATE TABLE IF NOT EXISTS channel_monitor_v2_service_minutes (
    bucket_start timestamptz NOT NULL,
    platform text NOT NULL,
    group_id bigint NOT NULL,
    model text NOT NULL, -- empty for the all-model, per-platform group total
    ok bigint NOT NULL,
    failed bigint NOT NULL,
    excluded bigint NOT NULL,
    uncertain bigint NOT NULL,
    evidence jsonb NOT NULL,
    PRIMARY KEY(bucket_start, group_id, platform, model)
);
CREATE INDEX IF NOT EXISTS idx_monitor_service_history
    ON channel_monitor_v2_service_minutes(group_id, platform, bucket_start);
-- A committed row certifies coverage even when there were zero calls.
CREATE TABLE IF NOT EXISTS channel_monitor_v2_service_coverage (
    bucket_start timestamptz PRIMARY KEY
);
CREATE TABLE IF NOT EXISTS channel_monitor_v2_incidents (
    id bigserial PRIMARY KEY,
    group_id bigint NOT NULL,
    platform text NOT NULL,
    model text NOT NULL,
    opened_at timestamptz NOT NULL,
    failed_at timestamptz NOT NULL,
    critical_at timestamptz,
    last_success_at timestamptz,
    resolved_at timestamptz,
    cause text NOT NULL,
    protocol text NOT NULL,
    affected_model text NOT NULL DEFAULT '',
    wide boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_active_incident
    ON channel_monitor_v2_incidents(group_id, platform, model) WHERE resolved_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_monitor_recent_incident
    ON channel_monitor_v2_incidents(resolved_at, group_id);
-- Reserve once before I/O. Pending attempts count against the budget, including
-- when a worker dies before it can store a response.
CREATE TABLE IF NOT EXISTS channel_monitor_v2_actions (
    id bigserial PRIMARY KEY,
    incident_id bigint NOT NULL REFERENCES channel_monitor_v2_incidents(id) ON DELETE CASCADE,
    action text NOT NULL,
    slot bigint NOT NULL,
    started_at timestamptz NOT NULL DEFAULT NOW(),
    finished_at timestamptz,
    result text NOT NULL DEFAULT 'pending',
    probe_key_id bigint,
    correlation_id text UNIQUE,
    UNIQUE(incident_id, action, slot)
);
CREATE INDEX IF NOT EXISTS idx_monitor_actions_time
    ON channel_monitor_v2_actions(action, started_at);
CREATE INDEX IF NOT EXISTS idx_monitor_proof
    ON channel_monitor_v2_actions(probe_key_id,started_at) WHERE probe_key_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_monitor_pending
    ON channel_monitor_v2_actions(started_at) WHERE finished_at IS NULL;



-- Keep both supported intervals selectable. Switch the old five-minute
-- default once so a low-traffic incident can be noticed within a minute.
ALTER TABLE channel_monitor_v2_config ALTER COLUMN refresh_interval_seconds SET DEFAULT 60;
UPDATE channel_monitor_v2_config SET refresh_interval_seconds = 60, version = version + 1,
    updated_at = NOW() WHERE refresh_interval_seconds = 300;

CREATE TABLE IF NOT EXISTS channel_monitor_v2_incident_progress (
    id smallint PRIMARY KEY CHECK (id = 1),
    evaluated_through timestamptz NOT NULL
);
