ALTER TABLE agentdock.task_attempts DROP CONSTRAINT task_attempts_outcome_check;
ALTER TABLE agentdock.task_attempts ADD CHECK
    (outcome IN ('SUCCEEDED','FAILED','CANCELED','EXPIRED','WAITING'));

CREATE INDEX tasks_waiting_due ON agentdock.tasks (tenant_id,available_at)
    WHERE state IN ('RETRY_WAIT','WAITING_TIMER');

CREATE FUNCTION agentdock.finish_canceled_run(scope text, target uuid)
RETURNS void LANGUAGE sql AS $$
    UPDATE agentdock.workflow_runs r SET state = 'CANCELED'
    WHERE (r.tenant_id,r.id) = (scope,target)
      AND r.cancel_requested_at IS NOT NULL
      AND NOT EXISTS (
        SELECT FROM agentdock.tasks t WHERE (t.tenant_id,t.run_id) = (scope,target)
          AND t.state NOT IN ('SUCCEEDED','FAILED','CANCELED')
      );
$$;

CREATE FUNCTION agentdock.cancel_workflow_run(scope text, target uuid)
RETURNS text LANGUAGE plpgsql AS $$
DECLARE
    current_run agentdock.workflow_runs%ROWTYPE;
    stopped agentdock.tasks%ROWTYPE;
BEGIN
    SELECT * INTO current_run FROM agentdock.workflow_runs
        WHERE (tenant_id,id) = (scope,target) FOR UPDATE;
    IF NOT FOUND THEN RETURN 'missing'; END IF;
    IF current_run.cancel_requested_at IS NOT NULL THEN RETURN 'accepted'; END IF;
    IF current_run.state IN ('SUCCEEDED','FAILED','CANCELED') THEN RETURN 'terminal'; END IF;
    UPDATE agentdock.workflow_runs SET cancel_requested_at = clock_timestamp()
        WHERE (tenant_id,id) = (scope,target);

    FOR stopped IN
        UPDATE agentdock.tasks SET state = 'CANCELED', version = version + 1,
            worker_id = NULL, lease_expires_at = NULL, updated_at = clock_timestamp()
        WHERE (tenant_id,run_id) = (scope,target)
          AND state IN ('QUEUED','BLOCKED','LEASED','RETRY_WAIT','WAITING_TIMER','WAITING_APPROVAL')
        RETURNING *
    LOOP
        UPDATE agentdock.task_attempts SET outcome = 'CANCELED', finished_at = clock_timestamp()
        WHERE (tenant_id,task_id,attempt) = (scope,stopped.id,stopped.attempt)
          AND outcome IS NULL;
        PERFORM agentdock.record_worker_event(stopped, 'task.canceled');
    END LOOP;
    PERFORM agentdock.finish_canceled_run(scope,target);
    RETURN 'accepted';
END;
$$;

CREATE OR REPLACE FUNCTION agentdock.mutate_lease(scope text, task_id uuid, owner_id text, attempt_no integer,
    fence_no bigint, expected_version bigint, action text, duration_ms integer)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    current_task agentdock.tasks%ROWTYPE;
    checked_at timestamptz;
    next_state text;
    attempt_outcome text;
    wake_at timestamptz;
    cancel_at timestamptz;
