CREATE TABLE agentdock.transport_events (
    position bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id text NOT NULL UNIQUE,
    payload bytea NOT NULL CHECK (octet_length(payload) BETWEEN 1 AND 262144)
);

CREATE TABLE agentdock.transport_cursors (
    consumer text PRIMARY KEY,
    position bigint NOT NULL CHECK (position > 0)
);

CREATE FUNCTION agentdock.publish_transport_event(identity text, message bytea)
RETURNS boolean LANGUAGE plpgsql AS $$
BEGIN
    -- Serialize append transactions so a cursor cannot pass a late commit.
    PERFORM pg_advisory_xact_lock(60190072);
    INSERT INTO agentdock.transport_events (event_id,payload) VALUES (identity,message)
    ON CONFLICT (event_id) DO NOTHING;
    IF FOUND THEN RETURN true; END IF;
    RETURN EXISTS (SELECT FROM agentdock.transport_events WHERE event_id = identity AND payload = message);
END;
$$;

CREATE TABLE agentdock.kafka_transport_cursors (
    consumer text PRIMARY KEY,
    next_offset bigint NOT NULL CHECK (next_offset >= 0)
);
