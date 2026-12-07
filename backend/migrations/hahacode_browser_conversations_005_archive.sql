ALTER TABLE hahacode_browser_conversations
    ADD COLUMN archived BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN archive_revision BIGINT NOT NULL DEFAULT 0 CHECK (archive_revision >= 0);

CREATE OR REPLACE FUNCTION hahacode_check_conversation_transition() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.sync_version=2 AND (
        NEW.sync_version<>2 OR
        (NEW.deleted_at IS NULL AND (
            NEW.snapshot IS DISTINCT FROM OLD.snapshot OR
            NEW.branch_from IS DISTINCT FROM OLD.branch_from OR
            NEW.legacy_revision IS DISTINCT FROM OLD.legacy_revision OR
            (NEW.history_bytes<=OLD.history_bytes AND NOT (
                NEW.history_bytes=OLD.history_bytes AND NEW.revision=OLD.revision AND
                NEW.head_turn_id IS NOT DISTINCT FROM OLD.head_turn_id AND
                NEW.context_version=OLD.context_version AND NEW.title=OLD.title AND
                NEW.archived IS DISTINCT FROM OLD.archived AND NEW.archive_revision=OLD.archive_revision+1
            ))
        )) OR
        (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL AND (
            NEW.snapshot<>'{}'::jsonb OR NEW.head_turn_id IS NOT NULL OR
            NEW.context_version<>'' OR NEW.history_bytes<>0 OR
            NEW.legacy_revision IS NOT NULL OR NEW.branch_from IS NOT NULL
        )) OR
        (OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL)
    ) THEN
        RETURN NULL;
    END IF;
    RETURN NEW;
END;
$$;
