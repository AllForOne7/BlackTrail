#!/bin/sh
# Applies the migrations to a throwaway PostgreSQL container and checks the rules.
# Usage: sh test/schema/run.sh [image]
set -eu
cd "$(dirname "$0")/../.."
image=${1:-postgres:17}
name=blacktrail-schema-$$

docker run -d --rm --name "$name" --network none -e POSTGRES_HOST_AUTH_METHOD=trust "$image" >/dev/null
trap 'docker stop "$name" >/dev/null' EXIT
# TCP answers only once the initialisation restart is over.
tries=0
until docker exec "$name" pg_isready -q -h 127.0.0.1; do
    tries=$((tries + 1))
    [ "$tries" -lt 60 ] || { echo "postgres did not start" >&2; exit 1; }
    sleep 1
done

sql() { docker exec -i "$name" psql -U postgres -X -q -v ON_ERROR_STOP=1 "$@"; }
# Up runs the files in order, Down in reverse order, as goose does.
section() {
    if [ "$1" = Down ]; then files=$(ls -r migrations/*.sql); else files=$(ls migrations/*.sql); fi
    for f in $files; do awk -v want="$1" '/^-- \+goose (Up|Down)$/ {on = ($3 == want); next} on' "$f"; done
}

# up, down and up again: the rollback must leave nothing behind
section Up | sql
section Down | sql
left=$(sql -At -c "select count(*) from pg_class c join pg_namespace n on n.oid = c.relnamespace where n.nspname = 'public'")
[ "$left" = 0 ] || { echo "down left $left objects" >&2; exit 1; }
section Up | sql
sql < test/schema/checks.sql >/dev/null
echo "rules: ok"

# two admins demote each other at the same time: exactly one must succeed
sql -c "insert into users (handle, password_hash, role) values ('second', '\$argon2id\$x', 'admin')"
sql -c "begin; update users set role = 'student' where handle = 'root'; select pg_sleep(2); commit" >/dev/null &
first=$!
refusal=$(sql -c "select pg_sleep(0.7)" -c "update users set role = 'student' where handle = 'second'" 2>&1 >/dev/null || true)
case $refusal in
    *"last active admin"*) ;;
    *) echo "second demotion was not refused: $refusal" >&2; exit 1 ;;
esac
wait "$first"
[ "$(sql -At -c "select count(*) from users where role = 'admin' and active")" = 1 ] || { echo "no admin left" >&2; exit 1; }
echo "concurrent demotion: ok"
