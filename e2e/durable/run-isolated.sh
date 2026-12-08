#!/usr/bin/env bash
# Runs e2e/durable against an isolated API that has the durable flags on.
#
# The flags are set for this process tree only. Nothing is written to an env file, and the product
# defaults stay off. The database must be a dedicated *_test database (scripts/require-test-database.sh),
# so the dev and `make up` databases are never touched.
#
#   DATABASE_URL='postgres://user:pass@localhost:5432/app_test?sslmode=disable' \
#     bash e2e/durable/run-isolated.sh [playwright args...]
#
# Ports: API on DURABLE_E2E_API_PORT (default 18231), fake Composio on DURABLE_E2E_COMPOSIO_PORT (default 18233).
# The frontend must already be running on DURABLE_E2E_FRONTEND_PORT (default 13231) and call this API. Build it
# with NEXT_PUBLIC_API_URL set to the API above; a production build serves pages far faster than `next dev`:
#   NEXT_PUBLIC_API_URL=http://localhost:18231 pnpm --filter @multica/web build
#   pnpm --filter @multica/web exec next start --port 13231
set -eu

REPO_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
api_port=${DURABLE_E2E_API_PORT:-18231}
composio_port=${DURABLE_E2E_COMPOSIO_PORT:-18233}
frontend_port=${DURABLE_E2E_FRONTEND_PORT:-13231}

bash "$REPO_ROOT/scripts/require-test-database.sh" >/dev/null || exit 1

# The logs stay in $work after the run, so a failed start can be read there.
work=$(mktemp -d)
echo "run-isolated: logs in $work"
pids=()
cleanup() {
  for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
}
trap cleanup EXIT

# The fake Composio stands in for the hosted service, so no real email or app is called.
node "$REPO_ROOT/scripts/catalog/cli.mjs" build --target go >/dev/null
(cd "$REPO_ROOT/server" && go build -o "$work/server" ./cmd/server)

composio_state=$(openssl rand -hex 32)
node "$REPO_ROOT/scripts/fake-composio.mjs" serve --port "$composio_port" >"$work/composio.log" 2>&1 &
pids+=($!)

export PORT=$api_port
export JWT_SECRET=$(openssl rand -hex 32)
export FF_DURABLE_OUTCOMES=true FF_DURABLE_EFFECTS=true FF_DURABLE_PRINCIPAL=true
export FF_DURABLE_SEATS=true FF_DURABLE_OPEN=true
export MULTICA_TEST_ROUTES=1
export MULTICA_DEV_VERIFICATION_CODE=888888
export COMPOSIO_API_KEY=fake-composio
export COMPOSIO_BASE_URL="http://127.0.0.1:$composio_port/api/v3.1"
export COMPOSIO_STATE_SECRET=$composio_state
export FF_COMPOSIO_MCP_APPS=true
export CORS_ALLOWED_ORIGINS="http://localhost:$frontend_port"
export FRONTEND_ORIGIN="http://localhost:$frontend_port"
export MULTICA_APP_URL="http://localhost:$frontend_port"
export NEXT_PUBLIC_API_URL="http://localhost:$api_port"
export PLAYWRIGHT_BASE_URL="http://localhost:$frontend_port"

(cd "$work" && exec "$work/server") >"$work/api.log" 2>&1 &
pids+=($!)

for _ in $(seq 1 60); do
  if curl -fsS "http://localhost:$api_port/health" >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS "http://localhost:$api_port/health" >/dev/null || { echo "run-isolated: API did not start; see $work/api.log" >&2; exit 1; }

cd "$REPO_ROOT"
pnpm exec playwright test e2e/durable "$@"
