CREATE TABLE agentdock.workload_identities (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    tenant_id text NOT NULL REFERENCES agentdock.tenants (id),
    worker_id text NOT NULL CHECK (worker_id ~ '^[A-Za-z0-9._~-]{1,128}$'),
    capabilities text[] NOT NULL DEFAULT '{}',
    can_reap boolean NOT NULL DEFAULT false,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    UNIQUE (tenant_id, worker_id),
    CHECK (cardinality(capabilities) <= 32 AND array_position(capabilities, NULL) IS NULL)
);
