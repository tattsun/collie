#!/usr/bin/env bash
# One-time host preparation for Collie. Run on the server with sudo:
#
#   sudo ./deploy/setup-host.sh [--user collie] [--port 7878] [--preview-ports 4] [--allow CIDR]... [--dns IP]... [--public] [--cloudflared] [--memory-max SIZE|off]
#
# It works on systemd-based distributions with apt, dnf, zypper or pacman
# (Debian, Ubuntu, Fedora, RHEL and its rebuilds, openSUSE, Arch …). It
#   1. installs podman (rootless containers) and nftables,
#   2. creates a dedicated user (default: collie) that will run Collie and all
#      agents, with lingering so its services keep running, and makes sure
#      its containers can get resource limits; everything that user runs
#      together gets at most the server's memory minus 2 GB (--memory-max),
#      so a runaway build can't starve sshd, tailscaled or the system,
#   3. installs a firewall rule: every process of that user — including the
#      project containers — may reach the internet but NOT your LAN (private
#      addresses, and the networks this server is attached to), your tailnet,
#      link-local addresses, or any of this server's own addresses, Collie's
#      ports included. (--allow adds exceptions, e.g. --allow 192.168.1.20/32.)
#      DNS goes only to the resolvers in use: the containers' (the server's
#      upstream ones, never Tailscale's; --dns picks them instead, e.g.
#      --dns 1.1.1.1) and the server's own.
#   4. with --public (for `mise run install --domain …`): lets unprivileged
#      users bind ports 80 and up, so Collie can serve HTTPS itself, opens
#      80/443 (and 8443 and up, for previews) in ufw or firewalld if active,
#      and keeps agents off those ports.
#   5. with --cloudflared (for `mise run install --cloudflare …`): installs
#      cloudflared from Cloudflare's package repository and runs your tunnel
#      as the service collie-tunnel, under a user of its own (not root, not
#      the user above). It asks for the tunnel token (or reads it from
#      stdin) and keeps it in /etc/cloudflared/collie-tunnel.token, which
#      only root can read. Run again without a token to keep the current one.
#
# Then switch to that user and install Collie itself (see docs/setup.md).
set -euo pipefail

