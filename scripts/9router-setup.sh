#!/usr/bin/env bash
# Sets up the 9router gateway that gives the company knowledge sidecar its chat
# and embedding models. Run it from the directory that holds .env and the compose
# file, after filling GEMINI_API_KEY in .env. It is safe to run again: every step
# checks what already exists.
#
#   1. generates the 9router secrets that are still empty (NINEROUTER_*)
#   2. fills the knowledge model settings that are still empty, so they point at
#      the 9router service on the knowledge network
#   3. starts the 9router service (profile knowledge)
#   4. adds a Gemini provider connection from GEMINI_API_KEY, once
#   5. creates the API key the knowledge sidecar and backend send, once, and
#      writes it to .env (it is never printed)
#
# Afterwards restart the backend so it reads the new .env values:
#   docker compose --env-file .env -f docker-compose.selfhost.yml up -d --no-deps backend
#
# Environment (for tests and unusual hosts):
#   NINEROUTER_ADMIN_URL   where this script reaches 9router (default http://127.0.0.1:20128)
#   NINEROUTER_SKIP_START  set to 1 to skip starting the container
set -euo pipefail

ENV_FILE=".env"
COMPOSE_FILE="docker-compose.selfhost.yml"

usage() {
  cat <<'EOF'
Usage: scripts/9router-setup.sh [--env-file FILE] [--compose FILE]

Defaults: --env-file .env, --compose docker-compose.selfhost.yml
EOF
}

die() {
  echo "9router-setup: $*" >&2
  exit 1
}

info() {
  echo "9router-setup: $*"
}

while [ $# -gt 0 ]; do
  case "$1" in
    --env-file) [ $# -ge 2 ] || die "--env-file needs a value"; ENV_FILE="$2"; shift 2 ;;
    --compose) [ $# -ge 2 ] || die "--compose needs a value"; COMPOSE_FILE="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; die "unknown argument: $1" ;;
  esac
done

for tool in python3 openssl curl docker; do
  if [ "$tool" = docker ] && [ "${NINEROUTER_SKIP_START:-0}" = 1 ]; then continue; fi
  command -v "$tool" >/dev/null 2>&1 || die "$tool is required"
done
[ -f "$ENV_FILE" ] || die "$ENV_FILE does not exist; copy .env.example first"

ADMIN_URL="${NINEROUTER_ADMIN_URL:-http://127.0.0.1:20128}"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

# env_get KEY prints the value of KEY in $ENV_FILE (empty when unset).
env_get() {
  python3 - "$ENV_FILE" "$1" <<'PY'
import sys
path, key = sys.argv[1], sys.argv[2]
value = ""
for line in open(path, encoding="utf-8"):
    if line.startswith(key + "="):
        value = line.rstrip("\n")[len(key) + 1:]
print(value, end="")
PY
}

# env_set KEY VALUE writes KEY into $ENV_FILE, replacing an existing line. The
# value is passed through the environment so it never appears in a command line.
env_set() {
  ENV_SET_VALUE="$2" python3 - "$ENV_FILE" "$1" <<'PY'
import os, sys
path, key = sys.argv[1], sys.argv[2]
value = os.environ["ENV_SET_VALUE"]
lines = open(path, encoding="utf-8").read().split("\n")
out, done = [], False
for line in lines:
    if line.startswith(key + "=") and not done:
        out.append(f"{key}={value}")
        done = True
    else:
        out.append(line)
if not done:
    if out and out[-1] == "":
        out.insert(len(out) - 1, f"{key}={value}")
    else:
        out.append(f"{key}={value}")
open(path, "w", encoding="utf-8").write("\n".join(out))
PY
}

# env_default KEY VALUE sets KEY only when it is empty or missing.
env_default() {
  if [ -z "$(env_get "$1")" ]; then
    env_set "$1" "$2"
    info "set $1"
  fi
}

# 1. Secrets. The 9router container refuses to start without them.
for spec in NINEROUTER_INITIAL_PASSWORD:16 NINEROUTER_JWT_SECRET:32 NINEROUTER_API_KEY_SECRET:32 NINEROUTER_MACHINE_ID_SALT:16; do
  key="${spec%%:*}"; bytes="${spec##*:}"
  if [ -z "$(env_get "$key")" ]; then
    env_set "$key" "$(openssl rand -hex "$bytes")"
    info "generated $key"
  fi
done

# 2. Knowledge model settings. Values already in .env are kept, so an install that
#    uses another model or endpoint is not changed.
env_default KNOWLEDGE_EMBEDDING_PROVIDER generic
env_default KNOWLEDGE_EMBEDDING_URL "http://9router:20128/v1"
env_default KNOWLEDGE_EMBEDDING_MODEL "gemini/gemini-embedding-001"
env_default KNOWLEDGE_EMBEDDING_DIMENSION 1536
env_default KNOWLEDGE_LLM_BASE_URL "http://9router:20128/v1"
env_default KNOWLEDGE_LLM_MODEL "gemini/gemini-3.5-flash-lite"
ssrf="$(env_get KNOWLEDGE_SSRF_WHITELIST_EXTRA)"
if [ -z "$ssrf" ]; then
  env_set KNOWLEDGE_SSRF_WHITELIST_EXTRA "9router,host.docker.internal"
  info "set KNOWLEDGE_SSRF_WHITELIST_EXTRA"
elif ! printf '%s' "$ssrf" | tr ',' '\n' | grep -qx 9router; then
  env_set KNOWLEDGE_SSRF_WHITELIST_EXTRA "$ssrf,9router"
  info "added 9router to KNOWLEDGE_SSRF_WHITELIST_EXTRA"
fi

# 3. The 9router service.
if [ "${NINEROUTER_SKIP_START:-0}" != 1 ]; then
  docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" --profile knowledge \
    up -d --no-deps 9router >/dev/null
  info "started the 9router service"
fi

wait_for_admin() {
  local deadline=$((SECONDS + 120)) code
  while [ "$SECONDS" -lt "$deadline" ]; do
    code="$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$ADMIN_URL/api/settings" || true)"
    if [ "$code" != 000 ] && [ "$code" -lt 500 ]; then return 0; fi
    sleep 2
  done
  die "9router does not answer at $ADMIN_URL; check: docker logs 9router"
}
wait_for_admin

