#!/usr/bin/env bash
# Checks a production .env before scripts/deploy.sh pushes any image. The deploy
# pipes the server's .env through this script over ssh, so a bad server config
# stops the deploy before anything is built or pushed.
#
# Usage:
#   scripts/deploy-preflight.sh <env-file>
#   scripts/deploy-preflight.sh -          # read the env file from stdin
#
# Every problem is printed on its own line as "preflight: FAIL: ..."; the script
# exits 1 when there is at least one. "WARN" lines do not fail the check. Values
# are read, never sourced, and are never printed except URLs in messages.
#
# The names and rules follow the code that reads them:
#   APP_ENV, JWT_SECRET                 server/cmd/server/main.go, server/internal/auth/jwt.go
#   RESEND_API_KEY, SMTP_HOST           server/cmd/server/main.go, server/internal/service/email.go
#   FRONTEND_ORIGIN, DELEGORA_APP_URL,   server/cmd/server/router.go, server/internal/realtime/hub.go
#   CORS_ALLOWED_ORIGINS,
#   DELEGORA_PUBLIC_URL, DELEGORA_TRUSTED_PROXIES
#   RATE_LIMIT_TRUSTED_PROXIES          server/cmd/server/router.go
#   DELEGORA_DEV_VERIFICATION_CODE       server/internal/handler/auth.go
#   PLATFORM_APP_URL, PLATFORM_CONSOLE_ORIGIN,
#   PLATFORM_DEV_VERIFICATION_CODE      platform-management/internal/config/config.go
#   DELEGORA_PLUGIN_DEV_ORIGINS, _CA     server/internal/service/plugin.go
#   GOOGLE_CLIENT_ID, GOOGLE_REDIRECT_URI server/internal/handler/auth.go
set -euo pipefail
set -f # values are split on commas only; never glob-expanded

SOURCE="${1:?usage: scripts/deploy-preflight.sh <env-file> | -}"
if [ "$SOURCE" != "-" ] && [ ! -r "$SOURCE" ]; then
  echo "preflight: cannot read $SOURCE" >&2
  exit 2
fi

# Parses KEY=VALUE lines into KEY<TAB>VALUE, one line per key; the last
# assignment wins, as it does for docker compose. Matching surrounding quotes
# are removed. Nothing is evaluated.
PARSE_AWK='
  { sub(/\r$/, "") }
  /^[[:space:]]*(#|$)/ { next }
  {
    line = $0
    sub(/^[[:space:]]*/, "", line)
    sub(/^export[[:space:]]+/, "", line)
    eq = index(line, "=")
    if (eq == 0) next
    key = substr(line, 1, eq - 1)
    sub(/[[:space:]]+$/, "", key)
    value = substr(line, eq + 1)
    if (value ~ /^".*"$/ || value ~ /^'\''.*'\''$/) value = substr(value, 2, length(value) - 2)
    values[key] = value
  }
  END { for (key in values) printf "%s\t%s\n", key, values[key] }
'
PARSED="$(awk "$PARSE_AWK" "$SOURCE")"

lookup() {
  local value
  value="$(awk -v key="$1" 'index($0, key "\t") == 1 { print substr($0, length(key) + 2) }' <<<"$PARSED")"
  trim "$value"
}

trim() {
  local value="$1"
  value="${value#"${value%%[![:space:]]*}"}"
  printf '%s' "${value%"${value##*[![:space:]]}"}"
}

failures=0
warnings=0
fail() {
  echo "preflight: FAIL: $*" >&2
  failures=$((failures + 1))
}
warn() {
  echo "preflight: WARN: $*" >&2
  warnings=$((warnings + 1))
}

# A public origin: https, not loopback. A comma-separated list is checked item by item.
check_public_origins() {
  local name="$1" value="$2" item
  if [ -z "$value" ]; then
    fail "$name is not set"
    return
  fi
  local IFS=','
  for item in $value; do
    item="$(trim "$item")"
    case "$item" in
      https://*) ;;
      *) fail "$name must start with https:// (got \"$item\")"; continue ;;
    esac
    case "$item" in
      *localhost* | *127.0.0.1*) fail "$name must not point at localhost or 127.0.0.1 (got \"$item\")" ;;
    esac
  done
}

