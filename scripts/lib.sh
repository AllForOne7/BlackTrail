# Shared by the backup scripts. Meant to be sourced, not run.
# Everything goes through "docker compose", so it works the same on any host
# where the stack runs. The runtime image has no shell, so the files are copied
# with "docker cp", which does not need one.

set -eu
umask 077
# Git Bash on Windows rewrites arguments that look like paths: not wanted here.
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

# BLACKTRAIL_PROJECT selects another compose project (a test copy of the stack).
# It is read on every call, so a script that sets it after sourcing this file
# still talks to the project it means.
dc() {
  if [ -n "${BLACKTRAIL_PROJECT:-}" ]; then
    docker compose -p "$BLACKTRAIL_PROJECT" "$@"
  else
    docker compose "$@"
  fi
}
BACKUP_DIR=${BACKUP_DIR:-$ROOT/backups}
BACKUP_KEEP=${BACKUP_KEEP:-14}

say() { printf '%s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# sha256 of stdin, as 64 hex characters.
sha() { sha256sum | cut -d' ' -f1; }

# A short fingerprint of the answer key in .env: the key itself is never
# written to a backup, but a restore must be able to tell it is the same one.
# The line ending of .env does not count: Start.bat writes it with CRLF, a server has LF.
key_value() { sed -n 's/^BLACKTRAIL_ANSWER_KEY=//p' "$ROOT/.env" 2>/dev/null | head -n 1 | tr -d '\r'; }
key_fingerprint() {
  k=$(key_value)
  [ -n "$k" ] || { say none; return; }
  printf 'blacktrail-key:%s' "$k" | sha | cut -c1-16
}
# A backup made on Windows before the line ending was ignored holds the fingerprint of
# the key with a carriage return after it; restore accepts that one as well.
key_fingerprint_crlf() {
  k=$(key_value)
  [ -n "$k" ] || return 0
  printf 'blacktrail-key:%s\r' "$k" | sha | cut -c1-16
}

# A stack behind a reverse proxy (compose.proxy.yml) publishes the application on
# the loopback address only. Making the container again from compose.yml alone
# would open it to the network, so when the existing one is published that way the
# override stays in use. A COMPOSE_FILE set by the operator wins.
keep_proxy() {
  [ -z "${COMPOSE_FILE:-}" ] || return 0
  if grep -q '^COMPOSE_FILE=' "$ROOT/.env" 2>/dev/null; then return 0; fi
  c=$(dc ps -aq api)
  [ -n "$c" ] || return 0
  ips=$(docker inspect -f '{{range .HostConfig.PortBindings}}{{range .}}{{.HostIp}} {{end}}{{end}}' "$c")
  [ "$ips" = "127.0.0.1 " ] || return 0
  # A comma, so that Git Bash does not take the value for a list of paths.
  COMPOSE_PATH_SEPARATOR=,
  COMPOSE_FILE=compose.yml,compose.proxy.yml
  export COMPOSE_PATH_SEPARATOR COMPOSE_FILE
  say "the application is behind a proxy: compose.proxy.yml stays in use"
}

# Checks the files of one backup directory. Prints what is wrong and returns 1.
verify_backup() {
  d=$1
  [ -d "$d" ] || { say "no such backup: $d"; return 1; }
  [ -f "$d/manifest.txt" ] || { say "no manifest in $d"; return 1; }
  bad=0
  for f in db.dump files.tar; do
    [ -f "$d/$f" ] || { say "missing $f"; bad=1; continue; }
    want=$(sed -n "s/^sha256 $f //p" "$d/manifest.txt")
    got=$(sha < "$d/$f")
    [ -n "$want" ] && [ "$want" = "$got" ] || { say "checksum of $f does not match"; bad=1; }
  done
  [ "$bad" = 0 ] || return 1
  # The dump must be readable by pg_restore, and the archive by tar.
  dc exec -T db pg_restore --list < "$d/db.dump" > /dev/null 2>&1 || { say "db.dump is not a valid dump"; return 1; }
  tar -tf "$d/files.tar" > /dev/null 2>&1 || { say "files.tar is not a valid archive"; return 1; }
  return 0
}
