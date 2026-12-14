ALTER TABLE agentdock.workflow_versions
    ADD COLUMN definition_hash text CHECK (definition_hash ~ '^[0-9a-f]{64}$');

CREATE FUNCTION agentdock.reject_workflow_rewrite()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'workflow versions are immutable';
END;
$$;

CREATE TRIGGER workflow_versions_immutable
BEFORE UPDATE ON agentdock.workflow_versions
FOR EACH ROW EXECUTE FUNCTION agentdock.reject_workflow_rewrite();

ALTER TABLE agentdock.tasks
    ADD COLUMN task_key text,
    ADD COLUMN remaining_dependencies integer NOT NULL DEFAULT 0 CHECK (remaining_dependencies >= 0),
    ADD COLUMN task_definition jsonb,
    ADD COLUMN resolved_input jsonb,
    ADD COLUMN output jsonb,
    ADD COLUMN skipped boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT unique_workflow_task_key UNIQUE (tenant_id, run_id, task_key),
    ADD CONSTRAINT workflow_task_identity UNIQUE (tenant_id, run_id, id);

CREATE TABLE agentdock.task_dependencies (
    tenant_id text NOT NULL,
    run_id uuid NOT NULL,
    prerequisite uuid NOT NULL,
    dependent uuid NOT NULL,
    PRIMARY KEY (tenant_id, run_id, prerequisite, dependent),
    CHECK (prerequisite <> dependent),
    FOREIGN KEY (tenant_id, run_id, prerequisite) REFERENCES agentdock.tasks (tenant_id, run_id, id),
    FOREIGN KEY (tenant_id, run_id, dependent) REFERENCES agentdock.tasks (tenant_id, run_id, id)
);

CREATE INDEX task_dependency_inputs ON agentdock.task_dependencies (tenant_id, run_id, dependent);
