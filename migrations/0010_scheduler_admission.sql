CREATE INDEX tasks_active_admission ON agentdock.tasks (tenant_id,worker_id)
    INCLUDE (resource_units) WHERE worker_id IS NOT NULL;

CREATE INDEX tasks_pending_admission ON agentdock.tasks (tenant_id)
    WHERE state NOT IN ('SUCCEEDED','FAILED','CANCELED');

CREATE FUNCTION agentdock.enforce_pending_admission()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    pending_limit integer;
BEGIN
    IF NEW.state IN ('SUCCEEDED','FAILED','CANCELED') THEN RETURN NEW; END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('agentdock.admission.' || NEW.tenant_id, 0));
    SELECT max_pending INTO pending_limit FROM agentdock.scheduler_tenants WHERE tenant_id = NEW.tenant_id;
    IF (
        SELECT count(*) FROM agentdock.tasks
        WHERE tenant_id = NEW.tenant_id AND state NOT IN ('SUCCEEDED','FAILED','CANCELED')
    ) >= COALESCE(pending_limit,10000) THEN
        RAISE EXCEPTION 'tenant pending task quota exceeded' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER tasks_pending_admission BEFORE INSERT ON agentdock.tasks
FOR EACH ROW EXECUTE FUNCTION agentdock.enforce_pending_admission();

CREATE FUNCTION agentdock.claim_task_with_budget(scope text, claimant text, duration_ms integer,
    required_capability text, requested_budget integer)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    worker agentdock.workers%ROWTYPE;
    limits agentdock.scheduler_tenants%ROWTYPE;
    global_limits agentdock.scheduler_global%ROWTYPE;
    candidate uuid;
    leased agentdock.tasks%ROWTYPE;
    global_active bigint;
    global_units bigint;
    tenant_active bigint;
    tenant_units bigint;
    worker_active bigint;
    worker_units bigint;
    budget bigint;
    tick timestamptz;
BEGIN
    IF duration_ms NOT BETWEEN 100 AND 300000 THEN RAISE EXCEPTION 'invalid lease duration'; END IF;

    -- Only claims compete for this gate. Closing a lease releases its reservation
    -- through the task row, so the gate never waits for a release transaction.
    PERFORM pg_advisory_xact_lock(60190071);
    SELECT * INTO STRICT global_limits FROM agentdock.scheduler_global WHERE singleton;
    SELECT * INTO limits FROM agentdock.scheduler_tenants WHERE tenant_id = scope;
    SELECT * INTO worker FROM agentdock.workers
    WHERE tenant_id = scope AND id = claimant FOR UPDATE;
    IF NOT FOUND THEN RAISE EXCEPTION 'worker is not registered'; END IF;
    tick := clock_timestamp();
    UPDATE agentdock.workers SET last_seen_at = tick WHERE tenant_id = scope AND id = claimant;

    SELECT count(*),COALESCE(sum(resource_units),0),
        count(*) FILTER (WHERE tenant_id = scope),
        COALESCE(sum(resource_units) FILTER (WHERE tenant_id = scope),0),
        count(*) FILTER (WHERE tenant_id = scope AND worker_id = claimant),
        COALESCE(sum(resource_units) FILTER (WHERE tenant_id = scope AND worker_id = claimant),0)
    INTO global_active,global_units,tenant_active,tenant_units,worker_active,worker_units
    FROM agentdock.tasks WHERE worker_id IS NOT NULL;

    IF global_active >= global_limits.max_active OR tenant_active >= COALESCE(limits.max_active,32)
        OR worker_active >= worker.capacity THEN
        RETURN NULL;
    END IF;
    budget := LEAST(requested_budget, global_limits.max_units - global_units,
        COALESCE(limits.max_units,128) - tenant_units, worker.resource_limit - worker_units);
    IF budget < 1 THEN RETURN NULL; END IF;

    SELECT t.id INTO candidate
    FROM agentdock.workflow_runs r
    JOIN agentdock.tasks t ON (t.tenant_id,t.run_id) = (r.tenant_id,r.id)
    WHERE r.tenant_id = scope AND r.state IN ('QUEUED','RUNNING')
        AND t.state = 'QUEUED' AND t.worker_id IS NULL AND t.available_at <= tick
        AND t.pool = worker.pool AND t.resource_units <= budget
        AND t.requirements <@ worker.capabilities
        AND (required_capability IS NULL OR required_capability = ANY(t.requirements))
    ORDER BY
        CASE WHEN limits.policy = 'deadline' THEN t.deadline_at END ASC NULLS LAST,
        CASE COALESCE(limits.policy,'priority')
            WHEN 'priority' THEN t.priority::numeric
            WHEN 'aging' THEN t.priority + floor(extract(epoch FROM tick - t.available_at) / 30)
        END DESC NULLS LAST,
        t.available_at,t.id
    LIMIT 1 FOR UPDATE OF r SKIP LOCKED;
    IF NOT FOUND THEN RETURN NULL; END IF;

    UPDATE agentdock.tasks
    SET state = 'LEASED', version = version + 1, attempt = attempt + 1, fence = fence + 1,
        worker_id = claimant, lease_expires_at = clock_timestamp() + duration_ms * interval '1 millisecond',
        updated_at = clock_timestamp()
    WHERE tenant_id = scope AND id = candidate AND state = 'QUEUED' AND worker_id IS NULL
    RETURNING * INTO leased;
    IF NOT FOUND THEN RETURN NULL; END IF;

    INSERT INTO agentdock.task_attempts (tenant_id,task_id,attempt) VALUES (scope,leased.id,leased.attempt);
    PERFORM agentdock.record_worker_event(leased,'task.leased');
    RETURN agentdock.lease_view(leased) || jsonb_build_object('resource_units',leased.resource_units);
