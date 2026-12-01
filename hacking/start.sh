#!/usr/bin/env bash
set -euo pipefail

# Run from anywhere: ./hacking/start.sh
# Paths below are relative to the repo root.
cd "$(dirname "$0")/.."

# The defaults are the development cluster. Override these to run a second
# cluster alongside it.
CLUSTER_NAME="${CLUSTER_NAME:-launchbay-dev}"
HOST_PORT="${HOST_PORT:-8080}"
K8S_API_PORT="${K8S_API_PORT:-6550}"
read -r -a K3D_EXTRA_ARGS <<< "${K3D_EXTRA_ARGS:-}"
NAMESPACE="launchbay"

echo "🚀 Creating k3d cluster: ${CLUSTER_NAME}"

# HOST_PORT on the host reaches the cluster's ingress controller, which is how
# the *.localhost hostnames in the service manifests resolve.
k3d cluster create ${CLUSTER_NAME} \
    --api-port "${K8S_API_PORT}" \
    --servers 1 \
    --agents 0 \
    --port "${HOST_PORT}:80@loadbalancer" \
    ${K3D_EXTRA_ARGS[@]+"${K3D_EXTRA_ARGS[@]}"} \
    --wait

echo "✅ Cluster created successfully"

kubectl apply -f hacking/k8s/namespace/

# Wait for cluster to be ready
echo "⏳ Waiting for cluster to be ready..."
kubectl wait --for=condition=Ready nodes --all --timeout=60s

# rbac.yml's Role declares no namespace, so it lands wherever -n points. Passing
# it explicitly rather than switching context keeps this independent of kubens.
echo "📦 Deploying Argo Workflows..."
kubectl apply -n argo -f hacking/k8s/argo-workflows/

echo "📦 Deploying PostgreSQL..."
kubectl apply -f hacking/k8s/postgres/

echo "📦 Deploying NATS..."
kubectl apply -f hacking/k8s/nats/

# The satellite's identity and its API key, before anything that references them:
# the seeder hashes that key, and Vault's role binds to the service account by
# name. The satellite itself is deployed after seeding, by ./hacking/satellite.sh.
echo "📦 Deploying satellite identity..."
kubectl apply -f hacking/k8s/satellite/rbac.yml
kubectl apply -f hacking/k8s/satellite/secret.yml

echo "📦 Deploying Vault..."
kubectl apply -f hacking/k8s/vault/rbac.yml
kubectl apply -f hacking/k8s/vault/deployment.yml
kubectl apply -f hacking/k8s/vault/service.yml

echo "⏳ Waiting for PostgreSQL to be ready..."
kubectl -n ${NAMESPACE} wait --for=condition=Ready pod -l app=postgres --timeout=180s

echo "⏳ Waiting for NATS to be ready..."
kubectl -n ${NAMESPACE} wait --for=condition=Ready pod -l app=nats --timeout=180s

# Dev-mode Vault keeps everything in memory, so its setup is a job rather than
# state on a volume. ./hacking/vault.sh configure runs the same job again after
# the pod restarts and loses it all.
#
# Rollout status before readiness: during a rollout both the old and the new pod
# carry the app=vault label, so waiting on the label alone can be satisfied by a
# pod that is about to be terminated, and configuring that one writes into a
# Vault seconds from taking its contents with it.
echo "⏳ Waiting for Vault to be ready..."
kubectl -n ${NAMESPACE} rollout status deployment/vault --timeout=180s
kubectl -n ${NAMESPACE} wait --for=condition=Ready pod -l app=vault --timeout=180s

echo "🔧 Configuring Vault..."
kubectl -n ${NAMESPACE} delete job vault-configure --ignore-not-found=true
kubectl apply -f hacking/k8s/vault/configure-job.yml
kubectl -n ${NAMESPACE} wait --for=condition=complete --timeout=180s job/vault-configure

# River keeps its job tables in launchbay_queue, created by the postgres init
# script. The worker will not start until this schema exists.
echo "📦 Running River migrations..."
kubectl -n ${NAMESPACE} delete job river-migrate --ignore-not-found=true
kubectl apply -f hacking/k8s/river/
echo "⏳ Waiting for River migrations to complete (installs the CLI, takes a minute)..."
kubectl -n ${NAMESPACE} wait --for=condition=complete --timeout=300s job/river-migrate

echo ""
echo "✅ Development environment is ready!"
echo ""
echo "Next steps:"
echo "  1. Build and deploy: ./hacking/build-and-deploy.sh"
echo "  2. Seed demo data:   ./hacking/run-seeder.sh"
echo "  3. View logs:        ./hacking/logs.sh"
echo "  4. Teardown:         ./hacking/teardown.sh"
echo ""
echo "Services (after build-and-deploy.sh):"
echo "  - API:      http://launchbay-api.localhost:8080"
echo "  - Frontend: http://launchbay-frontend.localhost:8080"
echo "  - Postgres: kubectl -n ${NAMESPACE} port-forward svc/postgres 5432:5432"
echo "  - NATS:     kubectl -n ${NAMESPACE} port-forward svc/nats 4222:4222"
echo "  - Vault UI: http://launchbay-vault.localhost:8080"
echo "  - Vault:    ./hacking/vault.sh   (root token and satellite settings)"
