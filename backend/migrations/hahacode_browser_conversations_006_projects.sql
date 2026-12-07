CREATE TABLE hahacode_browser_projects (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    id UUID NOT NULL,
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    files_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, id)
);

CREATE TABLE hahacode_browser_project_memberships (
    user_id BIGINT NOT NULL,
    conversation_id UUID NOT NULL,
    project_id UUID,
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    PRIMARY KEY (user_id, conversation_id),
    FOREIGN KEY (user_id, conversation_id)
        REFERENCES hahacode_browser_conversations (user_id, id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, project_id)
        REFERENCES hahacode_browser_projects (user_id, id)
);

CREATE INDEX hahacode_browser_project_membership_project
    ON hahacode_browser_project_memberships (user_id, project_id)
    WHERE project_id IS NOT NULL;
