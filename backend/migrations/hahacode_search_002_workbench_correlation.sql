ALTER TABLE hahacode_search_operations ADD COLUMN workbench_run_id UUID;
ALTER TABLE hahacode_search_operations ADD COLUMN workbench_operation_id VARCHAR(128);

ALTER TABLE hahacode_search_operations ADD CONSTRAINT hahacode_search_workbench_link_pair CHECK (
    (workbench_run_id IS NULL) = (workbench_operation_id IS NULL)
);

CREATE UNIQUE INDEX hahacode_search_workbench_operations
    ON hahacode_search_operations (workbench_run_id, workbench_operation_id)
    WHERE workbench_run_id IS NOT NULL;
