package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

var errCheckpointConflict = errors.New("checkpoint step already committed with a different result")
var errInvalidCheckpoint = errors.New("invalid checkpoint step or result")

type taskCheckpoint struct {
	Sequence int             `json:"sequence"`
	Step     string          `json:"step"`
	Attempt  int32           `json:"attempt"`
	Result   json.RawMessage `json:"result"`
}

func (db database) saveCheckpoint(ctx context.Context, tenant string, lease taskLease, step string, result json.RawMessage) (*taskCheckpoint, error) {
	if !requestKey.MatchString(step) || len(result) > 64<<10 || !json.Valid(result) {
		return nil, errInvalidCheckpoint
	}
	return db.readCheckpoint(ctx, tenant, lease, step, result)
}

func (db database) latestCheckpoint(ctx context.Context, tenant string, lease taskLease) (*taskCheckpoint, error) {
	return db.readCheckpoint(ctx, tenant, lease, "", json.RawMessage("null"))
}

func checkpointSQL(tenant string, lease taskLease, step string, result json.RawMessage) string {
	return fmt.Sprintf("SELECT agentdock.task_checkpoint(%s,%s::uuid,%s,%d,%d,%d,NULLIF(%s,''),%s::jsonb);",
		sqlText(tenant), sqlText(lease.TaskID), sqlText(lease.WorkerID), lease.Attempt,
		lease.Fence, lease.Version, sqlText(step), sqlText(string(result)))
}

func (db database) readCheckpoint(ctx context.Context, tenant string, lease taskLease, step string, result json.RawMessage) (*taskCheckpoint, error) {
	if !runID.MatchString(lease.TaskID) || !requestKey.MatchString(lease.WorkerID) ||
		lease.Attempt < 1 || lease.Fence < 1 || lease.Version < 1 {
		return nil, errStaleLease
	}
	out, err := db.query(ctx, checkpointSQL(tenant, lease, step, result))
	if err != nil {
		return nil, err
	}
	var response struct {
		Status     string          `json:"status"`
		Checkpoint *taskCheckpoint `json:"checkpoint"`
	}
	if err := json.Unmarshal(out, &response); err != nil {
		return nil, err
	}
	switch response.Status {
	case "ok":
		if response.Checkpoint != nil {
			return response.Checkpoint, nil
		}
	case "empty":
		return nil, nil
	case "conflict":
		return nil, errCheckpointConflict
	case "stale":
		return nil, errStaleLease
	}
	return nil, errors.New("unexpected checkpoint response")
}
