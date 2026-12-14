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
    compose --profile workers down --volumes >/dev/null || status=1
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
docker run --rm --network "${COMPOSE_PROJECT_NAME}_default" \
    --env 'AGENTDOCK_TEST_DATABASE_URL=postgresql://agentdock:agentdock-local@postgres:5432/agentdock?sslmode=disable' \
    agentdock-integration:local -test.run '^Test(ExecutionStorage|WorkerLeases)Integration$' -test.v

curl -fsS --max-time 5 -H 'Content-Type: application/json' \
    --data '{"id":"smoke","definition":{}}' "http://$gateway/v1/workflows" >/dev/null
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

compose exec -T postgres psql -X -q -v ON_ERROR_STOP=1 -U agentdock -d agentdock <<'SQL'
INSERT INTO agentdock.tasks (tenant_id, run_id, state, requirements)
SELECT 'local', id, 'QUEUED', ARRAY['fixture']
FROM agentdock.workflow_runs
CROSS JOIN generate_series(1, 8)
WHERE tenant_id = 'local' AND workflow_id = 'smoke';
SQL
compose --profile workers up --detach --no-build --scale fixture-worker=2 fixture-worker
tries=0
while :; do
    completed=$(compose exec -T postgres psql -X -Atq -v ON_ERROR_STOP=1 -U agentdock \
        -d agentdock -c "SELECT count(*) FROM agentdock.tasks t JOIN agentdock.workflow_runs r ON (t.tenant_id,t.run_id) = (r.tenant_id,r.id) WHERE t.tenant_id='local' AND r.workflow_id='smoke' AND t.state='SUCCEEDED'")
    if [ "$completed" = 8 ]; then break; fi
    tries=$((tries + 1))
    if [ "$tries" -ge 30 ]; then
        compose --profile workers logs fixture-worker >&2
        exit 1
    fi
    sleep 1
done
printf 'Fixture replicas completed all eight queued tasks\n'
compose --profile workers stop fixture-worker

compose stop postgres
wait_for_status readyz 503
wait_for_status healthz 200
compose start postgres
wait_for_status readyz 200
[ "$(curl -fsS --max-time 5 "http://$gateway/v1/runs/$run")" = "$first" ]
printf 'Run survived the PostgreSQL restart\n'
