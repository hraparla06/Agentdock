CREATE OR REPLACE FUNCTION agentdock.submit_workflow_run(scope text, workflow text, pinned integer,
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
            CASE WHEN n = 0 THEN 'QUEUED' ELSE 'BLOCKED' END,n,
            CASE node->>'type' WHEN 'research' THEN ARRAY['local-research'] ELSE ARRAY['fixture'] END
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