# api_json METHOD PATH [BODY_FILE] [COOKIE_JAR] prints the response body and fails on HTTP >= 400.
api_json() {
  local method="$1" path="$2" body="${3:-}" jar="${4:-$WORK/jar}" out code
  out="$WORK/resp.json"
  if [ -n "$body" ]; then
    code="$(curl -s -o "$out" -w '%{http_code}' --max-time 30 -b "$jar" -c "$jar" \
      -X "$method" "$ADMIN_URL$path" -H 'Content-Type: application/json' --data-binary "@$body")"
  else
    code="$(curl -s -o "$out" -w '%{http_code}' --max-time 30 -b "$jar" -c "$jar" -X "$method" "$ADMIN_URL$path")"
  fi
  if [ "$code" -ge 400 ]; then
    die "9router $method $path failed with HTTP $code"
  fi
  cat "$out"
}

# 4. Log in with the initial password. Once the dashboard password is changed in
#    the UI, this step fails and the .env value is no longer the login.
umask 077
PW="$(env_get NINEROUTER_INITIAL_PASSWORD)" python3 -c 'import json,os; print(json.dumps({"password": os.environ["PW"]}))' > "$WORK/login.json"
login_code="$(curl -s -o "$WORK/login-resp.json" -w '%{http_code}' --max-time 30 -c "$WORK/jar" \
  -X POST "$ADMIN_URL/api/auth/login" -H 'Content-Type: application/json' --data-binary "@$WORK/login.json")"
if [ "$login_code" != 200 ]; then
  die "login to 9router failed (HTTP $login_code). If the dashboard password was changed in the UI, sign in there instead of using NINEROUTER_INITIAL_PASSWORD."
fi

# 5. Gemini provider connection, added once.
api_json GET /api/providers >"$WORK/providers.json"
has_gemini="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(any(c.get("provider")=="gemini" for c in d.get("connections",[])))' "$WORK/providers.json")"
if [ "$has_gemini" = True ]; then
  info "Gemini provider already connected"
else
  gemini_key="$(env_get GEMINI_API_KEY)"
  [ -n "$gemini_key" ] || die "GEMINI_API_KEY is empty in $ENV_FILE. Fill it in (Google AI Studio) and run this script again."
  GEMINI_KEY="$gemini_key" python3 -c 'import json,os; print(json.dumps({"provider":"gemini","name":"Gemini","apiKey":os.environ["GEMINI_KEY"]}))' > "$WORK/provider.json"
  api_json POST /api/providers "$WORK/provider.json" >/dev/null
  info "connected the Gemini provider"
fi

# 6. API key for the knowledge sidecar and the backend, created once. Its value is
#    stored in .env and never printed.
if [ -z "$(env_get KNOWLEDGE_LLM_API_KEY)" ]; then
  printf '{"name": "delegora-kb"}' > "$WORK/key.json"
  api_json POST /api/keys "$WORK/key.json" >"$WORK/key-resp.json"
  new_key="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("key",""))' "$WORK/key-resp.json")"
  [ -n "$new_key" ] || die "9router created no key"
  env_set KNOWLEDGE_LLM_API_KEY "$new_key"
  env_set KNOWLEDGE_EMBEDDING_API_KEY "$new_key"
  info "created the 9router API key and wrote it to $ENV_FILE"
else
  info "9router API key already in $ENV_FILE"
fi

info "done. Restart the backend so it reads the new values:"
echo "  docker compose --env-file $ENV_FILE -f $COMPOSE_FILE up -d --no-deps backend"
