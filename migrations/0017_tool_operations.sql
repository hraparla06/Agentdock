CREATE TABLE agentdock.tool_operations (
    tenant_id text NOT NULL,
    task_id uuid NOT NULL,
    step text NOT NULL CHECK (step ~ '^[A-Za-z0-9._~-]{1,128}$'),
    id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    tool text NOT NULL CHECK (tool = 'fixture-counter'),
    arguments jsonb NOT NULL CHECK (jsonb_typeof(arguments) = 'object' AND octet_length(arguments::text) <= 65536),
    argument_hash bytea NOT NULL CHECK (octet_length(argument_hash) = 32),
    intent_attempt integer NOT NULL,
    result jsonb CHECK (octet_length(result::text) <= 65536),
    result_attempt integer,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    completed_at timestamptz,
    PRIMARY KEY (tenant_id, task_id, step),
    FOREIGN KEY (tenant_id, task_id, intent_attempt) REFERENCES agentdock.task_attempts (tenant_id, task_id, attempt),
    FOREIGN KEY (tenant_id, task_id, result_attempt) REFERENCES agentdock.task_attempts (tenant_id, task_id, attempt),
    CHECK ((completed_at IS NULL AND result IS NULL AND result_attempt IS NULL)
        OR (completed_at IS NOT NULL AND result IS NOT NULL AND result_attempt IS NOT NULL))
);

CREATE FUNCTION agentdock.task_tool_operation(scope text, target uuid, owner_id text,
    attempt_no integer, fence_no bigint, expected_version bigint, action text,
    step_key text, tool_key text, tool_args jsonb, tool_result jsonb)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    active agentdock.tasks%ROWTYPE;
    saved agentdock.tool_operations%ROWTYPE;
    cancel_at timestamptz;
    outcome text;
    event_kind text;
BEGIN
    IF action IS NULL OR action NOT IN ('claim', 'finish')
       OR step_key IS NULL OR step_key !~ '^[A-Za-z0-9._~-]{1,128}$'
       OR tool_key IS DISTINCT FROM 'fixture-counter'
       OR jsonb_typeof(tool_args) IS DISTINCT FROM 'object' OR octet_length(tool_args::text) > 65536
       OR (action = 'finish' AND (tool_result IS NULL OR octet_length(tool_result::text) > 65536)) THEN
        RETURN '{"status":"invalid"}';
    END IF;

    SELECT r.cancel_requested_at INTO cancel_at FROM agentdock.workflow_runs r
    JOIN agentdock.tasks t ON (t.tenant_id,t.run_id) = (r.tenant_id,r.id)
    WHERE t.tenant_id = scope AND t.id = target FOR UPDATE OF r;

    SELECT * INTO active FROM agentdock.tasks
    WHERE tenant_id = scope AND id = target FOR UPDATE;
    IF NOT FOUND OR cancel_at IS NOT NULL OR active.state <> 'RUNNING'
       OR active.worker_id IS DISTINCT FROM owner_id OR active.attempt IS DISTINCT FROM attempt_no
       OR active.fence IS DISTINCT FROM fence_no OR active.version IS DISTINCT FROM expected_version
       OR active.lease_expires_at IS NULL OR active.lease_expires_at <= clock_timestamp() THEN
        RETURN '{"status":"stale"}';
    END IF;

    IF NOT COALESCE(active.requirements @> ARRAY['tool-fixture'], false) THEN
        RETURN '{"status":"forbidden"}';
    END IF;

    SELECT * INTO saved FROM agentdock.tool_operations
    WHERE tenant_id = scope AND task_id = target AND step = step_key;

    IF NOT FOUND THEN
        IF action <> 'claim' THEN
            RETURN '{"status":"missing"}';
        END IF;
        INSERT INTO agentdock.tool_operations (tenant_id, task_id, step, tool, arguments, argument_hash, intent_attempt)
        VALUES (scope, target, step_key, tool_key, tool_args, sha256(convert_to(tool_args::text, 'UTF8')), attempt_no)
        RETURNING * INTO saved;
        outcome := 'execute';
        event_kind := 'tool.intent_recorded';
    ELSIF saved.tool IS DISTINCT FROM tool_key OR saved.arguments IS DISTINCT FROM tool_args
       OR (action = 'finish' AND saved.completed_at IS NOT NULL AND saved.result IS DISTINCT FROM tool_result) THEN
        RETURN '{"status":"conflict"}';
    ELSIF saved.completed_at IS NOT NULL THEN
        outcome := 'complete';
    ELSIF action = 'claim' THEN
        outcome := 'reconcile';
    ELSE
        UPDATE agentdock.tool_operations
        SET result = tool_result, result_attempt = attempt_no, completed_at = clock_timestamp()
        WHERE tenant_id = scope AND task_id = target AND step = step_key
        RETURNING * INTO saved;
        outcome := 'complete';
        event_kind := 'tool.result_recorded';
    END IF;

    IF event_kind IS NOT NULL THEN
        PERFORM agentdock.record_worker_event(active, event_kind);
    END IF;
    RETURN jsonb_build_object('status', outcome, 'operation_id', saved.id,
        'argument_hash', encode(saved.argument_hash, 'hex'), 'result', saved.result);
END;
$$;
