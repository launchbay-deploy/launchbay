#!/usr/bin/env bash
set -euo pipefail

# Run from the repository root: ./hacking/build-and-deploy.sh
# Every path below is relative to the repo root, not to this directory.
cd "$(dirname "$0")/.."

CLUSTER_NAME="launchbay-dev"
NAMESPACE="launchbay"

echo "🔨 Building Docker images..."

# Build unified backend image (contains api, worker, and seeder)
echo "  Building Backend (API/Worker/Seeder)..."
docker build -f hacking/Dockerfile -t launchbay:latest backend

# Build Frontend image. Its build context is frontend/, so it picks up
# frontend/.dockerignore and never sees the Go tree.
echo "  Building Frontend..."
docker build -f frontend/Dockerfile -t launchbay-frontend:latest frontend

echo "📦 Importing images into k3d cluster..."

# Import the images into the k3d cluster
k3d image import launchbay:latest -c ${CLUSTER_NAME}
k3d image import launchbay-frontend:latest -c ${CLUSTER_NAME}

echo "🔍 Verifying kubectl context..."

# Get the current kubectl context
CURRENT_CONTEXT=$(kubectl config current-context)
EXPECTED_CONTEXT="k3d-${CLUSTER_NAME}"

if [ "$CURRENT_CONTEXT" != "$EXPECTED_CONTEXT" ]; then
  echo "❌ Error: kubectl is not connected to the correct cluster"
  echo "   Current context: $CURRENT_CONTEXT"
  echo "   Expected context: $EXPECTED_CONTEXT"
  echo ""
  echo "   Switching to correct context..."
  kubectl config use-context "$EXPECTED_CONTEXT"
fi

echo "✅ kubectl connected to: $EXPECTED_CONTEXT"

echo "🚀 Deploying services to Kubernetes..."

# The manifests all declare `namespace: launchbay`, so apply does not need -n.
# The rollout commands below do, because they name resources directly.
kubectl apply -f hacking/k8s/api/
kubectl apply -f hacking/k8s/worker/
kubectl apply -f hacking/k8s/frontend/

kubectl -n ${NAMESPACE} rollout restart deployment/api deployment/worker deployment/frontend

# Wait for rollouts to complete
echo "⏳ Waiting for deployments to complete..."
kubectl -n ${NAMESPACE} rollout status deployment/api --timeout=120s
kubectl -n ${NAMESPACE} rollout status deployment/worker --timeout=120s
kubectl -n ${NAMESPACE} rollout status deployment/frontend --timeout=120s

echo ""
echo "✅ All services deployed successfully!"
echo ""
echo "Services:"
echo "  - API:      http://launchbay-api.localhost:8080"
echo "  - Frontend: http://launchbay-frontend.localhost:8080"
echo "  - Worker:   running in background"
echo ""
echo "Next step:"
echo "  - Seed demo data: ./hacking/run-seeder.sh"
echo ""
echo "Useful commands:"
echo "  - View logs:        ./hacking/logs.sh"
echo "  - Check status:     ./hacking/status.sh"
echo "  - Restart API:      kubectl -n ${NAMESPACE} rollout restart deployment/api"
echo "  - Restart Worker:   kubectl -n ${NAMESPACE} rollout restart deployment/worker"
echo "  - Restart Frontend: kubectl -n ${NAMESPACE} rollout restart deployment/frontend"