BEGIN
    IF action NOT IN ('renew','start','complete','fail','retry','timer') OR
       (action = 'renew' AND duration_ms NOT BETWEEN 100 AND 300000) OR
       (action = 'timer' AND duration_ms NOT BETWEEN 100 AND 86400000) THEN
        RAISE EXCEPTION 'invalid lease mutation';
    END IF;
    IF action = 'renew' THEN
        PERFORM 1 FROM agentdock.workers WHERE tenant_id = scope AND id = owner_id FOR UPDATE;
    END IF;
    SELECT r.cancel_requested_at INTO cancel_at FROM agentdock.workflow_runs r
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

    IF action = 'renew' AND cancel_at IS NULL THEN
        UPDATE agentdock.workers SET last_seen_at = checked_at WHERE tenant_id = scope AND id = owner_id;
        UPDATE agentdock.tasks SET lease_expires_at = GREATEST(lease_expires_at,
                checked_at + duration_ms * interval '1 millisecond'), updated_at = checked_at
        WHERE tenant_id = scope AND id = task_id RETURNING * INTO current_task;
        RETURN agentdock.lease_view(current_task);
    END IF;

    IF cancel_at IS NOT NULL THEN
        IF current_task.task_definition->>'type' = 'fixture' THEN
            next_state := 'CANCELED';
        ELSE
            next_state := 'NEEDS_RECONCILIATION';
        END IF;
    ELSIF action = 'start' AND current_task.state = 'LEASED' THEN
        next_state := 'RUNNING';
    ELSIF action = 'complete' AND current_task.state = 'RUNNING' THEN
        next_state := 'SUCCEEDED';
    ELSIF action = 'fail' AND current_task.state = 'RUNNING' THEN
        next_state := 'FAILED';
    ELSIF action IN ('retry','timer') AND current_task.state = 'RUNNING'
          AND current_task.task_definition->>'type' = 'fixture' THEN
        IF action = 'timer' THEN
            next_state := 'WAITING_TIMER';
            wake_at := checked_at + duration_ms * interval '1 millisecond';
        ELSIF current_task.attempt < 4 THEN
            next_state := 'RETRY_WAIT';
            wake_at := checked_at + LEAST(10000, 250 * power(2,current_task.attempt - 1)
                * (0.75 + 0.5 * random())) * interval '1 millisecond';
        ELSE
            next_state := 'FAILED';
        END IF;
    ELSE
        RETURN NULL;
    END IF;
    UPDATE agentdock.tasks SET state = next_state, version = version + 1, updated_at = checked_at,
        available_at = COALESCE(wake_at, available_at),
        worker_id = CASE WHEN next_state = 'RUNNING' THEN owner_id END,
        lease_expires_at = CASE WHEN next_state = 'RUNNING' THEN lease_expires_at END
    WHERE tenant_id = scope AND id = task_id RETURNING * INTO current_task;
    IF next_state <> 'RUNNING' THEN
        attempt_outcome := CASE next_state
            WHEN 'RETRY_WAIT' THEN 'FAILED' WHEN 'WAITING_TIMER' THEN 'WAITING'
            WHEN 'NEEDS_RECONCILIATION' THEN 'EXPIRED' ELSE next_state END;
        UPDATE agentdock.task_attempts a SET outcome = attempt_outcome, finished_at = checked_at
        WHERE a.tenant_id = scope AND a.task_id = mutate_lease.task_id AND a.attempt = attempt_no;
    END IF;
    PERFORM agentdock.record_worker_event(current_task, 'task.' || action);
    IF cancel_at IS NOT NULL THEN
        PERFORM agentdock.finish_canceled_run(scope,current_task.run_id);
    END IF;
    RETURN agentdock.lease_view(current_task);
END;
$$;

CREATE OR REPLACE FUNCTION agentdock.reap_task(scope text)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    candidate uuid;
    expired agentdock.tasks%ROWTYPE;
    checked_at timestamptz;
    cancel_at timestamptz;
    prior_state text;
