#!/bin/sh
# Proves that a backup can be restored, without touching the real stack: it
# builds a separate copy (its own project, database and volumes, no published
# ports), restores the backup into it, checks the data and removes the copy.
#
#   sh scripts/restore-test.sh backups/20261215T020000Z
#
# The test copy uses the passwords and the answer key of .env, like the real one.
. "$(dirname "$0")/lib.sh"

[ $# -eq 1 ] || die "usage: sh scripts/restore-test.sh <backup directory>"
src=$1
[ -d "$src" ] || die "no such directory: $src"

BLACKTRAIL_PROJECT=${BLACKTRAIL_TEST_PROJECT:-blacktrail-restoretest}
export BLACKTRAIL_PROJECT
# "down -v" below deletes volumes: it must never reach a project that is not the test's
# own. Only a name that says so is accepted, so neither the real project nor any other
# project on this machine can be named by mistake.
case "$BLACKTRAIL_PROJECT" in
  *restoretest*) ;;
  *) die "the name of the test project must contain \"restoretest\" (got \"$BLACKTRAIL_PROJECT\"): it is deleted with its volumes" ;;
esac
cleanup() {
  case "$BLACKTRAIL_PROJECT" in *restoretest*) ;; *) return 0 ;; esac
  dc down -v --remove-orphans > /dev/null 2>&1 || true
}
trap cleanup EXIT
# Some shells skip the EXIT trap when a signal ends the script: turn the signal into an exit.
trap 'exit 130' INT TERM HUP
cleanup

say "starting an empty copy as project $BLACKTRAIL_PROJECT"
BLACKTRAIL_NO_START=1 BACKUP_SKIP_SAFETY=1 sh "$ROOT/scripts/restore.sh" "$src" --yes

count() { dc exec -T db psql -U blacktrail_owner -d blacktrail -Atc "$1"; }
users=$(count "SELECT count(*) FROM users")
tasks=$(count "SELECT count(*) FROM tasks")
articles=$(count "SELECT count(*) FROM articles")
records=$(count "SELECT (SELECT count(*) FROM task_files) + (SELECT count(*) FROM article_images)")
migration=$(count "SELECT max(version_id) FROM goose_db_version")
say "restored: $users accounts, $tasks tasks, $articles articles, $records file records, migration $migration"

want_records=$(sed -n 's/^records_of_files //p' "$src/manifest.txt")
want_migration=$(sed -n 's/^migration //p' "$src/manifest.txt")
[ "$records" = "$want_records" ] || die "the backup says $want_records file records, the copy has $records"
[ "$migration" = "$want_migration" ] || die "the backup is at migration $want_migration, the copy at $migration"

# The application role must work on the restored database, and keep its limits.
dc exec -T db psql -U blacktrail_app -d blacktrail -Atc "SELECT count(*) FROM audit_log" > /dev/null || die "the application role cannot read the restored database"
if dc exec -T db psql -U blacktrail_app -d blacktrail -Atc "DELETE FROM audit_log" > /dev/null 2>&1; then
  die "the application role can delete from the journal after the restore"
fi
say "restore test passed; the test copy is removed"
