CREATE TABLE hahacode_browser_project_file_states (
    user_id BIGINT NOT NULL,
    project_id UUID NOT NULL,
    revision BIGINT NOT NULL CHECK (revision BETWEEN 1 AND 9007199254740991),
    PRIMARY KEY (user_id, project_id),
    FOREIGN KEY (user_id, project_id) REFERENCES hahacode_browser_projects (user_id, id) ON DELETE CASCADE
);

-- Reservations survive account or project deletion so that private objects can be cleaned up.
CREATE TABLE hahacode_browser_project_objects (
    user_id BIGINT NOT NULL,
    project_id UUID NOT NULL,
    id UUID NOT NULL,
    bytes BIGINT NOT NULL CHECK (bytes BETWEEN 0 AND 25165824),
    storage_endpoint TEXT NOT NULL,
    storage_region TEXT NOT NULL,
    storage_bucket TEXT NOT NULL,
    cleanup_after TIMESTAMPTZ NOT NULL DEFAULT NOW() + INTERVAL '10 minutes',
    PRIMARY KEY (user_id, project_id, id)
);

CREATE INDEX hahacode_browser_project_objects_cleanup
    ON hahacode_browser_project_objects (cleanup_after);

CREATE TABLE hahacode_browser_project_file_heads (
    user_id BIGINT NOT NULL,
    project_id UUID NOT NULL,
    path TEXT NOT NULL CHECK (octet_length(path) BETWEEN 1 AND 768),
    version_id UUID NOT NULL,
    object_id UUID NOT NULL,
    sha256 TEXT NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    mime TEXT NOT NULL CHECK (octet_length(mime) <= 128),
    PRIMARY KEY (user_id, project_id, path),
    UNIQUE (user_id, project_id, version_id),
    UNIQUE (user_id, project_id, object_id),
    FOREIGN KEY (user_id, project_id) REFERENCES hahacode_browser_project_file_states (user_id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, project_id, object_id) REFERENCES hahacode_browser_project_objects (user_id, project_id, id)
);
