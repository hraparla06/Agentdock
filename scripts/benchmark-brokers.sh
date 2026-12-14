#!/bin/sh
set -eu

docker info --format '{{.ServerVersion}}' >/dev/null
results="$(pwd)/build/broker-bench/$(date -u +%Y%m%dT%H%M%SZ)-$$"
mkdir -p "$results"
export COMPOSE_PROJECT_NAME="agentdock-brokers-$$"
compose() { docker compose --profile core --profile events --profile kafka "$@"; }
sampler=
cleanup() {
    if [ -n "$sampler" ]; then kill "$sampler" 2>/dev/null || true; fi
    compose down --volumes >/dev/null
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

{
    uname -a
    if command -v sysctl >/dev/null 2>&1; then sysctl -n machdep.cpu.brand_string 2>/dev/null || true; fi
    docker info --format 'Docker Engine {{.ServerVersion}} {{.Architecture}} CPUs={{.NCPU}} bytes={{.MemTotal}}'
    git rev-parse HEAD
} > "$results/environment.txt"
docker build --target integration --tag agentdock-broker-bench:local --file services/gateway/Dockerfile .
compose up --detach --build migrate
compose wait migrate

nats_started=false
for backend in ${BROKER_BACKENDS:-postgres nats kafka}; do
    endpoint=
    component=postgres
    case "$backend" in
        postgres) ;;
        nats)
            compose up --detach nats
            nats_started=true
            endpoint=nats://nats:4222
            component=nats
            ;;
        kafka)
            if [ "$nats_started" = true ]; then compose stop nats; nats_started=false; fi
            compose up --detach redpanda
            tries=0
            until compose exec -T redpanda rpk topic create agentdock-events-v1 --partitions 1 --replicas 1 -X brokers=redpanda:9092; do
                tries=$((tries+1))
                [ "$tries" -lt 30 ] || exit 1
                sleep 1
            done
            endpoint=http://redpanda:8082
            component=redpanda
            ;;
        *) printf 'Unknown broker backend: %s\n' "$backend" >&2; exit 2 ;;
    esac
    id=$(compose ps -q "$component")
    (
        while :; do
            date -u +%Y-%m-%dT%H:%M:%SZ
            docker stats --no-stream --format '{{json .}}' "$id" || true
            sleep 1
        done
    ) > "$results/$backend-resources.log" &
    sampler=$!
    status=0
    docker run --rm --network "${COMPOSE_PROJECT_NAME}_default" \
        --env 'AGENTDOCK_TEST_DATABASE_URL=postgresql://agentdock:agentdock-local@postgres:5432/agentdock?sslmode=disable' \
        --env "AGENTDOCK_BENCH_TRANSPORT=$backend" --env "AGENTDOCK_BENCH_ENDPOINT=$endpoint" \
        agentdock-broker-bench:local -test.run '^TestBrokerComparison$' -test.timeout 16m -test.v > "$results/$backend.log" 2>&1 || status=$?
    kill "$sampler" 2>/dev/null || true
    wait "$sampler" 2>/dev/null || true
    sampler=
    sed -n 's/^BROKER_SAMPLE //p' "$results/$backend.log" | tee "$results/$backend.jsonl"
    if [ "$status" -ne 0 ]; then
        cat "$results/$backend.log" >&2
        printf 'Partial broker results: %s\n' "$results" >&2
        exit "$status"
    fi
done
printf 'Broker benchmark results: %s\n' "$results"
