#!/usr/bin/env bash
set -euo pipefail

# Quick rebuild of one service without redeploying the manifests.
# Run from anywhere: ./hacking/rebuild.sh [api|worker|frontend|all]
cd "$(dirname "$0")/.."

CLUSTER_NAME="launchbay-dev"
NAMESPACE="launchbay"

SERVICE="${1:-all}"

# api, worker and seeder all live in one image (hacking/Dockerfile builds all
# three binaries), so rebuilding either backend service rebuilds the same image.
build_backend() {
    echo "🔨 Building backend image (api/worker/seeder)..."
    docker build -f hacking/Dockerfile -t launchbay:latest backend
    echo "📦 Importing backend image..."
    k3d image import launchbay:latest -c ${CLUSTER_NAME}
}

restart() {
    local dep="$1"
    echo "🔄 Restarting ${dep} deployment..."
    kubectl -n ${NAMESPACE} rollout restart deployment/${dep}
    kubectl -n ${NAMESPACE} rollout status deployment/${dep} --timeout=120s
}

rebuild_frontend() {
    echo "🔨 Building frontend image..."
    docker build -f frontend/Dockerfile -t launchbay-frontend:latest frontend
    echo "📦 Importing frontend image..."
    k3d image import launchbay-frontend:latest -c ${CLUSTER_NAME}
    restart frontend
}

echo "🔄 Quick rebuild and restart"
echo ""

case "${SERVICE}" in
    api)
        build_backend
        restart api
        ;;
    worker)
        build_backend
        restart worker
        ;;
    frontend)
        rebuild_frontend
        ;;
    all)
        build_backend
        restart api
        restart worker
        rebuild_frontend
        ;;
    *)
        echo "Usage: $0 [api|worker|frontend|all]"
        echo "  api      - Rebuild the backend image and restart the API"
        echo "  worker   - Rebuild the backend image and restart the Worker"
        echo "  frontend - Rebuild and restart the Frontend"
        echo "  all      - All of the above (default)"
        exit 1
        ;;
esac

echo ""
echo "✅ Rebuild complete!"
echo ""
echo "View logs: ./hacking/logs.sh -f"
