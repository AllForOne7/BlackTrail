#!/bin/sh
# Restores a backup made by backup.sh over the running stack: the database is
# replaced and so are the stored files. Whatever is there now is lost, so the
# script takes a backup of the current state first and refuses without --yes.
#
#   sh scripts/restore.sh backups/20261215T020000Z --yes
#
# The same script restores a test copy: set BLACKTRAIL_PROJECT to another
# project name (see restore-test.sh, which does exactly that).
. "$(dirname "$0")/lib.sh"

[ $# -ge 1 ] || die "usage: sh scripts/restore.sh <backup directory> --yes"
src=$1
[ "${2:-}" = "--yes" ] || die "this replaces the database and the files; run again with --yes after reading docs/backup.md"
[ -d "$src" ] || die "no such directory: $src"
src=$(cd "$src" && pwd)

keep_proxy

say "checking the backup"
dc up -d --wait db > /dev/null
verify_backup "$src" || die "the backup did not pass the check; nothing was changed"

want=$(sed -n 's/^answer_key_fingerprint //p' "$src/manifest.txt")
have=$(key_fingerprint)
if [ -n "$want" ] && [ "$want" != "none" ] && [ "$want" != "$have" ] && [ "$want" != "$(key_fingerprint_crlf)" ]; then
  die "BLACKTRAIL_ANSWER_KEY in .env is not the key of this backup; with another key every stored answer would stop matching. Put the right key into .env and run again"
fi

# A stopped or crashed application is exactly when this copy matters (say, after a failed
# update), so it is made when the container exists, whether it runs or not.
if [ "${BACKUP_SKIP_SAFETY:-0}" != 1 ] && [ -n "$(dc ps -aq api)" ]; then
  say "making a backup of the current state first"
  BACKUP_PRUNE=0 sh "$ROOT/scripts/backup.sh" || die "the safety backup failed; nothing was changed (set BACKUP_SKIP_SAFETY=1 to go on without it)"
fi

say "stopping the application"
dc stop api > /dev/null 2>&1 || true

say "restoring the database"
psql_owner() { dc exec -T db psql -v ON_ERROR_STOP=1 -U blacktrail_owner -d postgres "$@"; }
psql_owner -c 'DROP DATABASE IF EXISTS blacktrail WITH (FORCE)' > /dev/null
psql_owner -c 'CREATE DATABASE blacktrail OWNER blacktrail_owner' > /dev/null
psql_owner -c 'REVOKE ALL ON DATABASE blacktrail FROM PUBLIC' -c 'GRANT CONNECT ON DATABASE blacktrail TO blacktrail_app' > /dev/null
dc exec -T db pg_restore -U blacktrail_owner -d blacktrail --exit-on-error --no-owner < "$src/db.dump"

say "restoring the files"
# The volume is replaced by a new one: the container has no shell to empty it.
dc rm -f api > /dev/null 2>&1 || true
proj=$(dc config --format json 2>/dev/null | sed -n 's/^  "name": "\(.*\)",$/\1/p' | head -n 1)
[ -n "$proj" ] || proj=${BLACKTRAIL_PROJECT:-blacktrail}
docker volume rm "${proj}_blacktrail_uploads" > /dev/null 2>&1 || true
dc create api > /dev/null
api=$(dc ps -aq api)
[ -s "$src/files.tar" ] && docker cp - "$api:/data" < "$src/files.tar"

say "checking the result"
dc run --rm --no-deps api admin files verify || die "some records have no file; see the list above"

if [ "${BLACKTRAIL_NO_START:-0}" != 1 ]; then
  # A backup from before an update has the older schema: bring it up to date,
  # or the application would refuse to start.
  dc -f compose.yml -f compose.migrate.yml run --rm --no-deps api migrate || die "the data is restored, but the migrations failed; see docs/deploy.md"
  dc up -d api > /dev/null
  say "the application is running again"
fi
say "restored from $src"
