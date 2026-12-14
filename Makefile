.PHONY: build test test-unit test-race test-integration ci up down demo

build:
	go build -trimpath -o build/agentdock ./services/gateway

test: test-unit

test-unit:
	go test -count=1 ./services/gateway/... ./packages/protocol/proto/...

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

demo: test-integration
