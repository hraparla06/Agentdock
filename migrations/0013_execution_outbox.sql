CREATE TABLE agentdock.execution_outbox (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id text NOT NULL,
    run_id uuid NOT NULL,
    seq bigint NOT NULL,
    available_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    lease_token uuid,
    lease_until timestamptz,
    published_at timestamptz,
    dead_at timestamptz,
    CHECK ((lease_token IS NULL) = (lease_until IS NULL)),
    CHECK (published_at IS NULL OR dead_at IS NULL),
    UNIQUE (tenant_id,run_id,seq),
    FOREIGN KEY (tenant_id,run_id,seq) REFERENCES agentdock.execution_events (tenant_id,run_id,seq)
);

CREATE INDEX execution_outbox_ready ON agentdock.execution_outbox (available_at,id)
    WHERE published_at IS NULL AND dead_at IS NULL;

CREATE FUNCTION agentdock.enqueue_execution_event()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO agentdock.execution_outbox (tenant_id,run_id,seq)
    VALUES (NEW.tenant_id,NEW.run_id,NEW.seq);
    RETURN NULL;
END;
$$;

CREATE TRIGGER execution_event_outbox AFTER INSERT ON agentdock.execution_events
FOR EACH ROW EXECUTE FUNCTION agentdock.enqueue_execution_event();

CREATE FUNCTION agentdock.claim_execution_event()
RETURNS jsonb LANGUAGE sql AS $$
    WITH candidate AS (
        SELECT id FROM agentdock.execution_outbox
        WHERE published_at IS NULL AND dead_at IS NULL AND available_at <= clock_timestamp()
          AND (lease_until IS NULL OR lease_until <= clock_timestamp())
        ORDER BY available_at,id
        LIMIT 1 FOR UPDATE SKIP LOCKED
    ), leased AS (
        UPDATE agentdock.execution_outbox o
        SET lease_token = gen_random_uuid(), lease_until = clock_timestamp() + interval '15 seconds',
            attempts = LEAST(o.attempts::bigint + 1,2147483647)::integer
        FROM candidate c WHERE o.id = c.id
        RETURNING o.*
    )
    SELECT jsonb_build_object('id',o.id,'token',o.lease_token,'attempts',o.attempts,
        'envelope',jsonb_build_object('schema_version',1,'event_id',o.id,'tenant_id',o.tenant_id,
            'run_id',o.run_id,'sequence',o.seq,'event_type',e.event_type,
            'occurred_at',e.created_at,'payload',e.payload))
    FROM leased o JOIN agentdock.execution_events e USING (tenant_id,run_id,seq);
$$;

CREATE FUNCTION agentdock.settle_execution_event(target uuid, token uuid, disposition text, delay_ms integer)
RETURNS boolean LANGUAGE sql AS $$
    WITH settled AS (
        UPDATE agentdock.execution_outbox
        SET lease_token = NULL, lease_until = NULL,
            available_at = CASE WHEN disposition = 'retry'
                THEN clock_timestamp() + delay_ms * interval '1 millisecond' ELSE available_at END,
            published_at = CASE WHEN disposition = 'published' THEN clock_timestamp() END,
            dead_at = CASE WHEN disposition = 'poison' THEN clock_timestamp() END
        WHERE id = target AND lease_token = token AND lease_until > clock_timestamp()
            AND disposition IN ('retry','published','poison') AND delay_ms BETWEEN 0 AND 60000
        RETURNING id
    ) SELECT EXISTS (SELECT FROM settled);
$$;

CREATE TABLE agentdock.execution_event_inbox (
    consumer text NOT NULL,
    event_id uuid NOT NULL,
    tenant_id text NOT NULL,
    run_id uuid NOT NULL,
    seq bigint NOT NULL CHECK (seq > 0),
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (consumer,event_id)
);

CREATE TABLE agentdock.execution_event_watermarks (
    consumer text NOT NULL,
    tenant_id text NOT NULL,
    run_id uuid NOT NULL,
    seq bigint NOT NULL CHECK (seq > 0),
    PRIMARY KEY (consumer,tenant_id,run_id)
);

CREATE FUNCTION agentdock.receive_execution_event(reader text, event uuid, scope text, run uuid, sequence_no bigint)
RETURNS boolean LANGUAGE sql AS $$
    WITH first_seen AS (
        INSERT INTO agentdock.execution_event_inbox (consumer,event_id,tenant_id,run_id,seq)
        VALUES (reader,event,scope,run,sequence_no)
        ON CONFLICT (consumer,event_id) DO NOTHING
        RETURNING consumer,tenant_id,run_id,seq
    ), advanced AS (
        INSERT INTO agentdock.execution_event_watermarks AS w (consumer,tenant_id,run_id,seq)
        SELECT consumer,tenant_id,run_id,seq FROM first_seen
        ON CONFLICT (consumer,tenant_id,run_id) DO UPDATE SET seq = excluded.seq
        WHERE excluded.seq > w.seq
        RETURNING seq
    ) SELECT EXISTS (SELECT FROM advanced);
$$;

CREATE TABLE agentdock.execution_event_rejections (
    consumer text NOT NULL,
    digest text NOT NULL,
    rejected_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (consumer,digest)
);
