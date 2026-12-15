package main

import (
	"context"
	"os"
	"testing"
	"time"
)

func BenchmarkPostgresSubprocess(b *testing.B) {
	dsn := os.Getenv("AGENTDOCK_TEST_DATABASE_URL")
	if dsn == "" {
		b.Skip("requires the integration PostgreSQL URL")
	}
	db, err := newDatabase(dsn)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, err := db.query(ctx, "SELECT 1;")
		cancel()
		if err != nil || string(out) != "1" {
			b.Fatalf("health query: %q %v", out, err)
		}
	}
}
