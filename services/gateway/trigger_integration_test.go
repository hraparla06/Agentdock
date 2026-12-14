package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestTriggerIntegration(t *testing.T) {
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
	const tenant = "trigger-test"
	if _, err := db.query(ctx, `INSERT INTO agentdock.tenants(id) VALUES ('trigger-test');`); err != nil {
		t.Fatal(err)
	}
	graph, err := compileWorkflow([]byte(`{"tasks":[{"id":"work","type":"fixture"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := db.createWorkflow(ctx, tenant, "fixture", 1, graph); !ok || err != nil {
		t.Fatalf("create workflow: %t %v", ok, err)
	}
	spec := triggerSpec{WorkflowID: "fixture", WorkflowVersion: 1, DebounceMS: 2000, CooldownMS: 10000}
	for _, kind := range []string{"webhook", "conditional"} {
		if ok, err := db.addTrigger(ctx, tenant, "sample", kind, spec); !ok || err != nil {
			t.Fatalf("create %s: %t %v", kind, ok, err)
		}
	}
	start := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	observe := func(kind, id string, value *bool, input string, elapsed time.Duration, want string) string {
		t.Helper()
		out, err := db.observeTrigger(ctx, tenant, "sample", kind, id, value, []byte(input), start.Add(elapsed))
		var result struct{ Status string }
		if err != nil || json.Unmarshal(out, &result) != nil || result.Status != want {
			t.Fatalf("%s %s: %s %v, want %s", kind, id, out, err, want)
		}
		return string(out)
	}
	first := observe("webhook", "hook-1", nil, `{"ok":true}`, 0, "ok")
	if observe("webhook", "hook-1", nil, `{ "ok": true }`, time.Second, "ok") != first {
		t.Fatal("webhook replay changed response")
	}
	observe("webhook", "hook-1", nil, `{"ok":false}`, time.Second, "conflict")
	yes, no := true, false
	observe("conditional", "first", &yes, "{}", 0, "waiting")
	observe("conditional", "first", &yes, "{}", 3*time.Second, "waiting")
	observe("conditional", "confirm", &yes, "{}", 3*time.Second, "ok")
	observe("conditional", "another", &yes, "{}", 4*time.Second, "waiting")
	observe("conditional", "clear", &no, "{}", 5*time.Second, "waiting")
	observe("conditional", "rise", &yes, "{}", 6*time.Second, "waiting")
	observe("conditional", "cooldown", &yes, "{}", 8*time.Second, "waiting")
	observe("conditional", "confirmed", &yes, "{}", 13*time.Second, "ok")
	out, err := db.query(ctx, `SELECT count(*) FROM agentdock.workflow_runs WHERE tenant_id='trigger-test';`)
	if err != nil || string(out) != "3" {
		t.Fatalf("expected three logical runs: %q %v", out, err)
	}
}
