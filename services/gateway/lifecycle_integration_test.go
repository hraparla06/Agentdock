package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExecutionStorageIntegration(t *testing.T) {
	raw := os.Getenv("AGENTDOCK_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires an isolated PostgreSQL database")
	}
	db, err := newDatabase(raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	query := func(sql string) string {
		t.Helper()
		out, err := db.query(ctx, sql)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	verifyPopulatedUpgrade(t, ctx, db, raw)
	query(`
INSERT INTO agentdock.workflows VALUES ('local', 'cas-fixture');
INSERT INTO agentdock.workflow_versions (tenant_id, workflow_id, version, definition)
VALUES ('local', 'cas-fixture', 1, '{}');
INSERT INTO agentdock.workflow_runs (tenant_id, id, workflow_id, workflow_version, request_hash, idempotency_key)
VALUES ('local', '11111111-1111-4111-8111-111111111111', 'cas-fixture', 1, repeat('a', 64), 'cas-fixture');
INSERT INTO agentdock.tasks (tenant_id, id, run_id)
VALUES ('local', '22222222-2222-4222-8222-222222222222', '11111111-1111-4111-8111-111111111111');
`)
	const task = "22222222-2222-4222-8222-222222222222"
	results := make(chan error, 2)
	for range 2 {
		go func() {
			results <- db.transitionTask(ctx, localTenant, task, 0, "BLOCKED", "QUEUED")
		}()
	}
	wins := 0
	for range 2 {
		err := <-results
		if err == nil {
			wins++
		} else if !errors.Is(err, errVersionConflict) {
			t.Fatal(err)
		}
	}
	if wins != 1 {
		t.Fatalf("got %d winning transitions, want one", wins)
	}

	query(`ALTER TABLE agentdock.execution_events ADD CONSTRAINT reject_second_event CHECK (
        tenant_id <> 'local' OR run_id <> '11111111-1111-4111-8111-111111111111' OR seq <> 2
    );`)
	defer query(`ALTER TABLE agentdock.execution_events DROP CONSTRAINT reject_second_event;`)
	if err := db.transitionTask(ctx, localTenant, task, 1, "QUEUED", "LEASED"); err == nil || errors.Is(err, errVersionConflict) {
		t.Fatalf("expected event insertion failure, got %v", err)
	}
	if got := query(`SELECT state || ':' || version FROM agentdock.tasks WHERE id = '22222222-2222-4222-8222-222222222222';`); got != "QUEUED:1" {
		t.Fatalf("event failure left task at %s", got)
	}
	if got := query(`SELECT count(*) FROM agentdock.execution_events WHERE run_id = '11111111-1111-4111-8111-111111111111';`); got != "1" {
		t.Fatalf("expected one committed event, got %s", got)
	}
}

func verifyPopulatedUpgrade(t *testing.T, ctx context.Context, db database, raw string) {
	t.Helper()
	if _, err := db.query(ctx, "CREATE DATABASE agentdock_upgrade;"); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/agentdock_upgrade"
	upgrade, err := newDatabase(u.String())
	if err != nil {
		t.Fatal(err)
	}
	full := "migrations"
	baseline := t.TempDir()
	migration := "0001_initial_schema.sql"
	sql, err := os.ReadFile(filepath.Join(full, migration))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseline, migration), sql, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTDOCK_MIGRATIONS_DIR", baseline)
	if err := upgrade.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := upgrade.query(ctx, "CREATE TABLE agentdock.upgrade_fixture (id int PRIMARY KEY); INSERT INTO agentdock.upgrade_fixture VALUES (42);"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTDOCK_MIGRATIONS_DIR", full)
	if err := upgrade.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	out, err := upgrade.query(ctx, "SELECT id FROM agentdock.upgrade_fixture; SELECT count(*) FROM agentdock.schema_migrations WHERE version BETWEEN '0001' AND '0004';")
	if err != nil || string(out) != "42\n4" {
		t.Fatalf("upgrade result %q, error %v", out, err)
	}
}
