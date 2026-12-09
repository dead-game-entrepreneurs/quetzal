#!/bin/sh
# Runs once, when the postgres service initialises an empty volume. The
# image's superuser (POSTGRES_USER) bootstraps the cluster; Quetzal logs in
# as its own role, which owns only the quetzal database and its schema, so a
# leaked Quetzal credential gives no cluster-wide authority.
set -eu
: "${QUETZAL_DB_PASSWORD:?Set QUETZAL_DB_PASSWORD in .env}"
psql -v ON_ERROR_STOP=1 -v password="$QUETZAL_DB_PASSWORD" --username "$POSTGRES_USER" --dbname postgres <<'SQL'
CREATE ROLE quetzal LOGIN PASSWORD :'password' NOSUPERUSER NOCREATEDB NOCREATEROLE;
CREATE DATABASE quetzal OWNER quetzal;
REVOKE ALL ON DATABASE quetzal FROM PUBLIC;
SQL
