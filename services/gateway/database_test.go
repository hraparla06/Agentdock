package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDatabaseConfiguration(t *testing.T) {
	db, err := newDatabase("postgresql://agentdock:s%40cret@postgres:5432/agentdock?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(db.env, "\n"); !strings.Contains(got, "PGPASSWORD=s@cret") || !strings.Contains(got, "PGDATABASE=agentdock") {
		t.Fatal("URI fields did not reach libpq configuration")
	}
	for _, invalid := range []string{"", "http://postgres/db", "postgresql://postgres/", "postgresql://postgres/a/b", "postgresql://postgres/db?unknown=x", "postgresql://postgres:99999/db", "postgresql://postgres/db?sslmode=invalid"} {
		if _, err := newDatabase(invalid); err == nil {
			t.Errorf("accepted invalid database URI %q", invalid)
		}
	}
}

func TestMigrationOrderingAndLedger(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"0002_second.sql": "SELECT 2;",
		"0001_first.sql":  "SELECT 1;",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	script, err := migrationScript(dir)
	if err != nil {
		t.Fatal(err)
	}
	first, second := strings.Index(script, "SELECT 1;"), strings.Index(script, "SELECT 2;")
	if first < 0 || second <= first || !strings.Contains(script, "pg_advisory_xact_lock") || !strings.Contains(script, "checksum") || !strings.HasSuffix(script, "COMMIT;\n") {
		t.Fatal("migration ordering, locking, or ledger missing")
	}
	if err := os.WriteFile(filepath.Join(dir, "0001_duplicate.sql"), []byte("SELECT 3;"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := migrationScript(dir); err == nil {
		t.Fatal("accepted duplicate migration version")
	}
}

func TestDatabaseClientDoesNotInheritConnectionSettings(t *testing.T) {
	dir := t.TempDir()
	client := filepath.Join(dir, "psql")
	if err := os.WriteFile(client, []byte(`#!/bin/sh
set -eu
[ "$PGHOST" = postgres ]
[ "$PGUSER" = agentdock ]
[ "$PGPASSWORD" = 's@cret' ]
[ "$PGDATABASE" = agentdock ]
[ "$PGSSLMODE" = disable ]
[ -z "${PGHOSTADDR-}" ]
[ -z "${PGOPTIONS-}" ]
[ "$*" = "-X -w -q -v ON_ERROR_STOP=1 -f -" ]
[ "$(cat)" = "SELECT 1;" ]
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PGHOSTADDR", "203.0.113.10")
	t.Setenv("PGOPTIONS", "-c statement_timeout=1")
	db, err := newDatabase("postgresql://agentdock:s%40cret@postgres/agentdock?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := db.PingContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
}
