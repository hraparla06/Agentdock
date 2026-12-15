package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

func TestCheckpointIntegration(t *testing.T) {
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
	const tenant = "checkpoint-test"
	const worker = "checkpoint-worker"
	query := func(sql string) {
		t.Helper()
		if _, err := db.query(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	query(`
INSERT INTO agentdock.tenants (id) VALUES ('checkpoint-test');
INSERT INTO agentdock.workflows (tenant_id,id) VALUES ('checkpoint-test','fixture');
INSERT INTO agentdock.workflow_versions (tenant_id,workflow_id,version,definition)
VALUES ('checkpoint-test','fixture',1,'{}');
INSERT INTO agentdock.workflow_runs (tenant_id,id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES ('checkpoint-test','61616161-6161-4161-8161-616161616161','fixture',1,repeat('c',64),'checkpoint-test');
INSERT INTO agentdock.tasks (tenant_id,run_id,state,task_definition,requirements)
VALUES ('checkpoint-test','61616161-6161-4161-8161-616161616161','QUEUED','{"type":"fixture"}',ARRAY['model-fixture']);
`)
	if err := db.registerWorker(ctx, tenant, worker, 1, []string{"model-fixture"}); err != nil {
		t.Fatal(err)
	}

	if reply, err := db.claimWorkerPayload(ctx, tenant, worker, time.Minute, "wrong-pool"); err != nil || reply.GetLease() != nil {
		t.Fatalf("claim filter did not exclude task: %+v %v", reply, err)
	}

	start := func() *taskLease {
		t.Helper()
		reply, err := db.claimWorkerPayload(ctx, tenant, worker, time.Minute, "model-fixture")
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
	query("BEGIN; " + checkpointSQL(tenant, *active, "rolled-back", json.RawMessage("1")) + " ROLLBACK;")
	if got, err := db.latestCheckpoint(ctx, tenant, *active); got != nil || err != nil {
		t.Fatalf("uncommitted checkpoint visible: %+v, %v", got, err)
	}

	for _, value := range []string{`{"ok":true}`, `{ "ok" : true }`} {
		got, err := db.saveCheckpoint(ctx, tenant, *active, "prepare", json.RawMessage(value))
		if err != nil || got == nil || got.Sequence != 1 || got.Step != "prepare" {
			t.Fatalf("save/replay: %+v, %v", got, err)
		}
	}
	if _, err := db.saveCheckpoint(ctx, tenant, *active, "prepare", json.RawMessage("false")); !errors.Is(err, errCheckpointConflict) {
		t.Fatalf("conflicting replay: %v", err)
	}
	query("UPDATE agentdock.tasks SET lease_expires_at = clock_timestamp() - interval '1 second' WHERE tenant_id='checkpoint-test';")
	if _, err := db.saveCheckpoint(ctx, tenant, *active, "late", json.RawMessage("0")); !errors.Is(err, errStaleLease) {
		t.Fatalf("expired checkpoint writer: %v", err)
	}
	if got, err := db.reapTask(ctx, tenant); !got || err != nil {
		t.Fatalf("reap: %t, %v", got, err)
	}
	resumed := start()
	got, err := db.latestCheckpoint(ctx, tenant, *resumed)
	if err != nil || got == nil || got.Sequence != 1 || got.Step != "prepare" || got.Attempt != active.Attempt {
		t.Fatalf("resume: %+v, %v", got, err)
	}
	got, err = db.saveCheckpoint(ctx, tenant, *resumed, "finish", json.RawMessage("null"))
	if err != nil || got == nil || got.Sequence != 2 {
		t.Fatalf("second result: %+v, %v", got, err)
	}
}
