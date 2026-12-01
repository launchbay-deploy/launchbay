#!/usr/bin/env bash
set -euo pipefail

# Stands up a satellite and everything a deploy needs to reach it, so the Vault
# secret path can be run end to end. Use it after ./hacking/run-seeder.sh.
#
#   ./hacking/satellite.sh            wire everything up and start the satellite
#   ./hacking/satellite.sh deploy     run a deploy and show what the step logged
#   ./hacking/satellite.sh status     what is wired up right now
#
# What it wires:
#
#   1. The secret DB_PASSWORD, registered against the team-vault backend and
#      pointing at secret/launchbay/demo#password. LaunchBay never reads it.
#   2. A step type that runs a pod, with one input marked as holding a secret.
#   3. A step sequence on the seeded application that passes
#      {{ secrets.DB_PASSWORD }} into that input.
#   4. A satellite, which is the only process in this environment that can talk
#      to Vault, targeted at environment=dev.
#
# A deploy then resolves the reference on the satellite, runs the pod with the
# value in its environment, and masks the value out of the deploy log.

cd "$(dirname "$0")/.."

NAMESPACE="launchbay"
API="${LAUNCHBAY_API:-http://launchbay-api.localhost:8080}"
USERNAME="admin"
PASSWORD="launchbay"

SECRET_NAME="DB_PASSWORD"
SECRET_BACKEND="team-vault"
SECRET_KEY="secret/launchbay/demo#password"
SECRET_VALUE="hunter2"          # what the demo secret holds, for the pod to check against
STEP_TYPE="demo.vault-echo"
# A deploy target names every dimension, and the dimension group's rules
# restrict dev to us-east. The satellite only pins environment, and a dimension it
# leaves out matches any value, so it takes this work.
TARGET_ENVIRONMENT="dev"
TARGET_JSON='{"environment":"dev","region":"us-east","tenant":"tenant-a"}'

say() { printf '%s\n' "$*"; }

# api METHOD PATH [BODY] performs one authenticated request and prints the body.
api() {
    local method="$1" path="$2" body="${3:-}"
    if [ -n "${body}" ]; then
        curl -sS -X "${method}" "${API}${path}" \
            -H "Authorization: Bearer ${TOKEN}" -H 'Content-Type: application/json' -d "${body}"
    else
        curl -sS -X "${method}" "${API}${path}" -H "Authorization: Bearer ${TOKEN}"
    fi
}

# api_status is the same, printing only the HTTP status, for calls whose body
# does not matter but whose failure does. A fourth argument is sent as
# If-Match, which saving a step sequence requires.
api_status() {
    local method="$1" path="$2" body="${3:-}" if_match="${4:-}"
    curl -sS -o /dev/null -w '%{http_code}' -X "${method}" "${API}${path}" \
        -H "Authorization: Bearer ${TOKEN}" -H 'Content-Type: application/json' \
        ${if_match:+-H "If-Match: ${if_match}"} ${body:+-d "${body}"}
}

# etag prints the ETag a GET of path answers with.
etag() {
    curl -sS -o /dev/null -D - "${API}$1" -H "Authorization: Bearer ${TOKEN}" |
        tr -d '\r' | awk 'tolower($1) == "etag:" { print $2 }'
}

json() { python3 -c "import sys,json; $1"; }

require_cluster() {
    if ! kubectl -n "${NAMESPACE}" get deployment api >/dev/null 2>&1; then
        say "❌ No API in this cluster. Run ./hacking/start.sh and ./hacking/build-and-deploy.sh first."
        exit 1
    fi
}

sign_in() {
    TOKEN=$(curl -sS -X POST "${API}/api/v1/auth/login" -H 'Content-Type: application/json' \
        -d "{\"username\":\"${USERNAME}\",\"password\":\"${PASSWORD}\"}" \
        | json 'print(json.load(sys.stdin)["access_token"])') || {
        say "❌ Could not sign in to ${API}. Is the API up, and has ./hacking/run-seeder.sh run?"
        exit 1
    }
}

