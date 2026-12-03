# Environment for the isolated managed-machine e2e stack. Source it; do not run it.
#
#   . e2e/managed-machine-stack/env.sh
#
# The database is the isolated one, derived from the checkout's .env.worktree at
# runtime. Nothing is printed and no .env file is written. The script refuses to
# run against a DSN that does not name the isolated database, or against `multica`.

_repo_root="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"

_iso_dsn="$(grep '^DATABASE_URL=' "$_repo_root/.env.worktree" | head -1 | cut -d= -f2- \
  | sed -E 's#/[^/?]+(\?|$)#/delegora_phase2_iso_e2e\1#')"
case "$_iso_dsn" in
  *delegora_phase2_iso_e2e*) ;;
  *) echo "env.sh: refusing, DSN does not name the isolated database" >&2; return 1 2>/dev/null || exit 1 ;;
esac
case "$_iso_dsn" in
  */multica|*/multica\?*) echo "env.sh: refusing, the dev database is not used here" >&2; return 1 2>/dev/null || exit 1 ;;
esac

export DATABASE_URL="$_iso_dsn"
export PORT=18941
export FRONTEND_PORT=13941
export APP_ENV=development
export FF_MANAGED_MACHINE=true
export DELEGORA_DEV_VERIFICATION_CODE=888888
export DELEGORA_CLOUD_URL=http://127.0.0.1:18943
export CLOUD_STUB_PORT=18943
export RATE_LIMIT_AUTH=1000
export RATE_LIMIT_AUTH_VERIFY=1000
export FRONTEND_ORIGIN=http://localhost:13941
export NEXT_PUBLIC_API_URL=http://localhost:18941
export NEXT_PUBLIC_WS_URL=ws://localhost:18941/ws
export MULTICA_SERVER_URL=http://localhost:18941
export MULTICA_APP_URL=http://localhost:13941
# JWT_SECRET is generated per run by the start script, never stored here.

unset _iso_dsn _repo_root
