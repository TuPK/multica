#!/usr/bin/env bash
# Isolated stack for the profession-pack end-to-end tests (docs/specs/profession-packs, plan V1).
#
#   bash e2e/profession-packs-stack.sh up     create + migrate the test database, start backend and frontend
#   bash e2e/profession-packs-stack.sh down   stop the two processes this script started
#
# The stack never touches the checkout's dev database or dev ports. It uses its own database (its name must end in
# _test), its own ports, DELEGORA_TEST_ROUTES=1 and FF_PROFESSION_PACKS=true, and it starts with the outbound
# integrations blanked (email, LLM, OAuth, object storage, GitHub) so a test cannot send anything out.
# Never run it against a production host, and never turn these flags on anywhere else.
#
# Then run the specs against it (the test subcommand sets the database, the ports and the dev verification code):
#   bash e2e/profession-packs-stack.sh test e2e/profession-packs.spec.ts

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# The names below must not collide with names the checkout's .env sets (it defines BACKEND_PORT, FRONTEND_PORT and PORT
# for the dev stack, and sourcing it would overwrite a variable of the same name). Hence the E2E_ prefix.
E2E_DB="${PACKS_E2E_DB:-delegora_packs_v1_e2e_test}"
E2E_BACKEND_PORT="${PACKS_E2E_BACKEND_PORT:-19231}"
E2E_FRONTEND_PORT="${PACKS_E2E_FRONTEND_PORT:-19232}"
E2E_STATE="${PACKS_E2E_STATE:-/tmp/delegora-packs-e2e}"

case "$E2E_DB" in
  *_test) ;;
  *) echo "refusing: the stack database must end in _test (got $E2E_DB)" >&2; exit 1 ;;
esac

# The checkout's .env supplies the Postgres role and password. The DSN is built here so the password is never printed.
source_env() {
  set -a
  # shellcheck disable=SC1091
  . "$ROOT/.env"
  set +a
}

with_db() { # with_db <database name>: the checkout's DATABASE_URL with its database replaced
  printf '%s' "$BASE_DSN" | sed -E "s#/[^/?]+(\?|\$)#/$1\\1#"
}

stop_pids() {
  local name pid
  for name in backend frontend; do
    [ -f "$E2E_STATE/$name.pid" ] || continue
    pid="$(cat "$E2E_STATE/$name.pid")"
    if kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
      echo "stopped $name (pid $pid)"
    fi
    rm -f "$E2E_STATE/$name.pid"
  done
}

cmd_down() { stop_pids; }

cmd_up() {
  mkdir -p "$E2E_STATE"
  source_env
  BASE_DSN="$DATABASE_URL"
  local dsn admin_dsn exists
  dsn="$(with_db "$E2E_DB")"
  admin_dsn="$(with_db postgres)"

  exists="$(psql "$admin_dsn" -Atc "SELECT 1 FROM pg_database WHERE datname = '$E2E_DB'")"
  if [ "$exists" != "1" ]; then
    echo "creating database $E2E_DB"
    psql "$admin_dsn" -v ON_ERROR_STOP=1 -c "CREATE DATABASE \"$E2E_DB\""
  fi

  (cd "$ROOT" && pnpm catalog:build >"$E2E_STATE/catalog.log" 2>&1)
  (cd "$ROOT/server" && DATABASE_URL="$dsn" go run ./cmd/migrate up >"$E2E_STATE/migrate.log" 2>&1)
  (cd "$ROOT/server" && go build -o "$E2E_STATE/delegora-server" ./cmd/server)

  stop_pids
  (
    cd "$ROOT/server"
    export DATABASE_URL="$dsn" PORT="$E2E_BACKEND_PORT"
    export FRONTEND_ORIGIN="http://localhost:$E2E_FRONTEND_PORT" CORS_ALLOWED_ORIGINS="http://localhost:$E2E_FRONTEND_PORT"
    export MULTICA_APP_URL="http://localhost:$E2E_FRONTEND_PORT" DELEGORA_APP_URL="http://localhost:$E2E_FRONTEND_PORT"
    export APP_ENV=development DELEGORA_TEST_ROUTES=1 FF_PROFESSION_PACKS=true
    export DELEGORA_DEV_VERIFICATION_CODE=888888 RATE_LIMIT_AUTH=1000 RATE_LIMIT_AUTH_VERIFY=1000
    unset RESEND_API_KEY SMTP_HOST SMTP_USERNAME SMTP_PASSWORD MULTICA_LLM_API_KEY GOOGLE_CLIENT_ID GOOGLE_CLIENT_SECRET
    unset AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY CLOUDFRONT_PRIVATE_KEY GITHUB_APP_PRIVATE_KEY GITHUB_WEBHOOK_SECRET
    exec "$E2E_STATE/delegora-server" >"$E2E_STATE/backend.log" 2>&1
  ) &
  echo $! >"$E2E_STATE/backend.pid"

  for _ in $(seq 1 90); do
    curl -sf "http://localhost:$E2E_BACKEND_PORT/health" >/dev/null 2>&1 && break
    sleep 1
  done
  curl -sf "http://localhost:$E2E_BACKEND_PORT/health" >/dev/null || { echo "backend did not start; see $E2E_STATE/backend.log" >&2; exit 1; }

  (
    cd "$ROOT"
    export DELEGORA_WEB_DIST_DIR=".next/e2e-packs" FRONTEND_PORT="$E2E_FRONTEND_PORT" REMOTE_API_URL="http://localhost:$E2E_BACKEND_PORT" NEXT_PUBLIC_API_URL="http://localhost:$E2E_BACKEND_PORT"
    exec pnpm --filter @delegora/web dev >"$E2E_STATE/frontend.log" 2>&1
  ) &
  echo $! >"$E2E_STATE/frontend.pid"

  for _ in $(seq 1 180); do
    curl -sf "http://localhost:$E2E_FRONTEND_PORT/" >/dev/null 2>&1 && break
    sleep 1
  done

  # next dev adds the stack's build directory to apps/web/tsconfig.json. Put back a file that holds only those lines.
  if ! git -C "$ROOT" diff --quiet -- apps/web/tsconfig.json &&
    ! git -C "$ROOT" diff -U0 -- apps/web/tsconfig.json | grep -E '^[-+][^-+]' | grep -qv 'e2e-packs'; then
    git -C "$ROOT" checkout -- apps/web/tsconfig.json
  fi

  echo "backend   http://localhost:$E2E_BACKEND_PORT   (log $E2E_STATE/backend.log)"
  echo "frontend  http://localhost:$E2E_FRONTEND_PORT  (log $E2E_STATE/frontend.log)"
  echo "database  $E2E_DB"
}

# Runs Playwright against the stack. Extra arguments go to `playwright test`, e.g. e2e/profession-packs.spec.ts.
cmd_test() {
  source_env
  BASE_DSN="$DATABASE_URL"
  cd "$ROOT"
  DATABASE_URL="$(with_db "$E2E_DB")" \
    PORT="$E2E_BACKEND_PORT" \
    NEXT_PUBLIC_API_URL="http://localhost:$E2E_BACKEND_PORT" \
    PLAYWRIGHT_BASE_URL="http://localhost:$E2E_FRONTEND_PORT" \
    DELEGORA_DEV_VERIFICATION_CODE=888888 \
    pnpm exec playwright test --output "$E2E_STATE/test-results" "${@:2}"
}

case "${1:-}" in
  up) cmd_up ;;
  down) cmd_down ;;
  test) cmd_test "$@" ;;
  *) echo "usage: $0 up|down|test [playwright args]" >&2; exit 2 ;;
esac
