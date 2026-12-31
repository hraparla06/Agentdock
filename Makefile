.PHONY: build test test-unit test-python test-race test-integration test-e2e ci up down demo demo-recovery benchmark-scheduler benchmark-brokers

build:
	go build -trimpath -o build/agentdock ./services/gateway

test: test-unit

test-unit:
	go test -count=1 ./services/gateway/... ./packages/protocol/proto/...

test-python:
	PYTHONPATH=services/agent-runtime/src python3 -B -m unittest discover -s services/agent-runtime/tests

test-race:
	go test -race -count=1 ./services/gateway/... ./packages/protocol/proto/...

test-integration:
	sh scripts/smoke.sh

ci:
	docker compose --profile core config --quiet
	go vet ./services/gateway/... ./packages/protocol/proto/...
	$(MAKE) build test

up:
	docker compose --profile core up --build --detach

down:
	docker compose --profile core down

test-e2e: test-integration

demo: test-e2e

demo-recovery: test-e2e

benchmark-scheduler:
	go test ./services/gateway -run '^TestSchedulerFairnessBaseline$$' -bench '^BenchmarkSchedulerFairnessBaseline$$' -benchmem -v

benchmark-brokers:
	sh scripts/benchmark-brokers.sh
