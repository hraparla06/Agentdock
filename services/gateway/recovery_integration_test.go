package main

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestRecoveryIntegration(t *testing.T) {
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
	sql := func(statement string) string {
		t.Helper()
		out, err := db.query(ctx, statement)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	sql(`
INSERT INTO agentdock.tenants (id) VALUES ('recovery-test');
INSERT INTO agentdock.workflows (tenant_id,id) VALUES ('recovery-test','fixture');
INSERT INTO agentdock.workflow_versions (tenant_id,workflow_id,version,definition) VALUES ('recovery-test','fixture',1,'{}');
INSERT INTO agentdock.workflow_runs (tenant_id,id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES ('recovery-test','66666666-6666-4666-8666-666666666666','fixture',1,repeat('a',64),'test');
INSERT INTO agentdock.tasks (tenant_id,run_id,task_key,task_definition,state,requirements)
VALUES ('recovery-test','66666666-6666-4666-8666-666666666666','task','{"type":"fixture"}','QUEUED',ARRAY['fixture']);
`)
	const tenant = "recovery-test"
	const run = "66666666-6666-4666-8666-666666666666"
	if err := db.registerWorker(ctx, tenant, "worker", 1, []string{"fixture"}); err != nil {
		t.Fatal(err)
	}
	claim := func() *taskLease {
		t.Helper()
		token, err := db.claimTask(ctx, tenant, "worker", time.Minute)
		if token == nil || err != nil {
			t.Fatalf("claim: %+v %v", token, err)
		}
		return token
	}
	mutate := func(token *taskLease, action string, duration time.Duration) *taskLease {
		t.Helper()
		next, err := db.mutateLease(ctx, tenant, *token, action, duration)
		if next == nil || err != nil {
			t.Fatalf("%s: %+v %v", action, next, err)
		}
		return next
	}
	parked := mutate(mutate(claim(), "start", 0), "timer", time.Minute)
	if parked.State != "WAITING_TIMER" || parked.ExpiresAt != nil {
		t.Fatalf("parked lease: %+v", parked)
	}
	if reaped, err := db.reapTask(ctx, tenant); reaped || err != nil {
		t.Fatalf("early wake: %v %v", reaped, err)
	}
	for attempt := 2; attempt <= 4; attempt++ {
		sql("UPDATE agentdock.tasks SET available_at = clock_timestamp() - interval '1 second' WHERE tenant_id='recovery-test';")
		if woke, err := db.reapTask(ctx, tenant); !woke || err != nil {
			t.Fatalf("wake attempt %d: %v %v", attempt, woke, err)
		}
		next := mutate(mutate(claim(), "start", 0), "retry", 0)
		want := "RETRY_WAIT"
		if attempt == 4 {
			want = "FAILED"
		}
		if next.State != want {
			t.Fatalf("retry attempt %d: %s, want %s", attempt, next.State, want)
		}
	}
	if status, err := db.cancelRun(ctx, tenant, run); err != nil || status != "terminal" {
		t.Fatalf("cancel terminal: %q %v", status, err)
	}
	const raceRun = "77777777-7777-4777-8777-777777777777"
	sql(`
INSERT INTO agentdock.workflow_runs (tenant_id,id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES ('recovery-test','77777777-7777-4777-8777-777777777777','fixture',1,repeat('b',64),'race');
INSERT INTO agentdock.tasks (tenant_id,run_id,task_key,task_definition,state)
VALUES ('recovery-test','77777777-7777-4777-8777-777777777777','task','{"type":"fixture"}','QUEUED');
`)
	active := mutate(claim(), "start", 0)
	start := make(chan struct{})
	type result struct {
		state string
		err   error
	}
	cancelled, completed := make(chan result, 1), make(chan result, 1)
	go func() {
		<-start
		status, err := db.cancelRun(ctx, tenant, raceRun)
		cancelled <- result{status, err}
	}()
	go func() {
		<-start
		finished, err := db.mutateLease(ctx, tenant, *active, "complete", 0)
		if err != nil {
			completed <- result{err: err}
			return
		}
		completed <- result{finished.State, nil}
	}()
	close(start)
	c, f := <-cancelled, <-completed
	if c.err != nil || f.err != nil {
		t.Fatalf("race: cancel %+v, completion %+v", c, f)
	}
	got := sql("SELECT state FROM agentdock.workflow_runs WHERE id='77777777-7777-4777-8777-777777777777';")
	if (c.state == "accepted" && (f.state != "CANCELED" || got != "CANCELED")) ||
		(c.state == "terminal" && (f.state != "SUCCEEDED" || got != "SUCCEEDED")) ||
		(c.state != "accepted" && c.state != "terminal") {
		t.Fatalf("inconsistent race result: %s %s %s", c.state, f.state, got)
	}

}
