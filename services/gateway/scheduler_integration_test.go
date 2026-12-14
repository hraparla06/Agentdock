package main

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"
)

func TestSchedulerIntegration(t *testing.T) {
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
INSERT INTO agentdock.tenants (id) VALUES ('scheduler-test');
INSERT INTO agentdock.workflows (tenant_id,id) VALUES ('scheduler-test','fixture');
INSERT INTO agentdock.workflow_versions (tenant_id,workflow_id,version,definition)
VALUES ('scheduler-test','fixture',1,'{}');
INSERT INTO agentdock.workflow_runs (tenant_id,id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES
 ('scheduler-test','aaaa0000-0000-4000-8000-000000000001','fixture',1,repeat('a',64),'first'),
 ('scheduler-test','aaaa0000-0000-4000-8000-000000000002','fixture',1,repeat('a',64),'second');
INSERT INTO agentdock.scheduler_tenants (tenant_id,policy,max_active,max_units,max_pending)
VALUES ('scheduler-test','deadline',1,2,3);
INSERT INTO agentdock.tasks (tenant_id,id,run_id,state,pool,resource_units,deadline_at,priority)
VALUES
 ('scheduler-test','bbbb0000-0000-4000-8000-000000000001','aaaa0000-0000-4000-8000-000000000001',
  'QUEUED','default',2,clock_timestamp() + interval '1 hour', 10),
 ('scheduler-test','bbbb0000-0000-4000-8000-000000000002','aaaa0000-0000-4000-8000-000000000002',
  'QUEUED','default',2,clock_timestamp() + interval '5 minutes', 0),
 ('scheduler-test','bbbb0000-0000-4000-8000-000000000003','aaaa0000-0000-4000-8000-000000000002',
  'QUEUED','isolated',1,clock_timestamp() + interval '1 minute', 100);
`)
	for _, worker := range []string{"sched-a", "sched-b"} {
		if err := db.registerWorker(ctx, "scheduler-test", worker, 2, nil); err != nil {
			t.Fatal(err)
		}
	}

	sql(`DO $$ BEGIN
        INSERT INTO agentdock.tasks (tenant_id,run_id,state)
        VALUES ('scheduler-test','aaaa0000-0000-4000-8000-000000000001','QUEUED');
        RAISE EXCEPTION 'pending admission bypassed';
    EXCEPTION WHEN check_violation THEN NULL; END $$;`)

	type result struct {
		lease *taskLease
		err   error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var ready sync.WaitGroup
	ready.Add(2)
	for _, worker := range []string{"sched-a", "sched-b"} {
		go func() {
			ready.Done()
			<-start
			lease, err := db.claimTask(ctx, "scheduler-test", worker, time.Minute)
			results <- result{lease, err}
		}()
	}
	ready.Wait()
	close(start)
	claims := 0
	var winner *taskLease
	for range 2 {
		result := <-results
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.lease != nil {
			claims++
			winner = result.lease
		}
	}
	if claims != 1 || winner.TaskID != "bbbb0000-0000-4000-8000-000000000002" {
		t.Fatalf("deadline, pool, or quota violation: %d claims, %+v", claims, winner)
	}
	active, err := db.mutateLease(ctx, "scheduler-test", *winner, "start", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.mutateLease(ctx, "scheduler-test", *active, "complete", 0); err != nil {
		t.Fatal(err)
	}
	next, err := db.claimTask(ctx, "scheduler-test", winner.WorkerID, time.Minute)
	if err != nil || next == nil || next.TaskID != "bbbb0000-0000-4000-8000-000000000001" {
		t.Fatalf("reservation did not release: %+v %v", next, err)
	}
}

func TestSharedSchedulerIntegration(t *testing.T) {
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
	if _, err := db.query(ctx, `
INSERT INTO agentdock.tenants (id) VALUES ('share-a'),('share-b');
INSERT INTO agentdock.scheduler_tenants (tenant_id,weight) VALUES ('share-a',1),('share-b',3);
INSERT INTO agentdock.workers (tenant_id,id,capacity,capabilities)
SELECT tenant_id,'shared-worker',1,'{}' FROM agentdock.scheduler_tenants WHERE tenant_id IN ('share-a','share-b');
INSERT INTO agentdock.workflows (tenant_id,id) VALUES ('share-a','test'),('share-b','test');
INSERT INTO agentdock.workflow_versions (tenant_id,workflow_id,version,definition)
VALUES ('share-a','test',1,'{}'),('share-b','test',1,'{}');
INSERT INTO agentdock.workflow_runs (tenant_id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES ('share-a','test',1,repeat('a',64),'share'),('share-b','test',1,repeat('b',64),'share');
INSERT INTO agentdock.tasks (tenant_id,run_id,state,resource_units,available_at)
SELECT tenant_id,id,'QUEUED',1 + (n % 3),clock_timestamp() - interval '1 hour' + n * interval '1 second'
FROM agentdock.workflow_runs CROSS JOIN generate_series(1,300) n
WHERE tenant_id IN ('share-a','share-b');
DO $$
DECLARE h jsonb;
        wide jsonb;
        mode text;
        a integer;
        b integer;
        cost integer;
        scope text;
        i integer;
BEGIN
    -- The isolated suite has earlier fixtures with active leases. Set the
    -- global ceiling to their exact usage and verify no scope can overbook.
    UPDATE agentdock.scheduler_global SET max_active = GREATEST(1,(
        SELECT count(*) FROM agentdock.tasks WHERE worker_id IS NOT NULL
    )) WHERE singleton;
    IF EXISTS (SELECT FROM agentdock.tasks WHERE worker_id IS NOT NULL) THEN
        wide := agentdock.claim_task('share-a','shared-worker',10000);
        IF wide IS NOT NULL THEN RAISE EXCEPTION 'global slots overbooked'; END IF;
    END IF;
    UPDATE agentdock.scheduler_global SET max_active = 128 WHERE singleton;

    FOREACH mode IN ARRAY ARRAY['weighted','deficit'] LOOP
        a := 0;
        b := 0;
        FOR i IN 1..100 LOOP
            h := agentdock.claim_shared_task('shared-worker',10000,mode);
            IF h IS NULL THEN CONTINUE; END IF;
            scope := h->>'tenant_id';
            cost := (h->>'resource_units')::integer;
            IF scope = 'share-a' THEN a := a + cost; ELSE b := b + cost; END IF;
            h := agentdock.mutate_lease(scope,(h->>'task_id')::uuid,'shared-worker',
                (h->>'attempt')::int,(h->>'fence')::bigint,(h->>'version')::bigint,'start',0);
            h := agentdock.mutate_lease(scope,(h->>'task_id')::uuid,'shared-worker',
                (h->>'attempt')::int,(h->>'fence')::bigint,(h->>'version')::bigint,'complete',0);
            IF h->>'state' IS DISTINCT FROM 'SUCCEEDED' THEN RAISE EXCEPTION 'fixture completion failed'; END IF;
        END LOOP;
        IF a = 0 OR b < 2*a OR b > 4*a THEN
            RAISE EXCEPTION 'unexpected % service share: % vs %',mode,a,b;
        END IF;
    END LOOP;
END;
$$;
`); err != nil {
		t.Fatal(err)
	}
}
