package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestWorkflowGraphIntegration(t *testing.T) {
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
	sql := func(query string) string {
		t.Helper()
		out, err := db.query(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	sql("INSERT INTO agentdock.tenants (id) VALUES ('graph-test');")
	const tenant = "graph-test"
	graph, err := compileWorkflow([]byte(`{"input_types":{"seed":"string"},"tasks":[
        {"id":"left","type":"fixture","input":{"value":"${inputs.seed}"},"output":"left"},
        {"id":"right","type":"fixture","output":"right"},
        {"id":"join","type":"fixture","depends_on":["left","right"],"input":{"left":"${tasks.left.output}","right":"${tasks.right.output}"}}
    ]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []int{1, 2} {
		ok, err := db.createWorkflow(ctx, tenant, "diamond", version, graph)
		if err != nil || !ok {
			t.Fatalf("create version %d: %t %v", version, ok, err)
		}
	}
	if ok, err := db.createWorkflow(ctx, tenant, "diamond", 1, graph); err != nil || ok {
		t.Fatalf("overwriting workflow version: %t %v", ok, err)
	}
	req := runRequest{Version: 1, Inputs: map[string]any{"seed": "input"}}
	const hash = "abcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcd"
	invalid := runRequest{Version: 1, Inputs: map[string]any{"seed": true}}
	if status, _, err := db.submitRun(ctx, tenant, "diamond", "invalid-key", hash, invalid); err != nil || status != "inputs" {
		t.Fatalf("invalid typed inputs: %s %v", status, err)
	}
	status, first, err := db.submitRun(ctx, tenant, "diamond", "run-key", hash, req)
	if err != nil || status != "ok" {
		t.Fatalf("submit: %q %v", status, err)
	}
	status, second, err := db.submitRun(ctx, tenant, "diamond", "run-key", hash, req)
	if err != nil || status != "ok" || string(first) != string(second) {
		t.Fatalf("replay: %q %v", status, err)
	}
	for _, id := range []string{"left-worker", "right-worker"} {
		if err := db.registerWorker(ctx, tenant, id, 1, []string{"fixture"}); err != nil {
			t.Fatal(err)
		}
	}
	claim := func(id string) *taskLease {
		t.Helper()
		lease, err := db.claimTask(ctx, tenant, id, time.Minute)
		if err != nil || lease == nil {
			t.Fatalf("claim %s: %+v %v", id, lease, err)
		}
		return lease
	}
	mutate := func(lease *taskLease, action string) *taskLease {
		t.Helper()
		next, err := db.mutateLease(ctx, tenant, *lease, action, 0)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return next
	}
	if got := sql("SELECT count(*) FROM agentdock.tasks WHERE tenant_id='graph-test';"); got != "3" {
		t.Fatalf("replay changed task count: %s", got)
	}
	left := mutate(claim("left-worker"), "start")
	right := mutate(claim("right-worker"), "start")
	mutate(left, "complete")
	if _, err := db.mutateLease(ctx, tenant, *left, "complete", 0); !errors.Is(err, errStaleLease) {
		t.Fatalf("duplicate completion: %v", err)
	}
	if lease, err := db.claimTask(ctx, tenant, "left-worker", time.Minute); err != nil || lease != nil {
		t.Fatalf("join became runnable before both dependencies finished: %+v %v", lease, err)
	}
	mutate(right, "complete")
	mutate(mutate(claim("left-worker"), "start"), "complete")
	if got := sql("SELECT output FROM agentdock.tasks WHERE tenant_id='graph-test' AND task_key='join';"); got != `{"left": "left", "right": "right"}` {
		t.Fatalf("join output: %s", got)
	}
	if got := sql("SELECT state || ':' || workflow_version FROM agentdock.workflow_runs WHERE tenant_id='graph-test';"); got != "SUCCEEDED:1" {
		t.Fatalf("run state or version: %s", got)
	}
	status, _, err = db.submitRun(ctx, tenant, "diamond", "fail-key", hash, runRequest{Version: 2, Inputs: req.Inputs})
	if err != nil || status != "ok" {
		t.Fatalf("submit second version: %s %v", status, err)
	}
	mutate(mutate(claim("left-worker"), "start"), "fail")
	mutate(mutate(claim("right-worker"), "start"), "complete")
	if got := sql("SELECT state || ':' || workflow_version FROM agentdock.workflow_runs WHERE tenant_id='graph-test' AND idempotency_key='fail-key';"); got != "FAILED:2" {
		t.Fatalf("run state after failed branch: %s", got)
	}
	skip, err := compileWorkflow([]byte(`{"tasks":[{"id":"skip","condition":false,"output":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := db.createWorkflow(ctx, tenant, "diamond", 3, skip); !ok || err != nil {
		t.Fatalf("register conditional fixture: %t %v", ok, err)
	}
	status, _, err = db.submitRun(ctx, tenant, "diamond", "skip-key", hash, runRequest{Version: 3, Inputs: map[string]any{}})
	if err != nil || status != "ok" {
		t.Fatalf("submit skipped fixture: %s %v", status, err)
	}
	mutate(mutate(claim("left-worker"), "start"), "complete")
	if got := sql("SELECT skipped::text || ':' || output::text FROM agentdock.tasks WHERE tenant_id='graph-test' AND task_key='skip';"); got != "true:null" {
		t.Fatalf("skipped fixture: %s", got)
	}

}

func TestResearchWorkflowRoutingIntegration(t *testing.T) {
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

	const tenant = "research-routing-test"
	const otherTenant = "research-routing-other"
	if _, err := db.query(ctx, "INSERT INTO agentdock.tenants (id) VALUES ('research-routing-test'),('research-routing-other');"); err != nil {
		t.Fatal(err)
	}
	graph, err := compileWorkflow([]byte(`{"tasks":[{"id":"search","type":"research","input":{"query":"checkpoint"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := db.createWorkflow(ctx, tenant, "research", 1, graph); !ok || err != nil {
		t.Fatalf("register research workflow: %t %v", ok, err)
	}
	const hash = "abcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcd"
	if status, _, err := db.submitRun(ctx, tenant, "research", "research-run", hash, runRequest{
		Version: 1, Inputs: map[string]any{},
	}); status != "ok" || err != nil {
		t.Fatalf("submit research workflow: %q %v", status, err)
	}
	for _, worker := range []struct {
		scope, id, capability string
	}{
		{tenant, "fixture-worker", "fixture"},
		{otherTenant, "research-worker", "local-research"},
		{tenant, "research-worker", "local-research"},
	} {
		if err := db.registerWorker(ctx, worker.scope, worker.id, 1, []string{worker.capability}); err != nil {
			t.Fatal(err)
		}
		grant, err := db.claimWorkerPayload(ctx, worker.scope, worker.id, time.Minute, worker.capability)
		if err != nil {
			t.Fatal(err)
		}
		wantTask := worker.scope == tenant && worker.capability == "local-research"
		if (grant.GetLease() != nil) != wantTask {
			t.Fatalf("claim for %s/%s: %v", worker.scope, worker.id, grant)
		}
		if wantTask && (grant.GetTask().GetTaskKey() != "search" || grant.GetTask().GetWorkflowId() != "research") {
			t.Fatalf("wrong task for research worker: %v", grant)
		}
	}
}
