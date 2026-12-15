package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	pb "github.com/hraparla06/Agentdock/packages/protocol/proto/worker/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (db database) claimWorkerPayload(ctx context.Context, tenant, worker string, duration time.Duration, requiredCapability string) (*pb.ClaimTaskResponse, error) {
	if !requestKey.MatchString(worker) || !validLeaseDuration(duration) || (requiredCapability != "" && !requestKey.MatchString(requiredCapability)) {
		return nil, errWorkerConfig
	}
	out, err := db.query(ctx, fmt.Sprintf("SELECT agentdock.claim_worker_payload(%s,%s,%d,NULLIF(%s,''));",
		sqlText(tenant), sqlText(worker), duration.Milliseconds(), sqlText(requiredCapability)))
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return &pb.ClaimTaskResponse{}, nil
	}
	var grant struct {
		Lease *taskLease
		Task  struct {
			RunID           string          `json:"run_id"`
			TaskKey         string          `json:"task_key"`
			WorkflowID      string          `json:"workflow_id"`
			WorkflowVersion int32           `json:"workflow_version"`
			Definition      json.RawMessage `json:"task_definition"`
			Inputs          json.RawMessage `json:"run_inputs"`
		}
	}
	if err := json.Unmarshal(out, &grant); err != nil {
		return nil, err
	}
	task := grant.Task
	return &pb.ClaimTaskResponse{Lease: leaseMessage(grant.Lease), Task: &pb.ClaimedTask{
		RunId: task.RunID, TaskKey: task.TaskKey, WorkflowId: task.WorkflowID, WorkflowVersion: task.WorkflowVersion,
		TaskDefinitionJson: task.Definition, RunInputsJson: task.Inputs,
	}}, nil
}

func checkpointLease(h *pb.LeaseHandle) (taskLease, error) {
	if h.GetAttempt() < 1 || h.GetAttempt() > math.MaxInt32 {
		return taskLease{}, errStaleLease
	}
	return taskLease{TaskID: h.GetTaskId(), WorkerID: h.GetWorkerId(), Attempt: int32(h.GetAttempt()),
		Fence: h.GetFence(), Version: h.GetVersion()}, nil
}

func (c coordinator) ReadCheckpoint(ctx context.Context, req *pb.ReadCheckpointRequest) (*pb.CheckpointResponse, error) {
	lease, err := checkpointLease(req.GetHandle())
	if err != nil {
		return nil, coordinatorError(err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	saved, err := c.db.latestCheckpoint(ctx, workloadTenant(ctx), lease)
	return checkpointReply(saved, err)
}

func (c coordinator) SaveCheckpoint(ctx context.Context, req *pb.SaveCheckpointRequest) (*pb.CheckpointResponse, error) {
	lease, err := checkpointLease(req.GetHandle())
	if err != nil {
		return nil, coordinatorError(err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	saved, err := c.db.saveCheckpoint(ctx, workloadTenant(ctx), lease, req.GetStep(), req.GetResultJson())
	return checkpointReply(saved, err)
}

func checkpointReply(saved *taskCheckpoint, err error) (*pb.CheckpointResponse, error) {
	switch {
	case errors.Is(err, errInvalidCheckpoint):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, errCheckpointConflict):
		return nil, status.Error(codes.AlreadyExists, err.Error())
	case err != nil:
		return nil, coordinatorError(err)
	case saved == nil:
		return &pb.CheckpointResponse{}, nil
	default:
		return &pb.CheckpointResponse{Checkpoint: &pb.Checkpoint{
			Sequence: int64(saved.Sequence), Step: saved.Step, Attempt: saved.Attempt, ResultJson: saved.Result,
		}}, nil
	}
}
