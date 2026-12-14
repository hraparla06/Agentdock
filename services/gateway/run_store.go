package main

import (
	"context"
	"encoding/json"
	"fmt"
)

func (db database) createWorkflow(ctx context.Context, tenant, id string, version int, graph compiledWorkflow) (bool, error) {
	out, err := db.query(ctx, fmt.Sprintf(`
WITH fresh AS (
    INSERT INTO agentdock.workflows (tenant_id,id)
    SELECT %[1]s, %[2]s WHERE %[3]d = 1
    ON CONFLICT DO NOTHING RETURNING tenant_id,id
), target AS (
    SELECT tenant_id,id FROM fresh
    UNION ALL
    SELECT tenant_id,id FROM agentdock.workflows WHERE tenant_id = %[1]s AND id = %[2]s AND %[3]d > 1
)
INSERT INTO agentdock.workflow_versions (tenant_id,workflow_id,version,definition,definition_hash)
SELECT tenant_id,id,%[3]d,%[4]s::jsonb,%[5]s FROM target
ON CONFLICT DO NOTHING RETURNING 1;
`, sqlText(tenant), sqlText(id), version, sqlText(string(graph.Definition)), sqlText(graph.Hash)))
	return string(out) == "1", err
}

func (db database) submitRun(ctx context.Context, tenant, id, key, hash string, req runRequest) (string, json.RawMessage, error) {
	input, err := json.Marshal(req.Inputs)
	if err != nil {
		return "", nil, err
	}
	out, err := db.query(ctx, fmt.Sprintf("SELECT agentdock.submit_workflow_run(%s,%s,%d,%s::jsonb,%s,%s);",
		sqlText(tenant), sqlText(id), req.Version, sqlText(string(input)), sqlText(key), sqlText(hash)))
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
