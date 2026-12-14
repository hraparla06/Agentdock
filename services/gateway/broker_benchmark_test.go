package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

const (
	brokerContractBudget = 90 * time.Second
	brokerScenarioBudget = 60 * time.Second
	brokerSuiteBudget    = 15 * time.Minute
)

func brokerScenarioContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, brokerScenarioBudget)
}

func TestBrokerComparison(t *testing.T) {
	backend := os.Getenv("AGENTDOCK_BENCH_TRANSPORT")
	if backend == "" {
		t.Skip("requires the broker benchmark stack")
	}
	dsn := os.Getenv("AGENTDOCK_TEST_DATABASE_URL")
	db, err := newDatabase(dsn)
	if err != nil {
		t.Fatal(err)
	}
	key := uint64(time.Now().UnixNano()) & 0xffffffffff
	var counter uint64
	id := func() string {
		counter++
		return fmt.Sprintf("babe0000-0000-4000-8000-%012x", key+counter)
	}
	open := func(ctx context.Context) (eventTransport, error) {
		return openConfiguredTransport(ctx, db, backend, os.Getenv("AGENTDOCK_BENCH_ENDPOINT"))
	}
	suite, stopSuite := context.WithTimeout(context.Background(), brokerSuiteBudget)
	defer stopSuite()
	ctx, stopContract := context.WithTimeout(suite, brokerContractBudget)
	defer stopContract()
	broker, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { broker.Close() }()
	next := func(ctx context.Context) (*eventDelivery, error) {
		for {
			item, err := broker.Pull(ctx)
			if err != nil || item != nil {
				return item, err
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	marker := id()
	if err := broker.Publish(ctx, marker, []byte(marker)); err != nil {
		t.Fatal(err)
	}
	first, err := next(ctx)
	if err != nil || string(first.Payload) != marker {
		t.Fatalf("first delivery: %+v %v", first, err)
	}
	broker.Close()
	resumed, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	broker = resumed
	first, err = next(ctx)
	if err != nil || string(first.Payload) != marker {
		t.Fatalf("unsettled delivery after restart: %+v %v", first, err)
	}
	if err := first.ack(ctx); err != nil {
		t.Fatal(err)
	}
	unique := id()
	if err := broker.Publish(ctx, unique, []byte(unique)); err != nil {
		t.Fatal(err)
	}
	if err := broker.Publish(ctx, unique, []byte(unique)); err != nil {
		t.Fatal(err)
	}
	end := id()
	if err := broker.Publish(ctx, end, []byte(end)); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	duplicates := 0
	for {
		message, err := next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		value := string(message.Payload)
		if err := message.ack(ctx); err != nil {
			t.Fatal(err)
		}
		if value == end {
			break
		}
		if value != unique {
			t.Fatalf("unexpected contract event %q", value)
		}
		if seen[value] {
			duplicates++
		}
		seen[value] = true
	}
	if len(seen) != 1 {
		t.Fatal("duplicate delivery contract lost an event")
	}
	fmt.Printf("BROKER_SAMPLE {\"backend\":%q,\"contract_duplicate_deliveries\":%d}\n", backend, duplicates)

	stopContract()
	const count = 64
	for round := 1; round <= 3; round++ {
		for _, scenario := range []string{"steady", "burst", "slow-consumer", "recovery"} {
			if !t.Run(fmt.Sprintf("%s/round-%d", scenario, round), func(t *testing.T) {
				ctx, cancel := brokerScenarioContext(suite)
				producerDone := make(chan struct{})
				defer func() {
					cancel()
					<-producerDone
				}()
				var mutex sync.Mutex
				sentAt := make(map[string]time.Time, count)
				maxBacklog, received := 0, 0
				latencies := make([]int64, 0, count)
				ids := make([]string, count)
				for i := range ids {
					ids[i] = id()
				}
				began := time.Now()
				published := make(chan error, 1)
				publish := func() {
					defer close(producerDone)
					for _, key := range ids {
						mutex.Lock()
						sentAt[key] = time.Now()
						maxBacklog = max(maxBacklog, len(sentAt)-received)
						mutex.Unlock()
						payload := make([]byte, 512)
						copy(payload, key)
						if err := broker.Publish(ctx, key, payload); err != nil {
							published <- err
							cancel()
							return
						}
						if scenario == "steady" {
							select {
							case <-ctx.Done():
								published <- ctx.Err()
								return
							case <-time.After(10 * time.Millisecond):
							}
						}
					}
					published <- nil
				}
				waited := false
				if scenario == "recovery" {
					publish()
					waited = true
					if err := <-published; err != nil {
						t.Fatal(err)
					}
					broker.Close()
					replacement, err := open(ctx)
					if err != nil {
						t.Fatal(err)
					}
					broker = replacement
				} else {
					go publish()
				}
				uniqueSeen := make(map[string]bool, count)
				for len(uniqueSeen) < count {
					message, err := next(ctx)
					if err != nil {
						select {
						case sendErr := <-published:
							if sendErr != nil {
								t.Fatal(sendErr)
							}
						default:
						}
						t.Fatal(err)
					}
					if len(message.Payload) != 512 {
						t.Fatal("unexpected benchmark payload size")
					}
					key := string(message.Payload[:36])
					mutex.Lock()
					sent, exists := sentAt[key]
					if !uniqueSeen[key] {
						received++
					}
					mutex.Unlock()
					if !exists {
						t.Fatalf("unexpected benchmark event %s", key)
					}
					if scenario == "slow-consumer" {
						time.Sleep(20 * time.Millisecond)
					}
					if err := message.ack(ctx); err != nil {
						t.Fatal(err)
					}
					if !uniqueSeen[key] {
						latencies = append(latencies, time.Since(sent).Microseconds())
						uniqueSeen[key] = true
					}
				}
				if !waited {
					if err := <-published; err != nil {
						t.Fatal(err)
					}
				}
				slices.Sort(latencies)
				result := map[string]any{"backend": backend, "round": round, "scenario": scenario, "messages": count,
					"messages_per_sec": float64(count) / time.Since(began).Seconds(), "p95_us": latencies[(95*count+99)/100-1],
					"p99_us": latencies[(99*count+99)/100-1], "max_unsettled": maxBacklog, "os": runtime.GOOS, "arch": runtime.GOARCH}
				data, err := json.Marshal(result)
				if err != nil {
					t.Fatal(err)
				}
				fmt.Printf("BROKER_SAMPLE %s\n", data)
			}) {
				return
			}
		}
	}
}
