#!/usr/bin/env bash
# Start the packaged single-process development application on loopback.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
: "${MYSQL_DSN:?Set MYSQL_DSN to the development database}"
: "${M1_CODE_SECRET:?Set a stable M1_CODE_SECRET of at least 32 bytes}"
: "${AUTH_DEV_PASSWORD:?Set a 10-72 byte password for the development accounts}"
export LISTEN_ADDR=${LISTEN_ADDR:-127.0.0.1:8080}
case "$LISTEN_ADDR" in 127.0.0.1:*|localhost:*) ;; *) echo "Development listener must be on loopback" >&2; exit 2;; esac
export M1_DEV_MODE=true M2_ENABLED=true M3_ENABLED=true M3_DEV_MODE=true
export M1_DEV_FIXTURE=${M1_DEV_FIXTURE:-"$root/backend/dev-fixture.json"}
export AUTH_DEV_SEED=true M3_DEV_STUDENT_REPORTING=true
export M2_CATALOG_DEV_SEED=${M2_CATALOG_DEV_SEED:-true}
export M3_DEV_STAFF_FIXTURE=${M3_DEV_STAFF_FIXTURE:-"$root/backend/dev-maintenance-staff.json"}
export M2_RESOURCE_URL="http://$LISTEN_ADDR" M3_RESOURCE_URL="http://$LISTEN_ADDR" M2_IMPACT_URL="http://$LISTEN_ADDR"
M2_SERVICE_TOKEN=${M2_SERVICE_TOKEN:-$(openssl rand -hex 32)}
M3_SERVICE_TOKEN=${M3_SERVICE_TOKEN:-$(openssl rand -hex 32)}
M1_IMPACT_SERVICE_TOKEN=${M1_IMPACT_SERVICE_TOKEN:-$(openssl rand -hex 32)}
export M2_SERVICE_TOKEN M3_SERVICE_TOKEN M1_IMPACT_SERVICE_TOKEN
exec "${1:-$root/backend/server}"
