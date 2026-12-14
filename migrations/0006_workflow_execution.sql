CREATE FUNCTION agentdock.submit_workflow_run(scope text, workflow text, pinned integer,
    parameters jsonb, idem text, digest text)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    definition jsonb;
    compiled boolean;
    run agentdock.workflow_runs%ROWTYPE;
    inserted boolean;
BEGIN
    SELECT v.definition, v.definition_hash IS NOT NULL INTO definition, compiled
    FROM agentdock.workflow_versions v WHERE (v.tenant_id,v.workflow_id,v.version) = (scope,workflow,pinned);
    IF NOT FOUND THEN
        IF EXISTS (SELECT FROM agentdock.workflow_runs r WHERE
            (r.tenant_id,r.workflow_id,r.idempotency_key) = (scope,workflow,idem)) THEN
            RETURN '{"status":"conflict"}';
        END IF;
        RETURN '{"status":"missing"}';
    END IF;

    IF compiled AND EXISTS (
        SELECT FROM jsonb_each_text(COALESCE(definition->'input_types','{}')) AS spec(key, kind)
        WHERE CASE
            WHEN kind <> 'integer' THEN jsonb_typeof(parameters->key) IS DISTINCT FROM kind
            WHEN jsonb_typeof(parameters->key) = 'number' THEN
                (parameters->>key)::numeric <> trunc((parameters->>key)::numeric)
            ELSE true
        END
    ) THEN
        RETURN '{"status":"inputs"}';
    END IF;

    INSERT INTO agentdock.workflow_runs (tenant_id,workflow_id,workflow_version,inputs,request_hash,idempotency_key)
    VALUES (scope,workflow,pinned,parameters,digest,idem)
    ON CONFLICT (tenant_id,workflow_id,idempotency_key) DO NOTHING RETURNING * INTO run;
    inserted := FOUND;
    IF NOT inserted THEN
        SELECT * INTO STRICT run FROM agentdock.workflow_runs r
        WHERE (r.tenant_id,r.workflow_id,r.idempotency_key) = (scope,workflow,idem);
        IF run.request_hash <> digest THEN
            RETURN '{"status":"conflict"}';
        END IF;
    ELSIF compiled THEN
        INSERT INTO agentdock.tasks
            (tenant_id,run_id,task_key,task_definition,state,remaining_dependencies,requirements)
        SELECT scope,run.id,node->>'id',node,
            CASE WHEN n = 0 THEN 'QUEUED' ELSE 'BLOCKED' END,n,ARRAY['fixture']
        FROM jsonb_array_elements(definition->'tasks') AS graph(node)
        CROSS JOIN LATERAL (SELECT jsonb_array_length(COALESCE(node->'depends_on','[]')) AS n) AS deps;

        INSERT INTO agentdock.task_dependencies (tenant_id,run_id,prerequisite,dependent)
        SELECT scope,run.id,parent.id,child.id
        FROM agentdock.tasks child
        CROSS JOIN LATERAL jsonb_array_elements_text(child.task_definition->'depends_on') AS dependency(key)
        JOIN agentdock.tasks parent ON (parent.tenant_id,parent.run_id,parent.task_key) = (scope,run.id,dependency.key)
        WHERE (child.tenant_id,child.run_id) = (scope,run.id);
    END IF;
    RETURN jsonb_build_object('status','ok','run',
        to_jsonb(run) - ARRAY['tenant_id','agent_id','parent_run_id','priority','idempotency_key','request_hash']);
END;
$$;

CREATE FUNCTION agentdock.resolve_workflow_value(value jsonb, parameters jsonb, outputs jsonb)
RETURNS jsonb LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE
    reference text[];
    resolved jsonb;
