package main

import (
	"context"
	"net"
	"testing"
	"time"

	pb "github.com/hraparla06/Agentdock/packages/protocol/proto/worker/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestCoordinatorRejectsMalformedLeaseRequests(t *testing.T) {
	listener := bufconn.Listen(1 << 16)
	server := grpc.NewServer()
	pb.RegisterWorkerCoordinatorServer(server, coordinator{})
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///coordinator", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	client := pb.NewWorkerCoordinatorClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := client.ClaimTask(ctx, &pb.ClaimTaskRequest{LeaseDurationMs: 1 << 62}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("overflowing duration: %v", err)
	}
	if _, err := client.StartTask(ctx, &pb.StartTaskRequest{}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("missing token: %v", err)
	}
	if _, err := client.ReadCheckpoint(ctx, &pb.ReadCheckpointRequest{}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("unfenced checkpoint read: %v", err)
	}
	if _, err := client.SaveCheckpoint(ctx, &pb.SaveCheckpointRequest{
		Handle: &pb.LeaseHandle{Attempt: 1}, Step: "model-decision", ResultJson: []byte("invalid"),
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("malformed checkpoint write: %v", err)
	}

}
