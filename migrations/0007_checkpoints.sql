ALTER TABLE agentdock.workflow_runs ADD COLUMN cancel_requested_at timestamptz;

CREATE TABLE agentdock.task_checkpoints (
    tenant_id text NOT NULL,
    task_id uuid NOT NULL,
    sequence integer NOT NULL CHECK (sequence > 0),
    step text NOT NULL CHECK (step ~ '^[A-Za-z0-9._~-]{1,128}$'),
    attempt integer NOT NULL,
    result jsonb NOT NULL CHECK (octet_length(result::text) <= 65536),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id,task_id,sequence),
    UNIQUE (tenant_id,task_id,step),
    FOREIGN KEY (tenant_id,task_id,attempt) REFERENCES agentdock.task_attempts (tenant_id,task_id,attempt)
);

CREATE FUNCTION agentdock.task_checkpoint(scope text, target uuid, owner_id text,
    attempt_no integer, fence_no bigint, expected_version bigint, step_key text, step_result jsonb)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    active agentdock.tasks%ROWTYPE;
    saved agentdock.task_checkpoints%ROWTYPE;
    cancel_at timestamptz;
BEGIN
    SELECT r.cancel_requested_at INTO cancel_at FROM agentdock.workflow_runs r
    JOIN agentdock.tasks t ON (t.tenant_id,t.run_id) = (r.tenant_id,r.id)
    WHERE t.tenant_id = scope AND t.id = target FOR UPDATE OF r;

    SELECT * INTO active FROM agentdock.tasks
    WHERE tenant_id = scope AND id = target FOR UPDATE;
    IF NOT FOUND OR cancel_at IS NOT NULL OR active.state <> 'RUNNING'
       OR active.worker_id IS DISTINCT FROM owner_id
       OR active.attempt <> attempt_no OR active.fence <> fence_no
       OR active.version <> expected_version
       OR active.lease_expires_at IS NULL OR active.lease_expires_at <= clock_timestamp() THEN
        RETURN '{"status":"stale"}';
    END IF;

    IF step_key IS NULL THEN
        SELECT * INTO saved FROM agentdock.task_checkpoints
        WHERE tenant_id = scope AND task_id = target ORDER BY sequence DESC LIMIT 1;
        IF NOT FOUND THEN
            RETURN '{"status":"empty"}';
        END IF;
    ELSE
        SELECT * INTO saved FROM agentdock.task_checkpoints c
        WHERE c.tenant_id = scope AND c.task_id = target AND c.step = step_key;
        IF FOUND AND saved.result IS DISTINCT FROM step_result THEN
            RETURN '{"status":"conflict"}';
        ELSIF NOT FOUND THEN
            INSERT INTO agentdock.task_checkpoints (tenant_id,task_id,sequence,step,attempt,result)
            SELECT scope,target,COALESCE(max(sequence),0)+1,step_key,attempt_no,step_result
            FROM agentdock.task_checkpoints WHERE tenant_id = scope AND task_id = target
            RETURNING * INTO saved;
            PERFORM agentdock.record_worker_event(active,'task.checkpointed');
        END IF;
    END IF;
    RETURN jsonb_build_object('status','ok','checkpoint',to_jsonb(saved));
END;
$$;