APP_ENV_VALUE="$(lookup APP_ENV)"
if [ "$(printf '%s' "$APP_ENV_VALUE" | tr '[:upper:]' '[:lower:]')" != "production" ]; then
  fail "APP_ENV must be production (got \"${APP_ENV_VALUE:-unset}\")"
fi

JWT_VALUE="$(lookup JWT_SECRET)"
if [ -z "$JWT_VALUE" ]; then
  fail "JWT_SECRET is not set (generate one with: openssl rand -hex 32)"
else
  if [ "${#JWT_VALUE}" -lt 32 ]; then
    fail "JWT_SECRET must be at least 32 characters"
  fi
  case "$JWT_VALUE" in
    delegora-dev-secret-change-in-production | change-me-in-production)
      fail "JWT_SECRET is a publicly known default; generate a new one" ;;
  esac
fi

check_public_origins FRONTEND_ORIGIN "$(lookup FRONTEND_ORIGIN)"
check_public_origins DELEGORA_APP_URL "$(lookup DELEGORA_APP_URL)"
check_public_origins CORS_ALLOWED_ORIGINS "$(lookup CORS_ALLOWED_ORIGINS)"
check_public_origins DELEGORA_PUBLIC_URL "$(lookup DELEGORA_PUBLIC_URL)"
check_public_origins PLATFORM_APP_URL "$(lookup PLATFORM_APP_URL)"
check_public_origins PLATFORM_CONSOLE_ORIGIN "$(lookup PLATFORM_CONSOLE_ORIGIN)"

if [ -z "$(lookup RESEND_API_KEY)" ] && [ -z "$(lookup SMTP_HOST)" ]; then
  fail "RESEND_API_KEY or SMTP_HOST must be set; without an email provider, login codes are only written to the log"
fi

if [ -z "$(lookup DELEGORA_TRUSTED_PROXIES)" ]; then
  fail "DELEGORA_TRUSTED_PROXIES is not set; behind nginx the backend would take the proxy address as every client IP"
fi
if [ -z "$(lookup RATE_LIMIT_TRUSTED_PROXIES)" ]; then
  fail "RATE_LIMIT_TRUSTED_PROXIES is not set; behind nginx every user would share one rate-limit bucket"
fi

PROFILES="$(lookup COMPOSE_PROFILES)"
PROFILES="${PROFILES// /}"
case ",$PROFILES," in
  *,proxy,*)
    if [ -z "$(lookup TLS_DOMAIN)" ]; then fail "TLS_DOMAIN is not set; COMPOSE_PROFILES includes proxy"; fi
    if [ -z "$(lookup TLS_EMAIL)" ]; then fail "TLS_EMAIL is not set; COMPOSE_PROFILES includes proxy"; fi
    ;;
esac

if [ -n "$(lookup DELEGORA_DEV_VERIFICATION_CODE)" ]; then
  fail "DELEGORA_DEV_VERIFICATION_CODE must be empty in production (it fixes the login code)"
fi
if [ -n "$(lookup PLATFORM_DEV_VERIFICATION_CODE)" ]; then
  fail "PLATFORM_DEV_VERIFICATION_CODE must be empty in production (it fixes the login code)"
fi
if [ -n "$(lookup DELEGORA_PLUGIN_DEV_ORIGINS)" ]; then
  fail "DELEGORA_PLUGIN_DEV_ORIGINS must be empty in production"
fi
if [ -n "$(lookup DELEGORA_PLUGIN_DEV_CA)" ]; then
  fail "DELEGORA_PLUGIN_DEV_CA must be empty in production"
fi

if [ -n "$(lookup GOOGLE_CLIENT_ID)" ]; then
  TLS_DOMAIN_VALUE="$(lookup TLS_DOMAIN)"
  if [ -n "$TLS_DOMAIN_VALUE" ]; then
    expected_redirect="https://app.$TLS_DOMAIN_VALUE/auth/callback"
  else
    app_url="$(lookup DELEGORA_APP_URL)"
    expected_redirect="${app_url%/}/auth/callback"
  fi
  if [ "$(lookup GOOGLE_REDIRECT_URI)" != "$expected_redirect" ]; then
    warn "GOOGLE_REDIRECT_URI should be $expected_redirect for Google login to return to the app"
  fi
fi

if [ "$failures" -gt 0 ]; then
  echo "preflight: $failures problem(s) in the env file; fix the server's .env, then deploy again" >&2
  exit 1
fi
echo "preflight: ok ($warnings warning(s))"
