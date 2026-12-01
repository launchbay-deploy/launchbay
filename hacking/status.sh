#!/usr/bin/env bash
set -euo pipefail

# Everything lives in the launchbay namespace.
NAMESPACE="launchbay"

CLUSTER_NAME="launchbay-dev"

echo "🔍 LaunchBay Development Environment Status"
echo ""

# Check if cluster exists
if k3d cluster list | grep "${CLUSTER_NAME}"; then
    echo ""
else
    echo "❌ Cluster '${CLUSTER_NAME}' does not exist"
    echo ""
    echo "To create it, run: ./hacking/start.sh"
    exit 1
fi

echo "✅ Cluster: ${CLUSTER_NAME} is running"
echo ""

echo "📦 Pods:"
kubectl -n ${NAMESPACE} get pods -o wide
echo ""

echo "🌐 Services:"
kubectl -n ${NAMESPACE} get services
echo ""

echo "📊 Deployments:"
kubectl -n ${NAMESPACE} get deployments
echo ""

echo "💾 Persistent Volume Claims:"
kubectl -n ${NAMESPACE} get pvc
echo ""

echo "🔗 Access Information:"
echo "  - API:      http://launchbay-api.localhost:8080"
echo "  - Frontend: http://launchbay-frontend.localhost:8080"
echo "  - Postgres: kubectl -n ${NAMESPACE} port-forward svc/postgres 5432:5432"
echo "  - NATS:     kubectl -n ${NAMESPACE} port-forward svc/nats 4222:4222"
echo "  - Vault UI: http://launchbay-vault.localhost:8080"
echo "  - Vault:    kubectl -n ${NAMESPACE} port-forward svc/vault 8200:8200"
echo ""

echo "Useful commands:"
echo "  - View API logs: ./hacking/logs.sh"
echo "  - Rebuild and redeploy: ./hacking/build-and-deploy.sh"
echo "  - Vault address, root token and satellite settings: ./hacking/vault.sh"
echo "  - Teardown everything: ./hacking/teardown.sh"
