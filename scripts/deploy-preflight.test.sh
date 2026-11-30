#!/usr/bin/env bash
# Offline tests for scripts/deploy-preflight.sh: a passing production env, one
# failing case per rule, and the warning. Run: bash scripts/deploy-preflight.test.sh
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PREFLIGHT="$ROOT_DIR/scripts/deploy-preflight.sh"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
failed=0

# A production env that passes every rule.
base_env() {
  cat <<'EOF'
APP_ENV=production
JWT_SECRET=0123456789abcdef0123456789abcdef
FRONTEND_ORIGIN=https://app.delegora.io.vn
DELEGORA_APP_URL=https://app.delegora.io.vn
CORS_ALLOWED_ORIGINS=https://app.delegora.io.vn
DELEGORA_PUBLIC_URL=https://app.delegora.io.vn
PLATFORM_APP_URL=https://platform.delegora.io.vn
PLATFORM_CONSOLE_ORIGIN=https://platform.delegora.io.vn
RESEND_API_KEY=re_test_key
DELEGORA_TRUSTED_PROXIES=172.16.0.0/12
RATE_LIMIT_TRUSTED_PROXIES=172.16.0.0/12
COMPOSE_PROFILES=proxy
TLS_DOMAIN=delegora.io.vn
TLS_EMAIL=ops@example.com
EOF
}

# make_env <name> [-KEY ...] [KEY=value ...]
# Writes the base env to $WORK/<name>.env minus the -KEY names, then appends the
# KEY=value overrides (the last assignment wins, as in the script). Prints the path.
make_env() {
  local out="$WORK/$1.env" arg drop=" " line key
  shift
  for arg in "$@"; do
    case "$arg" in
      -*) drop="$drop${arg#-} " ;;
    esac
  done
  : >"$out"
  while IFS= read -r line; do
    key="${line%%=*}"
    case "$drop" in
      *" $key "*) continue ;;
    esac
    printf '%s\n' "$line" >>"$out"
  done < <(base_env)
  for arg in "$@"; do
    case "$arg" in
      -*) ;;
      *) printf '%s\n' "$arg" >>"$out" ;;
    esac
  done
  printf '%s\n' "$out"
}

report() {
  # report <ok|FAIL> <name> [details]
  if [ "$1" = ok ]; then
    echo "ok   - $2"
    return 0
  fi
  echo "FAIL - $2"
  if [ -n "${3:-}" ]; then
    printf '%s\n' "$3" | sed 's/^/       /'
  fi
  failed=1
}

expect_pass() {
  # expect_pass <name> <env-file> [warn-fragment]
  local name="$1" file="$2" out status=0
  out="$(bash "$PREFLIGHT" "$file" 2>&1)" || status=$?
  if [ "$status" -ne 0 ]; then
    report FAIL "$name" "expected exit 0, got $status:
$out"
  elif [ -n "${3:-}" ] && ! grep -Fq -- "$3" <<<"$out"; then
    report FAIL "$name" "expected a warning containing: $3
$out"
  else
    report ok "$name"
  fi
}

expect_fail() {
  # expect_fail <name> <env-file> <message-fragment>
  local name="$1" file="$2" fragment="$3" out status=0
  out="$(bash "$PREFLIGHT" "$file" 2>&1)" || status=$?
  if [ "$status" -ne 1 ]; then
    report FAIL "$name" "expected exit 1, got $status:
$out"
  elif ! grep -Fq -- "$fragment" <<<"$out"; then
    report FAIL "$name" "expected a message containing: $fragment
$out"
  else
    report ok "$name"
  fi
}

expect_pass "passing production env" "$(make_env pass)"

stdin_out="$(bash "$PREFLIGHT" - <"$WORK/pass.env" 2>&1)" && stdin_status=0 || stdin_status=$?
if [ "$stdin_status" -eq 0 ] && grep -Fq "preflight: ok" <<<"$stdin_out"; then
  report ok "reads the env from stdin"
else
  report FAIL "reads the env from stdin" "exit $stdin_status: $stdin_out"
fi

missing_out="$(bash "$PREFLIGHT" "$WORK/does-not-exist.env" 2>&1)" && missing_status=0 || missing_status=$?
if [ "$missing_status" -eq 2 ]; then
  report ok "unreadable file exits 2"
else
  report FAIL "unreadable file exits 2" "exit $missing_status: $missing_out"
fi

# APP_ENV
expect_fail "APP_ENV=staging fails" "$(make_env app-env-staging APP_ENV=staging)" "APP_ENV must be production"
expect_fail "APP_ENV unset fails" "$(make_env app-env-unset -APP_ENV)" "APP_ENV must be production"

# JWT_SECRET
expect_fail "JWT_SECRET unset fails" "$(make_env jwt-unset -JWT_SECRET)" "JWT_SECRET is not set"
expect_fail "JWT_SECRET of 31 characters fails" "$(make_env jwt-short JWT_SECRET=0123456789abcdef0123456789abcde)" "at least 32 characters"
expect_fail "default dev JWT_SECRET fails" "$(make_env jwt-default JWT_SECRET=delegora-dev-secret-change-in-production)" "publicly known default"
expect_fail "change-me JWT_SECRET fails" "$(make_env jwt-change-me JWT_SECRET=change-me-in-production)" "publicly known default"

