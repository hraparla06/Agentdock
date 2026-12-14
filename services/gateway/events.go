package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
	"unicode/utf8"
)

const maxEventBytes = 256 << 10

type executionEvent struct {
	Version    int            `json:"schema_version"`
	ID         string         `json:"event_id"`
	Tenant     string         `json:"tenant_id"`
	Run        string         `json:"run_id"`
	Sequence   int64          `json:"sequence"`
	Kind       string         `json:"event_type"`
	OccurredAt time.Time      `json:"occurred_at"`
	Payload    map[string]any `json:"payload"`
}

func decodeExecutionEvent(raw []byte) (executionEvent, error) {
	var event executionEvent
	if len(raw) > maxEventBytes || !utf8.Valid(raw) {
		return event, errors.New("invalid execution event size or encoding")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	if err := decoder.Decode(&event); err != nil {
		return event, err
	}
	if decoder.Decode(new(any)) != io.EOF || event.Version != 1 || !runID.MatchString(event.ID) ||
		!runID.MatchString(event.Run) || event.Sequence < 1 || event.OccurredAt.IsZero() ||
		len(event.Tenant) < 1 || utf8.RuneCountInString(event.Tenant) > 128 ||
		len(event.Kind) < 1 || utf8.RuneCountInString(event.Kind) > 128 || event.Payload == nil {
		return event, errors.New("invalid execution event envelope")
	}
	return event, nil
}

type outboxLease struct {
	ID       string          `json:"id"`
	Token    string          `json:"token"`
	Attempts int             `json:"attempts"`
	Envelope json.RawMessage `json:"envelope"`
}

func eventRetryDelay(attempt int) time.Duration {
	exp := min(max(attempt-1, 0), 6)
	return min(time.Second<<exp, time.Minute)
}

func (db database) claimEvent(ctx context.Context) (*outboxLease, error) {
	out, err := db.query(ctx, "SELECT agentdock.claim_execution_event();")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	var lease outboxLease
	if err := json.Unmarshal(out, &lease); err != nil {
		return nil, err
	}
	return &lease, nil
}

func (db database) settleEvent(ctx context.Context, lease outboxLease, disposition string, delay time.Duration) (bool, error) {
	out, err := db.query(ctx, fmt.Sprintf("SELECT agentdock.settle_execution_event(%s::uuid,%s::uuid,%s,%d);",
		sqlText(lease.ID), sqlText(lease.Token), sqlText(disposition), delay.Milliseconds()))
	return string(out) == "t", err
}

func (db database) receiveEvent(ctx context.Context, consumer string, event executionEvent) (bool, error) {
	out, err := db.query(ctx, fmt.Sprintf("SELECT agentdock.receive_execution_event(%s,%s::uuid,%s,%s::uuid,%d);",
		sqlText(consumer), sqlText(event.ID), sqlText(event.Tenant), sqlText(event.Run), event.Sequence))
	return string(out) == "t", err
}

func (db database) rejectEvent(ctx context.Context, consumer string, payload []byte) error {
	_, err := db.query(ctx, fmt.Sprintf("INSERT INTO agentdock.execution_event_rejections (consumer,digest) VALUES (%s,%s) ON CONFLICT DO NOTHING;",
		sqlText(consumer), sqlText(fmt.Sprintf("%x", sha256.Sum256(payload)))))
	return err
}