BEGIN
    SELECT t.id,t.state,r.cancel_requested_at INTO candidate,prior_state,cancel_at FROM agentdock.workflow_runs r
    JOIN agentdock.tasks t ON (t.tenant_id,t.run_id) = (r.tenant_id,r.id)
    WHERE t.tenant_id = scope AND (
        t.lease_expires_at <= clock_timestamp() OR
        (t.state IN ('RETRY_WAIT','WAITING_TIMER') AND t.available_at <= clock_timestamp())
    )
    ORDER BY COALESCE(t.lease_expires_at,t.available_at), t.id
    LIMIT 1 FOR UPDATE OF r SKIP LOCKED;
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    checked_at := clock_timestamp();
    UPDATE agentdock.tasks
    SET state = CASE
        WHEN cancel_at IS NOT NULL AND (state <> 'RUNNING' OR task_definition->>'type' = 'fixture') THEN 'CANCELED'
        WHEN state IN ('LEASED','RETRY_WAIT','WAITING_TIMER') THEN 'QUEUED'
        WHEN task_definition->>'type' = 'fixture' AND attempt < 4 THEN 'QUEUED'
        WHEN task_definition->>'type' = 'fixture' THEN 'FAILED'
        ELSE 'NEEDS_RECONCILIATION' END,
        version = version + 1, worker_id = NULL, lease_expires_at = NULL, updated_at = checked_at
    WHERE tenant_id = scope AND id = candidate AND (
        lease_expires_at <= checked_at OR
        (state IN ('RETRY_WAIT','WAITING_TIMER') AND available_at <= checked_at)
    )
    RETURNING * INTO expired;
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    IF prior_state IN ('LEASED','RUNNING') THEN
        UPDATE agentdock.task_attempts SET outcome = 'EXPIRED', finished_at = checked_at
        WHERE tenant_id = scope AND task_id = expired.id AND attempt = expired.attempt;
        PERFORM agentdock.record_worker_event(expired, 'task.lease_expired');
    ELSE
        PERFORM agentdock.record_worker_event(expired, 'task.woke');
    END IF;
    IF cancel_at IS NOT NULL THEN
        PERFORM agentdock.finish_canceled_run(scope,expired.run_id);
    END IF;
    RETURN true;
END;
$$;

CREATE FUNCTION agentdock.evaluate_fixture(scope text, target uuid)
RETURNS jsonb LANGUAGE sql STABLE AS $$
    SELECT jsonb_build_object(
        'input', CASE WHEN evaluate.skipped THEN NULL ELSE evaluate.resolved END,
        'skipped', evaluate.skipped,
        'output', CASE WHEN evaluate.skipped THEN NULL
            WHEN t.task_definition ? 'output' THEN
                agentdock.resolve_workflow_value(t.task_definition->'output',r.inputs,upstream.outputs)
            ELSE evaluate.resolved END)
    FROM agentdock.tasks t JOIN agentdock.workflow_runs r
      ON (t.tenant_id,t.run_id) = (r.tenant_id,r.id)
    CROSS JOIN LATERAL (
        SELECT COALESCE(jsonb_object_agg(p.task_key,p.output),'{}') AS outputs
        FROM agentdock.task_dependencies d JOIN agentdock.tasks p
          ON (p.tenant_id,p.run_id,p.id) = (d.tenant_id,d.run_id,d.prerequisite)
        WHERE (d.tenant_id,d.run_id,d.dependent) = (t.tenant_id,t.run_id,t.id)
    ) upstream
    CROSS JOIN LATERAL (
        SELECT agentdock.resolve_workflow_value(COALESCE(t.task_definition->'input','{}'),r.inputs,upstream.outputs)
            AS resolved,
            COALESCE(t.task_definition ? 'condition', false) AND agentdock.resolve_workflow_value(
                t.task_definition->'condition',r.inputs,upstream.outputs) IS DISTINCT FROM 'true'::jsonb AS skipped
    ) evaluate
    WHERE (t.tenant_id,t.id) = (scope,target);
$$;

CREATE OR REPLACE FUNCTION agentdock.workflow_task_output()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    result jsonb;
BEGIN
    SELECT c.result INTO result FROM agentdock.task_checkpoints c
    WHERE (c.tenant_id,c.task_id,c.step) = (NEW.tenant_id,NEW.id,'fixture.evaluate.v1');
    IF NOT FOUND THEN
        result := agentdock.evaluate_fixture(NEW.tenant_id,NEW.id);
    END IF;
    NEW.skipped := (result->>'skipped')::boolean;
    NEW.output := result->'output';
    NEW.resolved_input := NULLIF(result->'input','null');
    RETURN NEW;
END;
$$;
