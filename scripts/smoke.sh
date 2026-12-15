#!/bin/sh
set -eu

export COMPOSE_PROJECT_NAME="agentdock-smoke-$$"
export AGENTDOCK_HTTP_PORT=0

compose() {
    docker compose --profile core "$@"
}

docker info --format '{{.ServerVersion}}' >/dev/null
cleanup() {
    status=$?
    trap - EXIT
    if [ "$status" -ne 0 ]; then
        compose logs --no-color >&2 || true
    fi
    compose --profile events --profile workers down --volumes >/dev/null || status=1
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

compose up --build --detach
gateway=$(compose port gateway 8080)

wait_for_status() {
    path=$1
    expected=$2
    attempts=0
    while [ "$attempts" -lt 30 ]; do
        actual=$(curl --silent --output /dev/null --write-out '%{http_code}' \
            --max-time 2 "http://$gateway/$path") || actual=000
        if [ "$actual" = "$expected" ]; then
            printf '%s returned %s\n' "$path" "$actual"
            return 0
        fi
        attempts=$((attempts + 1))
        sleep 1
    done
    printf '%s returned %s, expected %s\n' "$path" "$actual" "$expected" >&2
    return 1
}

wait_for_status healthz 200
wait_for_status readyz 200
compose run --rm migrate
rows=$(compose exec -T postgres psql -X -Atq -v ON_ERROR_STOP=1 -U agentdock \
    -d agentdock -c "SELECT count(*) FROM agentdock.schema_migrations WHERE version = '0001'")
[ "$rows" = 1 ]

compose exec -T postgres psql -X -q -v ON_ERROR_STOP=1 -U agentdock \
    -d agentdock < tests/integration/execution_constraints.sql
docker build --target integration --tag agentdock-integration:local \
    --file services/gateway/Dockerfile .
compose --profile events up --detach nats
docker run --rm --network "${COMPOSE_PROJECT_NAME}_default" \
    --env 'AGENTDOCK_TEST_NATS_URL=nats://nats:4222' \
    --env 'AGENTDOCK_TEST_DATABASE_URL=postgresql://agentdock:agentdock-local@postgres:5432/agentdock?sslmode=disable' \
    agentdock-integration:local -test.run '^Test(ExecutionStorage|WorkerLeases|WorkflowGraph|Checkpoint|ToolOperationLedger|WorkloadIdentity|Recovery|EventDelivery|PostgresTransport|Scheduler|SharedScheduler|Schedule|Trigger)Integration$' -test.v

if [ "${AGENTDOCK_BENCH_DATABASE:-0}" = 1 ]; then
    docker run --rm --network "${COMPOSE_PROJECT_NAME}_default" \
        --env 'AGENTDOCK_TEST_DATABASE_URL=postgresql://agentdock:agentdock-local@postgres:5432/agentdock?sslmode=disable' \
        agentdock-integration:local -test.run '^$' -test.bench '^BenchmarkPostgresSubprocess$' \
        -test.benchtime 30x -test.count 3 -test.benchmem
fi

curl -fsS --max-time 5 -H 'Content-Type: application/json' \
    --data-binary @examples/fixture-diamond.json "http://$gateway/v1/workflows" >/dev/null
submit() {
    curl "$@" --max-time 5 -H 'Content-Type: application/json' -H 'Idempotency-Key: smoke' \
        --data "$request" "http://$gateway/v1/workflows/smoke/runs"
}
request='{"workflow_version":1,"inputs":{"value":1}}'
first=$(submit -fsS)
[ "$(submit -fsS)" = "$first" ]
request='{"workflow_version":1,"inputs":{"value":2}}'
[ "$(submit -s -o /dev/null -w '%{http_code}')" = 409 ]
run=$(compose exec -T postgres psql -X -Atq -v ON_ERROR_STOP=1 -U agentdock \
    -d agentdock -c "SELECT id FROM agentdock.workflow_runs WHERE tenant_id='local' AND workflow_id='smoke'")
[ -n "$run" ]

compose --profile workers up --detach --no-build --scale fixture-worker=2 fixture-worker
tries=0
while :; do
    completed=$(compose exec -T postgres psql -X -Atq -v ON_ERROR_STOP=1 -U agentdock \
        -d agentdock -c "SELECT count(*) FROM agentdock.tasks t JOIN agentdock.workflow_runs r ON (t.tenant_id,t.run_id) = (r.tenant_id,r.id) WHERE t.tenant_id='local' AND r.workflow_id='smoke' AND t.state='SUCCEEDED'")
    if [ "$completed" = 4 ]; then break; fi
    tries=$((tries + 1))
    if [ "$tries" -ge 30 ]; then
        compose --profile workers logs fixture-worker >&2
        exit 1
    fi
    sleep 1
done
printf 'Fixture replicas completed all four DAG tasks\n'
compose --profile workers stop fixture-worker
final=$(curl -fsS --max-time 5 "http://$gateway/v1/runs/$run")
case "$final" in
    *'"state": "SUCCEEDED"'*) ;;
    *) printf 'Expected a successful run, got %s\n' "$final" >&2; exit 1 ;;