# collie_dns works out the resolvers. It prints two lines: the ones
# containers use, and every one Collie's user may reach on port 53 (the
# containers' and the server's own), each comma-separated. Arguments: the
# --dns list (comma-separated, may be empty), then (for tests) the server's
# resolv.conf, systemd-resolved's list of upstream resolvers and Tailscale's
# copy of the resolv.conf it replaced.
collie_dns() {
  local explicit="${1:-}" resolv="${2:-/etc/resolv.conf}" resolved="${3:-/run/systemd/resolve/resolv.conf}"
  local backup="${4:-/etc/resolv.pre-tailscale-backup.conf}"
  _ns() { awk '$1 == "nameserver" { sub(/%.*/, "", $2); print $2 }' "$1" 2>/dev/null || true; }
  _loopback() { [[ $1 == 127.* || $1 == ::1 ]]; }
  # Tailscale's MagicDNS: containers must not resolve the tailnet's names.
  _tailnet() { [[ $1 == 100.100.100.100 || $1 == fd7a:115c:a1e0::53 ]]; }
  local host=() cands=() ctr=() all=() x stub=1
  mapfile -t host < <(_ns "$resolv")
  if [[ -n $explicit ]]; then
    IFS=, read -ra ctr <<<"$explicit"
  else
    for x in "${host[@]}"; do _loopback "$x" || stub=0; done
    cands=("${host[@]}")
    # Behind a resolver on this server (systemd-resolved, dnsmasq …), the
    # ones it asks: containers can't reach this server's loopback.
    if ((stub)) && [[ -r $resolved ]]; then mapfile -t cands < <(_ns "$resolved"); fi
    for x in "${cands[@]}"; do _loopback "$x" || _tailnet "$x" || ctr+=("$x"); done
    # Tailscale wrote its own resolver into resolv.conf: the ones before it.
    if ((${#ctr[@]} == 0)) && [[ -r $backup ]]; then
      while read -r x; do _loopback "$x" || _tailnet "$x" || ctr+=("$x"); done < <(_ns "$backup")
    fi
  fi
  all=("${ctr[@]}")
  for x in "${host[@]}"; do _loopback "$x" || all+=("$x"); done
  mapfile -t ctr < <(printf '%s\n' "${ctr[@]}" | awk 'NF && !seen[$0]++')
  mapfile -t all < <(printf '%s\n' "${all[@]}" | awk 'NF && !seen[$0]++')
  (IFS=,; echo "${ctr[*]}")
  (IFS=,; echo "${all[*]}")
}

# collie_onlink prints the networks this server is directly attached to (no
# gateway) as two comma-separated lines, IPv4 then IPv6. Routes wider than
# /8 (IPv4) or /16 (IPv6) are not a LAN: a VPN client may send the whole
# internet through gateway-less routes such as 0.0.0.0/1. Argument: the ip
# command ("" when there is none).
collie_onlink() {
  local ip="${1:-}"
  if [[ -z $ip ]]; then
    printf '\n\n'
    return
  fi
  echo "$("$ip" -o -4 route show table main scope link 2>/dev/null |
    awk '$1 ~ /^[0-9.]+(\/[0-9]+)?$/ { n = split($1, a, "/"); if (n == 1 || a[2] + 0 >= 8) print $1 }' | sort -u | paste -sd, -)"
  echo "$("$ip" -o -6 route show table main 2>/dev/null |
    awk '$1 ~ /^[0-9a-f:]+(\/[0-9]+)?$/ && $0 !~ / via / && $0 !~ / dev lo / { n = split($1, a, "/"); if (n == 1 || a[2] + 0 >= 16) print $1 }' |
    sort -u | paste -sd, -)"
}

# collie_family prints the IPv4 (4) or IPv6 (6) entries of a comma list.
collie_family() {
  tr , '\n' <<<"$2" | if [[ $1 == 4 ]]; then grep -v : || true; else grep : || true; fi | paste -sd, -
}

# collie_ruleset prints the nftables ruleset for Collie's user. Loaded with
# `nft -f`, it replaces the table in one transaction: if it doesn't load,
# the rules in force stay. Arguments (lists comma-separated): the user's
# name, the socket owner uids (and ranges), Collie's own ports, the --allow
# ranges, and the resolvers (IPv4, IPv6) and directly attached networks
# (IPv4, IPv6) it starts with (collie-firewall-onlink keeps those up to
# date).
collie_ruleset() {
  local user="$1" skuids="$2" ports="$3" allow="$4" dns4="$5" dns6="$6" on4="$7" on6="$8"
  _elems() { if [[ -n $1 ]]; then echo "elements = { $1 }"; fi; }
  cat <<EOF
# Managed by collie deploy/setup-host.sh — egress policy for user $user.
table inet collie
delete table inet collie
table inet collie {
  set lan4 {
    type ipv4_addr; flags interval
    elements = { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 100.64.0.0/10, 169.254.0.0/16 }
  }
  set lan6 {
    type ipv6_addr; flags interval
    elements = { fc00::/7, fe80::/10 }
  }
  # the networks this server is attached to, also when their addresses are
  # public (an IPv6 LAN, say); kept up to date by collie-firewall-onlink
  set onlink4 {
    type ipv4_addr; flags interval; auto-merge
    $(_elems "$on4")
  }
  set onlink6 {
    type ipv6_addr; flags interval; auto-merge
    $(_elems "$on6")
  }
  set allow4 {
    type ipv4_addr; flags interval
    $(_elems "$allow")
  }
  # the resolvers in use (the containers' and this server's own); kept up
  # to date by collie-firewall-onlink
  set dns4 {
    type ipv4_addr; flags interval; auto-merge
    $(_elems "$dns4")
  }
  set dns6 {
    type ipv6_addr; flags interval; auto-merge
    $(_elems "$dns6")
  }
  chain output {
    type filter hook output priority filter; policy accept;
    meta skuid != { $skuids } accept
    ct state established,related accept
    # name resolution only through the resolvers in use: anywhere else on
    # port 53, agents could resolve the tailnet's or a VPC's private names
    # and reach DNS services on your network
    ip daddr @dns4 meta l4proto { tcp, udp } th dport 53 accept
    ip6 daddr @dns6 meta l4proto { tcp, udp } th dport 53 accept
    ip daddr 127.0.0.0/8 meta l4proto { tcp, udp } th dport 53 accept
    ip6 daddr ::1 meta l4proto { tcp, udp } th dport 53 accept
    meta l4proto { tcp, udp } th dport 53 reject
    # agents must never talk to Collie's own API
    ip daddr 127.0.0.0/8 tcp dport { $ports } reject
    ip6 daddr ::1 tcp dport { $ports } reject
    # other loopback services stay usable (e.g. dev servers of host-mode projects)
    ip daddr 127.0.0.0/8 accept
    ip6 daddr ::1 accept
    # none of this server's own addresses (LAN, tailnet or public IP), not
    # even within an --allow range …
    fib daddr type local reject
    ip daddr @allow4 accept
    # … nor anything else on the LAN / tailnet / link-local
    ip daddr @lan4 reject
    ip6 daddr @lan6 reject
    ip daddr @onlink4 reject
    ip6 daddr @onlink6 reject
  }
}
EOF
}

# Sourced (by tests): only the functions above.
if [[ ${BASH_SOURCE[0]} != "$0" ]]; then return 0; fi

user=collie
port=7878
preview_ports=4
allow=()
dns=()
public=0
cloudflared=0
memory_max=auto
while [[ $# -gt 0 ]]; do
  case "$1" in
    --user) user="$2"; shift 2 ;;
    --port) port="$2"; shift 2 ;;
    --preview-ports) preview_ports="$2"; shift 2 ;;
    --allow) allow+=("$2"); shift 2 ;;
    --dns) dns+=("$2"); shift 2 ;;
    --public) public=1; shift ;;
    --cloudflared) cloudflared=1; shift ;;
    --memory-max) memory_max="$2"; shift 2 ;;
    -h|--help) sed -n '2,33p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done

