ALTER TABLE office_resources ADD COLUMN hahacode_delivery BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE hahacode_browser_conversation_file_refs (
    user_id BIGINT NOT NULL,
    conversation_id UUID NOT NULL,
    turn_id UUID NOT NULL,
    local_version_id UUID NOT NULL,
    resource_id UUID,
    cloud_version_id UUID,
    sha256 CHAR(64) NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    byte_size BIGINT NOT NULL CHECK (byte_size > 0 AND byte_size <= 25165824),
    PRIMARY KEY (user_id, conversation_id, turn_id, local_version_id),
    FOREIGN KEY (user_id, conversation_id) REFERENCES hahacode_browser_conversations (user_id, id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, resource_id, cloud_version_id) REFERENCES office_resource_versions (user_id, resource_id, id) ON DELETE RESTRICT,
    CHECK ((resource_id IS NULL) = (cloud_version_id IS NULL))
);

CREATE INDEX hahacode_browser_conversation_file_resource ON hahacode_browser_conversation_file_refs (resource_id) WHERE resource_id IS NOT NULL;
CREATE INDEX hahacode_browser_conversation_file_version ON hahacode_browser_conversation_file_refs (cloud_version_id) WHERE cloud_version_id IS NOT NULL;
CREATE INDEX hahacode_browser_conversations_admin_page ON hahacode_browser_conversations (updated_at DESC, user_id DESC, id DESC) WHERE deleted_at IS NULL;
