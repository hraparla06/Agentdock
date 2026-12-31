CREATE OR REPLACE FUNCTION agentdock.workflow_task_output()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    result jsonb;
    checkpoint_step text := 'fixture.evaluate.v1';
BEGIN
    IF NEW.task_definition->>'type' = 'research' THEN
        checkpoint_step := 'research.extractive.v1';
    END IF;

    SELECT c.result INTO result FROM agentdock.task_checkpoints c
    WHERE (c.tenant_id,c.task_id,c.step) = (NEW.tenant_id,NEW.id,checkpoint_step);
    IF NOT FOUND THEN
        IF checkpoint_step = 'research.extractive.v1' THEN
            RAISE EXCEPTION 'research task requires a saved checkpoint before completion';
        END IF;
        result := agentdock.evaluate_fixture(NEW.tenant_id,NEW.id);
    END IF;
    NEW.skipped := (result->>'skipped')::boolean;
    NEW.output := result->'output';
    NEW.resolved_input := NULLIF(result->'input','null');
    RETURN NEW;
END;
$$;
