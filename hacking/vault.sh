#!/usr/bin/env bash
set -euo pipefail

# Everything a tester needs to point a satellite at the development Vault.
#
#   ./hacking/vault.sh             what to export, and what to register
#   ./hacking/vault.sh configure   run the setup again after Vault restarted
#   ./hacking/vault.sh token       mint a fresh satellite token and print its path
#   ./hacking/vault.sh cli <args>  run the vault CLI inside the cluster
#
# Dev-mode Vault is in-memory. When its pod restarts, the auth method, the
# policy and the demo secret are gone; "configure" puts them back.

cd "$(dirname "$0")/.."

NAMESPACE="launchbay"
ROOT_TOKEN="launchbay-dev-root"
BACKEND_NAME="team-vault"
# A satellite reads a backend's Vault settings from variables built on its name,
# uppercased with hyphens as underscores. Two backends therefore never read the
# same Vault, which they used to.
BACKEND_PREFIX="$(printf '%s' "${BACKEND_NAME}" | tr 'a-z-' 'A-Z_')"
DEMO_KEY="secret/launchbay/demo#password"
# The ingress serves the UI and the API on one host, so nothing here needs a
# port-forward. A satellite on this machine can use the same address.
VAULT_URL="http://launchbay-vault.localhost:8080"
SATELLITE_SERVICE_ACCOUNT="launchbay-satellite"
VAULT_ROLE="launchbay-satellite"
# TMPDIR carries a trailing slash on macOS, which would double up here.
TOKEN_FILE="${TMPDIR:-/tmp}"
TOKEN_FILE="${TOKEN_FILE%/}/launchbay-satellite-vault-token"

require_vault() {
    if ! kubectl -n "${NAMESPACE}" get deployment vault >/dev/null 2>&1; then
        echo "❌ No Vault in this cluster. Run ./hacking/start.sh first."
        exit 1
    fi
}

# mint_token writes a service account token for the satellite identity to a file.
# Vault's Kubernetes auth method verifies it against the cluster, so this is
# the same proof a satellite pod would present from its own projected token.
mint_token() {
    # The umask matters: the redirect creates the file, so chmod afterwards
    # would leave a window where anyone on the machine could read the token.
    ( umask 077; kubectl -n "${NAMESPACE}" create token "${SATELLITE_SERVICE_ACCOUNT}" --duration=24h > "${TOKEN_FILE}" )
}

# wait_ready blocks until the Vault pod will actually answer, so a command run
# straight after start.sh fails with a reason rather than a kubectl error.
#
# Rollout status first, and only then readiness: during a rollout both the old
# and the new pod carry the app=vault label, so waiting on the label alone can
# be satisfied by a pod that is about to be terminated. Configuring that one
# writes into a Vault that is seconds from taking its contents with it.
wait_ready() {
    kubectl -n "${NAMESPACE}" rollout status deployment/vault --timeout=120s >/dev/null
    kubectl -n "${NAMESPACE}" wait --for=condition=Ready pod -l app=vault --timeout=120s >/dev/null
}

case "${1:-info}" in
configure)
    require_vault
    echo "⏳ Waiting for Vault to be ready..."
    wait_ready
    echo "🔧 Configuring Vault..."
    kubectl -n "${NAMESPACE}" delete job vault-configure --ignore-not-found=true
    kubectl apply -f hacking/k8s/vault/configure-job.yml
    kubectl -n "${NAMESPACE}" wait --for=condition=complete --timeout=180s job/vault-configure
    echo "✅ Vault configured. Run ./hacking/vault.sh to see how to use it."
    ;;

token)
    require_vault
    mint_token
    echo "${TOKEN_FILE}"
    ;;

cli)
    require_vault
    wait_ready
    shift
    kubectl -n "${NAMESPACE}" exec -i deployment/vault -- \
        env VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN="${ROOT_TOKEN}" vault "$@"
    ;;

info)
    require_vault
    # Only when there is none. Printing how to use Vault should not quietly
    # replace a token a satellite is already reading from that file.
    if [ ! -s "${TOKEN_FILE}" ]; then
        mint_token
    fi

    cat <<EOF
🔐 Development Vault

  Address              http://launchbay-vault.localhost:8080   (UI and API)
  In-cluster address   http://vault:8200
  Root token           ${ROOT_TOKEN}
  Vault role           ${VAULT_ROLE}
  Demo secret          ${DEMO_KEY}   (also #port and #tls)

  Backend              ${BACKEND_NAME}   (declared by the organization, not the installation)

  Dev mode keeps everything in memory. After the Vault pod restarts, run
  ./hacking/vault.sh configure to put the auth method, policy and demo
  secret back. The backend declaration lives in the database and survives
  that; ./hacking/run-seeder.sh puts it back if the database is reseeded.

1. Reach Vault from your machine

   The same address serves the UI and the API, through the k3d load balancer,
   so nothing needs a port-forward. In a browser, sign in with the Token method
   and the root token above.

     export VAULT_ADDR=${VAULT_URL}
     export VAULT_TOKEN=${ROOT_TOKEN}

   Or without installing the CLI: ./hacking/vault.sh cli kv get secret/launchbay/demo

2. Register the secret in LaunchBay

   Nothing in server configuration mentions this Vault. The organization
   declares it for itself, under Administration → Secret Backends, and the
   seeder has already declared one called "${BACKEND_NAME}". Declare another the
   same way, or delete this one and start over, to see that path.

   A Vault backend is decentralized, so LaunchBay will not write to it and
   cannot check the key: register an existing one instead of supplying a value.

     Backend      ${BACKEND_NAME}
     Backend key  ${DEMO_KEY}

   The secret comes back unverified. That is the taken-on-trust notice, not a
   problem.

3. Run a satellite that can read it

   A 24-hour service account token for "${SATELLITE_SERVICE_ACCOUNT}" is at

     ${TOKEN_FILE}

   Run ./hacking/vault.sh token for a fresh one once it expires.

   Point a satellite at Vault with it. The variables carry the backend's name, so
   a satellite serving two Vaults keeps them apart. Alongside its usual settings:

     export SATELLITE_${BACKEND_PREFIX}_VAULT_ADDR=${VAULT_URL}
     export SATELLITE_${BACKEND_PREFIX}_VAULT_ROLE=${VAULT_ROLE}
     export SATELLITE_${BACKEND_PREFIX}_VAULT_TOKEN_PATH=${TOKEN_FILE}

   A satellite running as a pod in this namespace needs none of that last part:
   give it the "${SATELLITE_SERVICE_ACCOUNT}" service account and it presents its own
   projected token.

4. Use it in a step sequence

   Reference it from a satellite-run step as {{ secrets.DB_PASSWORD }}, using
   whatever name you registered it under. A stdlib step will refuse to save:
   those run inside LaunchBay, which holds no Vault token.

EOF
    ;;

*)
    echo "Usage: ./hacking/vault.sh [info|configure|token|cli <args>]"
    exit 1
    ;;
esac
