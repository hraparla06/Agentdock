#!/bin/sh
set -eu
docker info --format '{{.ServerVersion}}' >/dev/null
export COMPOSE_PROJECT_NAME="agentdock-worker-rpc-$$"
export AGENTDOCK_HTTP_PORT=0
compose() { docker compose --profile core "$@"; }
coordinator=
cleanup() {
    if [ -n "$coordinator" ]; then docker rm -f "$coordinator" >/dev/null || true; fi
    compose down --volumes >/dev/null
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
docker build -f tests/integration/worker-recovery.Dockerfile -t agentdock-worker-recovery:local .
compose up -d --build migrate
compose wait migrate
sql() { compose exec -T postgres psql -X -Atq -v ON_ERROR_STOP=1 -U agentdock -d agentdock "$@"; }
sql <<'SQL'
INSERT INTO agentdock.workflows (tenant_id,id) VALUES ('local','rpc-smoke');
INSERT INTO agentdock.workflow_versions (tenant_id,workflow_id,version,definition)
VALUES ('local','rpc-smoke',1,'{}');
INSERT INTO agentdock.workflow_runs (tenant_id,id,workflow_id,workflow_version,request_hash,idempotency_key)
VALUES ('local','79797979-7979-4797-8797-797979797979','rpc-smoke',1,repeat('a',64),'rpc-smoke');
INSERT INTO agentdock.tasks (tenant_id,run_id,task_key,state,task_definition,requirements)
VALUES ('local','79797979-7979-4797-8797-797979797979','summary','QUEUED',
        '{"type":"fixture","input":{"prompt":"Summarize the fixture."}}',ARRAY['model-fixture']);
SQL
export AGENTDOCK_FIXTURE_TOKEN=$(openssl rand -hex 32)
export AGENTDOCK_REAPER_TOKEN=$(openssl rand -hex 32)
for worker in smoke-interrupt smoke-resume; do
    # Each worker gets a distinct secret, derived from a per-run random seed.
    token=$(printf '%s:%s' "$AGENTDOCK_FIXTURE_TOKEN" "$worker" | openssl dgst -sha256 -r | cut -d ' ' -f1)
    digest=$(printf '%s' "$token" | openssl dgst -sha256 -r | cut -d ' ' -f1)
    sql -v digest="$digest" -v worker="$worker" <<'SQL'
INSERT INTO agentdock.workload_identities (token_hash, tenant_id, worker_id, capabilities, expires_at)
VALUES (decode(:'digest','hex'), 'local', :'worker', ARRAY['model-fixture'], clock_timestamp() + interval '15 minutes');
SQL
done
digest=$(printf '%s' "$AGENTDOCK_REAPER_TOKEN" | openssl dgst -sha256 -r | cut -d ' ' -f1)
sql -v digest="$digest" <<'SQL'
INSERT INTO agentdock.workload_identities (token_hash, tenant_id, worker_id, can_reap, expires_at)
VALUES (decode(:'digest','hex'), 'local', 'smoke-reaper', true, clock_timestamp() + interval '15 minutes');
SQL
coordinator=$(compose run -d --no-deps gateway coordinator)
docker run --rm -e AGENTDOCK_FIXTURE_TOKEN -e AGENTDOCK_REAPER_TOKEN --network "container:$coordinator" agentdock-worker-recovery:local interrupt
[ "$(sql -c "SELECT count(*) FROM agentdock.task_checkpoints;")" = 1 ]
sql -c "UPDATE agentdock.tasks SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE run_id='79797979-7979-4797-8797-797979797979';"
docker run --rm -e AGENTDOCK_FIXTURE_TOKEN -e AGENTDOCK_REAPER_TOKEN --network "container:$coordinator" agentdock-worker-recovery:local resume
[ "$(sql -c "SELECT state || ':' || attempt || ':' || (output->>'summary') FROM agentdock.tasks WHERE run_id='79797979-7979-4797-8797-797979797979';")" = 'SUCCEEDED:2:recovered fixture' ]
[ "$(sql -c "SELECT count(*) FROM agentdock.task_checkpoints;")" = 1 ]
printf 'Python worker recovered through Go gRPC without a repeated model call\n'