END;
$$;

CREATE OR REPLACE FUNCTION agentdock.claim_task(scope text, claimant text, duration_ms integer,
    required_capability text DEFAULT NULL)
RETURNS jsonb LANGUAGE sql AS $$
    SELECT agentdock.claim_task_with_budget(scope,claimant,duration_ms,required_capability,256);
$$;

-- Internal dispatcher for a trusted worker registered in each eligible tenant.
-- Scoped coordinator calls continue to use claim_task.
CREATE FUNCTION agentdock.claim_shared_task(claimant text, duration_ms integer, policy text)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    candidate record;
    granted jsonb;
    budget integer;
    cost integer;
    open_scope text;
BEGIN
    IF policy NOT IN ('weighted','deficit') THEN RAISE EXCEPTION 'invalid shared scheduling policy'; END IF;
    PERFORM pg_advisory_xact_lock(60190071);
    IF (SELECT count(*) FROM agentdock.tasks t JOIN agentdock.scheduler_tenants s
        ON s.tenant_id = t.tenant_id WHERE t.worker_id = claimant) >= (
        SELECT min(w.capacity) FROM agentdock.workers w JOIN agentdock.scheduler_tenants s
        ON s.tenant_id = w.tenant_id WHERE w.id = claimant
    ) THEN
        RETURN NULL;
    END IF;
    SELECT open_drr_tenant INTO open_scope FROM agentdock.scheduler_global WHERE singleton;

    FOR candidate IN
        SELECT s.*,head.resource_units AS head_cost
        FROM agentdock.scheduler_tenants s
        JOIN agentdock.workers w ON (w.tenant_id,w.id) = (s.tenant_id,claimant)
        CROSS JOIN LATERAL (
            SELECT t.resource_units FROM agentdock.tasks t
            JOIN agentdock.workflow_runs r ON (r.tenant_id,r.id) = (t.tenant_id,t.run_id)
            WHERE t.tenant_id = s.tenant_id AND t.state = 'QUEUED'
                AND r.state IN ('QUEUED','RUNNING') AND t.available_at <= clock_timestamp()
                AND t.pool = w.pool AND t.resource_units <= w.resource_limit
                AND t.requirements <@ w.capabilities
            ORDER BY
                CASE WHEN s.policy = 'deadline' THEN t.deadline_at END ASC NULLS LAST,
                CASE s.policy WHEN 'priority' THEN t.priority::numeric
                    WHEN 'aging' THEN t.priority + floor(extract(epoch FROM clock_timestamp() - t.available_at) / 30)
                END DESC NULLS LAST,
                t.available_at,t.id
            LIMIT 1
        ) head
        ORDER BY
            CASE WHEN claim_shared_task.policy = 'weighted'
                THEN s.virtual_finish + head.resource_units::numeric / s.weight END,
            CASE WHEN claim_shared_task.policy = 'deficit'
                THEN CASE WHEN s.tenant_id = open_scope THEN -1 ELSE s.last_turn END END,
            s.tenant_id
    LOOP
        budget := 256;
        IF policy = 'deficit' THEN
            budget := candidate.deficit;
            IF open_scope IS DISTINCT FROM candidate.tenant_id THEN
                budget := LEAST(256,budget + candidate.weight);
                UPDATE agentdock.scheduler_global SET turn = turn + 1, open_drr_tenant = candidate.tenant_id WHERE singleton;
                UPDATE agentdock.scheduler_tenants SET deficit = budget,
                    last_turn = (SELECT turn FROM agentdock.scheduler_global WHERE singleton)
                WHERE tenant_id = candidate.tenant_id;
                open_scope := candidate.tenant_id;
            END IF;
        END IF;
        IF policy = 'weighted' OR candidate.head_cost <= budget THEN
            granted := agentdock.claim_task_with_budget(candidate.tenant_id,claimant,duration_ms,NULL,budget);
            IF granted IS NOT NULL THEN
                cost := (granted->>'resource_units')::integer;
                IF policy = 'weighted' THEN
                    UPDATE agentdock.scheduler_tenants
                    SET virtual_finish = virtual_finish + cost::numeric / weight
                    WHERE tenant_id = candidate.tenant_id;
                ELSE
                    UPDATE agentdock.scheduler_tenants SET deficit = budget - cost
                    WHERE tenant_id = candidate.tenant_id;
                END IF;
                RETURN granted || jsonb_build_object('tenant_id',candidate.tenant_id);
            END IF;
        END IF;
        IF policy = 'deficit' THEN
            UPDATE agentdock.scheduler_global SET open_drr_tenant = NULL WHERE singleton;
            open_scope := NULL;
        END IF;
    END LOOP;
    IF policy = 'deficit' THEN
        UPDATE agentdock.scheduler_global SET open_drr_tenant = NULL WHERE singleton;
    END IF;
    RETURN NULL;
END;
$$;
