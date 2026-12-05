#!/bin/sh
set -eu
if [ "$#" -ne 1 ]; then
    printf '%s\n' 'Usage: harness/ops/package-console.sh <new-archive.tar.gz>' >&2
    exit 2
fi
destination=$1
if [ -e "$destination" ] || [ -L "$destination" ]; then
    printf '%s\n' 'Console archive already exists' >&2
    exit 2
fi
output=apps/console/.next
if [ ! -f "$output/standalone/apps/console/server.js" ] || [ ! -d "$output/static" ]; then
    printf '%s\n' 'Run npm run build:console before packaging' >&2
    exit 1
fi
temporary=$(mktemp -d)
archive=
cleanup() {
    rm -r "$temporary"
    if [ -n "$archive" ]; then rm -f "$archive"; fi
}
trap cleanup EXIT
archive=$(mktemp "$destination.partial.XXXXXX")
cp -R "$output/standalone/." "$temporary/"
mkdir -p "$temporary/apps/console/.next"
cp -R "$output/static" "$temporary/apps/console/.next/static"
tar -C "$temporary" -czf "$archive" .
ln "$archive" "$destination"
