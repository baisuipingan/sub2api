-- Keep deleted project IDs reserved so stale browsers cannot recreate them.
ALTER TABLE hahacode_browser_projects
    ADD COLUMN deleted_at TIMESTAMPTZ,
    ADD COLUMN delete_keep_files BOOLEAN NOT NULL DEFAULT FALSE;
