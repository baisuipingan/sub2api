CREATE TABLE hahacode_native_web_read_operations (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    api_key_id BIGINT NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
    operation_id UUID NOT NULL,
    request_digest BYTEA NOT NULL CHECK (octet_length(request_digest) = 32),
    status TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    error_code TEXT NOT NULL DEFAULT '',
    result_url TEXT NOT NULL DEFAULT '',
    result_text TEXT NOT NULL DEFAULT '' CHECK (octet_length(result_text) <= 65536),
    payload_purged_at TIMESTAMPTZ,
    lease_expires_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, api_key_id, operation_id),
    CHECK (
        (status = 'running' AND result_url = '' AND result_text = '' AND error_code = '') OR
        (status = 'succeeded' AND error_code = '' AND
            ((payload_purged_at IS NULL AND result_url <> '') OR
             (payload_purged_at IS NOT NULL AND result_url = '' AND result_text = ''))) OR
        (status = 'failed' AND result_url = '' AND result_text = '' AND error_code <> '')
    )
);

CREATE INDEX hahacode_native_web_read_expiry_idx ON hahacode_native_web_read_operations (expires_at);
CREATE INDEX hahacode_native_web_read_key_rate_idx ON hahacode_native_web_read_operations (api_key_id, created_at DESC);