for d in ${dns[@]+"${dns[@]}"}; do
  [[ $d =~ ^[0-9.]+$ || $d =~ ^[0-9a-fA-F:]+$ ]] || { echo "--dns: give an IP address, not $d" >&2; exit 2; }
done
[[ $EUID -eq 0 ]] || { echo "run with sudo" >&2; exit 1; }
[[ "$(uname -s)" == Linux ]] || { echo "this script prepares a Linux server (on a Mac, see docs/setup.md)" >&2; exit 1; }
if [[ ! -d /run/systemd/system ]]; then
  echo "Collie's setup needs systemd (the service, lingering and the firewall are systemd units)." >&2
  exit 1
fi

# The tunnel token is read first, before anything else can read stdin. It is
# never taken as an argument, where every user on the machine could see it.
tunnel_unit=/etc/systemd/system/collie-tunnel.service
token_file=/etc/cloudflared/collie-tunnel.token
metrics_port=20241 # cloudflared's metrics, on loopback
tunnel_token=""
if [[ $cloudflared == 1 ]]; then
  if [[ -t 0 ]]; then
    echo "Your tunnel's token: in the Cloudflare dashboard, Networking → Tunnels → your" >&2
    echo "tunnel → Add a replica shows an install command. The token is the long part" >&2
    echo "that starts with eyJ (pasting the whole command works too). It isn't shown as" >&2
    echo "you paste." >&2
    keep=""
    [[ -s $token_file ]] && keep=" (Enter keeps the current one)"
    read -rs -p "Tunnel token$keep: " tunnel_token || true
    echo >&2
  else
    IFS= read -r tunnel_token || true
  fi
  # (The last word: the token, if a whole install command was pasted.)
  tunnel_token="$(printf '%s' "$tunnel_token" | tr -d '\r' | awk '{print $NF}')"
  if [[ -n $tunnel_token && ! $tunnel_token =~ ^eyJ[A-Za-z0-9+/=_-]{40,}$ ]]; then
    echo "--cloudflared: that isn't a tunnel token (those start with eyJ)" >&2
    exit 2
  fi
  if [[ -z $tunnel_token && ! -s $token_file ]]; then
    echo "--cloudflared: give the tunnel token (see docs/cloudflare.md)" >&2
    exit 2
  fi
