#!/usr/bin/env bash
# Egress rules for the host that runs the managed machines (Dockerfile.node,
# platform-management/internal/fleet/docker.go). Every machine has its own
# bridge named dn-<12 hex>; the pattern dn-+ matches all of them.
#
# A machine may reach: the public API address, the model gateway, the resolvers
# it is given, and the public internet. It may not reach: another machine,
# private (RFC 1918), shared (100.64/10), loopback, link-local and metadata
# (169.254.169.254) addresses, nor the host itself except the addresses above.
# /api/v1/internal/ and /api/v1/pat/verify are on a listener the public address
# does not serve; the rules keep the machine from reaching any other address.
#
# Usage:
#   NODE_API_ADDR=<ipv4>:<port> NODE_GATEWAY_ADDR=<ipv4>:<port> [NODE_DNS=<ipv4>,...] \
#     scripts/node-host-firewall.sh --print    write the rules; change nothing
#   ... scripts/node-host-firewall.sh --apply  load them (root; iptables)
#
# The rules live in two chains of their own, DELEGORA-NODE (forwarded traffic,
# reached from DOCKER-USER) and DELEGORA-NODE-HOST (traffic to the host itself,
# reached from INPUT). --apply rewrites both chains and adds each jump once, so
# it can run again after a change.
set -euo pipefail

BRIDGES="dn-+"
FORWARD_CHAIN="DELEGORA-NODE"
HOST_CHAIN="DELEGORA-NODE-HOST"
# Destinations a machine never reaches by the forward chain, after the allowed ones.
DENIED=(
  0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.169.254/32 169.254.0.0/16
  172.16.0.0/12 192.0.0.0/24 192.168.0.0/16 198.18.0.0/15 224.0.0.0/4 240.0.0.0/4
)

usage() {
  sed -n '13,17p' "$0" | sed 's/^# \{0,1\}//' >&2
  exit 2
}

die() {
  echo "node-host-firewall: $*" >&2
  exit 2
}

ipv4_re='^((25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])\.){3}(25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])$'

# split_addr <name> <value> sets ADDR_IP and ADDR_PORT.
split_addr() {
  local name="$1" value="$2"
  [[ "$value" == *:* ]] || die "$name must be <ipv4>:<port>"
  ADDR_IP="${value%:*}"
  ADDR_PORT="${value##*:}"
  [[ "$ADDR_IP" =~ $ipv4_re ]] || die "$name must hold an IPv4 address"
  [[ "$ADDR_PORT" =~ ^[0-9]{1,5}$ ]] && ((ADDR_PORT >= 1 && ADDR_PORT <= 65535)) || die "$name must hold a port from 1 to 65535"
}

MODE="${1:-}"
case "$MODE" in
  --print | --apply) ;;
  *) usage ;;
esac

[ -n "${NODE_API_ADDR:-}" ] || die "NODE_API_ADDR is not set"
[ -n "${NODE_GATEWAY_ADDR:-}" ] || die "NODE_GATEWAY_ADDR is not set"
split_addr NODE_API_ADDR "$NODE_API_ADDR"
API_IP="$ADDR_IP" API_PORT="$ADDR_PORT"
split_addr NODE_GATEWAY_ADDR "$NODE_GATEWAY_ADDR"
GW_IP="$ADDR_IP" GW_PORT="$ADDR_PORT"
DNS_IPS=()
if [ -n "${NODE_DNS:-}" ]; then
  IFS=',' read -r -a DNS_IPS <<<"$NODE_DNS"
  for ip in "${DNS_IPS[@]}"; do
    [[ "$ip" =~ $ipv4_re ]] || die "NODE_DNS must be a comma-separated list of IPv4 addresses"
  done
fi

# allowed <chain> writes the accept rules for the addresses a machine may use.
allowed() {
  local chain="$1" ip
  echo "-A $chain -d $API_IP/32 -p tcp --dport $API_PORT -j ACCEPT"
  echo "-A $chain -d $GW_IP/32 -p tcp --dport $GW_PORT -j ACCEPT"
  for ip in ${DNS_IPS[@]+"${DNS_IPS[@]}"}; do
    echo "-A $chain -d $ip/32 -p udp --dport 53 -j ACCEPT"
    echo "-A $chain -d $ip/32 -p tcp --dport 53 -j ACCEPT"
  done
}

restore_rules() {
  local cidr
  echo "*filter"
  echo ":$FORWARD_CHAIN - [0:0]"
  echo ":$HOST_CHAIN - [0:0]"
  echo "-F $FORWARD_CHAIN"
  echo "-F $HOST_CHAIN"
  echo "# Forwarded traffic of a machine."
  echo "-A $FORWARD_CHAIN -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT"
  echo "# Machine to machine: dropped in both directions."
  echo "-A $FORWARD_CHAIN -o $BRIDGES -j DROP"
  echo "# The addresses a machine is given."
  allowed "$FORWARD_CHAIN"
  echo "# Internal, link-local, metadata and reserved destinations."
  for cidr in "${DENIED[@]}"; do
    echo "-A $FORWARD_CHAIN -d $cidr -j DROP"
  done
  echo "# The public internet."
  echo "-A $FORWARD_CHAIN -j RETURN"
  echo "# Traffic from a machine to the host itself."
  echo "-A $HOST_CHAIN -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT"
  allowed "$HOST_CHAIN"
  echo "-A $HOST_CHAIN -j DROP"
  echo "COMMIT"
}

jump_commands() {
  echo "iptables -C DOCKER-USER -i $BRIDGES -j $FORWARD_CHAIN 2>/dev/null || iptables -I DOCKER-USER 1 -i $BRIDGES -j $FORWARD_CHAIN"
  echo "iptables -C INPUT -i $BRIDGES -j $HOST_CHAIN 2>/dev/null || iptables -I INPUT 1 -i $BRIDGES -j $HOST_CHAIN"
}

case "$MODE" in
  --print)
    echo "# iptables-restore --noflush, filter table"
    restore_rules
    echo "# jumps, run after the restore"
    jump_commands
    ;;
  --apply)
    [ "$(id -u)" -eq 0 ] || die "--apply must run as root"
    command -v iptables-restore >/dev/null || die "iptables-restore is not installed"
    restore_rules | iptables-restore --noflush
    jump_commands | bash
    ;;
esac
