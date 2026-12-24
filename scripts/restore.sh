#!/usr/bin/env bash
# Restores a scripts/backup.sh archive into this compose stack: the dump is restored
# into a new empty database that then replaces the live one, and the ssh host key is
# put back into the backend's volume. Works on a fresh host (nothing started yet) and
# on a running one. Destructive: it asks first unless given -y.
#
# Accounts deleted since the archive was made are deleted again, read from the live
# database before it is replaced. If that cannot be read this stops; --lose-erasures
# skips it and lets them come back. docs/operations.md, "What a restore cannot do".
#
#   scripts/restore.sh [-y] [--lose-erasures] backups/tty-cards-<stamp>.tar
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077

die() {
	echo "restore: $*" >&2
	exit 1
}

yes='' lose_erasures=''
while :; do
	case ${1:-} in
	-y) yes=1 ;;
	--lose-erasures) lose_erasures=1 ;;
	*) break ;;
	esac
	shift
done
archive=${1:-}
[ -f "$archive" ] || die "usage: scripts/restore.sh [-y] [--lose-erasures] <backup.tar>"

# Runs the SQL on stdin as the application's role, in the live database ('') or the
# restored one (_restore). Never as the superuser: either may carry code.
app_sql() {
	docker compose exec -T db sh -c \
		'exec psql -XAtq -v ON_ERROR_STOP=1 -U "$DB_USER" -d "$POSTGRES_DB$1"' sh "$1"
}

erased_accounts() {
	local has_users ids
	has_users=$(app_sql '' <<<"SELECT to_regclass('public.users') IS NOT NULL") || return
	if [ "$has_users" != t ]; then
		echo "restore: no accounts here yet, so any deleted since this archive was made come back" >&2
		return 0
	fi
	ids=$(app_sql '' <scripts/erased-accounts.sql) || return
	# psql reads these lines back, and a tampered database could make them commands.
	if [ -n "$ids" ] && grep -qvxE '[0-9a-f-]{36}' <<<"$ids"; then return 1; fi
	echo "$ids"
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -xf "$archive" -C "$work" db.dump ssh-keys.tar

if [ -z "$yes" ]; then
	printf 'This replaces the database and the ssh host key with %s.\nType "restore" to continue: ' "$archive"
	read -r answer
	[ "$answer" = restore ] || die "aborted"
fi

# The image has to match this checkout: a deploy that failed left the newer one behind.
docker compose build backend

# Nothing may write while the database is replaced. --wait: dropdb below needs the
# server accepting connections, not just its container started.
docker compose stop backend
docker compose up -d --wait db

if [ -n "$lose_erasures" ]; then
	erased=''
	echo "restore: accounts deleted since this archive was made come back (--lose-erasures)"
else
	erased=$(erased_accounts) ||
		die "cannot read which accounts were deleted since this archive was made, so nothing was replaced; the backend is stopped (docs/operations.md, \"What a restore cannot do\")"
fi

# A fresh database rather than pg_restore --clean over the old one: --clean drops
# only what the dump contains, so a table from a newer migration would survive and
# make the next `migrate up` fail. It is restored beside the live one and swapped
# in only once pg_restore succeeds, so a truncated or corrupt dump leaves the live
# database as it was. template1, not postgres, so DB_NAME=postgres works too.
# POSTGRES_* and DB_USER are the db container's own, so no password is handled here.
# Logged in as the backend's role, not as the superuser with --role: a dump can carry
# code, and code can undo a SET ROLE.
docker compose exec -T db sh -euc '
	dropdb --if-exists --maintenance-db=template1 -U "$POSTGRES_USER" "${POSTGRES_DB}_restore"
	createdb --maintenance-db=template1 -U "$POSTGRES_USER" --owner="$DB_USER" "${POSTGRES_DB}_restore"'
docker compose exec -T db sh -c \
	'exec pg_restore --exit-on-error --no-owner -U "$DB_USER" -d "${POSTGRES_DB}_restore"' <"$work/db.dump" ||
	die "pg_restore failed; the live database is untouched and the backend stopped (docker compose up -d)"

if [ -n "$erased" ]; then
	{
		echo 'BEGIN; CREATE TEMP TABLE erased (id uuid) ON COMMIT DROP; COPY erased FROM stdin;'
		printf '%s\n' "$erased" '\.'
		cat scripts/erase-accounts.sql
		echo 'COMMIT;'
	} | app_sql _restore ||
		die "could not delete the erased accounts again; the live database is untouched and the backend stopped (docker compose up -d)"
	echo "restore: accounts deleted again: $(wc -l <<<"$erased")"
fi

# Both renames commit together: interrupted anywhere, there is always one whole live database.
docker compose exec -T db sh -euc '
	dropdb --if-exists --force --maintenance-db=template1 -U "$POSTGRES_USER" "${POSTGRES_DB}_replaced"
	psql -Xq -v ON_ERROR_STOP=1 -d template1 -U "$POSTGRES_USER" -v live="$POSTGRES_DB" >/dev/null
	dropdb --if-exists --force --maintenance-db=template1 -U "$POSTGRES_USER" "${POSTGRES_DB}_replaced"' <<'SQL'
SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname IN (:'live', :'live' || '_restore');
BEGIN;
SELECT format('ALTER DATABASE %I RENAME TO %I', datname, datname || '_replaced') FROM pg_database WHERE datname = :'live' \gexec
SELECT format('ALTER DATABASE %I RENAME TO %I', :'live' || '_restore', :'live') \gexec
COMMIT;
SQL

# The key goes in through a created-but-stopped backend: its image has no shell, and
# docker cp writes into the container's volumes without starting it, and into the
# volume itself only, since the rest of that filesystem is read-only. -a keeps the
# owner (the image's nonroot user) the archive recorded.
docker compose create backend
docker cp -a - "$(docker compose ps -aq backend):/data/ssh" <"$work/ssh-keys.tar"

# migrate runs first, as on every start, and applies anything newer than the dump.
docker compose up -d
echo "restored $archive"
