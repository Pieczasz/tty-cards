#!/bin/sh
# Makes DB_USER a login that owns the database and is not a superuser. The postgres
# image runs this only when it creates the data directory; it is safe to run again,
# which an older data directory needs once, by hand: docs/operations.md, "The
# application's database role".
set -eu

: "${POSTGRES_USER:?}" "${POSTGRES_DB:?}" "${POSTGRES_PASSWORD:?}" "${DB_USER:?}"
if [ "$DB_USER" = "$POSTGRES_USER" ]; then
    echo "init-app-role: DB_USER must not be $POSTGRES_USER, the bootstrap superuser" >&2
    exit 1
fi

# \getenv: the password must not be in psql's argv.
psql -X -q -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" <<'SQL'
\getenv app_user DB_USER
\getenv app_password POSTGRES_PASSWORD
\getenv superuser POSTGRES_USER

SELECT format('CREATE ROLE %I', :'app_user')
 WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = :'app_user') \gexec

-- A statement that fails is written to the server log whole, password included.
SET log_min_error_statement = panic;
SELECT format('ALTER ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L',
              :'app_user', :'app_password') \gexec
RESET log_min_error_statement;

SELECT format('ALTER ROLE %I PASSWORD NULL', :'superuser') \gexec

-- The public schema belongs to pg_database_owner: owning the database is what lets
-- migrate create tables in it.
SELECT format('ALTER DATABASE %I OWNER TO %I', current_database(), :'app_user') \gexec

-- Tables a superuser created before this role existed. A sequence that a column
-- owns cannot be altered on its own and follows its table.
SELECT format('ALTER TABLE %s OWNER TO %I', c.oid::regclass, :'app_user')
  FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
  JOIN pg_roles r ON r.oid = c.relowner
 WHERE n.nspname = 'public'
   AND c.relkind IN ('r', 'p', 'v', 'm', 'S')
   AND r.rolname <> :'app_user'
   AND (c.relkind <> 'S' OR NOT EXISTS (
        SELECT FROM pg_depend d
         WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype IN ('a', 'i')))
 ORDER BY c.relkind = 'S', c.oid \gexec
SQL