fi

# shellcheck source=/dev/null
. /etc/os-release
echo "== packages (${PRETTY_NAME:-unknown system})"
# newuidmap/newgidmap (rootless podman) and machinectl come in different
# packages per distribution.
common=(podman passt nftables git)
command -v curl >/dev/null 2>&1 || common+=(curl)  # RHEL's curl-minimal conflicts with curl
if command -v apt-get >/dev/null 2>&1; then
  apt-get update -qq
  DEBIAN_FRONTEND=noninteractive apt-get install -y "${common[@]}" uidmap systemd-container ca-certificates
elif command -v dnf >/dev/null 2>&1; then
  dnf install -y "${common[@]}" shadow-utils systemd-container ca-certificates
elif command -v zypper >/dev/null 2>&1; then
  zypper --non-interactive install "${common[@]}" shadow systemd-container ca-certificates
elif command -v pacman >/dev/null 2>&1; then
  # (machinectl is part of systemd here)
  pacman -S --needed --noconfirm "${common[@]}" shadow ca-certificates || {
    echo "pacman failed; if packages were not found, update first (pacman -Syu) and run this again" >&2
    exit 1
  }
else
  echo "warning: no apt-get, dnf, zypper or pacman; install these yourself:" >&2
  echo "  podman (5+), passt, nftables, git, curl, newuidmap/newgidmap, machinectl" >&2
fi
for tool in podman nft newuidmap machinectl git; do
  command -v "$tool" >/dev/null 2>&1 || { echo "missing: $tool" >&2; exit 1; }
done
podman_version="$(podman --version | awk '{print $NF}')"
if (( ${podman_version%%.*} < 5 )); then
  echo "warning: Collie needs Podman 5 or later, this is $podman_version — isolated projects will not start" >&2
fi

echo "== user '$user'"
created=0
if ! id "$user" >/dev/null 2>&1; then
  useradd --create-home --shell /bin/bash "$user"
  created=1
fi
uid="$(id -u "$user")"
# A home folder that was there before the user (a volume mounted on it, as
# docs/setup.md suggests on a cloud server) is made theirs while it is empty.
home="$(getent passwd "$user" | cut -d: -f6)"
if [[ -d $home && "$(stat -c %u "$home")" != "$uid" ]] &&
  [[ -z "$(find "$home" -mindepth 1 -maxdepth 1 ! -name lost+found -print -quit)" ]]; then
  chown "$user:" "$home"
  chmod 750 "$home"
fi
grep -q "^$user:" /etc/subuid || usermod --add-subuids 200000-265535 "$user"
grep -q "^$user:" /etc/subgid || usermod --add-subgids 200000-265535 "$user"
loginctl enable-linger "$user"

# Memory/CPU/process limits for rootless containers need those cgroup
# controllers delegated to the user's systemd instance. Recent systemd does
# that by default; older setups get a drop-in.
systemctl start "user@$uid.service" || true
controllers="/sys/fs/cgroup/user.slice/user-$uid.slice/user@$uid.service/cgroup.controllers"
if [[ ! -f /sys/fs/cgroup/cgroup.controllers ]]; then
  echo "warning: this host uses cgroup v1, where rootless containers get no resource limits" >&2
elif [[ -r $controllers ]]; then
  missing=""
  for c in cpu memory pids; do
    grep -qw "$c" "$controllers" || missing+=" $c"
  done
  if [[ -n $missing ]]; then
    echo "delegating cgroup controllers to user services (missing:$missing)"
    mkdir -p /etc/systemd/system/user@.service.d
    printf '[Service]\nDelegate=cpu cpuset io memory pids\n' > /etc/systemd/system/user@.service.d/60-collie-delegate.conf
    systemctl daemon-reload
    if [[ $created == 1 ]]; then
      systemctl restart "user@$uid.service"
    else
      echo "note: takes effect when $user's services restart (reboot, or: systemctl restart user@$uid.service — stops Collie)"
    fi
  fi
