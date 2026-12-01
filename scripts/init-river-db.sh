#!/bin/bash
set -e

# Create the River queue database
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<-EOSQL
    -- Create the River queue database
    CREATE DATABASE launchbay_queue;
    GRANT ALL PRIVILEGES ON DATABASE launchbay_queue TO $POSTGRES_USER;
EOSQL

echo "River queue database 'launchbay_queue' created successfully"
