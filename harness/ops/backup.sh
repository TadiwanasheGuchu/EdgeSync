#!/bin/sh
set -eu
if [ "$#" -ne 1 ]; then
    printf '%s\n' 'Usage: harness/ops/backup.sh <new-dump-path>' >&2
    exit 2
fi
umask 077
destination=$1
if [ -e "$destination" ] || [ -L "$destination" ]; then
    printf '%s\n' 'Backup destination already exists' >&2
    exit 2
fi
temporary=$(mktemp "$destination.partial.XXXXXX")
trap 'rm -f "$temporary"' EXIT
docker compose exec -T -u postgres db pg_dump -U postgres --format=custom --dbname=edgesync >"$temporary"
ln "$temporary" "$destination"
