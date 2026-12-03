#!/usr/bin/env bash
# Runs the managed-machine e2e stack on isolated ports, with the isolated database.
#
#   e2e/managed-machine-stack/run.sh <command>
#
# Commands:
#   build-api    build the API and migration binaries from the checkout into $STACK_DIR
#   migrate      apply migrations to the isolated database
#   stub         start the local cloud stub (entitlement + Fleet) on 127.0.0.1:18943
#   api          start the API on 127.0.0.1:18941 (JWT_SECRET is generated per start)
#   web-prepare  copy the web app and packages into $STACK_DIR/repo (the dev stack's
#                .next in the checkout is left alone) and link node_modules back
#   web-build    next build of the copy (NEXT_PUBLIC_* are baked in here)
#   web-start    next start of the copy on 127.0.0.1:13941
#   stop         stop the processes this script started (by PID file)
#
# The checkout's live dev stack (ports 5432, 18131, 13051) is never touched.

set -euo pipefail

REPO="$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"
STACK_DIR="${MANAGED_STACK_DIR:-${TMPDIR:-/tmp}/delegora-managed-stack}"
mkdir -p "$STACK_DIR"

# shellcheck source=env.sh
. "$REPO/e2e/managed-machine-stack/env.sh"

pid_file() { echo "$STACK_DIR/$1.pid"; }

start_bg() { # name, command...
  local name="$1"; shift
  nohup "$@" >"$STACK_DIR/$name.log" 2>&1 &
  echo $! >"$(pid_file "$name")"
  echo "started $name pid=$!"
}

case "${1:-}" in
  build-api)
    (cd "$REPO/server" && go build -o "$STACK_DIR/api" ./cmd/server && go build -o "$STACK_DIR/migrate" ./cmd/migrate)
    echo "built $STACK_DIR/api and $STACK_DIR/migrate"
    ;;
  migrate)
    (cd "$REPO/server" && "$STACK_DIR/migrate" up)
    ;;
  stub)
    start_bg cloud-stub node "$REPO/e2e/managed-machine-stack/cloud-stub.mjs"
    ;;
  api)
    export JWT_SECRET="$(openssl rand -hex 32)"
    (cd "$STACK_DIR" && start_bg api ./api)
    ;;
  web-prepare)
    mkdir -p "$STACK_DIR/repo"
    rsync -a --delete \
      --exclude node_modules --exclude .next --exclude .turbo --exclude '*.tsbuildinfo' \
      --exclude .git --exclude server --exclude apps/desktop --exclude apps/mobile \
      --exclude apps/docs --exclude e2e --exclude '.env*' --exclude '*.log' \
      "$REPO/" "$STACK_DIR/repo/"
    for nm in node_modules apps/web/node_modules $(cd "$REPO" && ls -d packages/*/node_modules 2>/dev/null); do
      mkdir -p "$STACK_DIR/repo/$(dirname "$nm")"
      ln -sfn "$REPO/$nm" "$STACK_DIR/repo/$nm"
    done
    echo "web copy ready at $STACK_DIR/repo"
    ;;
  web-build)
    (cd "$STACK_DIR/repo/apps/web" && NODE_ENV=production ./node_modules/.bin/next build --webpack)
    ;;
  web-start)
    (cd "$STACK_DIR/repo/apps/web" && start_bg web ./node_modules/.bin/next start --port "$FRONTEND_PORT")
    ;;
  stop)
    for f in "$STACK_DIR"/*.pid; do
      [ -e "$f" ] || continue
      kill "$(cat "$f")" 2>/dev/null && echo "stopped $(basename "$f" .pid)" || true
      rm -f "$f"
    done
    ;;
  *)
    sed -n '2,20p' "$0"
    exit 2
    ;;
esac
