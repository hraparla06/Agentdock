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
export AGENTDOCK_FIXTURE_TOKEN=$(openssl rand -hex 32)
export AGENTDOCK_REAPER_TOKEN=$(openssl rand -hex 32)
for worker in before-effect after-effect after-result resume; do
    # Each worker gets a distinct secret, derived from a per-run random seed.
    token=$(printf '%s:%s' "$AGENTDOCK_FIXTURE_TOKEN" "$worker" | openssl dgst -sha256 -r | cut -d ' ' -f1)
    digest=$(printf '%s' "$token" | openssl dgst -sha256 -r | cut -d ' ' -f1)
    sql -v digest="$digest" -v worker="$worker" <<'SQL'
INSERT INTO agentdock.workload_identities (token_hash, tenant_id, worker_id, capabilities, expires_at)
VALUES (decode(:'digest','hex'), 'local', :'worker', ARRAY['tool-fixture'], clock_timestamp() + interval '15 minutes');
SQL
done
digest=$(printf '%s' "$AGENTDOCK_REAPER_TOKEN" | openssl dgst -sha256 -r | cut -d ' ' -f1)
sql -v digest="$digest" <<'SQL'
INSERT INTO agentdock.workload_identities (token_hash, tenant_id, worker_id, can_reap, expires_at)
VALUES (decode(:'digest','hex'), 'local', 'smoke-reaper', true, clock_timestamp() + interval '15 minutes');
SQL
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
        docker run --rm -e AGENTDOCK_FIXTURE_TOKEN -e AGENTDOCK_REAPER_TOKEN --network "container:$coordinator" -v "$volume:/effects" \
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
