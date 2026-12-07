-- Keep storage cleanup metadata after a conversation and its runs are removed.
-- The existing run foreign keys still validate new uploads and snapshots.
ALTER TABLE office_resource_versions
    ADD COLUMN run_released BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN cleanup_not_before TIMESTAMPTZ NOT NULL DEFAULT '-infinity';

ALTER TABLE office_workspace_snapshots
    ALTER COLUMN run_id DROP NOT NULL,
    ADD COLUMN cleanup_not_before TIMESTAMPTZ NOT NULL DEFAULT '-infinity';

-- Active worker jobs keep their assignment until the worker can be cancelled.
ALTER TABLE workbench_office_dispatch
    ADD COLUMN purge_pending BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX idx_office_dispatch_run ON workbench_office_dispatch(user_id,run_id) WHERE run_id IS NOT NULL;
CREATE INDEX idx_office_dispatch_version ON workbench_office_dispatch(user_id,version_id) WHERE version_id IS NOT NULL;

-- The browser supplies conversation and run IDs. Retire them on deletion so a
-- delayed request cannot recreate a conversation or reuse billing/job IDs.
-- The reservations contain no conversation content or raw idempotency keys.
CREATE TABLE office_agent_retired_ids (
    object_kind TEXT NOT NULL CHECK (object_kind IN ('conversation','run')),
    object_id UUID NOT NULL,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    idempotency_hash BYTEA,
    PRIMARY KEY (object_kind, object_id),
    UNIQUE (user_id, idempotency_hash),
    CHECK ((object_kind = 'run') = (idempotency_hash IS NOT NULL))
);

CREATE FUNCTION enforce_office_agent_identity() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
DECLARE
    kind TEXT := TG_ARGV[0];
    key_hash BYTEA;
BEGIN
    IF kind = 'run' THEN
        PERFORM pg_advisory_xact_lock(1129270850, hashtext(NEW.id::text));
        key_hash := sha256(convert_to(NEW.idempotency_key,'UTF8'));
    ELSE
        PERFORM pg_advisory_xact_lock(1129270851, hashtext(NEW.id::text));
    END IF;
    IF EXISTS (SELECT 1 FROM office_agent_retired_ids
               WHERE (object_kind = kind AND object_id = NEW.id)
                  OR (user_id = NEW.user_id AND idempotency_hash = key_hash)) THEN
        RAISE unique_violation USING CONSTRAINT = 'office_agent_retired_ids_pkey';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER enforce_office_agent_conversation_identity
BEFORE INSERT ON office_agent_conversations
FOR EACH ROW EXECUTE FUNCTION enforce_office_agent_identity('conversation');

CREATE TRIGGER enforce_office_agent_run_identity
BEFORE INSERT ON office_agent_runs
FOR EACH ROW EXECUTE FUNCTION enforce_office_agent_identity('run');
