package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	pb "github.com/hraparla06/Agentdock/packages/protocol/proto/worker/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (c coordinator) ClaimToolOperation(ctx context.Context, req *pb.ClaimToolOperationRequest) (*pb.ToolOperationResponse, error) {
	return c.toolOperation(ctx, req, "claim", []byte("null"))
}

func (c coordinator) FinishToolOperation(ctx context.Context, req *pb.FinishToolOperationRequest) (*pb.ToolOperationResponse, error) {
	return c.toolOperation(ctx, req.GetOperation(), "finish", req.GetResultJson())
}

func (c coordinator) toolOperation(ctx context.Context, req *pb.ClaimToolOperationRequest, action string, result []byte) (*pb.ToolOperationResponse, error) {
	lease, err := checkpointLease(req.GetHandle())
	if err != nil || !runID.MatchString(lease.TaskID) || !requestKey.MatchString(lease.WorkerID) || lease.Fence < 1 || lease.Version < 1 {
		return nil, coordinatorError(errStaleLease)
	}
	args := req.GetArgumentsJson()
	if req.GetTool() != "fixture-counter" || !requestKey.MatchString(req.GetStep()) ||
		len(args) > 64<<10 || !json.Valid(args) || len(result) > 64<<10 || !json.Valid(result) {
		return nil, status.Error(codes.InvalidArgument, "invalid fixture operation")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := c.db.query(ctx, fmt.Sprintf(
		"SELECT agentdock.task_tool_operation(%s,%s::uuid,%s,%d,%d,%d,%s,%s,%s,%s::jsonb,%s::jsonb);",
		sqlText(workloadTenant(ctx)), sqlText(lease.TaskID), sqlText(lease.WorkerID), lease.Attempt, lease.Fence, lease.Version,
		sqlText(action), sqlText(req.GetStep()), sqlText(req.GetTool()), sqlText(string(args)), sqlText(string(result))))
	if err != nil {
		return nil, coordinatorError(err)
	}
	var saved struct {
		Status       string
		OperationID  string          `json:"operation_id"`
		ArgumentHash string          `json:"argument_hash"`
		Result       json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(out, &saved); err != nil {
		return nil, coordinatorError(err)
	}
	reply := &pb.ToolOperationResponse{OperationId: saved.OperationID, ArgumentHash: saved.ArgumentHash}
	switch saved.Status {
	case "execute":
		reply.Disposition = pb.ToolOperationDisposition_TOOL_OPERATION_DISPOSITION_EXECUTE
	case "reconcile":
		reply.Disposition = pb.ToolOperationDisposition_TOOL_OPERATION_DISPOSITION_RECONCILE
	case "complete":
		reply.Disposition = pb.ToolOperationDisposition_TOOL_OPERATION_DISPOSITION_COMPLETE
		reply.ResultJson = saved.Result
	case "invalid":
		return nil, status.Error(codes.InvalidArgument, "invalid fixture operation")
	case "stale":
		return nil, coordinatorError(errStaleLease)
	case "forbidden":
		return nil, status.Error(codes.PermissionDenied, "tool fixture capability is required")
	case "conflict":
		return nil, status.Error(codes.AlreadyExists, "tool operation conflicts with saved intent or result")
	case "missing":
		return nil, status.Error(codes.FailedPrecondition, "tool operation must be claimed first")
	default:
		return nil, status.Error(codes.Internal, "unexpected tool operation response")
	}
	return reply, nil
}
