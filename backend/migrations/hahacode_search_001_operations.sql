ALTER TABLE usage_logs ALTER COLUMN account_id DROP NOT NULL;
ALTER TABLE usage_logs ADD COLUMN search_provider VARCHAR(32);
ALTER TABLE usage_logs ADD CONSTRAINT hahacode_usage_account_or_search_provider CHECK (
    (account_id IS NOT NULL AND search_provider IS NULL) OR
    (account_id IS NULL AND search_provider IN ('brave', 'tavily', 'exa', 'deepseek') AND search_provider IS NOT NULL)
) NOT VALID;

CREATE TABLE hahacode_search_operations (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    operation_id UUID NOT NULL,
    api_key_id BIGINT NOT NULL,
    group_id BIGINT,
    query TEXT NOT NULL,
    result_limit SMALLINT NOT NULL CHECK (result_limit BETWEEN 1 AND 20),
    provider VARCHAR(32) NOT NULL CHECK (provider IN ('brave', 'tavily', 'exa', 'deepseek')),
    price_usd NUMERIC(20,8) NOT NULL CHECK (price_usd >= 0),
    status VARCHAR(16) NOT NULL CHECK (status IN ('running', 'succeeded', 'failed', 'expired')),
    results JSONB NOT NULL DEFAULT '[]',
    error_code VARCHAR(64) NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, operation_id)
);

CREATE INDEX hahacode_search_running_expires_at ON hahacode_search_operations (expires_at)
    WHERE status = 'running';

CREATE INDEX hahacode_search_running_key ON hahacode_search_operations (api_key_id)
    WHERE status = 'running';
