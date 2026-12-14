CREATE TABLE agentdock.workers (
    tenant_id text NOT NULL REFERENCES agentdock.tenants(id),
    id text NOT NULL CHECK (length(id) BETWEEN 1 AND 128),
    capacity integer NOT NULL CHECK (capacity BETWEEN 1 AND 64),
    capabilities text[] NOT NULL CHECK (cardinality(capabilities) <= 32),
    last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id, id)
);

ALTER TABLE agentdock.tasks
    ADD COLUMN worker_id text,
    ADD COLUMN attempt integer NOT NULL DEFAULT 0 CHECK (attempt >= 0),
    ADD COLUMN fence bigint NOT NULL DEFAULT 0 CHECK (fence >= 0),
    ADD COLUMN lease_expires_at timestamptz,
    ADD COLUMN requirements text[] NOT NULL DEFAULT '{}',
    ADD FOREIGN KEY (tenant_id, worker_id) REFERENCES agentdock.workers(tenant_id, id),
    ADD CHECK ((worker_id IS NULL) = (lease_expires_at IS NULL)),
    ADD CHECK (worker_id IS NULL OR (state IN ('LEASED', 'RUNNING') AND attempt > 0 AND fence > 0));

CREATE INDEX tasks_active_worker ON agentdock.tasks (tenant_id, worker_id)
    WHERE worker_id IS NOT NULL;
CREATE INDEX tasks_expiring ON agentdock.tasks (tenant_id, lease_expires_at)
    WHERE lease_expires_at IS NOT NULL;

-- Callers hold the run row lock before allocating its next event sequence.
CREATE FUNCTION agentdock.record_worker_event(task agentdock.tasks, kind text)
RETURNS void LANGUAGE sql AS $$
    INSERT INTO agentdock.execution_events (tenant_id, run_id, seq, event_type, payload)
    SELECT (task).tenant_id, (task).run_id, COALESCE(max(seq), 0) + 1, kind,
        jsonb_build_object('task_id', (task).id, 'state', (task).state, 'version', (task).version,
            'attempt', (task).attempt, 'fence', (task).fence)
    FROM agentdock.execution_events
    WHERE (tenant_id, run_id) = ((task).tenant_id, (task).run_id);
$$;

CREATE FUNCTION agentdock.lease_view(task agentdock.tasks)
RETURNS jsonb LANGUAGE sql AS $$
    SELECT jsonb_build_object('task_id', (task).id, 'worker_id', (task).worker_id,
        'attempt', (task).attempt, 'fence', (task).fence, 'version', (task).version,
        'expires_at', (task).lease_expires_at, 'state', (task).state);
$$;

CREATE FUNCTION agentdock.claim_task(scope text, claimant text, duration_ms integer, required_capability text DEFAULT NULL)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    worker agentdock.workers%ROWTYPE;
    candidate uuid;
    leased agentdock.tasks%ROWTYPE;
BEGIN
    IF duration_ms NOT BETWEEN 100 AND 300000 THEN
        RAISE EXCEPTION 'invalid lease duration';
    END IF;
    SELECT * INTO worker FROM agentdock.workers
    WHERE tenant_id = scope AND id = claimant FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'worker is not registered';
    END IF;
    UPDATE agentdock.workers SET last_seen_at = clock_timestamp()
    WHERE tenant_id = scope AND id = claimant;
    IF (SELECT count(*) FROM agentdock.tasks WHERE tenant_id = scope AND worker_id = claimant) >= worker.capacity THEN
        RETURN NULL;
    END IF;

    SELECT t.id INTO candidate
    FROM agentdock.workflow_runs r
    JOIN agentdock.tasks t ON (t.tenant_id,t.run_id) = (r.tenant_id,r.id)
    WHERE r.tenant_id = scope AND r.state IN ('QUEUED','RUNNING')
        AND t.state = 'QUEUED' AND t.worker_id IS NULL AND t.available_at <= clock_timestamp()
        AND t.requirements <@ worker.capabilities
        AND (required_capability IS NULL OR required_capability = ANY(t.requirements))
    ORDER BY t.priority DESC, t.available_at, t.id
    LIMIT 1 FOR UPDATE OF r SKIP LOCKED;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;

    UPDATE agentdock.tasks
    SET state = 'LEASED', version = version + 1, attempt = attempt + 1, fence = fence + 1,
        worker_id = claimant, lease_expires_at = clock_timestamp() + duration_ms * interval '1 millisecond',
        updated_at = clock_timestamp()
    WHERE tenant_id = scope AND id = candidate AND state = 'QUEUED' AND worker_id IS NULL
    RETURNING * INTO leased;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    INSERT INTO agentdock.task_attempts (tenant_id, task_id, attempt)
    VALUES (scope, leased.id, leased.attempt);
    PERFORM agentdock.record_worker_event(leased, 'task.leased');
    RETURN agentdock.lease_view(leased);
END;
$$;