# Public origins
expect_fail "FRONTEND_ORIGIN over http fails" "$(make_env frontend-http FRONTEND_ORIGIN=http://app.delegora.io.vn)" "FRONTEND_ORIGIN must start with https://"
expect_fail "DELEGORA_APP_URL on localhost fails" "$(make_env app-url-localhost DELEGORA_APP_URL=https://localhost:3000)" "DELEGORA_APP_URL must not point at localhost"
expect_fail "DELEGORA_APP_URL unset fails" "$(make_env app-url-unset -DELEGORA_APP_URL)" "DELEGORA_APP_URL is not set"
expect_fail "CORS_ALLOWED_ORIGINS with 127.0.0.1 fails" "$(make_env cors-loopback CORS_ALLOWED_ORIGINS=https://app.delegora.io.vn,https://127.0.0.1:3000)" "CORS_ALLOWED_ORIGINS must not point at localhost"
expect_fail "DELEGORA_PUBLIC_URL over http fails" "$(make_env public-http DELEGORA_PUBLIC_URL=http://api.delegora.io.vn)" "DELEGORA_PUBLIC_URL must start with https://"
expect_fail "PLATFORM_APP_URL over http fails" "$(make_env platform-app-http PLATFORM_APP_URL=http://platform.delegora.io.vn)" "PLATFORM_APP_URL must start with https://"
expect_fail "PLATFORM_CONSOLE_ORIGIN on localhost fails" "$(make_env console-localhost PLATFORM_CONSOLE_ORIGIN=https://localhost:30001)" "PLATFORM_CONSOLE_ORIGIN must not point at localhost"
expect_fail "PLATFORM_APP_URL unset fails" "$(make_env platform-app-unset -PLATFORM_APP_URL)" "PLATFORM_APP_URL is not set"

# Email provider
expect_fail "no email provider fails" "$(make_env no-email -RESEND_API_KEY)" "RESEND_API_KEY or SMTP_HOST must be set"
expect_pass "SMTP_HOST alone is an email provider" "$(make_env smtp-only -RESEND_API_KEY SMTP_HOST=smtp.example.com)"

# Trusted proxies
expect_fail "DELEGORA_TRUSTED_PROXIES unset fails" "$(make_env trusted-unset -DELEGORA_TRUSTED_PROXIES)" "DELEGORA_TRUSTED_PROXIES is not set"
expect_fail "RATE_LIMIT_TRUSTED_PROXIES unset fails" "$(make_env rate-unset -RATE_LIMIT_TRUSTED_PROXIES)" "RATE_LIMIT_TRUSTED_PROXIES is not set"

# TLS settings only when the proxy profile runs
expect_fail "proxy profile without TLS_DOMAIN fails" "$(make_env tls-domain-unset -TLS_DOMAIN)" "TLS_DOMAIN is not set"
expect_fail "proxy profile without TLS_EMAIL fails" "$(make_env tls-email-unset -TLS_EMAIL)" "TLS_EMAIL is not set"
expect_pass "profiles without proxy need no TLS settings" "$(make_env no-proxy -TLS_DOMAIN -TLS_EMAIL COMPOSE_PROFILES=collab)"
expect_pass "proxy among several profiles passes with TLS set" "$(make_env proxy-list 'COMPOSE_PROFILES=collab, proxy')"
expect_fail "proxy among several profiles needs TLS_DOMAIN" "$(make_env proxy-list-no-tls -TLS_DOMAIN 'COMPOSE_PROFILES=collab, proxy')" "TLS_DOMAIN is not set"

# Dev verification codes and plugin dev hooks must be empty
expect_fail "DELEGORA_DEV_VERIFICATION_CODE set fails" "$(make_env mul-dev-code DELEGORA_DEV_VERIFICATION_CODE=123456)" "DELEGORA_DEV_VERIFICATION_CODE must be empty"
expect_fail "PLATFORM_DEV_VERIFICATION_CODE set fails" "$(make_env platform-dev-code PLATFORM_DEV_VERIFICATION_CODE=123456)" "PLATFORM_DEV_VERIFICATION_CODE must be empty"
expect_pass "empty dev verification codes pass" "$(make_env dev-codes-empty DELEGORA_DEV_VERIFICATION_CODE= PLATFORM_DEV_VERIFICATION_CODE=)"
expect_fail "DELEGORA_PLUGIN_DEV_ORIGINS set fails" "$(make_env plugin-origins DELEGORA_PLUGIN_DEV_ORIGINS=https://127.0.0.1:8443)" "DELEGORA_PLUGIN_DEV_ORIGINS must be empty"
expect_fail "DELEGORA_PLUGIN_DEV_CA set fails" "$(make_env plugin-ca DELEGORA_PLUGIN_DEV_CA=/etc/ssl/dev-ca.pem)" "DELEGORA_PLUGIN_DEV_CA must be empty"

# Google redirect is a warning only
google_ok="$(make_env google-ok GOOGLE_CLIENT_ID=client.apps.example GOOGLE_REDIRECT_URI=https://app.delegora.io.vn/auth/callback)"
expect_pass "Google login with the app redirect passes without a warning" "$google_ok"
google_out="$(bash "$PREFLIGHT" "$google_ok" 2>&1)"
if grep -Fq "WARN" <<<"$google_out"; then
  report FAIL "Google login with the app redirect prints no warning" "$google_out"
else
  report ok "Google login with the app redirect prints no warning"
fi
expect_pass "Google redirect on localhost warns, does not fail" "$(make_env google-local GOOGLE_CLIENT_ID=client.apps.example GOOGLE_REDIRECT_URI=http://localhost:3000/auth/callback)" "WARN"

# Values are read, never evaluated
canary="$WORK/canary"
expect_pass "a command substitution in a value is not run" "$(make_env canary-value "FRONTEND_ORIGIN=https://app.delegora.io.vn/\$(touch $canary)")"
if [ -e "$canary" ]; then
  report FAIL "a command substitution in a value is not run" "$canary was created"
fi

if [ "$failed" -ne 0 ]; then
  echo "deploy-preflight tests failed" >&2
  exit 1
fi
echo "deploy-preflight tests passed"
