ALTER TABLE office_resources
    ADD COLUMN in_library BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN library_hidden BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE office_resources SET in_library = FALSE WHERE hahacode_delivery;

UPDATE office_resources r SET source='generated'
WHERE r.hahacode_delivery AND r.source='upload' AND EXISTS (
    SELECT 1 FROM hahacode_browser_conversation_file_refs f
    JOIN hahacode_browser_conversation_changes c ON c.user_id=f.user_id AND c.conversation_id=f.conversation_id
        AND c.turn_id=f.turn_id AND c.kind='turn'
    CROSS JOIN LATERAL jsonb_array_elements(COALESCE(c.payload->'files','[]')) item
    WHERE f.user_id=r.user_id AND f.resource_id=r.id
        AND f.local_version_id::text=item->>'version_id' AND item->>'source'='generated'
);

-- Older snapshot clients stored file metadata only in JSON. Preserve a
-- separate reference so library removal cannot erase a still-open chat file.
CREATE TABLE hahacode_browser_legacy_file_refs (
    user_id BIGINT NOT NULL,
    conversation_id UUID NOT NULL,
    local_version_id UUID NOT NULL,
    resource_id UUID NOT NULL,
    cloud_version_id UUID NOT NULL,
    PRIMARY KEY (user_id, conversation_id, local_version_id),
    FOREIGN KEY (user_id, conversation_id) REFERENCES hahacode_browser_conversations (user_id, id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, resource_id, cloud_version_id) REFERENCES office_resource_versions (user_id, resource_id, id) ON DELETE RESTRICT
);

CREATE INDEX hahacode_browser_legacy_file_resource ON hahacode_browser_legacy_file_refs (resource_id);
CREATE INDEX hahacode_browser_legacy_file_version ON hahacode_browser_legacy_file_refs (cloud_version_id);
CREATE INDEX hahacode_browser_file_local_version ON hahacode_browser_conversation_file_refs (user_id, local_version_id);

INSERT INTO hahacode_browser_legacy_file_refs (user_id, conversation_id, local_version_id, resource_id, cloud_version_id)
SELECT c.user_id, c.id, (item->>'version_id')::uuid, v.resource_id, v.id
FROM hahacode_browser_conversations c
CROSS JOIN LATERAL jsonb_array_elements(COALESCE(c.snapshot->'files','[]')) item
JOIN office_resource_versions v ON v.user_id=c.user_id AND v.id::text=item->>'cloud_version_id'
    AND v.resource_id::text=item->>'resource_id' AND v.state='ready'
    AND v.sha256=item->>'sha256' AND v.byte_size::text=item->>'bytes'
JOIN office_resources r ON r.user_id=v.user_id AND r.id=v.resource_id AND r.deleted_at IS NULL
WHERE c.deleted_at IS NULL AND item->>'state'='synced'
ON CONFLICT (user_id, conversation_id, local_version_id) DO NOTHING;

-- Retain the logical IDs after object cleanup, so an offline client cannot
-- republish an explicitly removed cloud version or its original local alias.
CREATE TABLE hahacode_browser_revoked_file_versions (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    version_id UUID NOT NULL,
    resource_id UUID,
    PRIMARY KEY (user_id, version_id)
);
