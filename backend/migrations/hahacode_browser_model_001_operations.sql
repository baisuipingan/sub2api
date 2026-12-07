CREATE TABLE hahacode_browser_model_operations (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    operation_id UUID NOT NULL,
    api_key_id BIGINT,
    body_digest BYTEA,
    request_id TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed', 'cancelled', 'unknown')),
    http_status INTEGER NOT NULL DEFAULT 0,
    error_code TEXT NOT NULL DEFAULT '',
    retryable BOOLEAN NOT NULL DEFAULT FALSE,
    retry_after_ms INTEGER NOT NULL DEFAULT 0,
    last_event_id INTEGER NOT NULL DEFAULT 0,
    events BYTEA NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    dispatched_at TIMESTAMPTZ,
    abandon_at TIMESTAMPTZ NOT NULL,
    replay_expires_at TIMESTAMPTZ,
    replay_purged_at TIMESTAMPTZ,
    cancel_requested_at TIMESTAMPTZ,
    PRIMARY KEY (user_id, operation_id),
    CHECK ((api_key_id IS NULL AND body_digest IS NULL) OR (api_key_id IS NOT NULL AND body_digest IS NOT NULL AND octet_length(body_digest) = 32))
);

CREATE INDEX hahacode_browser_model_running_idx ON hahacode_browser_model_operations (abandon_at) WHERE status = 'running';
CREATE INDEX hahacode_browser_model_replay_idx ON hahacode_browser_model_operations (replay_expires_at)
    WHERE replay_purged_at IS NULL AND replay_expires_at IS NOT NULL;
