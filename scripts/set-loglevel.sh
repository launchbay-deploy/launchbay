#!/bin/bash
set -e

# Create the River queue database
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<-EOSQL
    ALTER DATABASE launchbay SET log_statement = 'all';
EOSQL

echo "updated logging for db launchbay"
