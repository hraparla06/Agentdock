package main

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestPostgresTransportIntegration(t *testing.T) {
	dsn := os.Getenv("AGENTDOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := newDatabase(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	first := postgresTransport{db: db, consumer: "transport-test"}
	const id = "11111111-1234-4111-8111-111111111111"
	if err := first.Publish(ctx, id, []byte(`{"test":1}`)); err != nil {
		t.Fatal(err)
	}
	delivery, err := first.Pull(ctx)
	if err != nil || delivery == nil {
		t.Fatalf("pull: %+v %v", delivery, err)
	}
	first.Close()
	restarted := postgresTransport{db: db, consumer: "transport-test"}
	delivery, err = restarted.Pull(ctx)
	if err != nil || delivery == nil || string(delivery.Payload) != `{"test":1}` {
		t.Fatalf("replay: %+v %v", delivery, err)
	}
	if err := delivery.ack(ctx); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Publish(ctx, id, []byte(`{"test":1}`)); err != nil {
		t.Fatal(err)
	}
	if leftover, err := restarted.Pull(ctx); leftover != nil || err != nil {
		t.Fatalf("replayed publication produced another item: %+v %v", leftover, err)
	}
}
