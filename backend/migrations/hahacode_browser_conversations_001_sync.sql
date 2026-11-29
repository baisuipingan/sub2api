CREATE TABLE IF NOT EXISTS hahacode_browser_conversations (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    id UUID NOT NULL,
    title TEXT NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    branch_from UUID,
    snapshot JSONB NOT NULL CHECK (jsonb_typeof(snapshot) = 'object'),
    deleted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, id)
);

CREATE INDEX IF NOT EXISTS hahacode_browser_conversations_page
    ON hahacode_browser_conversations(user_id, updated_at DESC, id)
    INCLUDE (revision, title, branch_from, deleted_at);
