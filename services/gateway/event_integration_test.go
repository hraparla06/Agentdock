package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

type unavailablePublisher struct{}

func (unavailablePublisher) Publish(context.Context, string, []byte) error {
	return errors.New("broker unavailable")
}

func TestEventDeliveryIntegration(t *testing.T) {
	dsn, endpoint := os.Getenv("AGENTDOCK_TEST_DATABASE_URL"), os.Getenv("AGENTDOCK_TEST_NATS_URL")
	if dsn == "" || endpoint == "" {
		t.Skip("requires isolated PostgreSQL and JetStream")
	}
	db, err := newDatabase(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
	defer cancel()
	query := func(sql string) string {
		t.Helper()
		out, err := db.query(ctx, sql)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	query(`
INSERT INTO agentdock.tenants (id) VALUES ('event-test');
INSERT INTO agentdock.workflows (tenant_id,id) VALUES ('event-test','fixture');
INSERT INTO agentdock.workflow_versions (tenant_id,workflow_id,version,definition) VALUES ('event-test','fixture',1,'{}');
INSERT INTO agentdock.workflow_runs (tenant_id,id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES ('event-test','baaaaaaa-1111-4111-8111-111111111111','fixture',1,repeat('a',64),'test');
BEGIN;
INSERT INTO agentdock.execution_events (tenant_id,run_id,seq,event_type)
VALUES ('event-test','baaaaaaa-1111-4111-8111-111111111111',1,'task.rolled_back');
ROLLBACK;
`)
	if got := query("SELECT count(*) FROM agentdock.execution_outbox WHERE tenant_id='event-test';"); got != "0" {
		t.Fatalf("outbox message escaped rollback: %s", got)
	}
	query(`INSERT INTO agentdock.execution_events (tenant_id,run_id,seq,event_type)
VALUES ('event-test','baaaaaaa-1111-4111-8111-111111111111',2,'task.done');
UPDATE agentdock.execution_outbox SET available_at='2000-01-01' WHERE tenant_id='event-test';`)
	if worked, err := relayEvent(ctx, db, unavailablePublisher{}); !worked || err == nil {
		t.Fatalf("did not exercise failed publish: %t %v", worked, err)
	}
	if got := query(`SELECT count(*) FROM agentdock.execution_outbox WHERE tenant_id='event-test'
AND attempts=1 AND published_at IS NULL AND dead_at IS NULL AND available_at>'2000-01-01';`); got != "1" {
		t.Fatalf("broker outage did not leave pending retry: %s", got)
	}
	query("UPDATE agentdock.execution_outbox SET available_at='2000-01-01' WHERE tenant_id='event-test';")
	open := func() *eventBroker {
		t.Helper()
		for range 15 {
			broker, err := openEventBroker(ctx, endpoint)
			if err == nil {
				return broker
			}
			if ctx.Err() != nil {
				t.Fatal(err)
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatal("JetStream could not be reached")
		return nil
	}
	broker := open()
	defer broker.Close()
	lease, err := db.claimEvent(ctx)
	if err != nil || lease == nil {
		t.Fatalf("claim: %+v %v", lease, err)
	}
	if err := broker.Publish(ctx, lease.ID, lease.Envelope); err != nil {
		t.Fatal(err)
	}
	query(`UPDATE agentdock.execution_outbox SET lease_until=clock_timestamp()-interval '1 second'
WHERE tenant_id='event-test';`)
	if ok, err := db.settleEvent(ctx, *lease, "published", 0); ok || err != nil {
		t.Fatalf("expired relay settled event: %t %v", ok, err)
	}
	if ok, err := relayEvent(ctx, db, broker); !ok || err != nil {
		t.Fatalf("relay recovery: %t %v", ok, err)
	}

	pull := func(b *eventBroker) *eventDelivery {
		t.Helper()
		for ctx.Err() == nil {
			item, err := b.Pull(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if item != nil {
				return item
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("timed out waiting for JetStream delivery")
		return nil
	}
	first := pull(broker)
	event, err := decodeExecutionEvent(first.Payload)
	if err != nil || event.ID != lease.ID {
		t.Fatalf("wrong delivery: %+v %v", event, err)
	}
	if advanced, err := db.receiveEvent(ctx, wakeConsumer, event); !advanced || err != nil {
		t.Fatalf("initial inbox: %t %v", advanced, err)
	}
	// Simulate a consumer disappearing after its database commit and before its ACK.
	broker.Close()
	resumed := open()
	defer resumed.Close()
	again := pull(resumed)
	if string(again.Payload) != string(first.Payload) {
		t.Fatal("unexpected redelivery")
	}
	wake := make(chan struct{}, 1)
	if err := consumeWake(ctx, db, again, wake); err != nil {
		t.Fatal(err)
	}
	if len(wake) != 0 {
		t.Fatal("duplicate delivery produced a second wake")
	}

	stale := event
	stale.ID = "baaaaaaa-2222-4222-8222-222222222222"
	stale.Sequence = 1
	if advanced, err := db.receiveEvent(ctx, wakeConsumer, stale); advanced || err != nil {
		t.Fatalf("out-of-order event advanced watermark: %t %v", advanced, err)
	}
	if err := resumed.Publish(ctx, "poison-demo", []byte("{")); err != nil {
		t.Fatal(err)
	}
	if err := consumeWake(ctx, db, pull(resumed), wake); err != nil {
		t.Fatal(err)
	}
	if got := query("SELECT count(*) FROM agentdock.execution_event_rejections;"); got != "1" {
		t.Fatalf("poison rejection count: %s", got)
	}
}
