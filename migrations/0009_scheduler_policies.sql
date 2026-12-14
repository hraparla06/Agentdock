CREATE TABLE agentdock.scheduler_tenants (
    tenant_id text PRIMARY KEY REFERENCES agentdock.tenants(id),
    policy text NOT NULL DEFAULT 'priority' CHECK (policy IN ('fifo','priority','aging','deadline')),
    weight integer NOT NULL DEFAULT 1 CHECK (weight BETWEEN 1 AND 100),
    max_active integer NOT NULL DEFAULT 32 CHECK (max_active BETWEEN 1 AND 10000),
    max_units integer NOT NULL DEFAULT 128 CHECK (max_units BETWEEN 1 AND 100000),
    max_pending integer NOT NULL DEFAULT 10000 CHECK (max_pending BETWEEN 1 AND 1000000),
    virtual_finish numeric NOT NULL DEFAULT 0 CHECK (virtual_finish >= 0),
    deficit integer NOT NULL DEFAULT 0 CHECK (deficit BETWEEN 0 AND 256),
    last_turn bigint NOT NULL DEFAULT 0
);

CREATE TABLE agentdock.scheduler_global (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    max_active integer NOT NULL DEFAULT 128 CHECK (max_active BETWEEN 1 AND 10000),
    max_units integer NOT NULL DEFAULT 512 CHECK (max_units BETWEEN 1 AND 100000),
    open_drr_tenant text REFERENCES agentdock.scheduler_tenants(tenant_id),
    turn bigint NOT NULL DEFAULT 0
);

INSERT INTO agentdock.scheduler_global DEFAULT VALUES;

ALTER TABLE agentdock.workers
    ADD COLUMN pool text NOT NULL DEFAULT 'default' CHECK (length(pool) BETWEEN 1 AND 128),
    ADD COLUMN resource_limit integer NOT NULL DEFAULT 64 CHECK (resource_limit BETWEEN 1 AND 10000);

ALTER TABLE agentdock.tasks
    ADD COLUMN pool text NOT NULL DEFAULT 'default' CHECK (length(pool) BETWEEN 1 AND 128),
    ADD COLUMN resource_units integer NOT NULL DEFAULT 1 CHECK (resource_units BETWEEN 1 AND 256),
    ADD COLUMN deadline_at timestamptz;

CREATE INDEX tasks_pool_ready ON agentdock.tasks (tenant_id,pool,available_at,id)
    WHERE state = 'QUEUED';
