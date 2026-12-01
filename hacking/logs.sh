#!/usr/bin/env bash
set -euo pipefail

# Everything lives in the launchbay namespace.
NAMESPACE="launchbay"

# Parse arguments
SERVICE="${1:-api}"
FOLLOW="${2:-}"

# Handle flags
if [ "$SERVICE" == "-f" ] || [ "$SERVICE" == "--follow" ]; then
    FOLLOW="-f"
    SERVICE="api"
fi

if [ "$FOLLOW" == "-f" ] || [ "$FOLLOW" == "--follow" ]; then
    FOLLOW="-f"
else
    FOLLOW=""
fi

case "$SERVICE" in
    api)
        if [ -n "$FOLLOW" ]; then
            echo "📋 Following API logs (Ctrl+C to stop)..."
            kubectl -n ${NAMESPACE} logs -l app=api --all-containers=true -f --tail=100
        else
            echo "📋 Recent API logs:"
            kubectl -n ${NAMESPACE} logs -l app=api --all-containers=true --tail=100
        fi
        ;;
    worker)
        if [ -n "$FOLLOW" ]; then
            echo "📋 Following Worker logs (Ctrl+C to stop)..."
            kubectl -n ${NAMESPACE} logs -l app=worker --all-containers=true -f --tail=100
        else
            echo "📋 Recent Worker logs:"
            kubectl -n ${NAMESPACE} logs -l app=worker --all-containers=true --tail=100
        fi
        ;;
    all)
        if [ -n "$FOLLOW" ]; then
            echo "📋 Following all service logs (Ctrl+C to stop)..."
            kubectl -n ${NAMESPACE} logs -l 'app in (api,worker,frontend)' --all-containers=true -f --tail=100
        else
            echo "📋 Recent logs from all services:"
            kubectl -n ${NAMESPACE} logs -l 'app in (api,worker,frontend)' --all-containers=true --tail=100
        fi
        ;;
    frontend)
        if [ -n "$FOLLOW" ]; then
            echo "📋 Following Frontend logs (Ctrl+C to stop)..."
            kubectl -n ${NAMESPACE} logs -l app=frontend --all-containers=true -f --tail=100
        else
            echo "📋 Recent Frontend logs:"
            kubectl -n ${NAMESPACE} logs -l app=frontend --all-containers=true --tail=100
        fi
        ;;
    satellite)
        if [ -n "$FOLLOW" ]; then
            echo "📋 Following Satellite logs..."
            kubectl -n ${NAMESPACE} logs -l app=satellite --all-containers=true -f --tail=100
        else
            echo "📋 Recent Satellite logs:"
            kubectl -n ${NAMESPACE} logs -l app=satellite --all-containers=true --tail=100
        fi
        ;;
    vault)
        if [ -n "$FOLLOW" ]; then
            echo "📋 Following Vault logs..."
            kubectl -n ${NAMESPACE} logs -l app=vault --all-containers=true -f --tail=100
        else
            echo "📋 Recent Vault logs:"
            kubectl -n ${NAMESPACE} logs -l app=vault --all-containers=true --tail=100
        fi
        ;;
    *)
        echo "Usage: $0 [api|worker|frontend|satellite|vault|all] [-f]"
        echo "  api    - Show API logs (default)"
        echo "  worker - Show Worker logs"
        echo "  frontend - Show Frontend logs"
        echo "  satellite  - Show Satellite logs (what it did with a job)"
        echo "  vault  - Show Vault logs (why a login was refused)"
        echo "  all    - Show all service logs"
        echo "  -f     - Follow logs in real-time"
        exit 1
        ;;
esac

if [ -z "$FOLLOW" ]; then
    echo ""
    echo "Tip: Use '$0 $SERVICE -f' to follow logs in real-time"
fi
