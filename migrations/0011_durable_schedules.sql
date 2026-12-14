CREATE TABLE agentdock.schedules (
    tenant_id text NOT NULL,
    id text NOT NULL,
    workflow_id text NOT NULL,
    workflow_version integer NOT NULL,
    cron text NOT NULL,
    timezone text NOT NULL,
    inputs jsonb NOT NULL CHECK (jsonb_typeof(inputs) = 'object'),
    misfire text NOT NULL CHECK (misfire IN ('skip','catch_up')),
    overlap text NOT NULL CHECK (overlap IN ('skip','allow')),
    next_at timestamptz NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant_id,id),
    FOREIGN KEY (tenant_id,workflow_id,workflow_version)
        REFERENCES agentdock.workflow_versions (tenant_id,workflow_id,version)
);

CREATE INDEX schedules_due ON agentdock.schedules (tenant_id,next_at,id);

CREATE TABLE agentdock.schedule_occurrences (
    tenant_id text NOT NULL,
    schedule_id text NOT NULL,
    scheduled_at timestamptz NOT NULL,
    status text NOT NULL CHECK (status IN ('started','overlap','misfire','rejected')),
    run_id uuid,
    PRIMARY KEY (tenant_id,schedule_id,scheduled_at),
    FOREIGN KEY (tenant_id,schedule_id) REFERENCES agentdock.schedules (tenant_id,id),
    FOREIGN KEY (tenant_id,run_id) REFERENCES agentdock.workflow_runs (tenant_id,id)
);

CREATE FUNCTION agentdock.submit_trigger_run(scope text, workflow text, pinned integer, parameters jsonb, idem text)
RETURNS jsonb LANGUAGE sql AS $$
    SELECT agentdock.submit_workflow_run(scope,workflow,pinned,parameters,idem,
        encode(sha256(convert_to(jsonb_build_array(pinned,parameters)::text,'UTF8')),'hex'));
$$;

CREATE FUNCTION agentdock.fire_schedule(scope text, target_schedule text, expected_revision bigint,
    due timestamptz, following timestamptz, tick timestamptz)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    schedule agentdock.schedules%ROWTYPE;
    outcome text;
    result jsonb;
BEGIN
    SELECT * INTO schedule FROM agentdock.schedules s
    WHERE (s.tenant_id,s.id,s.revision,s.next_at) = (scope,target_schedule,expected_revision,due)
        AND s.next_at <= tick
    FOR UPDATE;
    IF NOT FOUND OR following <= due THEN RETURN false; END IF;

    UPDATE agentdock.schedules SET next_at = following WHERE (tenant_id,id) = (scope,target_schedule);
    IF EXISTS (SELECT FROM agentdock.schedule_occurrences o
        WHERE (o.tenant_id,o.schedule_id,o.scheduled_at) = (scope,target_schedule,due)) THEN
        RETURN false;
    END IF;
    IF schedule.misfire = 'skip' AND tick - due >= interval '1 minute' THEN
        outcome := 'misfire';
    ELSIF schedule.overlap = 'skip' AND EXISTS (
        SELECT FROM agentdock.schedule_occurrences o JOIN agentdock.workflow_runs r
            ON (r.tenant_id,r.id) = (o.tenant_id,o.run_id)
        WHERE (o.tenant_id,o.schedule_id) = (scope,target_schedule) AND r.state IN ('QUEUED','RUNNING')
    ) THEN
        outcome := 'overlap';
    ELSE
        result := agentdock.submit_trigger_run(scope,schedule.workflow_id,schedule.workflow_version,
            schedule.inputs,'cron:' || target_schedule || ':' || (extract(epoch FROM due)::bigint)::text);
        outcome := CASE WHEN result->>'status' = 'ok' THEN 'started' ELSE 'rejected' END;
    END IF;
    INSERT INTO agentdock.schedule_occurrences (tenant_id,schedule_id,scheduled_at,status,run_id)
    VALUES (scope,target_schedule,due,outcome,(result#>>'{run,id}')::uuid);
    RETURN true;
END;
$$;
