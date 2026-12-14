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
    compose down --volumes >/dev/null || status=1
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

compose stop postgres
wait_for_status readyz 503
wait_for_status healthz 200
compose start postgres
wait_for_status readyz 200
