-- 为原生浏览器会话表增加多端同步的置顶状态字段，并更新状态转移触发器以放行置顶变更。
ALTER TABLE hahacode_browser_conversations
    ADD COLUMN IF NOT EXISTS pinned BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS pin_revision BIGINT NOT NULL DEFAULT 0 CHECK (pin_revision >= 0),
    ADD COLUMN IF NOT EXISTS pinned_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS hahacode_browser_conversations_pinned_page
    ON hahacode_browser_conversations (user_id, pinned DESC, updated_at DESC, id DESC);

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
                NEW.context_version=OLD.context_version AND NEW.title=OLD.title AND (
                    (
                        NEW.archived IS DISTINCT FROM OLD.archived AND
                        NEW.archive_revision=OLD.archive_revision+1 AND
                        (
                            (NEW.pinned=OLD.pinned AND NEW.pinned_at IS NOT DISTINCT FROM OLD.pinned_at AND NEW.pin_revision=OLD.pin_revision)
                            OR
                            (NEW.archived=TRUE AND OLD.pinned=TRUE AND NEW.pinned=FALSE AND NEW.pinned_at IS NULL AND NEW.pin_revision=OLD.pin_revision+1)
                        )
                    ) OR
                    (
                        NEW.archived=OLD.archived AND
                        NEW.archive_revision=OLD.archive_revision AND
                        NEW.pinned IS DISTINCT FROM OLD.pinned AND
                        NEW.pin_revision=OLD.pin_revision+1
                    )
                )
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
