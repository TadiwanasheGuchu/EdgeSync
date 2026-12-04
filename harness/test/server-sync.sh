#!/bin/sh
set -eu

# Run against a local Compose stack with an isolated test database.
compose() { docker compose "$@"; }
temporary=$(mktemp -d)
database="edgesync_test_$(openssl rand -hex 5)"
binary="/tmp/$database.test"
created=false
cleanup() {
    if [ "$created" = true ]; then
        compose exec -T -u postgres db dropdb -U postgres --if-exists "$database"
        compose exec -T db rm -f "$binary"
    fi
    rm -rf "$temporary"
}
trap cleanup EXIT

case "$(docker info --format '{{.Architecture}}')" in
    x86_64|amd64) architecture=amd64 ;;
    aarch64|arm64) architecture=arm64 ;;
    *) printf '%s\n' "Unsupported Docker architecture" >&2; exit 1 ;;
esac
GOOS=linux GOARCH="$architecture" CGO_ENABLED=0 go test -c -o "$temporary/sync.test" ./internal/syncapi
chmod 755 "$temporary/sync.test"
container=$(compose ps -q db)
compose exec -T -u postgres db createdb -U postgres -O edgesync_migrator "$database"
created=true
compose run --rm --no-deps -e PGDATABASE="$database" migrate
docker cp "$temporary/sync.test" "$container:$binary"
compose exec -T -u postgres db sh -ec '
    EDGESYNC_INTEGRATION=1 PGHOST=127.0.0.1 PGPORT=5432 PGSSLMODE=disable PGUSER=edgesync_runtime PGDATABASE="$1" PGPASSWORD="$EDGESYNC_RUNTIME_PASSWORD" "$2" -test.v
' sh "$database" "$binary"
