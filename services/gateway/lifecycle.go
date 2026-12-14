package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

var taskTransitions = map[string][]string{
	"BLOCKED":              {"QUEUED", "FAILED", "CANCELED"},
	"QUEUED":               {"LEASED", "CANCELED"},
	"LEASED":               {"RUNNING", "QUEUED", "CANCELED", "FAILED"},
	"RUNNING":              {"RETRY_WAIT", "WAITING_APPROVAL", "WAITING_TIMER", "NEEDS_RECONCILIATION", "SUCCEEDED", "FAILED", "CANCEL_REQUESTED"},
	"RETRY_WAIT":           {"QUEUED", "FAILED", "CANCELED"},
	"WAITING_APPROVAL":     {"QUEUED", "FAILED", "CANCELED"},
	"WAITING_TIMER":        {"QUEUED", "CANCELED"},
	"NEEDS_RECONCILIATION": {"SUCCEEDED", "QUEUED", "FAILED"},
	"CANCEL_REQUESTED":     {"CANCELED", "NEEDS_RECONCILIATION", "SUCCEEDED"},
}

var errInvalidTransition = errors.New("invalid task transition")
var errVersionConflict = errors.New("task state or version changed")

func validTaskTransition(from, to string) bool {
	return slices.Contains(taskTransitions[from], to)
}

func sqlText(s string) string {
	return fmt.Sprintf("convert_from(decode('%x','hex'),'UTF8')", s)
}

func (db database) transitionTask(ctx context.Context, tenant, id string, version int64, from, to string) error {
	if !validTaskTransition(from, to) {
		return errInvalidTransition
	}
	// Serialize event sequence allocation for this run before reading its events.
	// A scalar result also handles an absent task without psql's no-row gset error.
	sql := fmt.Sprintf(`
BEGIN;
SELECT (SELECT 1
FROM agentdock.workflow_runs AS r
JOIN agentdock.tasks AS t ON (t.tenant_id, t.run_id) = (r.tenant_id, r.id)
WHERE t.tenant_id = %[1]s AND t.id = %[2]s::uuid
FOR UPDATE OF r) AS locked
\gset
WITH changed AS (
    UPDATE agentdock.tasks
    SET state = %[5]s, version = version + 1, updated_at = clock_timestamp()
    WHERE tenant_id = %[1]s AND id = %[2]s::uuid AND version = %[3]d AND state = %[4]s AND worker_id IS NULL
    RETURNING tenant_id, run_id, id, version
), recorded AS (
    INSERT INTO agentdock.execution_events (tenant_id, run_id, seq, event_type, payload)
    SELECT tenant_id, run_id,
        COALESCE((SELECT max(e.seq) FROM agentdock.execution_events e
                  WHERE (e.tenant_id, e.run_id) = (changed.tenant_id, changed.run_id)), 0) + 1,
        'task.transitioned', jsonb_build_object('task_id', id, 'from', %[4]s, 'to', %[5]s, 'version', version)
    FROM changed
    RETURNING seq
)
SELECT count(*) FROM recorded;
COMMIT;
`, sqlText(tenant), sqlText(id), version, sqlText(from), sqlText(to))
	out, err := db.query(ctx, sql)
	if err != nil {
		return err
	}
	if string(out) != "1" {
		return errVersionConflict
	}
	return nil
}
