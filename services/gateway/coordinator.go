package main

import (
	"context"
	"errors"
	"math"
	"net"
	"time"

	pb "github.com/hraparla06/Agentdock/packages/protocol/proto/worker/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type coordinator struct {
	pb.UnimplementedWorkerCoordinatorServer
	db database
}

func serveCoordinator(ctx context.Context, db database) error {
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp", "127.0.0.1:9090")
	if err != nil {
		return err
	}
	server := grpc.NewServer(grpc.MaxRecvMsgSize(72<<10), grpc.UnaryInterceptor(workloadInterceptor(db.lookupWorkload)))
	pb.RegisterWorkerCoordinatorServer(server, coordinator{db: db})
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			server.Stop()
		case <-done:
		}
	}()
	if err := server.Serve(listener); !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}
	return nil
}

func coordinatorError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errStaleLease):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, errWorkerConfig):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	default:
		return status.Error(codes.Unavailable, "worker storage unavailable")
	}
}

func leaseMessage(lease *taskLease) *pb.Lease {
	if lease == nil || lease.ExpiresAt == nil {
		return nil
	}
	return &pb.Lease{
		Handle: &pb.LeaseHandle{TaskId: lease.TaskID, WorkerId: lease.WorkerID,
			Attempt: int64(lease.Attempt), Fence: lease.Fence, Version: lease.Version},
		ExpiresAt: timestamppb.New(*lease.ExpiresAt),
	}
}

func leaseDuration(ms int64) (time.Duration, error) {
	if ms < 100 || ms > 300000 {
		return 0, status.Error(codes.InvalidArgument, "lease duration must be between 100 and 300000 ms")
	}
	return time.Duration(ms) * time.Millisecond, nil
}

func (c coordinator) RegisterWorker(ctx context.Context, req *pb.RegisterWorkerRequest) (*pb.RegisterWorkerResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err := c.db.registerWorker(ctx, workloadTenant(ctx), req.GetWorkerId(), int(req.GetCapacity()), req.GetCapabilities())
	if err != nil {
		return nil, coordinatorError(err)
	}
	return &pb.RegisterWorkerResponse{WorkerId: req.GetWorkerId()}, nil
}

func (c coordinator) ClaimTask(ctx context.Context, req *pb.ClaimTaskRequest) (*pb.ClaimTaskResponse, error) {
	duration, err := leaseDuration(req.GetLeaseDurationMs())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	reply, err := c.db.claimWorkerPayload(ctx, workloadTenant(ctx), req.GetWorkerId(), duration, req.GetRequiredCapability())
	return reply, coordinatorError(err)
}

func (c coordinator) mutate(ctx context.Context, h *pb.LeaseHandle, action string, duration time.Duration) (*taskLease, error) {
	if h.GetAttempt() < 1 || h.GetAttempt() > math.MaxInt32 {
		return nil, coordinatorError(errStaleLease)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	lease, err := c.db.mutateLease(ctx, workloadTenant(ctx), taskLease{TaskID: h.GetTaskId(), WorkerID: h.GetWorkerId(),
		Attempt: int32(h.GetAttempt()), Fence: h.GetFence(), Version: h.GetVersion()}, action, duration)
	return lease, coordinatorError(err)
}

func (c coordinator) RenewLease(ctx context.Context, req *pb.RenewLeaseRequest) (*pb.RenewLeaseResponse, error) {
	duration, err := leaseDuration(req.GetLeaseDurationMs())
	if err != nil {
		return nil, err
	}
	lease, err := c.mutate(ctx, req.GetHandle(), "renew", duration)
	if err != nil {
		return nil, err
	}
	message := leaseMessage(lease)
	if message == nil {
		return nil, coordinatorError(errStaleLease)
	}
	return &pb.RenewLeaseResponse{Lease: message}, nil
}

func (c coordinator) StartTask(ctx context.Context, req *pb.StartTaskRequest) (*pb.StartTaskResponse, error) {
	lease, err := c.mutate(ctx, req.GetHandle(), "start", 0)
	if err != nil {
		return nil, err
	}
	message := leaseMessage(lease)
	if message == nil {
		return nil, coordinatorError(errStaleLease)
	}
	return &pb.StartTaskResponse{Lease: message}, nil
}

func (c coordinator) CompleteTask(ctx context.Context, req *pb.CompleteTaskRequest) (*pb.CompleteTaskResponse, error) {
	var action string
	var wait time.Duration
	switch req.GetOutcome() {
	case pb.CompletionOutcome_COMPLETION_OUTCOME_SUCCEEDED:
		action = "complete"
	case pb.CompletionOutcome_COMPLETION_OUTCOME_FAILED:
		action = "fail"
	case pb.CompletionOutcome_COMPLETION_OUTCOME_RETRYABLE:
		action = "retry"
	case pb.CompletionOutcome_COMPLETION_OUTCOME_WAIT_TIMER:
		ms := req.GetWaitDurationMs()
		if ms < 100 || ms > 86400000 {
			return nil, status.Error(codes.InvalidArgument, "wait duration must be between 100 and 86400000 ms")
		}
		wait = time.Duration(ms) * time.Millisecond
		action = "timer"
	default:
		return nil, status.Error(codes.InvalidArgument, "completion outcome is required")
	}
	lease, err := c.mutate(ctx, req.GetHandle(), action, wait)
	if err != nil {
		return nil, err
	}
	return &pb.CompleteTaskResponse{Version: lease.Version, State: lease.State}, nil
}

func (c coordinator) ReapExpired(ctx context.Context, req *pb.ReapExpiredRequest) (*pb.ReapExpiredResponse, error) {
	limit := req.GetLimit()
	if limit < 1 || limit > 64 {
		return nil, status.Error(codes.InvalidArgument, "reap limit must be between 1 and 64")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var count int32
	for count < limit {
		reaped, err := c.db.reapTask(ctx, workloadTenant(ctx))
		if err != nil {
			return nil, coordinatorError(err)
		}
		if !reaped {
			break
		}
		count++
	}
	return &pb.ReapExpiredResponse{Reaped: count}, nil
}
