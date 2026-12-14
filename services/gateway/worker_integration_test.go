package main

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

func TestWorkerLeasesIntegration(t *testing.T) {
	const tenant = "lease-integration"
	const taskID = "44444444-4444-4444-8444-444444444444"
	raw := os.Getenv("AGENTDOCK_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := newDatabase(raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	query := func(sql string) {
		t.Helper()
		if _, err := db.query(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	query(`
INSERT INTO agentdock.tenants (id) VALUES ('lease-integration');
INSERT INTO agentdock.workflows (tenant_id,id) VALUES ('lease-integration','lease-test');
INSERT INTO agentdock.workflow_versions (tenant_id,workflow_id,version,definition) VALUES ('lease-integration','lease-test',1,'{}');
INSERT INTO agentdock.workflow_runs (tenant_id,id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES ('lease-integration','33333333-3333-4333-8333-333333333333','lease-test',1,repeat('b',64),'lease-test');
INSERT INTO agentdock.tasks (tenant_id,id,run_id,state,requirements)
VALUES ('lease-integration','44444444-4444-4444-8444-444444444444','33333333-3333-4333-8333-333333333333','QUEUED',ARRAY['fixture']);
`)
	for _, id := range []string{"worker-a", "worker-b"} {
		if err := db.registerWorker(ctx, tenant, id, 1, []string{"fixture"}); err != nil {
			t.Fatal(err)
		}
	}

	type result struct {
		lease *taskLease
		err   error
	}
	start, results := make(chan struct{}), make(chan result, 2)
	var ready sync.WaitGroup
	ready.Add(2)
	for _, id := range []string{"worker-a", "worker-b"} {
		go func() {
			ready.Done()
			<-start
			lease, err := db.claimTask(ctx, tenant, id, time.Minute)
			results <- result{lease, err}
		}()
	}
	ready.Wait()
	close(start)
	var winner *taskLease
	for range 2 {
		res := <-results
		if res.err != nil {
			t.Fatal(res.err)
		}
		if res.lease == nil {
			continue
		}
		if res.lease.TaskID != taskID {
			t.Fatalf("worker %s claimed unexpected task %s, want %s", res.lease.WorkerID, res.lease.TaskID, taskID)
		}
		if winner != nil {
			t.Fatalf("workers %s and %s both claimed task %s", winner.WorkerID, res.lease.WorkerID, taskID)
		}
		winner = res.lease
	}
	if winner == nil {
		t.Fatal("neither worker obtained the lease")
	}
	query(`INSERT INTO agentdock.tasks (tenant_id,id,run_id,state,requirements)
VALUES ('lease-integration','55555555-5555-4555-8555-555555555555','33333333-3333-4333-8333-333333333333','QUEUED',ARRAY['fixture']);`)
	if lease, err := db.claimTask(ctx, tenant, winner.WorkerID, time.Minute); err != nil || lease != nil {
		t.Fatalf("worker already at capacity: lease=%v error=%v", lease, err)
	}
	query(`UPDATE agentdock.tasks SET requirements = ARRAY['different']
WHERE id = '55555555-5555-4555-8555-555555555555';`)
	other := "worker-a"
	if winner.WorkerID == other {
		other = "worker-b"
	}
	if lease, err := db.claimTask(ctx, tenant, other, time.Minute); err != nil || lease != nil {
		t.Fatalf("worker without the capability got lease=%v error=%v", lease, err)
	}
	renewed, err := db.mutateLease(ctx, tenant, *winner, "renew", 2*time.Minute)
	if err != nil || renewed.ExpiresAt == nil || !renewed.ExpiresAt.After(*winner.ExpiresAt) {
		t.Fatalf("renewal returned %+v, %v", renewed, err)
	}
	query(`UPDATE agentdock.tasks SET lease_expires_at = clock_timestamp() - interval '1 second'
WHERE id = '44444444-4444-4444-8444-444444444444';`)
	if _, err := db.mutateLease(ctx, tenant, *winner, "renew", time.Minute); !errors.Is(err, errStaleLease) {
		t.Fatalf("late renew before reclaim: %v", err)
	}
	if recovered, err := db.reapTask(ctx, tenant); err != nil || !recovered {
		t.Fatalf("reap returned %t, %v", recovered, err)
	}
	current, err := db.claimTask(ctx, tenant, winner.WorkerID, time.Minute)
	if err != nil || current == nil || current.Fence <= winner.Fence || current.Attempt != winner.Attempt+1 {
		t.Fatalf("reclaim returned %+v, %v", current, err)
	}
	if _, err := db.mutateLease(ctx, tenant, *winner, "start", 0); !errors.Is(err, errStaleLease) {
		t.Fatalf("stale start after reclaim: %v", err)
	}
	running, err := db.mutateLease(ctx, tenant, *current, "start", 0)
	if err != nil {
		t.Fatal(err)
	}
	finished, err := db.mutateLease(ctx, tenant, *running, "complete", 0)
	if err != nil || finished.State != "SUCCEEDED" {
		t.Fatalf("completion returned %+v, %v", finished, err)
	}
	if _, err := db.mutateLease(ctx, tenant, *running, "complete", 0); !errors.Is(err, errStaleLease) {
		t.Fatalf("duplicate completion: %v", err)
	}
	query(`UPDATE agentdock.tasks SET requirements = ARRAY['fixture']
WHERE id = '55555555-5555-4555-8555-555555555555';`)
	crashLease, err := db.claimTask(ctx, tenant, other, time.Minute)
	if err != nil || crashLease == nil {
		t.Fatalf("crash fixture claim: %+v, %v", crashLease, err)
	}
	crashed, err := db.mutateLease(ctx, tenant, *crashLease, "start", 0)
	if err != nil {
		t.Fatal(err)
	}
	query(`UPDATE agentdock.tasks SET lease_expires_at = clock_timestamp() - interval '1 second'
WHERE id = '55555555-5555-4555-8555-555555555555';`)
	if recovered, err := db.reapTask(ctx, tenant); err != nil || !recovered {
		t.Fatalf("reap running task: %t, %v", recovered, err)
	}
	if _, err := db.mutateLease(ctx, tenant, *crashed, "complete", 0); !errors.Is(err, errStaleLease) {
		t.Fatalf("crashed worker completed: %v", err)
	}
	out, err := db.query(ctx, `SELECT state FROM agentdock.tasks WHERE id = '55555555-5555-4555-8555-555555555555';`)
	if err != nil || string(out) != "NEEDS_RECONCILIATION" {
		t.Fatalf("unsafe recovery state: %s, %v", out, err)
	}

}
