package main

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"
)

func TestScheduleIntegration(t *testing.T) {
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
	const tenant = "schedule-test"
	if _, err := db.query(ctx, `INSERT INTO agentdock.tenants(id) VALUES ('schedule-test');`); err != nil {
		t.Fatal(err)
	}
	graph, err := compileWorkflow([]byte(`{"tasks":[{"id":"work","type":"fixture"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := db.createWorkflow(ctx, tenant, "fixture", 1, graph); !ok || err != nil {
		t.Fatalf("create workflow: %t %v", ok, err)
	}
	start := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	schedule := scheduleSpec{WorkflowID: "fixture", WorkflowVersion: 1, Cron: "* * * * *", Timezone: "UTC",
		Misfire: "catch_up", Overlap: "skip", Inputs: map[string]any{}}
	if ok, err := db.putSchedule(ctx, tenant, "cron", schedule, start); !ok || err != nil {
		t.Fatalf("create schedule: %t %v", ok, err)
	}
	barrier := make(chan struct{})
	errs := make(chan error, 2)
	var ready sync.WaitGroup
	ready.Add(2)
	for range 2 {
		go func() {
			ready.Done()
			<-barrier
			errs <- db.tickSchedules(ctx, tenant, start.Add(time.Second))
		}()
	}
	ready.Wait()
	close(barrier)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.tickSchedules(ctx, tenant, start.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	out, err := db.query(ctx, `SELECT string_agg(status,',' ORDER BY scheduled_at)
FROM agentdock.schedule_occurrences WHERE tenant_id='schedule-test';`)
	if err != nil || string(out) != "started,overlap" {
		t.Fatalf("durable occurrences: %q %v", out, err)
	}
	schedule.Revision = 1
	schedule.Misfire = "skip"
	if ok, err := db.putSchedule(ctx, tenant, "cron", schedule, start.Add(2*time.Minute)); !ok || err != nil {
		t.Fatalf("update schedule: %t %v", ok, err)
	}
	if ok, err := db.putSchedule(ctx, tenant, "cron", schedule, start); ok || err != nil {
		t.Fatalf("stale revision: %t %v", ok, err)
	}
	if err := db.tickSchedules(ctx, tenant, start.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	out, err = db.query(ctx, `SELECT string_agg(status,',' ORDER BY scheduled_at)
FROM agentdock.schedule_occurrences WHERE tenant_id='schedule-test';`)
	if err != nil || string(out) != "started,overlap,misfire" {
		t.Fatalf("misfire occurrence: %q %v", out, err)
	}

}
