#!/usr/bin/env bash
set -euo pipefail

# Run from anywhere: ./hacking/run-seeder.sh
cd "$(dirname "$0")/.."

CLUSTER_NAME="launchbay-dev"
NAMESPACE="launchbay"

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

# Delete any existing seeder job
echo "🧹 Cleaning up any existing seeder job..."
kubectl -n ${NAMESPACE} delete job seeder --ignore-not-found=true

echo "🚀 Running seeder job..."
kubectl apply -f hacking/k8s/seeder/job.yaml

echo "⏳ Waiting for seeder job to complete..."
kubectl -n ${NAMESPACE} wait --for=condition=complete --timeout=120s job/seeder

# Read the credentials back out of the manifest that was just applied, so the
# values printed here cannot drift from the ones the seeder actually used.
seed_value() {
  grep -A1 "name: $1\$" hacking/k8s/seeder/job.yaml | sed -n 's/.*value: "\(.*\)"/\1/p' | head -1
}

echo ""
echo "✅ Seeder job completed successfully!"
echo ""
echo "Sign in at http://launchbay-frontend.localhost:8080"
echo "  username: $(seed_value SEED_USERNAME)"
echo "  password: $(seed_value SEED_PASSWORD)"
echo ""
echo "The seeder also created an API key for a satellite. It hashed the key from the"
echo "launchbay-satellite-key Secret, so the satellite presents the same literal and a"
echo "re-seed does not strand a running one."
echo ""
echo "Next: ./hacking/satellite.sh   starts a satellite and wires up a Vault-backed deploy"
echo ""
echo "Useful commands:"
echo "  - View logs: kubectl -n ${NAMESPACE} logs job/seeder"
echo "  - Check status: kubectl -n ${NAMESPACE} get job seeder"
echo "  - Delete job: kubectl -n ${NAMESPACE} delete job seeder"
echo ""
