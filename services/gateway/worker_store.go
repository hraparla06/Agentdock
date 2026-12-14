package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var errStaleLease = errors.New("lease is stale, expired, or invalid for operation")
var errWorkerConfig = errors.New("invalid worker configuration")

type taskLease struct {
	TaskID    string     `json:"task_id"`
	WorkerID  string     `json:"worker_id"`
	Attempt   int32      `json:"attempt"`
	Fence     int64      `json:"fence"`
	Version   int64      `json:"version"`
	ExpiresAt *time.Time `json:"expires_at"`
	State     string     `json:"state"`
}

func (db database) registerWorker(ctx context.Context, tenant, id string, capacity int, capabilities []string) error {
	if !requestKey.MatchString(id) || capacity < 1 || capacity > 64 || len(capabilities) > 32 {
		return errWorkerConfig
	}
	for _, capability := range capabilities {
		if !requestKey.MatchString(capability) {
			return errWorkerConfig
		}
	}
	if capabilities == nil {
		capabilities = []string{}
	}
	encoded, err := json.Marshal(capabilities)
	if err != nil {
		return err
	}
	_, err = db.query(ctx, fmt.Sprintf(`
INSERT INTO agentdock.workers (tenant_id,id,capacity,capabilities)
VALUES (%s,%s,%d,ARRAY(SELECT jsonb_array_elements_text(%s::jsonb)))
ON CONFLICT (tenant_id,id) DO UPDATE
SET capacity = excluded.capacity, capabilities = excluded.capabilities, last_seen_at = clock_timestamp();
`, sqlText(tenant), sqlText(id), capacity, sqlText(string(encoded))))
	return err
}

func validLeaseDuration(duration time.Duration) bool {
	return duration >= 100*time.Millisecond && duration <= 5*time.Minute
}

func (db database) claimTask(ctx context.Context, tenant, worker string, duration time.Duration) (*taskLease, error) {
	return db.claimEligible(ctx, tenant, worker, duration, "")
}

func (db database) claimEligible(ctx context.Context, tenant, worker string, duration time.Duration, capability string) (*taskLease, error) {
	if !requestKey.MatchString(worker) || !validLeaseDuration(duration) {
		return nil, errWorkerConfig
	}
	return db.queryLease(ctx, fmt.Sprintf("SELECT agentdock.claim_task(%s,%s,%d,NULLIF(%s,''));",
		sqlText(tenant), sqlText(worker), duration.Milliseconds(), sqlText(capability)))
}

func (db database) mutateLease(ctx context.Context, tenant string, lease taskLease, action string, duration time.Duration) (*taskLease, error) {
	if !runID.MatchString(lease.TaskID) || !requestKey.MatchString(lease.WorkerID) ||
		lease.Attempt < 1 || lease.Fence < 1 || lease.Version < 1 || (action == "renew" && !validLeaseDuration(duration)) {
		return nil, errStaleLease
	}
	next, err := db.queryLease(ctx, fmt.Sprintf("SELECT agentdock.mutate_lease(%s,%s::uuid,%s,%d,%d,%d,%s,%d);",
		sqlText(tenant), sqlText(lease.TaskID), sqlText(lease.WorkerID), lease.Attempt,
		lease.Fence, lease.Version, sqlText(action), duration.Milliseconds()))
	if err == nil && next == nil {
		err = errStaleLease
	}
	return next, err
}

func (db database) queryLease(ctx context.Context, sql string) (*taskLease, error) {
	out, err := db.query(ctx, sql)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	var lease taskLease
	if err := json.Unmarshal(out, &lease); err != nil {
		return nil, err
	}
	return &lease, nil
}

func (db database) reapTask(ctx context.Context, tenant string) (bool, error) {
	out, err := db.query(ctx, fmt.Sprintf("SELECT agentdock.reap_task(%s);", sqlText(tenant)))
	return string(out) == "t", err
}
