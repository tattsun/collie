#!/usr/bin/env bash
# Runs inside tools/firewall-check's container (see run.sh): root there, in
# a network namespace of its own; uid 1000 plays Collie's user.
set -euo pipefail
fails=0
step() { printf '\n== %s\n' "$*"; }
ok() { printf '  ok: %s\n' "$*"; }
bad() {
  printf '  FAIL: %s\n' "$*"
  fails=$((fails + 1))
}

adduser -D -u 1000 collie
mkdir -p /etc/collie
: > /etc/collie/dns
# shellcheck source=/dev/null
source /t/setup-host.sh # (the functions only)
nft="$(command -v nft)" # (used by the onlink.sh it renders)
export nft
ip="$(command -v ip)"
mapfile -t found < <(collie_dns "")
mapfile -t onlink < <(collie_onlink "$ip")
d4="$(collie_family 4 "${found[1]}")"
d6="$(collie_family 6 "${found[1]}")"
gw="$(ip -4 route | awk '/^default/ { print $3; exit }')"
me="$(ip -4 -o addr show scope global | awk '{ sub(/\/.*/, "", $4); print $4; exit }')"
resolver="${d4%%,*}"
echo "resolvers: ${found[1]:-none} · networks: ${onlink[0]:-none} ${onlink[1]} · gateway $gw · this namespace $me"

ports="7878, 7879-7882"
collie_ruleset collie 1000 "$ports" "" "$d4" "$d6" "${onlink[0]}" "${onlink[1]}" > /tmp/new.nft

step "nft checks and loads the ruleset setup-host.sh writes"
if nft -c -f /tmp/new.nft; then ok "nft -c -f"; else bad "nft -c -f refused it"; fi
if nft -f /tmp/new.nft; then ok "nft -f"; else bad "nft -f refused it"; fi
nft list table inet collie > /tmp/loaded
if nft -f /tmp/new.nft && nft list table inet collie | diff -q - /tmp/loaded >/dev/null; then
  ok "loading it again replaces the table with the same rules"
else
  bad "loading it again changed or broke the table"
fi

step "a ruleset that doesn't load leaves the rules in force (one transaction)"
sed 's/th dport 53 reject/th dport 53 rejekt/' /tmp/new.nft > /tmp/broken-syntax.nft
sed 's/ip6 daddr @onlink6 reject/ip6 daddr @nosuchset reject/' /tmp/new.nft > /tmp/broken-late.nft
for b in /tmp/broken-syntax.nft /tmp/broken-late.nft; do
  if nft -f "$b" 2>/dev/null; then
    bad "$b loaded"
  elif nft list table inet collie | diff -q - /tmp/loaded >/dev/null; then
    ok "$(basename "$b"): refused, the table in force is unchanged"
  else
    bad "$(basename "$b"): refused, but the table changed"
  fi
done

step "what the rules let Collie's user (uid 1000) reach"
listen() { socat "TCP-LISTEN:$1,bind=$2,fork,reuseaddr" SYSTEM:true & }
listen 7878 127.0.0.1 # Collie's API
listen 9000 127.0.0.1 # another service on loopback
listen 7000 0.0.0.0   # on this server's own address
sleep 1
probe() { su -s /bin/sh "$1" -c "/t/collie net-probe $2"; }
expect() { # who target want...
  local who="$1" target="$2" got
  shift 2
  got="$(probe "$who" "$target" | sed 's/.*"outcome":"\([a-z]*\)".*/\1/')"
  for w in "$@"; do
    if [[ $got == "$w" ]]; then
      ok "$who → $target: $got"
      return
    fi
  done
  bad "$who → $target: $got, want $*"
}
expect collie "imds=169.254.169.254:80" refused
expect collie "lan=$gw:80" refused
expect collie "server=$me:7000" refused
expect collie "api=127.0.0.1:7878" refused
expect collie "dns=10.255.255.254:53" refused
expect collie "dns=$gw:53" refused connected # (connected: the gateway is a resolver in use)
expect collie "loopback=127.0.0.1:9000" connected
expect collie "internet=1.1.1.1:443" connected
expect collie "resolver=$resolver:53" connected timeout
expect root "server=$me:7000" connected
expect root "api=127.0.0.1:7878" connected

step "collie-firewall-onlink fills the sets and writes firewall.json"
script="$(awk '/^cat > \/etc\/collie\/onlink.sh <<EOF$/ { f = 1; next } /^EOF$/ { if (f) exit } f' /t/setup-host.sh)"
allow_json=""
export allow_json
eval "cat <<EOF
$script
EOF" > /etc/collie/onlink.sh
chmod 755 /etc/collie/onlink.sh
if /etc/collie/onlink.sh; then ok "onlink.sh ran"; else bad "onlink.sh failed"; fi
if [[ -n $d4 ]] && nft list set inet collie dns4 | grep -q "${d4%%,*}"; then ok "dns4 has $d4"; else bad "dns4: $(nft list set inet collie dns4)"; fi
if grep -q '"version":2' /etc/collie/firewall.json; then ok "firewall.json: $(cat /etc/collie/firewall.json)"; else bad "no firewall.json"; fi

step "Collie's firewall check under this ruleset"
check() { # mode firewall.json
  if su -s /bin/sh collie -c "COLLIE_FIREWALL_E2E=$1 COLLIE_FIREWALL_JSON=$2 /t/sandbox.test -test.run TestFirewallInARealKernel -test.v" > "/tmp/check-$1" 2>&1; then
    ok "$1: $(grep -o '"state": "[a-z]*"' "/tmp/check-$1" | head -1)"
  else
    bad "$1"
    sed 's/^/    /' "/tmp/check-$1"
  fi
}
check new /etc/collie/firewall.json

step "the previous setup-host.sh's ruleset (a server not set up again yet)"
old="$(awk '/^cat > \/etc\/collie\/nftables.nft <<EOF$/ { f = 1; next } /^EOF$/ { if (f) exit } f' /t/old-setup-host.sh)"
user=collie skuids=1000 allow_elems=""
export user skuids allow_elems
eval "cat <<EOF
$old
EOF" > /tmp/old.nft
if nft -f /tmp/old.nft; then ok "the previous ruleset replaced this one"; else bad "the previous ruleset didn't load"; fi
expect collie "dns=10.255.255.254:53" timeout connected # (the gap it has)
expect collie "imds=169.254.169.254:80" refused
check old /nonexistent/firewall.json

step "no ruleset at all"
nft delete table inet collie
check none /nonexistent/firewall.json

printf '\n%s\n' "$([[ $fails == 0 ]] && echo "all checks passed" || echo "$fails check(s) failed")"
exit $((fails > 0))
