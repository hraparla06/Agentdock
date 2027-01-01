#!/bin/sh
set -eu

docker info --format '{{.ServerVersion}}' >/dev/null
export COMPOSE_PROJECT_NAME="agentdock-research-rpc-$$"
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
compose up -d --build gateway
gateway=$(compose port gateway 8080)
attempt=0
until curl -fsS --max-time 2 "http://$gateway/readyz" >/dev/null; do
    attempt=$((attempt + 1))
    if [ "$attempt" -ge 30 ]; then
        compose logs --no-color gateway >&2
        exit 1
    fi
    sleep 1
done
sql() { compose exec -T postgres psql -X -Atq -v ON_ERROR_STOP=1 -U agentdock -d agentdock "$@"; }

export AGENTDOCK_WORKER_TOKEN=$(openssl rand -hex 32)
export AGENTDOCK_REAPER_TOKEN=$(openssl rand -hex 32)
digest=$(printf '%s' "$AGENTDOCK_WORKER_TOKEN" | openssl dgst -sha256 -r | cut -d ' ' -f1)
reaper_digest=$(printf '%s' "$AGENTDOCK_REAPER_TOKEN" | openssl dgst -sha256 -r | cut -d ' ' -f1)
sql -v reaper_digest="$reaper_digest" -v digest="$digest" <<'SQL'
INSERT INTO agentdock.workload_identities (token_hash, tenant_id, worker_id, capabilities, expires_at)
VALUES (decode(:'digest','hex'), 'local', 'smoke-research', ARRAY['local-research'],
        clock_timestamp() + interval '15 minutes');
INSERT INTO agentdock.workload_identities (token_hash, tenant_id, worker_id, can_reap, expires_at)
VALUES (decode(:'reaper_digest','hex'), 'local', 'smoke-research-reaper', true,
        clock_timestamp() + interval '15 minutes');
SQL

curl -fsS --max-time 10 -H 'Content-Type: application/json' \
    --data-binary '{"id":"research-smoke","version":1,"definition":{"tasks":[{"id":"research","type":"research","input":{"query":"checkpoint","limit":1}}]}}' \
    "http://$gateway/v1/workflows" >/dev/null
curl -fsS --max-time 10 -H 'Content-Type: application/json' -H 'Idempotency-Key: research-smoke' \
    --data-binary '{"workflow_version":1,"inputs":{}}' \
    "http://$gateway/v1/workflows/research-smoke/runs" >/dev/null
coordinator=$(compose run -d --no-deps gateway coordinator)
docker run --rm -e AGENTDOCK_WORKER_TOKEN --network "container:$coordinator" \
    --mount "type=bind,src=$PWD/docs/operations/worker-leases.md,dst=/sources/worker-leases.md,readonly" \
    --mount "type=bind,src=$PWD/tests/integration/research-recovery.py,dst=/test/research-recovery.py,readonly" \
    --entrypoint sh agentdock-worker-recovery:local -ec '
        python -m agentdock.corpus build /tmp/research.sqlite3 /sources/worker-leases.md
        exec python /test/research-recovery.py
    '

[ "$(sql -c "SELECT count(*) FROM agentdock.task_checkpoints;")" = 1 ]
sql -c "UPDATE agentdock.tasks SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE task_key='research';"
docker run --rm -e AGENTDOCK_REAPER_TOKEN --network "container:$coordinator" \
    --entrypoint python agentdock-worker-recovery:local -m agentdock.lease_reaper
docker run --rm -e AGENTDOCK_WORKER_TOKEN --network "container:$coordinator" \
    --entrypoint python agentdock-worker-recovery:local -m agentdock.research_runner \
    --worker-id smoke-research --index /tmp/research.sqlite3

[ "$(sql -c "SELECT state || ':' || attempt || ':' || (output #>> '{evidence,0,source}') FROM agentdock.tasks WHERE task_key='research';")" = 'SUCCEEDED:2:/sources/worker-leases.md' ]
[ "$(sql -c "SELECT count(*) FROM agentdock.task_checkpoints;")" = 1 ]
printf 'Python research worker replayed its saved citations without the original index\n'
