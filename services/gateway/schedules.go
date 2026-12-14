package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"
)

type scheduleSpec struct {
	WorkflowID      string         `json:"workflow_id"`
	WorkflowVersion int            `json:"workflow_version"`
	Cron            string         `json:"cron"`
	Timezone        string         `json:"timezone"`
	Misfire         string         `json:"misfire"`
	Overlap         string         `json:"overlap"`
	Inputs          map[string]any `json:"inputs"`
	Revision        int64          `json:"revision"`
}

func (db database) putSchedule(ctx context.Context, tenant, id string, spec scheduleSpec, next time.Time) (bool, error) {
	input, err := json.Marshal(spec.Inputs)
	if err != nil {
		return false, err
	}
	const query = `
WITH valid AS (
    SELECT tenant_id,workflow_id,version FROM agentdock.workflow_versions
    WHERE (tenant_id,workflow_id,version) = (%[1]s,%[3]s,%[4]d)
), changed AS (
    UPDATE agentdock.schedules s
    SET workflow_id = v.workflow_id, workflow_version = v.version, cron = %[5]s,
        timezone = %[6]s, inputs = %[7]s::jsonb, misfire = %[8]s, overlap = %[9]s,
        next_at = %[10]s::timestamptz, revision = s.revision + 1
    FROM valid v WHERE (s.tenant_id,s.id,s.revision) = (v.tenant_id,%[2]s,%[11]d) AND %[11]d > 0
    RETURNING 1
), added AS (
    INSERT INTO agentdock.schedules (tenant_id,id,workflow_id,workflow_version,cron,timezone,inputs,misfire,overlap,next_at)
    SELECT tenant_id,%[2]s,workflow_id,version,%[5]s,%[6]s,%[7]s::jsonb,%[8]s,%[9]s,%[10]s::timestamptz
    FROM valid WHERE %[11]d = 0 ON CONFLICT DO NOTHING RETURNING 1
)
SELECT 1 FROM changed UNION ALL SELECT 1 FROM added;
`
	out, err := db.query(ctx, fmt.Sprintf(query, sqlText(tenant), sqlText(id), sqlText(spec.WorkflowID),
		spec.WorkflowVersion, sqlText(spec.Cron), sqlText(spec.Timezone), sqlText(string(input)),
		sqlText(spec.Misfire), sqlText(spec.Overlap), sqlTime(next), spec.Revision))
	return string(out) == "1", err
}

func sqlTime(value time.Time) string {
	return sqlText(value.UTC().Format(time.RFC3339Nano))
}

func (db database) tickSchedules(ctx context.Context, tenant string, now time.Time) error {
	out, err := db.query(ctx, fmt.Sprintf(`
SELECT COALESCE(jsonb_agg(to_jsonb(due) ORDER BY next_at,id),'[]')
FROM (SELECT id,revision,cron,timezone,misfire,next_at FROM agentdock.schedules
      WHERE tenant_id = %s AND next_at <= %s::timestamptz ORDER BY next_at,id LIMIT 32) due;
`, sqlText(tenant), sqlTime(now)))
	if err != nil {
		return err
	}
	var due []struct {
		ID, Cron, Timezone, Misfire string
		Revision                    int64
		Next                        time.Time `json:"next_at"`
	}
	if err := json.Unmarshal(out, &due); err != nil {
		return err
	}
	var tickErr error
	for _, item := range due {
		pattern, err := parseCron(item.Cron, item.Timezone)
		if err != nil {
			tickErr = errors.Join(tickErr, fmt.Errorf("schedule %s: %w", item.ID, err))
			continue
		}
		after := item.Next
		if item.Misfire == "skip" && now.Sub(item.Next) >= time.Minute {
			after = now
		}
		following, err := pattern.next(after)
		if err != nil {
			tickErr = errors.Join(tickErr, fmt.Errorf("schedule %s: %w", item.ID, err))
			continue
		}
		_, err = db.query(ctx, fmt.Sprintf("SELECT agentdock.fire_schedule(%s,%s,%d,%s::timestamptz,%s::timestamptz,%s::timestamptz);",
			sqlText(tenant), sqlText(item.ID), item.Revision, sqlTime(item.Next), sqlTime(following), sqlTime(now)))
		if err != nil {
			tickErr = errors.Join(tickErr, fmt.Errorf("schedule %s: %w", item.ID, err))
			continue
		}
	}
	return tickErr
}

func runScheduleLoop(ctx context.Context, db database) {
	interval := time.NewTicker(5 * time.Second)
	defer interval.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-interval.C:
			runCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			if err := db.tickSchedules(runCtx, localTenant, now); err != nil && ctx.Err() == nil {
				log.Printf("schedule tick: %v", err)
			}
			cancel()
		}
	}
}

func registerScheduleRoutes(mux *http.ServeMux, db database) {
	mux.HandleFunc("PUT /v1/schedules/{id}", localRoute(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleSpec
		id := r.PathValue("id")
		if !workflowID.MatchString(id) || !readRequest(w, r, &req) || !workflowID.MatchString(req.WorkflowID) ||
			req.WorkflowVersion < 1 || req.WorkflowVersion > 2147483647 || req.Inputs == nil || req.Revision < 0 ||
			(req.Misfire != "skip" && req.Misfire != "catch_up") || (req.Overlap != "skip" && req.Overlap != "allow") {
			runError(w, 400, "INVALID_SCHEDULE")
			return
		}
		pattern, err := parseCron(req.Cron, req.Timezone)
		if err != nil {
			runError(w, 400, "INVALID_CRON")
			return
		}
		next, err := pattern.next(time.Now())
		if err != nil {
			runError(w, 400, "INVALID_CRON")
			return
		}
		ok, err := db.putSchedule(r.Context(), localTenant, id, req, next)
		switch {
		case err != nil:
			runError(w, 503, "STORAGE_UNAVAILABLE")
		case !ok:
			runError(w, 409, "SCHEDULE_VERSION_CONFLICT")
		default:
			writeJSON(w, 200, []byte(fmt.Sprintf(`{"revision":%d,"next_at":%q}`, req.Revision+1, next.UTC().Format(time.RFC3339))))
		}
	}))
}
