#!/usr/bin/env bash
set -euo pipefail

# Everything lives in the launchbay namespace.
NAMESPACE="launchbay"

echo "🐘 Connecting to PostgreSQL..."
echo ""
echo "Database: launchbay"
echo "User: launchbay"
echo "Password: launchbay"
echo ""

# Get the postgres pod name
POD_NAME=$(kubectl -n ${NAMESPACE} get pods -l app=postgres -o jsonpath='{.items[0].metadata.name}')

if [ -z "$POD_NAME" ]; then
    echo "❌ No PostgreSQL pod found. Is the cluster running?"
    exit 1
fi

# Connect to PostgreSQL
kubectl -n ${NAMESPACE} exec -it $POD_NAME -- psql -U launchbay -d launchbay