# discover reads the ids the seeder generated. They are different every seed,
# which is the whole reason this script exists.
discover() {
    ORG_ID=$(api GET /api/v1/organizations | json 'print(json.load(sys.stdin)[0]["id"])')
    GROUP_ID=$(api GET "/api/v1/organizations/${ORG_ID}/application-groups" \
        | json 'print(json.load(sys.stdin)[0]["id"])')
    APP_ID=$(api GET "/api/v1/organizations/${ORG_ID}/application-groups/${GROUP_ID}/applications" \
        | json 'print(json.load(sys.stdin)[0]["id"])')
    APP_PATH="/api/v1/organizations/${ORG_ID}/application-groups/${GROUP_ID}/applications/${APP_ID}"
}

register_secret() {
    # Registering the same name twice is a conflict, not a problem: the point
    # is that it exists, and its value lives in Vault either way.
    local status
    status=$(api_status POST "/api/v1/organizations/${ORG_ID}/secrets" "$(cat <<JSON
{"name":"${SECRET_NAME}","backend":"${SECRET_BACKEND}","backend_key":"${SECRET_KEY}",
 "description":"Lives in the development Vault. LaunchBay holds the key, never the value."}
JSON
)")
    case "${status}" in
    201) say "   registered ${SECRET_NAME} against ${SECRET_BACKEND}" ;;
    409) say "   ${SECRET_NAME} was already registered" ;;
    *)   say "❌ Registering ${SECRET_NAME} failed with HTTP ${status}."
         say "   Is Vault declared as a backend? ./hacking/vault.sh"
         exit 1 ;;
    esac
}

# create_step_type declares a step that runs a pod and prints whether the
# secret arrived intact. It prints the value too, so the deploy log shows the
# masking working rather than only being claimed.
create_step_type() {
    local status
    status=$(api_status POST "/api/v1/organizations/${ORG_ID}/step-type-registry" "$(cat <<JSON
{
  "name": "${STEP_TYPE}",
  "version": "v1",
  "type": "RunKubernetesPodV1",
  "entrySpec": {
    "inputDefinition": [
      {"name": "password", "type": "string", "required": true, "renderable": true, "kind": "secret"}
    ],
    "spec": {
      "type": "RunKubernetesPodV1",
      "podMetadata": {"namespace": "${NAMESPACE}"},
      "skipPodDeletion": "Never",
      "podSpec": {
        "restartPolicy": "Never",
        "containers": [{
          "name": "check",
          "image": "alpine:3",
          "command": ["/bin/sh", "-c",
            "echo \\"the step was given: \$PASSWORD\\"; if [ \\"\$PASSWORD\\" = \\"${SECRET_VALUE}\\" ]; then echo 'resolved from Vault correctly'; else echo 'WRONG VALUE'; exit 1; fi"]
        }]
      }
    }
  }
}
JSON
)")
    case "${status}" in
    201) say "   created step type ${STEP_TYPE}" ;;
    409) say "   step type ${STEP_TYPE} already exists" ;;
    *)   say "❌ Creating the step type failed with HTTP ${status}."; exit 1 ;;
    esac
}

# set_step_sequence replaces the seeded GitHub Actions sequence, which needs a
# GitHub App this environment does not have, with one satellite step that does.
set_step_sequence() {
    local status
    status=$(api_status PUT "${APP_PATH}/step-sequence-definition" "$(cat <<JSON
{"step_sequence_definition": {
  "type": "StepSequence/v1",
  "name": "vault-demo",
  "spec": {"deploy": {"hooks": {"execute": {"steps": [
    {"name": "read the secret", "type": "${STEP_TYPE}",
     "spec": {"password": "{{ secrets.${SECRET_NAME} }}"}}
  ]}}}}
}}
JSON
)" "$(etag "${APP_PATH}/step-sequence-definition")")
    if [ "${status}" != "200" ]; then
        say "❌ Saving the step sequence failed with HTTP ${status}."
        exit 1
    fi
    say "   step sequence now runs ${STEP_TYPE} with {{ secrets.${SECRET_NAME} }}"
}

start_satellite() {
    # The organization id is the one thing the manifest cannot hold, because
    # the seeder mints a new one every run.
    kubectl -n "${NAMESPACE}" create configmap satellite-config \
        --from-literal=org-id="${ORG_ID}" \
        --dry-run=client -o yaml | kubectl apply -f - >/dev/null

    kubectl apply -f hacking/k8s/satellite/rbac.yml >/dev/null
    kubectl apply -f hacking/k8s/satellite/secret.yml >/dev/null
    kubectl apply -f hacking/k8s/satellite/deployment.yml >/dev/null

    # Restart rather than assume: a previous seed left a different org id in
    # the environment of a pod that is still running.
    kubectl -n "${NAMESPACE}" rollout restart deployment/satellite >/dev/null
    kubectl -n "${NAMESPACE}" rollout status deployment/satellite --timeout=120s >/dev/null
    say "   satellite running, targeted at environment=${TARGET_ENVIRONMENT}"
}

