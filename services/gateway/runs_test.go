package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type runFixture struct {
	tenant string
	hash   string
}

func (*runFixture) createWorkflow(context.Context, string, string, int, compiledWorkflow) (bool, error) {
	return true, nil
}

func (f *runFixture) submitRun(_ context.Context, tenant, _, _, hash string, _ runRequest) (string, json.RawMessage, error) {
	f.tenant = tenant
	if f.hash != "" && f.hash != hash {
		return "conflict", nil, nil
	}
	f.hash = hash
	return "ok", json.RawMessage(`{"id":"fixture","state":"QUEUED"}`), nil
}

func (*runFixture) getRun(context.Context, string, string) (json.RawMessage, error) {
	return nil, nil
}

func TestRunSubmissionScopeAndReplay(t *testing.T) {
	fixture := &runFixture{}
	mux := http.NewServeMux()
	registerRunRoutes(mux, fixture)
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"tenant_id":"other","workflow_version":1,"inputs":{}}`, 400},
		{`{"workflow_version":1,"inputs":{"b":2,"a":1}}`, 200},
		{`{"workflow_version":1,"inputs":{"a":1,"b":2}}`, 200},
		{`{"workflow_version":1,"inputs":{"a":2}}`, 409},
	} {
		r := httptest.NewRequest("POST", "http://localhost/v1/workflows/example/runs", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "demo")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s returned %d, want %d", tc.body, w.Code, tc.want)
		}
	}
	if fixture.tenant != "local" {
		t.Fatalf("unexpected tenant: %s", fixture.tenant)
	}
}

func (*runFixture) cancelRun(context.Context, string, string) (string, error) {
	return "accepted", nil
}