fi
# A cap on the memory of everything the user runs together (Collie, its
# containers, what agents build there): the server's memory minus 2 GB
# (half of it on a small server, at least 1 GB), so that sshd, tailscaled and the system
# keep what they need. Collie's containers have each a limit of their own
# too, and the kernel ends their processes before Collie's when memory runs
# out (Collie raises their oom_score_adj).
memory_dropin="/etc/systemd/system/user@$uid.service.d/50-collie-memory.conf"
total_mb=$(( $(awk '/^MemTotal:/ { print $2 }' /proc/meminfo) / 1024 ))
if [[ $memory_max == off ]]; then
  max_mb=0
elif [[ $memory_max == auto ]]; then
  max_mb=$(( total_mb - 2048 ))
  (( max_mb < total_mb / 2 )) && max_mb=$(( total_mb / 2 ))
  # (and at least 1 GB, the least a typed size may be: on a server with
  # 2 GB, which reports a little less, half would be under it)
  (( max_mb < 1024 )) && max_mb=1024
elif [[ $memory_max =~ ^([0-9]+)[Gg]$ ]]; then
  max_mb=$(( BASH_REMATCH[1] * 1024 ))
elif [[ $memory_max =~ ^([0-9]+)[Mm]$ ]]; then
  max_mb=$(( BASH_REMATCH[1] ))
else
  echo "--memory-max: give a size such as 12G or 12000M, or off" >&2
  exit 2
fi
if (( max_mb > 0 && max_mb < 1024 )); then
  echo "--memory-max: give at least 1G" >&2
  exit 2
fi
if (( max_mb == 0 )); then
  rm -f "$memory_dropin"
  systemctl daemon-reload
  systemctl set-property --runtime "user@$uid.service" MemoryHigh=infinity MemoryMax=infinity 2>/dev/null || true
  echo "no memory cap for $user's services"
else
  high_mb=$(( max_mb * 9 / 10 ))
  mkdir -p "$(dirname "$memory_dropin")"
  printf '# Managed by collie deploy/setup-host.sh (--memory-max): the memory of\n# everything %s runs together.\n[Service]\nMemoryHigh=%dM\nMemoryMax=%dM\n' \
    "$user" "$high_mb" "$max_mb" > "$memory_dropin"
  systemctl daemon-reload
  # (and right away, without restarting the user's services)
  systemctl set-property --runtime "user@$uid.service" "MemoryHigh=${high_mb}M" "MemoryMax=${max_mb}M" 2>/dev/null || true
  echo "$user's services may use up to ${max_mb} MB of the server's ${total_mb} MB (slowed down from ${high_mb} MB)"
fi

if command -v tailscale >/dev/null 2>&1; then
  # lets the user run `tailscale serve` for Collie
  tailscale set --operator="$user" || true
fi

# Collie's own ports, which agents must never reach: its API and the
# previews of the agents' servers (the next ports; 8443 and up with --domain).
if ! [[ "$preview_ports" =~ ^[0-9]+$ ]] || (( preview_ports < 1 || preview_ports > 16 )); then
  echo "--preview-ports: give 1 to 16" >&2
  exit 2
fi
last=$((preview_ports - 1))
# A range of one port is written as the port: older nft and ufw refuse it.
span() { if (( $2 == 0 )); then echo "$1"; else echo "$1$3$(($1 + $2))"; fi; }
ports="$port, $(span $((port + 1)) $last -)"
if [[ $cloudflared == 1 || -f $tunnel_unit ]]; then
  ports="$ports, $metrics_port" # (the tunnel's metrics)