wait_for_satellite_registration() {
    local i
    for i in $(seq 1 30); do
        if api GET "/api/v1/organizations/${ORG_ID}/satellites" | grep -q '"name"'; then
            say "   satellite registered with the API"
            return 0
        fi
        sleep 2
    done
    say "⚠️  The satellite has not registered yet. ./hacking/logs.sh satellite will say why."
}

# deploy_log prints what the step wrote. The API serves these over a websocket,
# which a shell script has no good way to read, so this goes to the rows the
# worker wrote instead.
deploy_log() {
    local pod
    pod=$(kubectl -n "${NAMESPACE}" get pods -l app=postgres -o name | head -1)
    kubectl -n "${NAMESPACE}" exec "${pod}" -- psql -U launchbay -d "${LAUNCHBAY_DB:-launchbay}" -At -c "
        SELECT l.log_data
        FROM deploy_logs l
        JOIN deploys d ON d.id = l.deploy_id
        WHERE d.public_id = '$1'
        ORDER BY l.chunk_sequence" 2>/dev/null | sed 's/^/    /' \
        || say "    (none; ./hacking/logs.sh worker and ./hacking/logs.sh satellite have more)"
}

case "${1:-wire}" in
wire)
    require_cluster
    sign_in
    discover
    say "🔌 Wiring a satellite and a Vault-backed deploy"
    say ""
    say "1. Secret"
    register_secret
    say "2. Step type"
    create_step_type
    say "3. Step sequence"
    set_step_sequence
    say "4. Satellite"
    start_satellite
    wait_for_satellite_registration
    say ""
    say "Ready. Run a deploy with:"
    say ""
    say "    ./hacking/satellite.sh deploy"
    say ""
    say "It deploys to environment=${TARGET_ENVIRONMENT}, which is what this satellite takes work for."
    say "The step prints the value it was given; the deploy log shows it masked."
    ;;

deploy)
    require_cluster
    sign_in
    discover

    VERSION_ID=$(api GET "${APP_PATH}/versions" | json 'print(json.load(sys.stdin)["data"][0]["id"])')
    say "🚀 Deploying version ${VERSION_ID} to ${TARGET_JSON}"

    DEPLOY=$(api POST "${APP_PATH}/deploys" \
        "{\"version_id\":\"${VERSION_ID}\",\"targets\":${TARGET_JSON}}")
    # The create response wraps the deploy; the detail response does not.
    DEPLOY_ID=$(printf '%s' "${DEPLOY}" | json 'print(json.load(sys.stdin)["deploy"]["id"])' 2>/dev/null) || {
        say "❌ The API refused the deploy:"
        printf '%s\n' "${DEPLOY}"
        exit 1
    }

    say "   deploy ${DEPLOY_ID}, waiting for it to finish..."
    for _ in $(seq 1 60); do
        STATUS=$(api GET "${APP_PATH}/deploys/${DEPLOY_ID}" | json 'print(json.load(sys.stdin)["status"])')
        case "${STATUS}" in
        success|failed|error) break ;;
        esac
        sleep 2
    done

    say ""
    say "   status: ${STATUS}"
    say ""
    say "Deploy log:"
    deploy_log "${DEPLOY_ID}"
    ;;

status)
    require_cluster
    sign_in
    discover
    say "Organization  ${ORG_ID}"
    say "Application   ${APP_PATH}"
    say ""
    say "Secrets:"
    api GET "/api/v1/organizations/${ORG_ID}/secrets" \
        | json 'print("\n".join("  %s -> %s %s" % (s["name"], s["backend"], s["backend_key"]) for s in json.load(sys.stdin)))'
    say ""
    say "Satellites:"
    api GET "/api/v1/organizations/${ORG_ID}/satellites" \
        | json 'print("\n".join("  %s  targets=%s  capabilities=%s" % (a["name"], a.get("targets"), a.get("capabilities")) for a in json.load(sys.stdin)))'
    ;;

*)
    say "Usage: ./hacking/satellite.sh [wire|deploy|status]"
    exit 1
    ;;
esac
