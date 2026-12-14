package main

import (
	"context"
	"encoding/json"
	"fmt"
)

func (db database) createWorkflow(ctx context.Context, tenant, id string, definition json.RawMessage) (bool, error) {
	out, err := db.query(ctx, fmt.Sprintf(`
WITH fresh AS (
    INSERT INTO agentdock.workflows (tenant_id, id) VALUES (%s, %s)
    ON CONFLICT DO NOTHING RETURNING tenant_id, id
)
INSERT INTO agentdock.workflow_versions (tenant_id, workflow_id, version, definition)
SELECT tenant_id, id, 1, %s::jsonb FROM fresh
RETURNING 1;
`, sqlText(tenant), sqlText(id), sqlText(string(definition))))
	return string(out) == "1", err
}

func (db database) submitRun(ctx context.Context, tenant, id, key, hash string, req runRequest) (string, json.RawMessage, error) {
	input, err := json.Marshal(req.Inputs)
	if err != nil {
		return "", nil, err
	}
	out, err := db.query(ctx, fmt.Sprintf(`
WITH source AS MATERIALIZED (
    SELECT tenant_id, workflow_id, version FROM agentdock.workflow_versions
    WHERE tenant_id = %[1]s AND workflow_id = %[2]s AND version = %[3]d
), saved AS (
    INSERT INTO agentdock.workflow_runs AS r
        (tenant_id, workflow_id, workflow_version, inputs, idempotency_key, request_hash)
    SELECT tenant_id, workflow_id, version, %[4]s::jsonb, %[5]s, %[6]s FROM source
    ON CONFLICT (tenant_id, workflow_id, idempotency_key)
    DO UPDATE SET request_hash = r.request_hash
    WHERE r.request_hash = excluded.request_hash
    RETURNING id, workflow_id, workflow_version, state, inputs, created_at
)
SELECT CASE WHEN EXISTS (SELECT FROM saved)
    THEN jsonb_build_object('status', 'ok', 'run', (SELECT to_jsonb(saved) FROM saved))
    WHEN EXISTS (SELECT FROM source) OR EXISTS (
        SELECT FROM agentdock.workflow_runs
        WHERE tenant_id = %[1]s AND workflow_id = %[2]s AND idempotency_key = %[5]s
    ) THEN '{"status":"conflict"}'::jsonb
    ELSE '{"status":"missing"}'::jsonb END;
`, sqlText(tenant), sqlText(id), req.Version, sqlText(string(input)), sqlText(key), sqlText(hash)))
	if err != nil {
		return "", nil, err
	}
	var result struct {
		Status string          `json:"status"`
		Run    json.RawMessage `json:"run"`
	}
	err = json.Unmarshal(out, &result)
	return result.Status, result.Run, err
}

func (db database) getRun(ctx context.Context, tenant, id string) (json.RawMessage, error) {
	return db.query(ctx, fmt.Sprintf(`
SELECT to_jsonb(r) FROM (
    SELECT id, workflow_id, workflow_version, state, inputs, created_at
    FROM agentdock.workflow_runs WHERE tenant_id = %s AND id = %s::uuid
) r;
`, sqlText(tenant), sqlText(id)))
}