fi
if [[ $public == 1 ]]; then
  ports="$ports, 80, 443, $(span 8443 $last -)"
  echo "== public HTTPS"
  # Ports below 1024 are root-only by default; Collie runs as $user.
  echo "net.ipv4.ip_unprivileged_port_start = 80" > /etc/sysctl.d/60-collie.conf
  sysctl -q -p /etc/sysctl.d/60-collie.conf
  if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
    ufw allow 80/tcp
    ufw allow 443/tcp
    ufw allow "$(span 8443 $last :)/tcp"
  fi
  if command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
    firewall-cmd --permanent --add-service=http --add-service=https "--add-port=$(span 8443 $last -)/tcp"
    firewall-cmd --reload
  fi
fi

echo "== firewall (uid $uid)"
mkdir -p /etc/collie
# The user's own uid, and its subordinate uids: a container on the host's
# network (`podman run --network host`, which a host-run agent can start)
# opens its sockets as one of those.
subids() {
  awk -F: -v u="$user" -v id="$uid" '($1 == u || $1 == id) && $2 ~ /^[0-9]+$/ && $3 ~ /^[0-9]+$/ && $3 > 0 {
    printf ", %d-%d", $2, $2 + $3 - 1 }' "$1" 2>/dev/null || true
}
skuids="$uid$(subids /etc/subuid)"
nft="$(command -v nft)"
ip="$(command -v ip || true)"
if [[ -z $ip ]]; then
  echo "warning: no 'ip' (iproute2): hosts on this server's own networks with public addresses stay reachable" >&2
