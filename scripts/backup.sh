#!/bin/sh
# Makes a backup of the database and the stored files into
# $BACKUP_DIR/<UTC time>/ (default: ./backups), checks it, and removes the
# oldest ones beyond $BACKUP_KEEP (default 14).
#
#   sh scripts/backup.sh
#
# The database is dumped first and the files are copied after it. A file that
# arrives in between is only extra (the check of the storage sweeps it later);
# the other order could leave a record without its file.
#
# The answer key (BLACKTRAIL_ANSWER_KEY in .env) is NOT in the backup: keep it
# apart, with the same care as the backup itself. Without it the stored answers
# cannot be checked.
. "$(dirname "$0")/lib.sh"

stamp=$(date -u +%Y%m%dT%H%M%SZ)
dir="$BACKUP_DIR/$stamp"
mkdir -p "$BACKUP_DIR"
[ ! -e "$dir" ] || die "$dir exists already; wait a second and run again"
mkdir "$dir"
trap 'rc=$?; if [ $rc -ne 0 ]; then rm -rf "$dir"; say "backup failed, nothing was kept" >&2; fi' EXIT

api=$(dc ps -aq api) && [ -n "$api" ] || die "the api container does not exist; start the stack first"
dc exec -T db pg_isready -h 127.0.0.1 -U blacktrail_owner -d blacktrail > /dev/null || die "the database is not ready"

say "dumping the database"
dc exec -T db pg_dump -U blacktrail_owner -d blacktrail --format=custom --compress=6 > "$dir/db.dump"
[ -s "$dir/db.dump" ] || die "the dump is empty"

say "copying the files"
# The directory may not exist yet when nothing was ever uploaded.
if docker cp "$api:/data/files" - > "$dir/files.tar" 2> "$dir/.cp.err"; then
  :
else
  grep -qi "could not find the file\|no such file" "$dir/.cp.err" || { cat "$dir/.cp.err" >&2; die "copying the files failed"; }
  : > "$dir/files.tar"
  tar -cf "$dir/files.tar" -T /dev/null
fi
rm -f "$dir/.cp.err"

dbfiles=$(dc exec -T db psql -U blacktrail_owner -d blacktrail -Atc "SELECT (SELECT count(*) FROM task_files) + (SELECT count(*) FROM article_images)")
migration=$(dc exec -T db psql -U blacktrail_owner -d blacktrail -Atc "SELECT max(version_id) FROM goose_db_version")
{
  say "blacktrail backup"
  say "created $stamp"
  say "migration $migration"
  say "records_of_files $dbfiles"
  say "answer_key_fingerprint $(key_fingerprint)"
  say "sha256 db.dump $(sha < "$dir/db.dump")"
  say "sha256 files.tar $(sha < "$dir/files.tar")"
} > "$dir/manifest.txt"

say "checking the backup"
verify_backup "$dir" || die "the backup did not pass the check"

# Retention: the newest $BACKUP_KEEP stay. Only directories named like a stamp are
# touched. restore.sh turns this off (BACKUP_PRUNE=0): the safety backup it takes
# must not remove the very backup it is about to restore.
# The list comes from a glob, not from the output of ls: a path with a space in it
# stays one path. A glob is sorted, and so the oldest come first.
if [ "${BACKUP_PRUNE:-1}" = 1 ]; then
  set --
  for d in "$BACKUP_DIR"/[0-9]*T[0-9]*Z; do
    if [ -d "$d" ]; then set -- "$@" "$d"; fi
  done
  while [ "$#" -gt "$BACKUP_KEEP" ]; do
    rm -rf "$1"
    say "removed the old backup $(basename "$1")"
    shift
  done
fi
say "backup ready: $dir ($(du -sh "$dir" | cut -f1))"
trap - EXIT
