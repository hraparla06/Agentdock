\set ON_ERROR_STOP on
BEGIN;

INSERT INTO agentdock.tenants (id) VALUES ('constraints-a'), ('constraints-b');
INSERT INTO agentdock.agents (tenant_id, id) VALUES ('constraints-a', 'shared-agent'), ('constraints-b', 'shared-agent'), ('constraints-b', 'other-agent');
INSERT INTO agentdock.workflows (tenant_id, id) VALUES ('constraints-a', 'shared-workflow'), ('constraints-b', 'shared-workflow'), ('constraints-b', 'other-workflow');
INSERT INTO agentdock.workflow_versions (tenant_id, workflow_id, version, definition) VALUES
    ('constraints-a', 'shared-workflow', 1, '{}'),
    ('constraints-b', 'shared-workflow', 1, '{}'),
    ('constraints-b', 'other-workflow', 1, '{}');

INSERT INTO agentdock.workflow_runs (tenant_id, id, workflow_id, workflow_version, agent_id, idempotency_key, request_hash) VALUES
    ('constraints-a', '00000000-0000-0000-0000-000000000001', 'shared-workflow', 1, 'shared-agent', 'a', repeat('a', 64)),
    ('constraints-b', '00000000-0000-0000-0000-000000000001', 'shared-workflow', 1, 'shared-agent', 'a', repeat('a', 64)),
    ('constraints-b', '00000000-0000-0000-0000-000000000002', 'shared-workflow', 1, 'shared-agent', 'b', repeat('b', 64));

INSERT INTO agentdock.tasks (tenant_id, id, run_id) VALUES
    ('constraints-b', '00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-000000000002');

DO $$
BEGIN
    BEGIN
        INSERT INTO agentdock.workflow_versions (tenant_id, workflow_id, version, definition)
        VALUES ('constraints-a', 'other-workflow', 1, '{}');
        RAISE EXCEPTION 'cross-tenant workflow parent was accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;

    BEGIN
        INSERT INTO agentdock.workflow_runs (tenant_id, workflow_id, workflow_version, idempotency_key, request_hash)
        VALUES ('constraints-a', 'other-workflow', 1, 'b', repeat('b', 64));
        RAISE EXCEPTION 'cross-tenant workflow version was accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;

    BEGIN
        INSERT INTO agentdock.workflow_runs (
            tenant_id, workflow_id, workflow_version, parent_run_id, idempotency_key, request_hash
        ) VALUES (
            'constraints-a', 'shared-workflow', 1, '00000000-0000-0000-0000-000000000002', 'b', repeat('b', 64)
        );
        RAISE EXCEPTION 'cross-tenant parent run was accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;

    BEGIN
        INSERT INTO agentdock.workflow_runs (tenant_id, workflow_id, workflow_version, agent_id, idempotency_key, request_hash)
        VALUES ('constraints-a', 'shared-workflow', 1, 'other-agent', 'b', repeat('b', 64));
        RAISE EXCEPTION 'cross-tenant agent was accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;

    BEGIN
        INSERT INTO agentdock.tasks (tenant_id, run_id)
        VALUES ('constraints-a', '00000000-0000-0000-0000-000000000002');
        RAISE EXCEPTION 'cross-tenant task run was accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;

    BEGIN
        INSERT INTO agentdock.task_attempts (tenant_id, task_id, attempt)
        VALUES ('constraints-a', '00000000-0000-0000-0000-000000000003', 1);
        RAISE EXCEPTION 'cross-tenant task attempt was accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;

    BEGIN
        INSERT INTO agentdock.execution_events (tenant_id, run_id, seq, event_type)
        VALUES ('constraints-a', '00000000-0000-0000-0000-000000000002', 1, 'test');
        RAISE EXCEPTION 'cross-tenant event run was accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;

    BEGIN
        INSERT INTO agentdock.workflow_runs (tenant_id, workflow_id, workflow_version, idempotency_key, request_hash)
        VALUES ('constraints-a', 'shared-workflow', 1, 'a', repeat('c', 64));
        RAISE EXCEPTION 'duplicate idempotency key was accepted';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;

    BEGIN
        INSERT INTO agentdock.tasks (tenant_id, run_id, state)
        VALUES ('constraints-a', '00000000-0000-0000-0000-000000000001', 'UNKNOWN');
        RAISE EXCEPTION 'invalid task state was accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
END
$$;

ROLLBACK;
