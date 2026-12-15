package main

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestToolOperationLedgerIntegration(t *testing.T) {
	raw := os.Getenv("AGENTDOCK_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := newDatabase(raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	const tenant = "tool-ledger-test"
	const worker = "checkpoint-worker"
	query := func(sql string) {
		t.Helper()
		if _, err := db.query(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	query(`
INSERT INTO agentdock.tenants (id) VALUES ('tool-ledger-test');
INSERT INTO agentdock.workflows (tenant_id,id) VALUES ('tool-ledger-test','fixture');
INSERT INTO agentdock.workflow_versions (tenant_id,workflow_id,version,definition)
VALUES ('tool-ledger-test','fixture',1,'{}');
INSERT INTO agentdock.workflow_runs (tenant_id,id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES ('tool-ledger-test','61616161-6161-4161-8161-616161616161','fixture',1,repeat('c',64),'tool-ledger-test');
INSERT INTO agentdock.tasks (tenant_id,run_id,state,task_definition,requirements)
VALUES ('tool-ledger-test','61616161-6161-4161-8161-616161616161','QUEUED','{"type":"fixture"}',ARRAY['tool-fixture']);
`)
	if err := db.registerWorker(ctx, tenant, worker, 1, []string{"tool-fixture"}); err != nil {
		t.Fatal(err)
	}

	if reply, err := db.claimWorkerPayload(ctx, tenant, worker, time.Minute, "wrong-pool"); err != nil || reply.GetLease() != nil {
		t.Fatalf("claim filter did not exclude task: %+v %v", reply, err)
	}

	start := func() *taskLease {
		t.Helper()
		reply, err := db.claimWorkerPayload(ctx, tenant, worker, time.Minute, "tool-fixture")
		if err != nil || reply.GetLease() == nil || reply.GetTask().GetWorkflowVersion() != 1 ||
			reply.GetTask().GetWorkflowId() != "fixture" {
			t.Fatalf("claim payload: %+v %v", reply, err)
		}
		lease, err := checkpointLease(reply.GetLease().GetHandle())
		if err != nil {
			t.Fatal(err)
		}
		active, err := db.mutateLease(ctx, tenant, lease, "start", 0)
		if err != nil {
			t.Fatal(err)
		}
		return active
	}
	active := start()
	call := func(lease *taskLease, action, arguments, result string) (string, error) {
		return queryToolStatus(ctx, db, tenant, *lease, action, arguments, result)
	}
	results := make(chan string, 2)
	for i := 0; i < 2; i++ {
		go func() {
			status, err := call(active, "claim", `{"count":1}`, "null")
			results <- fmt.Sprintf("%s/%v", status, err)
		}()
	}
	counts := map[string]int{<-results: 1}
	counts[<-results]++
	if counts["execute/<nil>"] != 1 || counts["reconcile/<nil>"] != 1 {
		t.Fatalf("concurrent claims: %v", counts)
	}
	check := func(lease *taskLease, action, args, result, want string) {
		t.Helper()
		if got, err := call(lease, action, args, result); err != nil || got != want {
			t.Fatalf("%s: got %q, %v, want %q", action, got, err, want)
		}
	}
	check(active, "claim", `{"count":2}`, "null", "conflict")
	query("UPDATE agentdock.tasks SET lease_expires_at = clock_timestamp() - interval '1 second' WHERE tenant_id='tool-ledger-test';")
	check(active, "finish", `{"count":1}`, "true", "stale")
	if got, err := db.reapTask(ctx, tenant); !got || err != nil {
		t.Fatalf("reap: %t, %v", got, err)
	}
	resumed := start()
	check(resumed, "claim", `{ "count": 1 }`, "null", "reconcile")
	check(resumed, "finish", `{"count":1}`, "true", "complete")
	check(resumed, "claim", `{"count":1}`, "null", "complete")
	check(resumed, "finish", `{"count":1}`, "false", "conflict")
}

func queryToolStatus(ctx context.Context, db database, tenant string, lease taskLease, action, args, result string) (string, error) {
	out, err := db.query(ctx, fmt.Sprintf(
		"SELECT agentdock.task_tool_operation(%s,%s::uuid,%s,%d,%d,%d,%s,'count','fixture-counter',%s::jsonb,%s::jsonb)->>'status';",
		sqlText(tenant), sqlText(lease.TaskID), sqlText(lease.WorkerID), lease.Attempt, lease.Fence, lease.Version,
		sqlText(action), sqlText(args), sqlText(result)))
	return string(out), err
}
