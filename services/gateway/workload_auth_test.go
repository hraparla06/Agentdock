package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	pb "github.com/hraparla06/Agentdock/packages/protocol/proto/worker/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestWorkloadAuthorization(t *testing.T) {
	principal := workloadIdentity{Tenant: "tenant-a", Worker: "worker-a", Capabilities: []string{"tool-fixture"}}
	token := strings.Repeat("a", 64)
	auth := workloadInterceptor(func(_ context.Context, presented string) (workloadIdentity, error) {
		if presented != token {
			t.Fatal("unexpected token passed to lookup")
		}
		return principal, nil
	})
	authenticated := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
	for _, tc := range []struct {
		name   string
		ctx    context.Context
		method string
		req    any
		want   codes.Code
	}{
		{"missing token", context.Background(), pb.WorkerCoordinator_ClaimTask_FullMethodName, &pb.ClaimTaskRequest{}, codes.Unauthenticated},
		{"impersonation", authenticated, pb.WorkerCoordinator_StartTask_FullMethodName, &pb.StartTaskRequest{Handle: &pb.LeaseHandle{WorkerId: "worker-b"}}, codes.PermissionDenied},
		{"escalation", authenticated, pb.WorkerCoordinator_RegisterWorker_FullMethodName, &pb.RegisterWorkerRequest{WorkerId: "worker-a", Capabilities: []string{"model-fixture"}}, codes.PermissionDenied},
		{"unfiltered claim", authenticated, pb.WorkerCoordinator_ClaimTask_FullMethodName, &pb.ClaimTaskRequest{WorkerId: "worker-a"}, codes.PermissionDenied},
		{"reap as worker", authenticated, pb.WorkerCoordinator_ReapExpired_FullMethodName, &pb.ReapExpiredRequest{}, codes.PermissionDenied},
		{"unknown RPC", authenticated, "/unexpected", nil, codes.PermissionDenied},
		{"valid claim", authenticated, pb.WorkerCoordinator_ClaimTask_FullMethodName, &pb.ClaimTaskRequest{WorkerId: "worker-a", RequiredCapability: "tool-fixture"}, codes.OK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := auth(tc.ctx, tc.req, &grpc.UnaryServerInfo{FullMethod: tc.method}, func(ctx context.Context, _ any) (any, error) {
				if tc.want != codes.OK || workloadTenant(ctx) != "tenant-a" {
					t.Fatal("handler received an unauthorized context")
				}
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) > 6*time.Second {
					t.Fatal("expected bounded coordinator deadline")
				}
				return nil, nil
			})
			if status.Code(err) != tc.want {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestWorkloadIdentityIntegration(t *testing.T) {
	raw := os.Getenv("AGENTDOCK_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := newDatabase(raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	token := strings.Repeat("b", 64)
	query := func(sql string) {
		t.Helper()
		if _, err := db.query(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	query(`
INSERT INTO agentdock.tenants (id) VALUES ('workload-isolation');
INSERT INTO agentdock.workload_identities (token_hash, tenant_id, worker_id, capabilities, expires_at)
VALUES (sha256(convert_to(repeat('b',64), 'UTF8')), 'workload-isolation', 'worker-a',
        ARRAY['tool-fixture'], clock_timestamp() + interval '1 minute');
`)
	check := func(presented, tenant string) {
		t.Helper()
		identity, err := db.lookupWorkload(ctx, presented)
		if err != nil || identity.Tenant != tenant {
			t.Fatalf("got tenant %q, want %q: %v", identity.Tenant, tenant, err)
		}
	}
	check(token, "workload-isolation")
	check(strings.Repeat("c", 64), "")
	query("UPDATE agentdock.workload_identities SET expires_at = clock_timestamp() WHERE tenant_id = 'workload-isolation';")
	check(token, "")
	query("UPDATE agentdock.workload_identities SET expires_at = clock_timestamp() + interval '1 minute', revoked_at = clock_timestamp() WHERE tenant_id = 'workload-isolation';")
	check(token, "")
}
