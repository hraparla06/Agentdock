package main

import (
	"strings"
	"testing"
	"time"
)

func TestExecutionEventEnvelopeValidation(t *testing.T) {
	const good = `{"schema_version":1,"event_id":"11111111-1111-4111-8111-111111111111","tenant_id":"local","run_id":"22222222-2222-4222-8222-222222222222","sequence":4,"event_type":"task.checkpointed","occurred_at":"2026-12-14T16:00:00Z","payload":{}}`
	if _, err := decodeExecutionEvent([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		strings.Replace(good, `"schema_version":1`, `"schema_version":2`, 1),
		strings.Replace(good, `"sequence":4`, `"sequence":0`, 1),
		strings.Replace(good, `"payload":{}`, `"payload":[]`, 1),
		good + "{}",
	} {
		if _, err := decodeExecutionEvent([]byte(invalid)); err == nil {
			t.Fatalf("accepted invalid envelope: %s", invalid)
		}
	}
}

func TestOutboxBackoffIsBounded(t *testing.T) {
	for attempt, want := range map[int]time.Duration{1: time.Second, 2: 2 * time.Second, 6: 32 * time.Second, 256: time.Minute} {
		if got := eventRetryDelay(attempt); got != want {
			t.Fatalf("attempt %d got %v, want %v", attempt, got, want)
		}
	}
}
