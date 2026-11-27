ALTER TABLE hahacode_search_operations ADD COLUMN payload_purged_at TIMESTAMPTZ;

CREATE INDEX hahacode_search_payload_retention ON hahacode_search_operations (expires_at)
    WHERE status <> 'running' AND payload_purged_at IS NULL;