esac

recovery_sql() {
    compose exec -T postgres psql -X -Atq -v ON_ERROR_STOP=1 -U agentdock -d agentdock "$@"
}
recovery_sql <<'SQL'
INSERT INTO agentdock.workers (tenant_id,id,capacity,capabilities)
VALUES ('local','restart-smoke',1,ARRAY['fixture']);
INSERT INTO agentdock.workflow_runs
    (tenant_id,id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES ('local','88888888-8888-4888-8888-888888888888','smoke',1,repeat('c',64),'timer-restart');
INSERT INTO agentdock.tasks (tenant_id,run_id,state,task_definition,requirements)
VALUES ('local','88888888-8888-4888-8888-888888888888','QUEUED','{"type":"fixture"}',ARRAY['fixture']);
DO $$
DECLARE h jsonb;
BEGIN
    h := agentdock.claim_task('local','restart-smoke',10000,'fixture');
    h := agentdock.mutate_lease('local',(h->>'task_id')::uuid,'restart-smoke',
        (h->>'attempt')::int,(h->>'fence')::bigint,(h->>'version')::bigint,'start',0);
    h := agentdock.mutate_lease('local',(h->>'task_id')::uuid,'restart-smoke',
        (h->>'attempt')::int,(h->>'fence')::bigint,(h->>'version')::bigint,'timer',120000);
    IF h->>'state' IS DISTINCT FROM 'WAITING_TIMER' THEN
        RAISE EXCEPTION 'fixture did not park';
    END IF;
END;
$$;
SQL
deadline=$(recovery_sql -c "SELECT available_at FROM agentdock.tasks WHERE run_id='88888888-8888-4888-8888-888888888888' AND state='WAITING_TIMER'")
[ -n "$deadline" ]

compose stop postgres
wait_for_status readyz 503
wait_for_status healthz 200
compose start postgres
wait_for_status readyz 200
[ "$(curl -fsS --max-time 5 "http://$gateway/v1/runs/$run")" = "$final" ]
printf 'Run survived the PostgreSQL restart\n'

[ "$(recovery_sql -c "SELECT available_at FROM agentdock.tasks WHERE run_id='88888888-8888-4888-8888-888888888888' AND state='WAITING_TIMER'")" = "$deadline" ]
curl -fsS --max-time 5 -X POST "http://$gateway/v1/runs/88888888-8888-4888-8888-888888888888/cancel" >/dev/null
[ "$(recovery_sql -c "SELECT state FROM agentdock.workflow_runs WHERE id='88888888-8888-4888-8888-888888888888'")" = CANCELED ]
printf 'Timer survived the restart and cancellation released it\n'
