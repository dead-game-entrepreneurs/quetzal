#!/bin/sh
# The postgres image runs this once, when it initialises an empty volume.
# The image's superuser (POSTGRES_USER) bootstraps the cluster; Quetzal logs
# in as its own role, which owns only the quetzal database and its schema, so
# a leaked Quetzal credential gives no cluster-wide authority.
#
# It creates only what is missing and (re)sets the quetzal role's password,
# so it also repairs a first start that was interrupted:
#   docker compose exec postgres /docker-entrypoint-initdb.d/10-quetzal-role.sh
set -eu
: "${QUETZAL_DB_PASSWORD:?Set QUETZAL_DB_PASSWORD in .env}"
psql -v ON_ERROR_STOP=1 -v password="$QUETZAL_DB_PASSWORD" --username "$POSTGRES_USER" --dbname postgres <<'SQL'
SELECT 'CREATE ROLE quetzal LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE'
  WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'quetzal') \gexec
ALTER ROLE quetzal LOGIN PASSWORD :'password';
SELECT 'CREATE DATABASE quetzal OWNER quetzal'
  WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'quetzal') \gexec
REVOKE ALL ON DATABASE quetzal FROM PUBLIC;
SQL
