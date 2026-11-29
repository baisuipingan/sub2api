ALTER TABLE hahacode_browser_conversations
    ADD COLUMN sync_version SMALLINT NOT NULL DEFAULT 1 CHECK (sync_version IN (1, 2)),
    ADD COLUMN legacy_revision BIGINT,
    ADD COLUMN head_turn_id UUID,
    ADD COLUMN context_version TEXT NOT NULL DEFAULT '',
    ADD COLUMN history_bytes BIGINT NOT NULL DEFAULT 0 CHECK (history_bytes >= 0);

CREATE TABLE hahacode_browser_conversation_changes (
    user_id BIGINT NOT NULL,
    conversation_id UUID NOT NULL,
    revision BIGINT NOT NULL CHECK (revision > 0),
    kind TEXT NOT NULL CHECK (kind IN ('turn', 'rename', 'files')),
    turn_id UUID,
    payload JSONB NOT NULL,
    head_turn_id UUID,
    context_version TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (user_id, conversation_id, revision),
    FOREIGN KEY (user_id, conversation_id)
        REFERENCES hahacode_browser_conversations (user_id, id) ON DELETE CASCADE,
    CHECK ((kind = 'rename') = (turn_id IS NULL))
);

CREATE UNIQUE INDEX hahacode_browser_conversation_turn_id
    ON hahacode_browser_conversation_changes (user_id, conversation_id, turn_id)
    WHERE kind = 'turn';

CREATE TABLE hahacode_browser_conversation_operations (
    user_id BIGINT NOT NULL,
    conversation_id UUID NOT NULL,
    operation_id UUID NOT NULL,
    request_hash BYTEA NOT NULL CHECK (octet_length(request_hash) = 32),
    target_id UUID NOT NULL,
    revision BIGINT NOT NULL CHECK (revision > 0),
    turn_id UUID,
    branched BOOLEAN NOT NULL,
    PRIMARY KEY (user_id, conversation_id, operation_id),
    FOREIGN KEY (user_id, conversation_id)
        REFERENCES hahacode_browser_conversations (user_id, id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, target_id)
        REFERENCES hahacode_browser_conversations (user_id, id) ON DELETE CASCADE
);

CREATE INDEX hahacode_browser_conversation_operation_targets
    ON hahacode_browser_conversation_operations (user_id, target_id);

UPDATE hahacode_browser_conversations
SET history_bytes=octet_length(snapshot::text)
WHERE deleted_at IS NULL;

CREATE FUNCTION hahacode_check_conversation_transition() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.sync_version=2 AND (
        NEW.sync_version<>2 OR
        (NEW.deleted_at IS NULL AND (
            NEW.snapshot IS DISTINCT FROM OLD.snapshot OR
            NEW.branch_from IS DISTINCT FROM OLD.branch_from OR
            NEW.legacy_revision IS DISTINCT FROM OLD.legacy_revision OR
            NEW.history_bytes<=OLD.history_bytes
        )) OR
        (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL AND (
            NEW.snapshot<>'{}'::jsonb OR NEW.head_turn_id IS NOT NULL OR
            NEW.context_version<>'' OR NEW.history_bytes<>0 OR
            NEW.legacy_revision IS NOT NULL OR NEW.branch_from IS NOT NULL
        )) OR
        (OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL)
    ) THEN
        -- Returning no row lets a pre-upgrade writer follow its existing
        -- version-conflict path during an application-only rollback.
        RETURN NULL;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER hahacode_conversation_transition
    BEFORE UPDATE ON hahacode_browser_conversations
    FOR EACH ROW EXECUTE FUNCTION hahacode_check_conversation_transition();
