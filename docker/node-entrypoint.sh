#!/bin/sh
# Entrypoint of the Delegora node image. It writes the daemon's configuration
# from the environment and the token file, then runs the command (by default
# the daemon). It does not run `delegora login`: a node token is refused on the
# routes login calls (/api/me, /api/workspaces).
#
# Environment:
#   DELEGORA_SERVER_URL         address of the Delegora API (required)
#   DELEGORA_NODE_TOKEN_FILE    file that holds the node token, mcn_... (required)
#   ANTHROPIC_BASE_URL          address of the model gateway (optional)
# The token is also the model API key: the gateway authenticates the node by it.
# No provider key is ever on the node. HOME is the per-node data volume.
set -eu
umask 077

die() {
  echo "node-entrypoint: $*" >&2
  exit 64
}

server="${DELEGORA_SERVER_URL:-}"
token_file="${DELEGORA_NODE_TOKEN_FILE:-}"
[ -n "$server" ] || die "DELEGORA_SERVER_URL is not set"
[ -n "$token_file" ] || die "DELEGORA_NODE_TOKEN_FILE is not set"
[ -r "$token_file" ] || die "the token file cannot be read"

token="$(cat "$token_file")"
case "$token" in
  mcn_*) ;;
  *) die "the token file does not hold a node token" ;;
esac
# Both values go into JSON by printf, so only plain characters are accepted.
case "$token" in
  *[!A-Za-z0-9_-]*) die "the node token has an unexpected character" ;;
esac
case "$server" in
  http://* | https://*) ;;
  *) die "DELEGORA_SERVER_URL must be an http or https URL" ;;
esac
case "$server" in
  *[!A-Za-z0-9:/._-]*) die "DELEGORA_SERVER_URL has an unexpected character" ;;
esac

config_dir="${HOME:?HOME is not set}/.delegora"
mkdir -p "$config_dir"
tmp="$(mktemp "$config_dir/config.json.XXXXXX")"
printf '{\n  "server_url": "%s",\n  "token": "%s",\n  "disable_auto_update": true,\n  "disable_auto_reload": true\n}\n' \
  "$server" "$token" >"$tmp"
mv "$tmp" "$config_dir/config.json"

if [ -n "${ANTHROPIC_BASE_URL:-}" ]; then
  export ANTHROPIC_API_KEY="$token"
fi
unset token

if [ "$#" -eq 0 ]; then
  set -- delegora daemon start --foreground --no-auto-update --no-auto-reload
fi
exec "$@"
