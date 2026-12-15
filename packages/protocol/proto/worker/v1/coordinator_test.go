package workerv1

import (
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestClaimLeaseRoundTrip(t *testing.T) {
	want := &ClaimTaskResponse{
		Lease: &Lease{
			Handle: &LeaseHandle{
				TaskId:   "task",
				WorkerId: "worker",
				Attempt:  2,
				Fence:    3,
				Version:  4,
			},
			ExpiresAt: &timestamppb.Timestamp{Seconds: 1735689600},
		},
	}
	data, err := proto.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	got := &ClaimTaskResponse{}
	if err := proto.Unmarshal(data, got); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
	if (&ClaimTaskResponse{}).GetLease() != nil {
		t.Fatal("no-claim reply must have no lease")
	}
}

func TestWorkerCoordinatorMethods(t *testing.T) {
	want := []string{"RegisterWorker", "ClaimTask", "RenewLease", "StartTask", "CompleteTask", "ReadCheckpoint", "SaveCheckpoint", "ClaimToolOperation", "FinishToolOperation", "ReapExpired"}
	service := File_worker_v1_coordinator_proto.Services().ByName("WorkerCoordinator")
	if service == nil {
		t.Fatal("worker coordinator service missing")
	}
	if n := service.Methods().Len(); n != len(want) {
		t.Fatalf("got %d methods, want %d", n, len(want))
	}
	for i, name := range want {
		method := service.Methods().Get(i)
		if string(method.Name()) != name {
			t.Fatalf("method %d: got %s, want %s", i, method.Name(), name)
		}
		if method.Input().Fields().ByName("tenant_id") != nil {
			t.Errorf("%s accepts a caller-supplied tenant", name)
		}
	}
}
