CREATE TABLE agentdock.workflow_triggers (
    tenant_id text NOT NULL,
    id text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('webhook','conditional')),
    workflow_id text NOT NULL,
    workflow_version integer NOT NULL,
    debounce_ms integer NOT NULL CHECK (debounce_ms BETWEEN 0 AND 86400000),
    cooldown_ms integer NOT NULL CHECK (cooldown_ms BETWEEN 0 AND 86400000),
    true_since timestamptz,
    last_fired_at timestamptz,
    fired_for_edge boolean NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id,id,kind),
    FOREIGN KEY (tenant_id,workflow_id,workflow_version)
        REFERENCES agentdock.workflow_versions (tenant_id,workflow_id,version)
);

CREATE TABLE agentdock.trigger_observations (
    tenant_id text NOT NULL,
    trigger_id text NOT NULL,
    kind text NOT NULL,
    observation_id text NOT NULL,
    input_hash text NOT NULL,
    observed_at timestamptz NOT NULL,
    signal boolean,
    outcome jsonb NOT NULL,
    PRIMARY KEY (tenant_id,trigger_id,kind,observation_id),
    FOREIGN KEY (tenant_id,trigger_id,kind) REFERENCES agentdock.workflow_triggers (tenant_id,id,kind)
);

CREATE FUNCTION agentdock.observe_trigger(scope text, target text, trigger_kind text, delivery text,
    signal_value boolean, parameters jsonb, tick timestamptz)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    spec agentdock.workflow_triggers%ROWTYPE;
    previous agentdock.trigger_observations%ROWTYPE;
    result jsonb := '{"status":"waiting"}';
    digest text;
BEGIN
    SELECT * INTO spec FROM agentdock.workflow_triggers
    WHERE (tenant_id,id,kind) = (scope,target,trigger_kind) FOR UPDATE;
    IF NOT FOUND THEN RETURN '{"status":"missing"}'; END IF;

    digest := encode(sha256(convert_to(jsonb_build_array(signal_value,parameters)::text,'UTF8')),'hex');
    SELECT * INTO previous FROM agentdock.trigger_observations
    WHERE (tenant_id,trigger_id,kind,observation_id) = (scope,target,trigger_kind,delivery);
    IF FOUND THEN
        IF previous.input_hash <> digest THEN RETURN '{"status":"conflict"}'; END IF;
        RETURN previous.outcome;
    END IF;

    IF trigger_kind = 'conditional' THEN
        IF signal_value IS FALSE THEN
            spec.true_since := NULL;
            spec.fired_for_edge := false;
        ELSE
            spec.true_since := COALESCE(spec.true_since,tick);
        END IF;
    END IF;

    IF trigger_kind = 'webhook' OR (signal_value IS TRUE AND NOT spec.fired_for_edge
        AND tick >= spec.true_since + spec.debounce_ms * interval '1 millisecond'
        AND (spec.last_fired_at IS NULL OR tick >= spec.last_fired_at + spec.cooldown_ms * interval '1 millisecond'))
    THEN
        result := agentdock.submit_trigger_run(scope,spec.workflow_id,spec.workflow_version,parameters,
            trigger_kind || ':' || target || ':' || delivery);
        IF trigger_kind = 'conditional' AND result->>'status' = 'ok' THEN
            spec.last_fired_at := tick;
            spec.fired_for_edge := true;
        END IF;
    END IF;

    UPDATE agentdock.workflow_triggers SET true_since = spec.true_since, last_fired_at = spec.last_fired_at,
        fired_for_edge = spec.fired_for_edge WHERE (tenant_id,id,kind) = (scope,target,trigger_kind);
    INSERT INTO agentdock.trigger_observations
        (tenant_id,trigger_id,kind,observation_id,input_hash,observed_at,signal,outcome)
    VALUES (scope,target,trigger_kind,delivery,digest,tick,signal_value,result);
    RETURN result;
END;
$$;
