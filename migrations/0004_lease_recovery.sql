CREATE FUNCTION agentdock.mutate_lease(scope text, task_id uuid, owner_id text, attempt_no integer,
    fence_no bigint, expected_version bigint, action text, duration_ms integer)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    current_task agentdock.tasks%ROWTYPE;
    checked_at timestamptz;
    next_state text;
BEGIN
    IF action NOT IN ('renew','start','complete','fail') OR
       (action = 'renew' AND duration_ms NOT BETWEEN 100 AND 300000) THEN
        RAISE EXCEPTION 'invalid lease mutation';
    END IF;
    IF action = 'renew' THEN
        PERFORM 1 FROM agentdock.workers WHERE tenant_id = scope AND id = owner_id FOR UPDATE;
    END IF;
    PERFORM 1 FROM agentdock.workflow_runs r
    JOIN agentdock.tasks t ON (t.tenant_id,t.run_id) = (r.tenant_id,r.id)
    WHERE t.tenant_id = scope AND t.id = task_id FOR UPDATE OF r;
    SELECT * INTO current_task FROM agentdock.tasks
    WHERE tenant_id = scope AND id = task_id FOR UPDATE;
    checked_at := clock_timestamp();
    IF NOT FOUND OR current_task.worker_id IS DISTINCT FROM owner_id OR
       current_task.attempt <> attempt_no OR current_task.fence <> fence_no OR
       current_task.version <> expected_version OR current_task.lease_expires_at <= checked_at THEN
        RETURN NULL;
    END IF;

    IF action = 'renew' THEN
        UPDATE agentdock.workers SET last_seen_at = checked_at WHERE tenant_id = scope AND id = owner_id;
        UPDATE agentdock.tasks SET lease_expires_at = GREATEST(lease_expires_at,
                checked_at + duration_ms * interval '1 millisecond'), updated_at = checked_at
        WHERE tenant_id = scope AND id = task_id RETURNING * INTO current_task;
        RETURN agentdock.lease_view(current_task);
    END IF;

    IF action = 'start' AND current_task.state = 'LEASED' THEN
        next_state := 'RUNNING';
    ELSIF action = 'complete' AND current_task.state = 'RUNNING' THEN
        next_state := 'SUCCEEDED';
    ELSIF action = 'fail' AND current_task.state = 'RUNNING' THEN
        next_state := 'FAILED';
    ELSE
        RETURN NULL;
    END IF;
    UPDATE agentdock.tasks SET state = next_state, version = version + 1, updated_at = checked_at,
        worker_id = CASE WHEN next_state = 'RUNNING' THEN owner_id END,
        lease_expires_at = CASE WHEN next_state = 'RUNNING' THEN lease_expires_at END
    WHERE tenant_id = scope AND id = task_id RETURNING * INTO current_task;
    IF next_state <> 'RUNNING' THEN
        UPDATE agentdock.task_attempts a SET outcome = next_state, finished_at = checked_at
        WHERE a.tenant_id = scope AND a.task_id = mutate_lease.task_id AND a.attempt = attempt_no;
    END IF;
    PERFORM agentdock.record_worker_event(current_task, 'task.' || action);
    RETURN agentdock.lease_view(current_task);
END;
$$;

CREATE FUNCTION agentdock.reap_task(scope text)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    candidate uuid;
    expired agentdock.tasks%ROWTYPE;
    checked_at timestamptz;
BEGIN
    SELECT t.id INTO candidate FROM agentdock.workflow_runs r
    JOIN agentdock.tasks t ON (t.tenant_id,t.run_id) = (r.tenant_id,r.id)
    WHERE t.tenant_id = scope AND t.lease_expires_at <= clock_timestamp()
    ORDER BY t.lease_expires_at, t.id
    LIMIT 1 FOR UPDATE OF r SKIP LOCKED;
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    checked_at := clock_timestamp();
    UPDATE agentdock.tasks
    SET state = CASE state WHEN 'LEASED' THEN 'QUEUED' ELSE 'NEEDS_RECONCILIATION' END,
        version = version + 1, worker_id = NULL, lease_expires_at = NULL, updated_at = checked_at
    WHERE tenant_id = scope AND id = candidate AND lease_expires_at <= checked_at
    RETURNING * INTO expired;
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    UPDATE agentdock.task_attempts SET outcome = 'EXPIRED', finished_at = checked_at
    WHERE tenant_id = scope AND task_id = expired.id AND attempt = expired.attempt;
    PERFORM agentdock.record_worker_event(expired, 'task.lease_expired');
    RETURN true;
END;
$$;
