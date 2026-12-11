#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
docker run --rm --network none --user postgres \
    -v "$PWD/sql/migrations:/migrations:ro" \
    --entrypoint sh postgres:18-alpine -ec '
        initdb -D /tmp/testdb >/dev/null
        pg_ctl -D /tmp/testdb -o "-k /tmp" -w start >/dev/null
        for direction in up down up; do
            psql -h /tmp -v ON_ERROR_STOP=1 -1 -f "/migrations/000001_init.$direction.sql"
        done
    '
