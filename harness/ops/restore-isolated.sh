#!/bin/sh
set -eu
if [ "$#" -ne 2 ] || ! printf '%s\n' "$2" | grep -Eq '^edgesync_restore_[a-z0-9]{1,32}$'; then
    printf '%s\n' 'Usage: harness/ops/restore-isolated.sh <dump-path> <new-edgesync_restore_name>' >&2
    exit 2
fi
dump=$1
database=$2
test -s "$dump"
docker compose exec -T -u postgres db createdb -U postgres -O edgesync_migrator "$database"
docker compose exec -T -u postgres db pg_restore -U postgres --exit-on-error --single-transaction --dbname="$database" <"$dump"
