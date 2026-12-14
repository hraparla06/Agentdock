package main

import (
	"context"
	"errors"
	"log"
	"time"
)

const wakeConsumer = "worker-wakeup-v1"

type eventPublisher interface {
	Publish(context.Context, string, []byte) error
}

func relayEvent(ctx context.Context, db database, broker eventPublisher) (bool, error) {
	lease, err := db.claimEvent(ctx)
	if err != nil || lease == nil {
		return false, err
	}
	event, err := decodeExecutionEvent(lease.Envelope)
	if err != nil || event.ID != lease.ID {
		_, storeErr := db.settleEvent(ctx, *lease, "poison", 0)
		return true, storeErr
	}
	publishCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	err = broker.Publish(publishCtx, lease.ID, lease.Envelope)
	cancel()
	if err != nil {
		_, storeErr := db.settleEvent(ctx, *lease, "retry", eventRetryDelay(lease.Attempts))
		return true, errors.Join(err, storeErr)
	}
	_, err = db.settleEvent(ctx, *lease, "published", 0)
	return true, err
}

func consumeWake(ctx context.Context, db database, delivery *eventDelivery, wake chan<- struct{}) error {
	event, err := decodeExecutionEvent(delivery.Payload)
	if err != nil {
		if err := db.rejectEvent(ctx, wakeConsumer, delivery.Payload); err != nil {
			return err
		}
		return delivery.reject(ctx)
	}
	advance, err := db.receiveEvent(ctx, wakeConsumer, event)
	if err != nil {
		return err
	}
	if advance {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	return delivery.ack(ctx)
}

func eventBrokerLoop(ctx context.Context, db database, backend, endpoint string, consume bool, step func(context.Context, eventTransport) (bool, error)) {
	var broker eventTransport
	defer func() {
		if broker != nil {
			broker.Close()
		}
	}()
	for ctx.Err() == nil {
		op, cancel := context.WithTimeout(ctx, 8*time.Second)
		var err error
		if broker == nil {
			if backend == "kafka" && !consume {
				broker, err = newKafkaTransport(endpoint)
			} else {
				broker, err = openConfiguredTransport(op, db, backend, endpoint)
			}
		}
		worked := false
		if err == nil {
			worked, err = step(op, broker)
		}
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Printf("event broker retry: %v", err)
			if broker != nil {
				broker.Close()
				broker = nil
			}
		}
		if err != nil || !worked {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}
}

func runEventRelay(ctx context.Context, db database, backend, endpoint string) {
	eventBrokerLoop(ctx, db, backend, endpoint, false, func(ctx context.Context, broker eventTransport) (bool, error) {
		return relayEvent(ctx, db, broker)
	})
}

func runWakeConsumer(ctx context.Context, db database, backend, endpoint string, wake chan<- struct{}) {
	eventBrokerLoop(ctx, db, backend, endpoint, true, func(ctx context.Context, broker eventTransport) (bool, error) {
		delivery, err := broker.Pull(ctx)
		if err != nil || delivery == nil {
			return false, err
		}
		return true, consumeWake(ctx, db, delivery, wake)
	})
}
