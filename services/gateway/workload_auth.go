package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	pb "github.com/hraparla06/Agentdock/packages/protocol/proto/worker/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type workloadIdentity struct {
	Tenant       string
	Worker       string
	Capabilities []string
	CanReap      bool
}

type workloadKey struct{}

func workloadTenant(ctx context.Context) string {
	identity, _ := ctx.Value(workloadKey{}).(workloadIdentity)
	return identity.Tenant
}

var workloadTokenPattern = regexp.MustCompile("^[0-9a-f]{64}$")

func (db database) lookupWorkload(ctx context.Context, token string) (workloadIdentity, error) {
	digest := sha256.Sum256([]byte(token))
	out, err := db.query(ctx, fmt.Sprintf(`
SELECT jsonb_build_object('Tenant', i.tenant_id, 'Worker', i.worker_id,
    'Capabilities', i.capabilities, 'CanReap', i.can_reap)
FROM agentdock.workload_identities i
LEFT JOIN agentdock.workers w ON (w.tenant_id, w.id) = (i.tenant_id, i.worker_id)
WHERE i.token_hash = decode('%x', 'hex') AND i.revoked_at IS NULL
    AND i.expires_at > clock_timestamp()
    AND (w.id IS NULL OR w.capabilities <@ i.capabilities);
`, digest))
	var identity workloadIdentity
	if err != nil || len(out) == 0 {
		return identity, err
	}
	err = json.Unmarshal(out, &identity)
	return identity, err
}

func workloadInterceptor(lookup func(context.Context, string) (workloadIdentity, error)) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		values := metadata.ValueFromIncomingContext(ctx, "authorization")
		if len(values) != 1 {
			return nil, status.Error(codes.Unauthenticated, "workload credential required")
		}
		token, ok := strings.CutPrefix(values[0], "Bearer ")
		if !ok || !workloadTokenPattern.MatchString(token) {
			return nil, status.Error(codes.Unauthenticated, "invalid workload credential")
		}
		ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		identity, err := lookup(ctx, token)
		if err != nil {
			return nil, coordinatorError(err)
		}
		if identity.Tenant == "" {
			return nil, status.Error(codes.Unauthenticated, "invalid workload credential")
		}
		if !identity.allows(info.FullMethod, req) {
			return nil, status.Error(codes.PermissionDenied, "workload scope does not permit this request")
		}
		return next(context.WithValue(ctx, workloadKey{}, identity), req)
	}
}

func (identity workloadIdentity) allows(method string, req any) bool {
	switch method {
	case pb.WorkerCoordinator_RegisterWorker_FullMethodName:
		request := req.(*pb.RegisterWorkerRequest)
		if request.GetWorkerId() != identity.Worker {
			return false
		}
		for _, capability := range request.GetCapabilities() {
			if !slices.Contains(identity.Capabilities, capability) {
				return false
			}
		}
		return true
	case pb.WorkerCoordinator_ClaimTask_FullMethodName:
		request := req.(*pb.ClaimTaskRequest)
		return request.GetWorkerId() == identity.Worker &&
			slices.Contains(identity.Capabilities, request.GetRequiredCapability())
	case pb.WorkerCoordinator_ReapExpired_FullMethodName:
		return identity.CanReap
	case pb.WorkerCoordinator_ClaimToolOperation_FullMethodName:
		return slices.Contains(identity.Capabilities, "tool-fixture") &&
			req.(*pb.ClaimToolOperationRequest).GetHandle().GetWorkerId() == identity.Worker
	case pb.WorkerCoordinator_FinishToolOperation_FullMethodName:
		return slices.Contains(identity.Capabilities, "tool-fixture") &&
			req.(*pb.FinishToolOperationRequest).GetOperation().GetHandle().GetWorkerId() == identity.Worker
	case pb.WorkerCoordinator_StartTask_FullMethodName, pb.WorkerCoordinator_RenewLease_FullMethodName,
		pb.WorkerCoordinator_CompleteTask_FullMethodName, pb.WorkerCoordinator_ReadCheckpoint_FullMethodName,
		pb.WorkerCoordinator_SaveCheckpoint_FullMethodName:
		return req.(interface{ GetHandle() *pb.LeaseHandle }).GetHandle().GetWorkerId() == identity.Worker
	default:
		return false
	}
}
