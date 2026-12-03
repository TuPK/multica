#!/usr/bin/env bash
# Tests scripts/node-host-firewall.sh in --print mode only. --apply is never run:
# it changes the host's firewall.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SCRIPT="$ROOT/scripts/node-host-firewall.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }

# A firewall tool on PATH that records a call: --print must never reach it.
mkdir -p "$TMP/bin"
for tool in iptables iptables-restore nft; do
  printf '#!/bin/sh\necho "$0 $*" >> "%s/called"\nexit 0\n' "$TMP" > "$TMP/bin/$tool"
  chmod +x "$TMP/bin/$tool"
done

export NODE_API_ADDR="192.0.2.10:8443" NODE_GATEWAY_ADDR="198.51.100.7:9443" NODE_DNS="192.0.2.53,192.0.2.54"
out="$(PATH="$TMP/bin:$PATH" bash "$SCRIPT" --print)"
[ ! -e "$TMP/called" ] || fail "--print called a firewall tool: $(cat "$TMP/called")"

has() { grep -qxF -- "$1" <<<"$out" || fail "missing rule: $1"; }
line_of() { grep -nxF -- "$1" <<<"$out" | head -1 | cut -d: -f1; }

has "-A DELEGORA-NODE -o dn-+ -j DROP"
for cidr in 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 169.254.0.0/16 169.254.169.254/32 100.64.0.0/10 127.0.0.0/8; do
  has "-A DELEGORA-NODE -d $cidr -j DROP"
done
has "-A DELEGORA-NODE -d 192.0.2.10/32 -p tcp --dport 8443 -j ACCEPT"
has "-A DELEGORA-NODE -d 198.51.100.7/32 -p tcp --dport 9443 -j ACCEPT"
has "-A DELEGORA-NODE -d 192.0.2.53/32 -p udp --dport 53 -j ACCEPT"
has "-A DELEGORA-NODE-HOST -d 192.0.2.10/32 -p tcp --dport 8443 -j ACCEPT"
has "-A DELEGORA-NODE-HOST -j DROP"
has "-A DELEGORA-NODE -j RETURN"
grep -q "iptables -I DOCKER-USER 1 -i dn-+ -j DELEGORA-NODE" <<<"$out" || fail "no jump from DOCKER-USER"

# Order decides: the allowed addresses come before the denied ranges, and the
# public internet (RETURN) comes after every drop.
api="$(line_of "-A DELEGORA-NODE -d 192.0.2.10/32 -p tcp --dport 8443 -j ACCEPT")"
drop10="$(line_of "-A DELEGORA-NODE -d 10.0.0.0/8 -j DROP")"
meta="$(line_of "-A DELEGORA-NODE -d 169.254.169.254/32 -j DROP")"
ret="$(line_of "-A DELEGORA-NODE -j RETURN")"
n2n="$(line_of "-A DELEGORA-NODE -o dn-+ -j DROP")"
[ "$api" -lt "$drop10" ] || fail "the API accept comes after the RFC1918 drop"
[ "$n2n" -lt "$api" ] || fail "the node-to-node drop comes after the allowed addresses"
[ "$drop10" -lt "$ret" ] && [ "$meta" -lt "$ret" ] || fail "RETURN comes before a drop"

# Bad input is refused before anything is written.
expect_exit_2() {
  local label="$1"; shift
  local code=0
  "$@" >"$TMP/o" 2>"$TMP/e" || code=$?
  [ "$code" -eq 2 ] || fail "$label exited $code, want 2"
  [ ! -s "$TMP/o" ] || fail "$label printed rules"
}
expect_exit_2 "no mode" env PATH="$TMP/bin:$PATH" bash "$SCRIPT"
expect_exit_2 "unknown mode" env PATH="$TMP/bin:$PATH" bash "$SCRIPT" --flush
expect_exit_2 "missing API address" env -u NODE_API_ADDR PATH="$TMP/bin:$PATH" bash "$SCRIPT" --print
expect_exit_2 "host name instead of address" env NODE_API_ADDR="api.example.test:443" PATH="$TMP/bin:$PATH" bash "$SCRIPT" --print
expect_exit_2 "port out of range" env NODE_GATEWAY_ADDR="192.0.2.1:70000" PATH="$TMP/bin:$PATH" bash "$SCRIPT" --print
expect_exit_2 "injected rule" env NODE_DNS="192.0.2.1,10.0.0.0/8 -j ACCEPT" PATH="$TMP/bin:$PATH" bash "$SCRIPT" --print
[ ! -e "$TMP/called" ] || fail "a bad input reached a firewall tool"

echo "ok: --print writes the egress rules in order, refuses bad input, and calls no firewall tool"
