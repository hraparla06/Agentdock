CREATE FUNCTION agentdock.claim_worker_payload(scope text, claimant text, duration_ms integer,
    required_capability text)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    lease jsonb;
    payload jsonb;
BEGIN
    lease := agentdock.claim_task(scope,claimant,duration_ms,required_capability);
    IF lease IS NULL THEN RETURN NULL; END IF;

    SELECT jsonb_build_object('run_id',r.id,'task_key',t.task_key,
        'workflow_id',r.workflow_id,'workflow_version',r.workflow_version,
        'task_definition',t.task_definition,'run_inputs',r.inputs)
    INTO STRICT payload
    FROM agentdock.tasks t JOIN agentdock.workflow_runs r
      ON (r.tenant_id,r.id) = (t.tenant_id,t.run_id)
    WHERE t.tenant_id = scope AND t.id = (lease->>'task_id')::uuid;
    RETURN jsonb_build_object('lease',lease,'task',payload);
END;
$$;
