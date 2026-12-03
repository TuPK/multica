#!/usr/bin/env bash
# Tests docker/node-entrypoint.sh: the daemon config it writes, the model key it
# sets, and the values it refuses. The daemon itself is replaced by a stub command.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENTRY="$ROOT/docker/node-entrypoint.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }

TOKEN="mcn_$(printf 'A%.0s' $(seq 1 43))"
mkdir -p "$TMP/home"
printf '%s' "$TOKEN" > "$TMP/token"

run() { env -i PATH="$PATH" HOME="$TMP/home" DELEGORA_NODE_TOKEN_FILE="$TMP/token" DELEGORA_SERVER_URL="https://api.example.test" "$@"; }

# 1. The config is written from the environment, without `delegora login`.
out="$(run ANTHROPIC_BASE_URL="https://gateway.example.test" sh "$ENTRY" sh -c 'echo "key=$ANTHROPIC_API_KEY"')"
[ "$out" = "key=$TOKEN" ] || fail "the model key is not the node token: $out"
cfg="$TMP/home/.delegora/config.json"
[ "$(sed -n 's/.*"server_url": "\(.*\)",/\1/p' "$cfg")" = "https://api.example.test" ] || fail "server_url: $(cat "$cfg")"
[ "$(sed -n 's/.*"token": "\(.*\)",/\1/p' "$cfg")" = "$TOKEN" ] || fail "token not written"
grep -q '"disable_auto_update": true' "$cfg" && grep -q '"disable_auto_reload": true' "$cfg" || fail "auto update is not off"
[ "$(stat -c %a "$cfg")" = "600" ] || fail "config mode is $(stat -c %a "$cfg"), want 600"
if command -v python3 >/dev/null; then python3 -c 'import json,sys; json.load(open(sys.argv[1]))' "$cfg" || fail "config is not JSON"; fi

# 2. Without a gateway no model key is set.
out="$(run sh "$ENTRY" sh -c 'echo "key=${ANTHROPIC_API_KEY:-none}"')"
[ "$out" = "key=none" ] || fail "a model key was set without a gateway: $out"

# 3. A new token replaces the old one at the next start.
NEW="mcn_$(printf 'B%.0s' $(seq 1 43))"
printf '%s' "$NEW" > "$TMP/token"
run sh "$ENTRY" true
grep -q "$NEW" "$cfg" && ! grep -q "$TOKEN" "$cfg" || fail "the token was not replaced"

# 4. Bad values are refused (exit 64) and nothing runs.
refuse() {
  local label="$1"; shift
  local code=0
  "$@" >"$TMP/o" 2>"$TMP/e" || code=$?
  [ "$code" -eq 64 ] || fail "$label exited $code, want 64"
  ! grep -q ran "$TMP/o" || fail "$label ran the command"
}
printf '%s' 'not-a-node-token' > "$TMP/token"
refuse "wrong token prefix" run sh "$ENTRY" echo ran
printf '%s' "mcn_abc\",\"x\":\"y" > "$TMP/token"
refuse "token with a quote" run sh "$ENTRY" echo ran
printf '%s' "$NEW" > "$TMP/token"
refuse "server URL with a quote" env DELEGORA_SERVER_URL='https://a.example.test/"x' PATH="$PATH" HOME="$TMP/home" DELEGORA_NODE_TOKEN_FILE="$TMP/token" sh "$ENTRY" echo ran
refuse "server URL not http" env DELEGORA_SERVER_URL='file:///etc' PATH="$PATH" HOME="$TMP/home" DELEGORA_NODE_TOKEN_FILE="$TMP/token" sh "$ENTRY" echo ran
refuse "missing token file" env DELEGORA_SERVER_URL='https://a.example.test' PATH="$PATH" HOME="$TMP/home" DELEGORA_NODE_TOKEN_FILE="$TMP/none" sh "$ENTRY" echo ran

echo "ok: the node entrypoint writes the daemon config and key from the token file, and refuses bad values"
