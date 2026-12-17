#!/bin/sh
# Runs once, on an empty data directory. Creates the unprivileged role the
# gateway connects with; the superuser stays reserved for administration.
set -eu
secret=/run/secrets/ocg_db_password
[ -s "$secret" ] || { echo "$secret is missing or empty: see docs/DEVELOPMENT.md" >&2; exit 1; }
app_password=$(cat "$secret")

# The password goes through a psql variable, so it is quoted by psql and
# never interpolated into SQL text.
psql -v ON_ERROR_STOP=1 -v app_password="$app_password" \
  --username "$POSTGRES_USER" --dbname postgres <<'SQL'
CREATE ROLE ocg_app LOGIN PASSWORD :'app_password'
  NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS
  CONNECTION LIMIT 20;
CREATE DATABASE opencommerce OWNER ocg_app;
REVOKE ALL ON DATABASE opencommerce FROM PUBLIC;
SQL
