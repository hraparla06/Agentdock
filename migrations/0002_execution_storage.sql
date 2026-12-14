CREATE TABLE agentdock.tenants (
    id text PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 128),
    status text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'DISABLED')),
    created_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO agentdock.tenants (id) VALUES ('local');

CREATE TABLE agentdock.agents (
    tenant_id text NOT NULL REFERENCES agentdock.tenants (id),
    id text NOT NULL CHECK (length(id) BETWEEN 1 AND 128),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE agentdock.workflows (
    tenant_id text NOT NULL REFERENCES agentdock.tenants (id),
    id text NOT NULL CHECK (length(id) BETWEEN 1 AND 128),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE agentdock.workflow_versions (
    tenant_id text NOT NULL,
    workflow_id text NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    definition jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, workflow_id, version),
    FOREIGN KEY (tenant_id, workflow_id) REFERENCES agentdock.workflows (tenant_id, id)
);

CREATE TABLE agentdock.workflow_runs (
    tenant_id text NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    workflow_id text NOT NULL,
    workflow_version integer NOT NULL,
    agent_id text,
    parent_run_id uuid,
    state text NOT NULL DEFAULT 'QUEUED'
        CHECK (state IN ('QUEUED', 'RUNNING', 'SUCCEEDED', 'FAILED', 'CANCELED')),
    inputs jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(inputs) = 'object'),
    priority integer NOT NULL DEFAULT 0,
    request_hash text NOT NULL CHECK (request_hash ~ '^[0-9a-f]{64}$'),
    idempotency_key text NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 128),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, workflow_id, idempotency_key),
    FOREIGN KEY (tenant_id, workflow_id, workflow_version)
        REFERENCES agentdock.workflow_versions (tenant_id, workflow_id, version),
    FOREIGN KEY (tenant_id, agent_id) REFERENCES agentdock.agents (tenant_id, id),
    FOREIGN KEY (tenant_id, parent_run_id) REFERENCES agentdock.workflow_runs (tenant_id, id)
);

CREATE INDEX workflow_runs_tenant_history
    ON agentdock.workflow_runs (tenant_id, created_at DESC, id DESC);

CREATE TABLE agentdock.tasks (
    tenant_id text NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    run_id uuid NOT NULL,
    state text NOT NULL DEFAULT 'BLOCKED'
        CHECK (state IN (
            'BLOCKED', 'QUEUED', 'LEASED', 'RUNNING', 'RETRY_WAIT', 'WAITING_APPROVAL',
            'WAITING_TIMER', 'NEEDS_RECONCILIATION', 'CANCEL_REQUESTED',
            'SUCCEEDED', 'FAILED', 'CANCELED'
        )),
    version bigint NOT NULL DEFAULT 0 CHECK (version >= 0),
    priority integer NOT NULL DEFAULT 0,
    available_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES agentdock.workflow_runs (tenant_id, id)
);

CREATE INDEX tasks_by_run ON agentdock.tasks (tenant_id, run_id);
CREATE INDEX tasks_queue ON agentdock.tasks (tenant_id, priority DESC, available_at, id)
    WHERE state = 'QUEUED';

CREATE TABLE agentdock.task_attempts (
    tenant_id text NOT NULL,
    task_id uuid NOT NULL,
    attempt integer NOT NULL CHECK (attempt > 0),
    outcome text CHECK (outcome IN ('SUCCEEDED', 'FAILED', 'CANCELED', 'EXPIRED')),
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    PRIMARY KEY (tenant_id, task_id, attempt),
    FOREIGN KEY (tenant_id, task_id) REFERENCES agentdock.tasks (tenant_id, id),
    CHECK ((outcome IS NULL AND finished_at IS NULL)
        OR (outcome IS NOT NULL AND finished_at >= started_at AND finished_at IS NOT NULL))
);

CREATE TABLE agentdock.execution_events (
    tenant_id text NOT NULL,
    run_id uuid NOT NULL,
    seq bigint NOT NULL CHECK (seq > 0),
    event_type text NOT NULL CHECK (length(event_type) BETWEEN 1 AND 128),
    payload jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(payload) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, run_id, seq),
    FOREIGN KEY (tenant_id, run_id) REFERENCES agentdock.workflow_runs (tenant_id, id)
);
