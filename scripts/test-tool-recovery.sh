#!/bin/sh
set -eu
docker info --format '{{.ServerVersion}}' >/dev/null
export COMPOSE_PROJECT_NAME="agentdock-tool-rpc-$$"
export AGENTDOCK_HTTP_PORT=0
compose() { docker compose --profile core "$@"; }
coordinator=
volume="${COMPOSE_PROJECT_NAME}-effects"
cleanup() {
    if [ -n "$coordinator" ]; then docker rm -f "$coordinator" >/dev/null || true; fi
    docker volume rm "$volume" >/dev/null 2>&1 || true
    compose down --volumes >/dev/null
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
docker build -f tests/integration/worker-recovery.Dockerfile -t agentdock-worker-recovery:local .
compose up -d --build migrate
compose wait migrate
sql() { compose exec -T postgres psql -X -Atq -v ON_ERROR_STOP=1 -U agentdock -d agentdock "$@"; }
coordinator=$(compose run -d --no-deps gateway coordinator)
for phase in before-effect after-effect after-result; do
    run_id=$(sql -c 'SELECT gen_random_uuid();')
    sql -v run_id="$run_id" -v phase="$phase" <<'SQL'
INSERT INTO agentdock.workflows (tenant_id,id) VALUES ('local', :'phase');
INSERT INTO agentdock.workflow_versions (tenant_id,workflow_id,version,definition)
VALUES ('local',:'phase',1,'{}');
INSERT INTO agentdock.workflow_runs (tenant_id,id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES ('local',:'run_id',:'phase',1,repeat('a',64),:'phase');
INSERT INTO agentdock.tasks (tenant_id,run_id,task_key,state,task_definition,requirements)
VALUES ('local',:'run_id','count','QUEUED',
        '{"type":"fixture","input":{"count":7}}',ARRAY['tool-fixture']);
SQL
    docker volume create "$volume" >/dev/null
    run_worker() {
        docker run --rm --network "container:$coordinator" -v "$volume:/effects" \
            --entrypoint python agentdock-worker-recovery:local /test/tool-recovery.py "$1"
    }
    run_worker "$phase"
    sql -c "UPDATE agentdock.tasks SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE run_id='$run_id';"
    run_worker resume
    [ "$(sql -c "SELECT state || ':' || attempt FROM agentdock.tasks WHERE run_id='$run_id';")" = 'SUCCEEDED:2' ]
    [ "$(sql -c "SELECT result->>'count' FROM agentdock.tool_operations WHERE task_id IN (SELECT id FROM agentdock.tasks WHERE run_id='$run_id');")" = 7 ]
    printf 'Recovered from %s with one fixture effect\n' "$phase"
    docker volume rm "$volume" >/dev/null
done