fi
: > /etc/collie/dns
allow_json=""
if [[ ${#dns[@]} -gt 0 ]]; then printf '%s\n' "${dns[@]}" > /etc/collie/dns; fi
if [[ ${#allow[@]} -gt 0 ]]; then allow_json="$(printf '"%s",' "${allow[@]}")"; fi
chmod 644 /etc/collie/dns
allow_json="${allow_json%,}"
mapfile -t found < <(collie_dns "$(paste -sd, /etc/collie/dns)")
if [[ ! ${found[0]} =~ (^|,)[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+(,|$) ]]; then
  echo "warning: there is no IPv4 resolver for containers besides this server's own (or Tailscale's), so they use this" >&2
  echo "  server's, which may resolve your tailnet's names. Pass the one they should use, e.g. --dns 1.1.1.1" >&2
else
  echo "containers resolve names with ${found[0]}"
fi
mapfile -t onlink < <(collie_onlink "$ip")
# The rules go in place only once nft has checked them: a ruleset that
# doesn't load never replaces the one in force, nor the one the next boot
# loads. They start with the resolvers and networks of now, so that from
# the moment they load nothing waits for collie-firewall-onlink.
rules="$(mktemp /etc/collie/nftables.nft.XXXXXX)"
collie_ruleset "$user" "$skuids" "$ports" "$(IFS=,; echo "${allow[*]}")" \
  "$(collie_family 4 "${found[1]}")" "$(collie_family 6 "${found[1]}")" "${onlink[0]}" "${onlink[1]}" > "$rules"
if ! "$nft" -c -f "$rules"; then
  rm -f "$rules"
  echo "error: nft refused the new firewall rules; the ones in force (if any) stay" >&2
  exit 1
fi
chmod 644 "$rules"
mv -f "$rules" /etc/collie/nftables.nft

# Keeps the onlink and DNS sets up to date, at start and every few minutes,
# as addresses come and go (DHCP, IPv6 router advertisements), and tells
# Collie which resolvers containers use and what --allow lets through
# (/etc/collie/firewall.json). Each refresh is one nft transaction.
cat > /etc/collie/onlink.sh <<EOF
#!/usr/bin/env bash
# Managed by collie deploy/setup-host.sh: puts the networks this server is
# attached to and the resolvers in use into the collie table's sets, and
# writes /etc/collie/firewall.json for Collie.
set -euo pipefail
$(declare -f collie_dns collie_onlink collie_family)
mapfile -t onlink < <(collie_onlink "$ip")
mapfile -t found < <(collie_dns "\$(paste -sd, /etc/collie/dns 2>/dev/null || true)")
d4=\$(collie_family 4 "\${found[1]}")
d6=\$(collie_family 6 "\${found[1]}")
{
  echo "flush set inet collie onlink4"
  echo "flush set inet collie onlink6"
  echo "flush set inet collie dns4"
  echo "flush set inet collie dns6"
  if [ -n "\${onlink[0]}" ]; then echo "add element inet collie onlink4 { \${onlink[0]} }"; fi
  if [ -n "\${onlink[1]}" ]; then echo "add element inet collie onlink6 { \${onlink[1]} }"; fi
  if [ -n "\$d4" ]; then echo "add element inet collie dns4 { \$d4 }"; fi
  if [ -n "\$d6" ]; then echo "add element inet collie dns6 { \$d6 }"; fi
} | $nft -f -
ctr=\$(tr , '\n' <<<"\${found[0]}" | awk 'NF { printf "%s\"%s\"", sep, \$0; sep = "," }')
tmp=/etc/collie/firewall.json.tmp
printf '{"version":2,"dns":[%s],"allow":[%s]}\n' "\$ctr" '$allow_json' > "\$tmp"
chmod 644 "\$tmp"
mv -f "\$tmp" /etc/collie/firewall.json
EOF
chmod 755 /etc/collie/onlink.sh

# Reloading replaces the rules in one nft transaction (the ruleset deletes
# and recreates its table): there is no moment without rules, and if the
# new ones don't load, the old ones stay. Stopping removes them.
cat > /etc/systemd/system/collie-firewall.service <<EOF
[Unit]
Description=Collie egress firewall for user $user (no LAN / tailnet access)
Wants=network-pre.target
Before=network-pre.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=$nft -f /etc/collie/nftables.nft
ExecStartPost=-/etc/collie/onlink.sh
ExecReload=$nft -f /etc/collie/nftables.nft
ExecReload=-/etc/collie/onlink.sh
ExecStop=$nft delete table inet collie

[Install]
WantedBy=multi-user.target
EOF
cat > /etc/systemd/system/collie-firewall-onlink.service <<EOF
[Unit]
Description=Collie egress firewall: this server's own networks and resolvers
After=collie-firewall.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=/etc/collie/onlink.sh
EOF
cat > /etc/systemd/system/collie-firewall-onlink.timer <<EOF
[Unit]
Description=Keep Collie's egress firewall up to date with this server's networks and resolvers

[Timer]
OnBootSec=30s
OnUnitActiveSec=2min

[Install]
WantedBy=timers.target
EOF
systemctl daemon-reload
systemctl enable collie-firewall.service
if systemctl is-active --quiet collie-firewall.service; then
  systemctl reload collie-firewall.service
else
  systemctl start collie-firewall.service
fi
if ! "$nft" list table inet collie >/dev/null; then
  echo "error: the firewall isn't loaded (see: systemctl status collie-firewall.service)" >&2
  exit 1
fi
systemctl enable --now collie-firewall-onlink.timer

if [[ $cloudflared == 1 ]]; then
  echo "== cloudflared (Cloudflare Tunnel)"
  if command -v apt-get >/dev/null 2>&1; then
    # Cloudflare's repository, as pkg.cloudflare.com describes it.
    install -d -m 0755 /usr/share/keyrings
    curl -fsSL https://pkg.cloudflare.com/cloudflare-main.gpg -o /usr/share/keyrings/cloudflare-main.gpg.new
    chmod 644 /usr/share/keyrings/cloudflare-main.gpg.new
    mv -f /usr/share/keyrings/cloudflare-main.gpg.new /usr/share/keyrings/cloudflare-main.gpg
    echo 'deb [signed-by=/usr/share/keyrings/cloudflare-main.gpg] https://pkg.cloudflare.com/cloudflared any main' \
      > /etc/apt/sources.list.d/cloudflared.list
    apt-get update -qq
    DEBIAN_FRONTEND=noninteractive apt-get install -y cloudflared
  elif command -v dnf >/dev/null 2>&1; then
    curl -fsSL https://pkg.cloudflare.com/cloudflared.repo -o /etc/yum.repos.d/cloudflared.repo
    dnf install -y cloudflared
  elif ! command -v cloudflared >/dev/null 2>&1; then
    echo "install cloudflared 2025.4 or later (https://pkg.cloudflare.com), then run this again" >&2
    exit 1
  fi
  cf="$(command -v cloudflared)"
  # --token-file came with 2025.4.
  cf_version="$("$cf" --version 2>/dev/null | awk '{print $3}' || true)"
  IFS=. read -r cf_year cf_month _ <<<"${cf_version:-0.0}"
  if ! [[ $cf_year =~ ^[0-9]+$ && $cf_month =~ ^[0-9]+$ ]] || (( cf_year < 2025 || (cf_year == 2025 && cf_month < 4) )); then
    echo "cloudflared ${cf_version:-?} is too old: Collie's tunnel service needs 2025.4 or later" >&2
    exit 1
  fi
  install -d -m 0755 /etc/cloudflared
  if [[ -n $tunnel_token ]]; then
    (umask 077 && printf '%s' "$tunnel_token" > "$token_file.new")
    mv -f "$token_file.new" "$token_file"
  fi
  chown root:root "$token_file"
  chmod 600 "$token_file"
  # It reaches Cloudflare and, on this machine, Collie: not the networks
  # around it, nor the cloud's metadata service. The name servers in
  # resolv.conf stay reachable.
  resolvers="$(awk '$1 == "nameserver" { sub(/%.*/, "", $2); print $2 }' /etc/resolv.conf 2>/dev/null | paste -sd' ' - || true)"
  cat > "$tunnel_unit" <<EOF
# Managed by collie deploy/setup-host.sh --cloudflared.
[Unit]
Description=Cloudflare Tunnel for Collie (cloudflared)
Documentation=https://github.com/tattsun/collie/blob/main/docs/cloudflare.md
After=network-online.target
Wants=network-online.target

[Service]
Type=notify
ExecStart=$cf tunnel --no-autoupdate --metrics 127.0.0.1:$metrics_port run --token-file %d/tunnel-token
# The token stays readable by root only; the service gets a copy of it.
LoadCredential=tunnel-token:$token_file
# Not root, and not '$user' (whose firewall rule keeps it off Collie's
# ports): a user of its own, which exists only while the service runs.
DynamicUser=yes
User=collie-tunnel
Restart=on-failure
RestartSec=5s
TimeoutStartSec=0
IPAddressDeny=link-local multicast 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 100.64.0.0/10 fc00::/7
IPAddressAllow=localhost $resolvers
NoNewPrivileges=yes
CapabilityBoundingSet=
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectProc=invisible
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
UMask=0077

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable collie-tunnel.service
  # (Not waited for: it is up once connected to Cloudflare, which may take
  # a while or not happen at all with a wrong token.)
  systemctl restart --no-block collie-tunnel.service
  if systemctl cat cloudflared.service >/dev/null 2>&1; then
    echo "warning: cloudflared.service (from 'cloudflared service install') is here too, running as root." >&2
    echo "  collie-tunnel.service takes its place; remove it with: sudo cloudflared service uninstall" >&2
  fi
  tunnel=""
  for _ in $(seq 1 30); do
    tunnel="$(systemctl is-active collie-tunnel.service 2>/dev/null || true)"
    [[ $tunnel == active || $tunnel == failed ]] && break
    sleep 1
  done
  if [[ $tunnel == active ]]; then
    echo "the tunnel is up (logs: journalctl -u collie-tunnel -f)"
  else
    echo "warning: the tunnel isn't connected (${tunnel:-unknown}); see: journalctl -u collie-tunnel -n 50" >&2
  fi
fi

# (deploy/get.sh does these steps itself and hides this text, from the
# "Done. Next, as the" line on.)
cat <<EOF

Done. Next, as the '$user' user:

  sudo machinectl shell $user@        # a proper login session (systemd --user works)
  curl https://mise.run | sh && exec bash -l   # then activate mise in ~/.bashrc
  git clone <collie repo> && cd collie
  mise trust && mise install
  mise run install --domain collie.example.com   # or --serve / --funnel / --proxy URL / --cloudflare URL (docs/setup.md)

Then open Collie, create your passkey (you become the first admin) and set
up your Claude / Codex accounts under Settings → Agent accounts.
EOF
