#!/bin/sh
# Runs once, when the database volume is empty: creates the role of the
# application. Its rights on the tables are granted by "blacktrail migrate".
psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v password="$BLACKTRAIL_DB_APP_PASSWORD" <<'SQL'
CREATE ROLE blacktrail_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD :'password';
REVOKE ALL ON DATABASE :"DBNAME" FROM PUBLIC;
GRANT CONNECT ON DATABASE :"DBNAME" TO blacktrail_app;
SQL