BEGIN
    CASE jsonb_typeof(value)
        WHEN 'object' THEN
            SELECT COALESCE(jsonb_object_agg(key,agentdock.resolve_workflow_value(item,parameters,outputs)), '{}')
            INTO resolved FROM jsonb_each(value) AS part(key,item);
        WHEN 'array' THEN
            SELECT COALESCE(jsonb_agg(agentdock.resolve_workflow_value(item,parameters,outputs) ORDER BY position), '[]')
            INTO resolved FROM jsonb_array_elements(value) WITH ORDINALITY AS part(item,position);
        WHEN 'string' THEN
            reference := regexp_match(value #>> '{}', '^\$\{inputs\.([a-z][a-z0-9_-]*)\}$');
            IF reference IS NOT NULL THEN
                RETURN COALESCE(parameters -> reference[1], 'null');
            END IF;
            reference := regexp_match(value #>> '{}', '^\$\{tasks\.([a-z][a-z0-9_-]*)\.output\}$');
            IF reference IS NOT NULL THEN
                RETURN COALESCE(outputs -> reference[1], 'null');
            END IF;
            RETURN value;
        ELSE RETURN value;
    END CASE;
    RETURN resolved;
END;
$$;

-- Lease mutations already hold the run row lock. Resolve fixture values at
-- completion, before releasing any outgoing graph edges.
CREATE FUNCTION agentdock.workflow_task_output()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    parameters jsonb;
    outputs jsonb;
BEGIN
    SELECT inputs INTO STRICT parameters FROM agentdock.workflow_runs
    WHERE (tenant_id,id) = (NEW.tenant_id,NEW.run_id);
    SELECT COALESCE(jsonb_object_agg(t.task_key,t.output),'{}') INTO outputs
    FROM agentdock.task_dependencies d JOIN agentdock.tasks t
      ON (t.tenant_id,t.run_id,t.id) = (d.tenant_id,d.run_id,d.prerequisite)
    WHERE (d.tenant_id,d.run_id,d.dependent) = (NEW.tenant_id,NEW.run_id,NEW.id);
    IF NEW.task_definition ? 'condition' AND agentdock.resolve_workflow_value(
        NEW.task_definition->'condition',parameters,outputs) IS DISTINCT FROM 'true'::jsonb THEN
        NEW.skipped := true;
        NEW.output := 'null';
    ELSE
        NEW.resolved_input := agentdock.resolve_workflow_value(
            COALESCE(NEW.task_definition->'input','{}'),parameters,outputs);
        IF NEW.task_definition ? 'output' THEN
            NEW.output := agentdock.resolve_workflow_value(NEW.task_definition->'output',parameters,outputs);
        ELSE
            NEW.output := NEW.resolved_input;
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER workflow_task_output BEFORE UPDATE OF state ON agentdock.tasks
FOR EACH ROW WHEN (OLD.state = 'RUNNING' AND NEW.state = 'SUCCEEDED' AND NEW.task_key IS NOT NULL)
EXECUTE FUNCTION agentdock.workflow_task_output();

CREATE FUNCTION agentdock.advance_workflow_graph()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.state = 'RUNNING' THEN
        UPDATE agentdock.workflow_runs SET state = 'RUNNING'
        WHERE (tenant_id,id) = (NEW.tenant_id,NEW.run_id) AND state = 'QUEUED';
    ELSIF NEW.state = 'SUCCEEDED' THEN
        UPDATE agentdock.tasks t
        SET remaining_dependencies = t.remaining_dependencies - 1,
            state = CASE WHEN t.remaining_dependencies = 1 THEN 'QUEUED' ELSE 'BLOCKED' END,
            updated_at = clock_timestamp(), version = t.version + 1
        FROM agentdock.task_dependencies d
        WHERE (t.tenant_id,t.run_id,t.id) = (d.tenant_id,d.run_id,d.dependent)
          AND (d.tenant_id,d.run_id,d.prerequisite) = (NEW.tenant_id,NEW.run_id,NEW.id)
          AND t.state = 'BLOCKED' AND t.remaining_dependencies > 0;
    ELSIF NEW.state = 'FAILED' THEN
        WITH RECURSIVE descendants(id) AS (
            SELECT dependent FROM agentdock.task_dependencies
            WHERE (tenant_id,run_id,prerequisite) = (NEW.tenant_id,NEW.run_id,NEW.id)
            UNION
            SELECT d.dependent FROM agentdock.task_dependencies d JOIN descendants f ON f.id = d.prerequisite
            WHERE (d.tenant_id,d.run_id) = (NEW.tenant_id,NEW.run_id)
        )
        UPDATE agentdock.tasks t SET state = 'FAILED', version = t.version + 1, updated_at = clock_timestamp()
        FROM descendants f
        WHERE (t.tenant_id,t.run_id,t.id) = (NEW.tenant_id,NEW.run_id,f.id) AND t.state = 'BLOCKED';
    END IF;

    IF NEW.state IN ('SUCCEEDED','FAILED') AND NOT EXISTS (
        SELECT FROM agentdock.tasks t WHERE (t.tenant_id,t.run_id) = (NEW.tenant_id,NEW.run_id)
        AND t.state NOT IN ('SUCCEEDED','FAILED','CANCELED')
    ) THEN
        UPDATE agentdock.workflow_runs r
        SET state = CASE WHEN EXISTS (
            SELECT FROM agentdock.tasks t WHERE (t.tenant_id,t.run_id) = (r.tenant_id,r.id)
              AND t.state IN ('FAILED','CANCELED')
        ) THEN 'FAILED' ELSE 'SUCCEEDED' END
        WHERE (r.tenant_id,r.id) = (NEW.tenant_id,NEW.run_id);
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER workflow_task_progress AFTER UPDATE OF state ON agentdock.tasks
FOR EACH ROW WHEN (NEW.task_key IS NOT NULL AND
    ((OLD.state = 'LEASED' AND NEW.state = 'RUNNING') OR
     (OLD.state = 'RUNNING' AND NEW.state IN ('SUCCEEDED','FAILED'))))
EXECUTE FUNCTION agentdock.advance_workflow_graph();
