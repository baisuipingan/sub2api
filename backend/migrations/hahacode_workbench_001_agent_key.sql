ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS purpose varchar(32) NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS api_keys_workbench_owner_active
    ON api_keys (user_id)
    WHERE purpose = 'workbench' AND deleted_at IS NULL;
