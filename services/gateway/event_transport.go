package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

type eventTransport interface {
	eventPublisher
	Pull(context.Context) (*eventDelivery, error)
	Close()
}

type postgresTransport struct {
	db       database
	consumer string
}

func (t postgresTransport) Close() {}

func (t postgresTransport) Publish(ctx context.Context, id string, payload []byte) error {
	if !requestKey.MatchString(id) || len(payload) == 0 || len(payload) > maxEventBytes {
		return errors.New("invalid PostgreSQL transport event")
	}
	out, err := t.db.query(ctx, fmt.Sprintf("SELECT agentdock.publish_transport_event(%s,decode('%x','hex'));", sqlText(id), payload))
	if err == nil && string(out) != "t" {
		return errors.New("event ID already has a different payload")
	}
	return err
}

func (t postgresTransport) Pull(ctx context.Context) (*eventDelivery, error) {
	out, err := t.db.query(ctx, fmt.Sprintf(`
SELECT jsonb_build_object('position',position,'payload',encode(payload,'hex'))
FROM agentdock.transport_events
WHERE position > COALESCE((SELECT position FROM agentdock.transport_cursors WHERE consumer=%s),0)
ORDER BY position LIMIT 1;
`, sqlText(t.consumer)))
	if err != nil || len(out) == 0 {
		return nil, err
	}
	var row struct {
		Position int64
		Payload  string
	}
	if err := json.Unmarshal(out, &row); err != nil {
		return nil, err
	}
	payload, err := hex.DecodeString(row.Payload)
	if err != nil {
		return nil, err
	}
	settle := func(ctx context.Context) error {
		_, err := t.db.query(ctx, fmt.Sprintf(`
INSERT INTO agentdock.transport_cursors AS c (consumer,position) VALUES (%s,%d)
ON CONFLICT (consumer) DO UPDATE SET position=GREATEST(c.position,excluded.position);
`, sqlText(t.consumer), row.Position))
		return err
	}
	return &eventDelivery{Payload: payload, ack: settle, reject: settle}, nil
}

func openConfiguredTransport(ctx context.Context, db database, backend, endpoint string) (eventTransport, error) {
	switch backend {
	case "postgres":
		return postgresTransport{db: db, consumer: wakeConsumer}, nil
	case "nats":
		return openEventBroker(ctx, endpoint)
	case "kafka":
		return openKafkaTransport(ctx, db, endpoint, wakeConsumer)
	default:
		return nil, fmt.Errorf("unknown event transport %q", backend)
	}
}
