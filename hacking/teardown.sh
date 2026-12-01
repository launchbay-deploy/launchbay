#!/usr/bin/env bash
set -euo pipefail

CLUSTER_NAME="launchbay-dev"

echo "🗑️  Tearing down k3d cluster: ${CLUSTER_NAME}"

# Check if cluster exists
if k3d cluster list | grep "${CLUSTER_NAME}"; then
  k3d cluster delete ${CLUSTER_NAME}
else
    echo "⚠️  Cluster ${CLUSTER_NAME} does not exist. Nothing to tear down."
    exit 0
fi

# Delete the cluster


echo "✅ Cluster deleted successfully"
echo ""
echo "To start fresh, run: ./hacking/start.sh"
