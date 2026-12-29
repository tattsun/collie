#!/usr/bin/env bash
# Collie's quick installer for a Linux server. It asks how people will open
# Collie, then does what docs/setup.md describes step by step: prepares the
# server (deploy/setup-host.sh) and installs the latest release as a service
# of the user 'collie' (deploy/install.sh), without building Collie.
#
#   sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"
#
# (Not curl … | sudo bash: under sudo's use_pty, the default on Debian and
# Ubuntu, a command whose stdin is a pipe can't read the terminal, so it
# couldn't ask anything. Without questions, piping works.)
#
# The release binary must carry a valid signature from Collie's release key
# (the check Settings → Updates makes too) before anything is installed. The
# two scripts above are taken from that release's tag.
#
# Run it again to update, or to change how Collie is reached: it offers the
# answers of the last run again. With --setup-host, it only prepares the
# server again, with setup-host.sh of the version installed.
#
# This file is served from main, and the scripts it runs come from a
# release: it passes them only options that the latest release's know.
set -euo pipefail

repo=tattsun/collie
user=collie
# Collie's release signing keys: those of internal/update/release.pub
# (internal/update checks), and while the key is being replaced, the old
# one too (docs/releasing.md).
keys="aJKwrDpf4fo7g/i7gwDkgUMOY78BdnwTzmGYnYhr9fM="

# The answers of the last successful run, which a run again offers, and the
# firewall rules the installer added (so that it can take them away again).
# No secrets: the tunnel token has a file of its own. Only root writes in
# /etc/collie.
conf=/etc/collie/install.conf
# What setup-host.sh sets up for --domain (--public) and for Cloudflare
# (--cloudflared), which a switch to another way undoes.
lowports_conf=/etc/sysctl.d/60-collie.conf
tunnel_unit=/etc/systemd/system/collie-tunnel.service
tunnel_token_file=/etc/cloudflared/collie-tunnel.token
# setup-host.sh's own record of --dns and --allow (for a server installed
# before install.conf).
dns_file=/etc/collie/dns
firewall_json=/etc/collie/firewall.json

usage() {
  cat <<'EOF'
Install Collie on this Linux server:

  sudo bash -c "$(curl -fsSL https://raw.githubusercontent.com/tattsun/collie/main/deploy/get.sh)"

Without questions (from cloud-init, say), choose how Collie is reached:

  … | sudo bash -s -- --serve --yes

  --serve           Tailscale: on your tailnet only
  --funnel          Tailscale Funnel: on your tailnet and the internet
  --domain NAME     your own domain, with a Let's Encrypt certificate
  --proxy URL       behind your reverse proxy, which serves URL
  --cloudflare URL  behind a Cloudflare Tunnel that serves URL and Cloudflare
                    Access, with these three (docs/cloudflare.md):
    --cf-access-team-domain TEAM   e.g. myteam.cloudflareaccess.com
    --cf-access-aud TAG            the Access application's AUD tag
    --tunnel-token-file FILE       the tunnel token, in a file only root reads
                                   (not needed again to keep the current one)
  --http            plain HTTP on port 7878, for trying it out (passkeys only at
                    http://localhost on this machine)

  --yes             don't ask before installing; on a server installed before,
                    without a choice above, do as the last run did
  --allow CIDR      let the agents reach this LAN range, e.g. a NAS (repeatable)
  --dns IP          the resolver agents' containers use, e.g. 1.1.1.1 (repeatable;
                    default: the one this server asks, never Tailscale's)
  --memory-max SIZE most memory Collie and its containers use together, e.g. 12G
                    (default: the server's memory minus 2 GB; off for no cap)
  --preview-url U   where previews of the agents' servers open (docs/setup.md#previews)
  --version TAG     install this release instead of the latest, e.g. v0.6.3

A run again offers the last run's answers and keeps its options (they are
in /etc/collie/install.conf). Give an option to change it, or - to drop it:
--allow -, --dns -, --memory-max -, --preview-url -.

  --fresh           start over: don't use the last run's answers and options
  --setup-host      only prepare the server again (packages, firewall, memory
                    cap) with the last run's options, without reinstalling
                    Collie. --allow, --dns and --memory-max change them.

These can go with the questions too:
  sudo bash -c "$(curl -fsSL …)" get.sh --allow 192.168.1.20/32
EOF
}

if [[ -t 1 ]]; then
  bold=$'\e[1m' dim=$'\e[2m' red=$'\e[31m' off=$'\e[0m'
else
  bold="" dim="" red="" off=""
fi
say() { printf '%s\n' "$*"; }
step() { printf '\n%s== %s%s\n' "$bold" "$*" "$off"; }
warn() { printf '%swarning:%s %s\n' "$red" "$off" "$*" >&2; }
die() { printf '%serror:%s %s\n' "$red" "$off" "$*" >&2; exit 1; }

# ask VAR PROMPT [DEFAULT]: reads a line from the terminal into VAR.
ask() {
  local _answer
  read -r -p "$2${3:+ [$3]}: " _answer || die "no answer (input closed)"
  printf -v "$1" '%s' "${_answer:-${3:-}}"
}

# ask_optional VAR PROMPT CURRENT NONE: like ask, for an answer that may be
# left out. Enter keeps CURRENT, and - takes NONE (no answer).
ask_optional() {
  local _answer
  if [[ -n $3 ]]; then
    read -r -p "$2 (- for $4) [$3]: " _answer || die "no answer (input closed)"
    case "$_answer" in
      "") _answer=$3 ;;
      -) _answer="" ;;
    esac
  else
    read -r -p "$2 (Enter for $4): " _answer || die "no answer (input closed)"
    [[ $_answer != - ]] || _answer=""
  fi
  printf -v "$1" '%s' "$_answer"
}

# eg EXAMPLE CURRENT: " (e.g. EXAMPLE)" for a question without an answer yet.
eg() {
  [[ -n $2 ]] || printf ' (e.g. %s)' "$1"
}

# confirm PROMPT DEFAULT(y|n): true for yes.
confirm() {
  local reply
  if [[ $interactive == 0 ]]; then
    [[ $2 == y ]]
    return
  fi
  while true; do
    if [[ $2 == y ]]; then ask reply "$1 [Y/n]"; else ask reply "$1 [y/N]"; fi
    case "${reply:-$2}" in
      [Yy]*) return 0 ;;
      [Nn]*) return 1 ;;
    esac
  done
}

pkg_install() {
  if command -v apt-get >/dev/null 2>&1; then
    apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "$@"
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y -q "$@"
  elif command -v zypper >/dev/null 2>&1; then
    zypper --non-interactive --quiet install "$@"
  elif command -v pacman >/dev/null 2>&1; then
    pacman -S --needed --noconfirm "$@"
  else
    die "install $* and run this again"
  fi
}

valid_domain() {
  [[ ${#1} -le 253 && $1 =~ ^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$ ]]
}

# valid_https URL: an https:// address with a host name (and maybe a port).
valid_https() {
  local hostport="${1#https://}"
  [[ $1 == https://* && $hostport != */* ]] && valid_domain "${hostport%:*}"
}

# valid_cidr4 RANGE: an IPv4 address or range (what setup-host.sh's --allow takes).
valid_cidr4() {
  [[ $1 =~ ^([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})(/([0-9]{1,2}))?$ ]] || return 1
  local i
  for i in 1 2 3 4; do
    (( 10#${BASH_REMATCH[i]} <= 255 )) || return 1
  done
  [[ -z ${BASH_REMATCH[6]} ]] || (( 10#${BASH_REMATCH[6]} <= 32 ))
}

valid_ip() {
  [[ $1 =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ || ( $1 == *:* && $1 =~ ^[0-9a-fA-F:]+$ ) ]]
}

valid_memory() {
  [[ $1 =~ ^([0-9]+[GgMm]|off)$ ]]
}

valid_tag() {
  [[ $1 =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]
}

# valid_preview MODE URL HOST: URL is where previews can open in MODE, for
# Collie at HOST: :PORTS of Collie's own name (not behind Cloudflare), or
# names of their own (https://*.example-preview.com) that don't cover
# HOST. Empty (the default) and off are fine everywhere.
valid_preview() {
  local mode=$1 url=$2 host=${3,,} names
  [[ -z $url || $url == off ]] && return 0
  if [[ $url == :* ]]; then
    [[ $mode != cloudflare && $url =~ ^:[0-9]+([,-][0-9]+)*$ ]]
    return
  fi
  [[ $url == "https://*."* ]] || return 1
  names=${url#https://\*.}
  names=${names,,}
  valid_domain "$names" || return 1
  [[ -z $host || ( $host != "$names" && $host != *".$names" ) ]]
}

# own_domain HOST: the domain Collie's HOST is under: its parent
# (collie.example.com → example.com), or HOST itself when it has two labels.
own_domain() {
  local own=${1,,}
  [[ $own == *.*.* ]] && own=${own#*.}
  printf '%s' "$own"
}

# preview_near URL HOST: true when URL's names (https://*.NAMES) are under
# the domain of Collie at HOST. Their pages could set cookies for Collie,
# and behind Cloudflare a wildcard two levels down takes Advanced
# Certificate Manager (paid). A domain of their own avoids both.
preview_near() {
  local names own
  [[ $1 == "https://*."* && -n $2 ]] || return 1
  names=${1#https://\*.}
  names=${names,,}
  own=$(own_domain "$2")
  [[ $names == "$own" || $names == *".$own" ]]
}

# near_note HOST: says why previews under the domain of Collie at HOST are
# a poor choice, for the way chosen.
near_note() {
  local own
  own=$(own_domain "$1")
  if [[ $mode == cloudflare ]]; then
    say "Preview names under $own, Collie's own domain, need Advanced Certificate"
    say "Manager (paid) on Cloudflare, and their pages could set cookies for Collie."
    say "A domain of their own, such as https://*.example-preview.com, avoids both"
    say "(docs/cloudflare.md#previews)."
  else
    say "Pages on preview names under $own, Collie's own domain, could set cookies"
    say "for Collie. A domain of their own, such as https://*.example-preview.com,"
    say "avoids that (docs/setup.md#previews)."
  fi
}

# foreground: false when this shell is in the background of its terminal,
# where reading the terminal fails. sudo's use_pty puts a command there
# when its stdin isn't a terminal (curl … | sudo bash).
foreground() {
  local st pgrp tpgid
  st="$(cat "/proc/$$/stat" 2>/dev/null)" || return 0
  st="${st##*) }"  # after "pid (comm) ": state ppid pgrp session tty tpgid …
  read -r _ _ pgrp _ _ tpgid _ <<<"$st"
  [[ -z ${tpgid:-} || $tpgid == "$pgrp" ]]
}

# add_swap MB: makes /swapfile, turns it on and keeps it across reboots.
add_swap() {
  local mb=$1 how
  # (fallocate is quick, but some filesystems refuse its files as swap.)
  for how in fallocate dd; do
    rm -f /swapfile
    case $how in
      fallocate) fallocate -l "${mb}M" /swapfile 2>/dev/null || continue ;;
      dd) dd if=/dev/zero of=/swapfile bs=1M count="$mb" status=none 2>/dev/null || continue ;;
    esac
    chmod 600 /swapfile
    if mkswap /swapfile >/dev/null 2>&1 && swapon /swapfile 2>/dev/null; then
      grep -qs '^/swapfile[[:space:]]' /etc/fstab || printf '/swapfile none swap sw 0 0\n' >> /etc/fstab
      return 0
    fi
  done
  rm -f /swapfile
  return 1
}

# tunnel_token TEXT: the tunnel token in TEXT (a pasted install command
# works too: its last word), or nothing.
tunnel_token() {
  local tok
  tok="$(printf '%s' "$1" | tr -d '\r' | awk '{print $NF}')"
  [[ $tok =~ ^eyJ[A-Za-z0-9+/=_-]{40,}$ ]] && printf '%s' "$tok"
}

tailscale_up() {
  tailscale status --json 2>/dev/null | grep -q '"BackendState": *"Running"'
}

# verify DIR TAG ARCH: checks DIR/SHA256SUMS.sig against the release keys
# (it covers "collie-release-v1\n<tag>\n" + SHA256SUMS) and the binary
# against SHA256SUMS.
verify() {
  local dir=$1 tag=$2 arch=$3 k ok=0
  { printf 'collie-release-v1\n%s\n' "$tag"; cat "$dir/SHA256SUMS"; } > "$dir/signed"
  base64 -d < "$dir/SHA256SUMS.sig" > "$dir/sig" 2>/dev/null || return 1
  for k in $keys; do
    # An Ed25519 public key in DER: a fixed prefix, then the 32 key bytes.
    { printf '\x30\x2a\x30\x05\x06\x03\x2b\x65\x70\x03\x21\x00'; printf '%s' "$k" | base64 -d; } > "$dir/key.der"
    if openssl pkeyutl -verify -pubin -inkey "$dir/key.der" -keyform DER -rawin \
      -in "$dir/signed" -sigfile "$dir/sig" >/dev/null 2>&1; then
      ok=1
      break
    fi
  done
  [[ $ok == 1 ]] || return 1
  local sum
  sum="$(awk -v f="collie-linux-$arch" '$2 == f || $2 == "*" f' "$dir/SHA256SUMS")"
  [[ -n $sum ]] && (cd "$dir" && printf '%s\n' "$sum" | sha256sum -c --status -)
}

# --- The last run's answers -------------------------------------------------

# valid_rule RULE: a firewall rule as the installer notes it: "ufw allow
# 80/tcp", "firewalld service http" or "firewalld port 8443-8446/tcp".
valid_rule() {
  local ufw='^ufw allow [0-9]+(:[0-9]+)?/(tcp|udp)$'
  local fwd='^firewalld (service [a-z0-9_-]+|port [0-9]+(-[0-9]+)?/(tcp|udp))$'
  [[ $1 =~ $ufw || $1 =~ $fwd ]]
}

# load_settings: the answers of the last successful run (s_*) and the
# firewall rules the installer added (added), from $conf. Without that file
# (a server installed before it), the --dns and --allow of setup-host.sh's
# last run.
load_settings() {
  s_mode="" s_url="" s_cf_team="" s_cf_aud="" s_preview="" s_memory="" s_version=""
  s_allow=() s_dns=() added=()
  local line k v bad=""
  if [[ ! -e $conf && ! -L $conf ]]; then
    if [[ -r $dns_file ]]; then
      while read -r v; do
        if valid_ip "$v"; then s_dns+=("$v"); fi
      done < "$dns_file"
    fi
    if [[ -r $firewall_json ]]; then
      # (setup-host.sh writes it: {"version":2,"dns":[…],"allow":["…","…"]})
      while read -r v; do
        if valid_cidr4 "$v"; then s_allow+=("$v"); fi
      done < <(sed -n 's/.*"allow":\[\([^]]*\)\].*/\1/p' "$firewall_json" | tr -d '" ' | tr , '\n')
    fi
    return 0
  fi
  # (Only a file of root's own: one that anyone else could write isn't used.)
  if [[ -L $conf || ! -f $conf || ! -O $conf || -n "$(find "$conf" -maxdepth 0 -perm /022)" ]]; then
    warn "$conf isn't a file only root can write, so it is ignored"
    return 0
  fi
  while IFS= read -r line || [[ -n $line ]]; do
    [[ $line == \#* || $line != *=* ]] && continue
    k=${line%%=*} v=${line#*=}
    case $k in
      mode) [[ $v =~ ^(serve|funnel|domain|proxy|cloudflare|http)?$ ]] && s_mode=$v || bad+=" $k" ;;
      url) [[ -z $v ]] || valid_https "$v" && s_url=$v || bad+=" $k" ;;
      cf_team) [[ -z $v ]] || valid_domain "$v" && s_cf_team=$v || bad+=" $k" ;;
      cf_aud) [[ $v =~ ^([A-Za-z0-9_-]+(,[A-Za-z0-9_-]+)*)?$ ]] && s_cf_aud=$v || bad+=" $k" ;;
      preview_url) valid_preview any "$v" "" && s_preview=$v || bad+=" $k" ;;
      memory_max) [[ -z $v ]] || valid_memory "$v" && s_memory=$v || bad+=" $k" ;;
      version) [[ -z $v ]] || valid_tag "$v" && s_version=$v || bad+=" $k" ;;
      allow) valid_cidr4 "$v" && s_allow+=("$v") || bad+=" $k" ;;
      dns) valid_ip "$v" && s_dns+=("$v") || bad+=" $k" ;;
      added) valid_rule "$v" && added+=("$v") || bad+=" $k" ;;
    esac
  done < "$conf"
  [[ -z $bad ]] || warn "$conf: left out what isn't valid:$bad"
}

# save_settings: writes the s_* answers and the added rules to $conf.
save_settings() {
  local tmp x
  mkdir -p "${conf%/*}"
  tmp="$(mktemp "$conf.XXXXXX")"
  {
    echo "# Collie's quick installer (deploy/get.sh) keeps the answers of its last"
    echo "# run here: a run again offers them (with --fresh, it doesn't)."
    echo "# 'added' lines are firewall rules it added, which it removes again"
    echo "# when Collie no longer needs them. No secrets here: the tunnel token"
    echo "# is in $tunnel_token_file."
    printf 'mode=%s\nurl=%s\ncf_team=%s\ncf_aud=%s\npreview_url=%s\nmemory_max=%s\nversion=%s\n' \
      "$s_mode" "$s_url" "$s_cf_team" "$s_cf_aud" "$s_preview" "$s_memory" "$s_version"
    for x in ${s_allow[@]+"${s_allow[@]}"}; do printf 'allow=%s\n' "$x"; done
    for x in ${s_dns[@]+"${s_dns[@]}"}; do printf 'dns=%s\n' "$x"; done
    for x in ${added[@]+"${added[@]}"}; do printf 'added=%s\n' "$x"; done
  } > "$tmp"
  chmod 644 "$tmp"
  mv -f "$tmp" "$conf"
}

# use_saved: the last run's answers become the defaults of the questions,
# and its options the options, where not given again (nor --fresh).
use_saved() {
  [[ $fresh == 0 ]] || return 0
  def_mode=$s_mode def_url=$s_url def_cf_team=$s_cf_team def_cf_aud=$s_cf_aud
  if [[ $allow_set == 0 ]]; then allow_list=(${s_allow[@]+"${s_allow[@]}"}); fi
  if [[ $dns_set == 0 ]]; then dns_list=(${s_dns[@]+"${s_dns[@]}"}); fi
  if [[ $memory_set == 0 ]]; then memory=$s_memory; fi
}

# kept_options [all]: the options taken from the last run (all: and those
# given), as options.
kept_options() {
  local x out=() all=0
  [[ ${1:-} != all ]] || all=1
  if (( all || ! allow_set )); then
    for x in ${allow_list[@]+"${allow_list[@]}"}; do out+=(--allow "$x"); done
  fi
  if (( all || ! dns_set )); then
    for x in ${dns_list[@]+"${dns_list[@]}"}; do out+=(--dns "$x"); done
  fi
  if (( all || ! memory_set )) && [[ -n $memory ]]; then out+=(--memory-max "$memory"); fi
  printf '%s' "${out[*]-}"
}

# --- What another way left ---------------------------------------------------

# tunnel_running: setup-host.sh's Cloudflare tunnel service is on.
tunnel_running() {
  grep -qs '^# Managed by collie deploy/setup-host.sh' "$tunnel_unit" || return 1
  systemctl is-enabled --quiet collie-tunnel.service 2>/dev/null ||
    systemctl is-active --quiet collie-tunnel.service 2>/dev/null
}

# lowports_set: setup-host.sh --public let every user listen on ports 80 and up.
lowports_set() {
  grep -qsx 'net.ipv4.ip_unprivileged_port_start = 80' "$lowports_conf"
}

# fw_rules: the simple allow rules of ufw and firewalld's permanent services
# and ports (default zone), one per line as valid_rule describes them.
fw_rules() {
  local x
  if command -v ufw >/dev/null 2>&1; then
    { ufw show added 2>/dev/null || true; } | while IFS= read -r x; do
      if valid_rule "$x"; then printf '%s\n' "$x"; fi
    done
  fi
  if command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
    for x in $(firewall-cmd --permanent --list-services 2>/dev/null); do printf 'firewalld service %s\n' "$x"; done
    for x in $(firewall-cmd --permanent --list-ports 2>/dev/null); do printf 'firewalld port %s\n' "$x"; done
  fi
  return 0
}

# note_added BEFORE AFTER: adds the rules of AFTER that BEFORE didn't have
# to the installer's own (added), and forgets those no longer there.
note_added() {
  local -A was=() now=() seen=()
  local l keep=()
  while IFS= read -r l; do if [[ -n $l ]]; then was[$l]=1; fi; done <<<"$1"
  while IFS= read -r l; do if [[ -n $l ]]; then now[$l]=1; fi; done <<<"$2"
  for l in ${added[@]+"${added[@]}"}; do
    if [[ -n ${now[$l]:-} && -z ${seen[$l]:-} ]]; then keep+=("$l"); seen[$l]=1; fi
  done
  while IFS= read -r l; do
    if [[ -n $l && -z ${was[$l]:-} && -z ${seen[$l]:-} ]] && valid_rule "$l"; then keep+=("$l"); seen[$l]=1; fi
  done <<<"$2"
  added=(${keep[@]+"${keep[@]}"})
}

# undo_cmd RULE: the command that removes RULE.
undo_cmd() {
  case $1 in
    "ufw allow "*) printf 'ufw delete allow %s' "${1#ufw allow }" ;;
    "firewalld service "*) printf 'firewall-cmd --permanent --remove-service=%s' "${1#firewalld service }" ;;
    "firewalld port "*) printf 'firewall-cmd --permanent --remove-port=%s' "${1#firewalld port }" ;;
  esac
}

# remove_added: removes the rules the installer added.
remove_added() {
  local r left=() reload=0 cmd
  for r in ${added[@]+"${added[@]}"}; do
    cmd="$(undo_cmd "$r")"
    # (ufw asks before deleting unless forced; the words of $cmd are checked by valid_rule)
    [[ $r == ufw* ]] && cmd="ufw --force ${cmd#ufw }"
    # shellcheck disable=SC2086
    if $cmd >/dev/null 2>&1; then
      say "Removed the firewall rule: $r"
      [[ $r == firewalld* ]] && reload=1
    else
      warn "couldn't remove the firewall rule: $r"
      left+=("$r")
    fi
  done
  if [[ $reload == 1 ]]; then firewall-cmd --reload >/dev/null 2>&1 || true; fi
  added=(${left[@]+"${left[@]}"})
}

# old_public_rules: rules such as setup-host.sh --public adds that are in
# place, but that no run noted as its own (an install from before notes).
old_public_rules() {
  local l pat='^(ufw allow (80|443|8443(:[0-9]+)?)/tcp|firewalld service https?|firewalld port 8443(-[0-9]+)?/tcp)$'
  local -A own=()
  for l in ${added[@]+"${added[@]}"}; do own[$l]=1; done
  while IFS= read -r l; do
    if [[ $l =~ $pat && -z ${own[$l]:-} ]]; then printf '%s\n' "$l"; fi
  done < <(fw_rules)
}

# undo_lowports: only root may listen on ports below 1024 again, as before
# setup-host.sh --public (unless another sysctl file says otherwise).
undo_lowports() {
  rm -f "$lowports_conf"
  sysctl -q -w net.ipv4.ip_unprivileged_port_start=1024 >/dev/null 2>&1 || true
  local s
  for s in /usr/lib/systemd/systemd-sysctl /lib/systemd/systemd-sysctl; do
    if [[ -x $s ]]; then
      "$s" --prefix=net.ipv4.ip_unprivileged_port_start >/dev/null 2>&1 || true
      break
    fi
  done
}

# --- Questions ----------------------------------------------------------------

# init_state: the options before they are read.
init_state() {
  mode="" domain="" proxy="" tag="" preview_url="" preview_set=0 assume_yes=0 fresh=0 host_only=0
  cf_url="" cf_team="" cf_aud="" token_file="" token="" have_token=0
  allow_list=() allow_set=0 dns_list=() dns_set=0 memory="" memory_set=0
  def_mode="" def_url="" def_cf_team="" def_cf_aud=""
  interactive=0 installed="" home="" retry=()
  undo_tunnel=0 undo_lowports=0 undo_rules=0
  s_mode="" s_url="" s_cf_team="" s_cf_aud="" s_preview="" s_memory="" s_version=""
  s_allow=() s_dns=() added=()
}

parse_args() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --serve) mode=serve; shift ;;
      --funnel) mode=funnel; shift ;;
      --domain) mode=domain; domain="${2:?--domain needs a name, e.g. collie.example.com}"; shift 2 ;;
      --proxy) mode=proxy; proxy="${2:?--proxy needs the URL people open, e.g. https://collie.example.com}"; shift 2 ;;
      --cloudflare) mode=cloudflare; cf_url="${2:?--cloudflare needs the URL people open, e.g. https://collie.example.com}"; shift 2 ;;
      --cf-access-team-domain) cf_team="${2:?--cf-access-team-domain needs your team domain, e.g. myteam.cloudflareaccess.com}"; shift 2 ;;
      --cf-access-aud) cf_aud="${2:?--cf-access-aud needs the AUD tag of the Access application}"; shift 2 ;;
      --tunnel-token-file) token_file="${2:?--tunnel-token-file needs a file}"; shift 2 ;;
      --http) mode=http; shift ;;
      --yes|-y) assume_yes=1; shift ;;
      --fresh) fresh=1; shift ;;
      --setup-host) host_only=1; shift ;;
      --allow)
        local a="${2:?--allow needs an address range, e.g. 192.168.1.20/32, or - for none}"
        [[ $allow_set == 1 ]] || allow_list=()
        allow_set=1
        if [[ $a != - ]]; then
          valid_cidr4 "$a" || die "--allow: give an IPv4 address or range such as 192.168.1.20/32, not $a"
          allow_list+=("$a")
        fi
        shift 2 ;;
      --dns)
        local d="${2:?--dns needs the IP address of a resolver, e.g. 1.1.1.1, or - for the default}"
        [[ $dns_set == 1 ]] || dns_list=()
        dns_set=1
        if [[ $d != - ]]; then
          valid_ip "$d" || die "--dns: give an IP address such as 1.1.1.1, not $d"
          dns_list+=("$d")
        fi
        shift 2 ;;
      --memory-max)
        memory="${2:?--memory-max needs a size such as 12G, off, or - for the default}"
        memory_set=1
        [[ $memory != - && $memory != auto ]] || memory=""
        [[ -z $memory ]] || valid_memory "$memory" || die "--memory-max: give a size such as 12G or 12000M, or off"
        shift 2 ;;
      --preview-url)
        preview_url="${2:?--preview-url needs :PORT or a URL, e.g. https://*.example-preview.com, or - for none}"
        preview_set=1
        [[ $preview_url != - ]] || preview_url=""
        shift 2 ;;
      --version) tag="${2:?--version needs a release tag, e.g. v0.6.3}"; shift 2 ;;
      -h|--help) usage; exit 0 ;;
      *) usage >&2; die "unknown option: $1" ;;
    esac
  done
}

# ask_preview HOST: where previews open, asked for the ways where that is a
# choice to make.
ask_preview() {
  local host=$1 none=none def=$preview_url
  say
  case $mode in
    domain)
      none="ports 8443-8446"
      say "Previews of the agents' dev servers open on ports 8443-8446 of Collie's"
      say "address. For names of their own, point a wildcard such as"
      say "*.example-preview.com at this server too, and give"
      say "https://*.example-preview.com (docs/setup.md#previews)."
      ;;
    proxy)
      say "To open the agents' dev servers from a session, your proxy serves them too."
      say "Give :8443 if it serves ports 8443-8446 of Collie's address from"
      say "127.0.0.1:7879-7882, or https://*.example-preview.com if it serves names of"
      say "their own from 127.0.0.1:7879 (docs/setup.md#previews)."
      ;;
    cloudflare)
      say "To open the agents' dev servers from a session, previews need host names of"
      say "their own under a domain of their own, such as https://*.example-preview.com"
      say "(docs/cloudflare.md#previews)."
      ;;
  esac
  while true; do
    ask_optional preview_url "Previews" "$def" "$none"
    if valid_preview "$mode" "$preview_url" "$host"; then
      preview_near "$preview_url" "$host" || break
      near_note "$host"
      confirm "Use them anyway?" n && break
      continue
    fi
    if [[ $mode == cloudflare ]]; then
      say "Give names of their own such as https://*.example-preview.com,"
    else
      say "Give :8443, or names of their own such as https://*.example-preview.com,"
    fi
    say "which must not cover $host."
  done
}

# choose: how Collie is reached, at which address, where previews open, and
# what of another way to undo, from the options, the last run's answers and
# the terminal.
choose() {
  if [[ -z $mode && $assume_yes == 1 && -n $def_mode ]]; then
    mode=$def_mode
  fi
  if [[ -z $mode ]]; then
    say
    say "${bold}How will you open Collie?${off}"
    say
    say "  1) Tailscale: from your own devices on your tailnet. Nothing is open to"
    say "     the internet and no domain is needed. Choose this if you're not sure."
    say "  2) Tailscale Funnel: from anywhere, at https://<machine>.<tailnet>.ts.net"
    say "  3) Your own domain: from anywhere, at e.g. https://collie.example.com."
    say "     Needs a domain name and ports 80 and 443 open to the internet."
    say "  4) Reverse proxy: behind Caddy or nginx on this server"
    say "  5) Cloudflare Tunnel: from anywhere, at e.g. https://collie.example.com, with"
    say "     Cloudflare Access in front. Nothing is open to the internet. Needs a"
    say "     domain on Cloudflare, a tunnel and an Access application (docs/cloudflare.md)."
    say "  6) Just try it: plain HTTP at http://<this server>:7878, on a network you"
    say "     trust. No passkeys, notifications or Home Screen app."
    say
    local choice def=1
    case $def_mode in
      funnel) def=2 ;;
      domain) def=3 ;;
      proxy) def=4 ;;
      cloudflare) def=5 ;;
      http) def=6 ;;
    esac
    while true; do
      ask choice "Choose 1-6" "$def"
      case "$choice" in
        1) mode=serve; break ;;
        2) mode=funnel; break ;;
        3) mode=domain; break ;;
        4) mode=proxy; break ;;
        5) mode=cloudflare; break ;;
        6) mode=http; break ;;
      esac
    done
  fi

  # The last run's answers: with --yes they are the answers, otherwise the
  # defaults of the questions.
  local def_domain="${def_url#https://}"
  def_domain="${def_domain%%:*}"
  local host=""
  case "$mode" in
    domain)
      if [[ -z $domain && $assume_yes == 1 ]]; then domain=$def_domain; fi
      while true; do
        if [[ -z $domain ]]; then
          [[ $interactive == 1 ]] || die "--domain: give a domain name such as collie.example.com"
          ask domain "Domain name$(eg collie.example.com "$def_domain")" "$def_domain"
        fi
        domain="${domain#http://}" domain="${domain#https://}" domain="${domain%%/*}"
        valid_domain "$domain" && break
        say "'$domain' is not a domain name."
        [[ $interactive == 1 ]] || exit 2
        domain=""
      done
      local addrs
      addrs="$(getent ahosts "$domain" 2>/dev/null | awk '{print $1}' | sort -u | paste -sd' ' - || true)"
      if [[ -z $addrs ]]; then
        warn "$domain doesn't resolve yet. Point its DNS at this server"
        warn "before you open Collie: the certificate is fetched on the first visit,"
        warn "and Let's Encrypt refuses for a while after failed tries."
      else
        say "$domain points at $addrs."
        say "That should be this server's public address."
      fi
      host=$domain
      ;;
    proxy)
      if [[ -z $proxy && $assume_yes == 1 ]]; then proxy=$def_url; fi
      while true; do
        if [[ -z $proxy ]]; then
          [[ $interactive == 1 ]] || die "--proxy: give the https:// address your proxy serves"
          ask proxy "The address your proxy serves Collie at$(eg https://collie.example.com "$def_url")" "$def_url"
        fi
        [[ $proxy == http://* ]] && { say "Passkeys need HTTPS: give the https:// address."; [[ $interactive == 1 ]] || exit 2; proxy=""; continue; }
        # (Collie uses only the address's host, and port if any.)
        local hostport="${proxy#https://}"
        hostport="${hostport%%/*}"
        proxy="https://$hostport"
        valid_domain "${hostport%:*}" && break
        say "'$proxy' is not an https:// address."
        [[ $interactive == 1 ]] || exit 2
        proxy=""
      done
      host=${proxy#https://}
      host=${host%:*}
      ;;
    cloudflare)
      if [[ $assume_yes == 1 ]]; then
        cf_url=${cf_url:-$def_url} cf_team=${cf_team:-$def_cf_team} cf_aud=${cf_aud:-$def_cf_aud}
      fi
      [[ $interactive == 1 ]] && say && say "The tunnel and the Access application come first: docs/cloudflare.md"
      while true; do
        if [[ -z $cf_url ]]; then
          [[ $interactive == 1 ]] || die "--cloudflare: give the https:// address your tunnel serves"
          ask cf_url "The address your tunnel serves Collie at$(eg https://collie.example.com "$def_url")" "$def_url"
        fi
        cf_url="${cf_url%/}"
        [[ $cf_url == *://* ]] || cf_url="https://$cf_url"
        valid_https "$cf_url" && break
        say "'$cf_url' is not an https:// address."
        [[ $interactive == 1 ]] || exit 2
        cf_url=""
      done
      while true; do
        if [[ -z $cf_team ]]; then
          [[ $interactive == 1 ]] || die "--cloudflare: give --cf-access-team-domain"
          ask cf_team "Your Zero Trust team domain$(eg myteam.cloudflareaccess.com "$def_cf_team")" "$def_cf_team"
        fi
        cf_team="${cf_team#https://}" cf_team="${cf_team%/}"
        [[ $cf_team == *.* ]] || cf_team="$cf_team.cloudflareaccess.com"
        valid_domain "$cf_team" && break
        say "'$cf_team' is not a team domain."
        [[ $interactive == 1 ]] || exit 2
        cf_team=""
      done
      while true; do
        if [[ -z $cf_aud ]]; then
          [[ $interactive == 1 ]] || die "--cloudflare: give --cf-access-aud"
          ask cf_aud "The Access application's Application Audience (AUD) tag" "$def_cf_aud"
        fi
        cf_aud="${cf_aud// /}"
        [[ $cf_aud =~ ^[A-Za-z0-9_-]+(,[A-Za-z0-9_-]+)*$ ]] && break
        say "'$cf_aud' is not an AUD tag."
        [[ $interactive == 1 ]] || exit 2
        cf_aud=""
      done
      [[ -s $tunnel_token_file ]] && have_token=1
      if [[ -n $token_file ]]; then
        token="$(tunnel_token "$(cat "$token_file")")" || die "--tunnel-token-file: no tunnel token (eyJ…) in $token_file"
      elif [[ $interactive == 1 && ! ( $assume_yes == 1 && $have_token == 1 ) ]]; then
        say "The tunnel's token: in the Cloudflare dashboard, Networking → Tunnels → your"
        say "tunnel → Add a replica shows an install command. The token is the long part"
        say "that starts with eyJ (pasting the whole command works too). It isn't shown as"
        say "you paste."
        while true; do
          local raw
          if [[ $have_token == 1 ]]; then
            read -rs -p "Tunnel token (Enter keeps the current one): " raw || die "no answer (input closed)"
          else
            read -rs -p "Tunnel token: " raw || die "no answer (input closed)"
          fi
          echo
          [[ -z $raw && $have_token == 1 ]] && break
          token="$(tunnel_token "$raw")" && break
          say "That isn't a tunnel token (those start with eyJ)."
        done
      elif [[ $have_token == 0 ]]; then
        die "--cloudflare: give the tunnel token with --tunnel-token-file"
      fi
      host=${cf_url#https://}
      host=${host%:*}
      ;;
  esac

  # Previews: the last run's, if it reached Collie the same way.
  if [[ $preview_set == 0 ]]; then
    preview_url=""
    if [[ -n $def_mode && $mode == "$def_mode" ]]; then preview_url=$s_preview; fi
  fi
  if ! valid_preview "$mode" "$preview_url" "$host"; then
    if [[ $preview_set == 1 ]]; then
      if [[ $mode == cloudflare ]]; then
        die "--preview-url: behind Cloudflare Tunnel, give names of their own, e.g. https://*.example-preview.com"
      fi
      die "--preview-url: give :8443 (other ports of Collie's name) or names of their own under another name, e.g. https://*.example-preview.com"
    fi
    preview_url=""
  fi
  if [[ $preview_set == 0 && $interactive == 1 && $assume_yes == 0 && $mode =~ ^(domain|proxy|cloudflare)$ ]]; then
    ask_preview "$host"
  elif preview_near "$preview_url" "$host"; then
    warn "the preview names are under Collie's own domain"
    near_note "$host" >&2
  fi

  # What another way set up, which this one doesn't need.
  if [[ $mode != cloudflare ]] && tunnel_running; then
    say
    say "Collie was reached through a Cloudflare Tunnel before, and its service"
    say "collie-tunnel still runs."
    if confirm "Stop it and turn it off?" y; then undo_tunnel=1; fi
  fi
  if [[ $mode != domain ]] && lowports_set; then
    say
    say "For your own domain, the installer let every user here listen on ports 80"
    say "and up (normally only root may use ports below 1024)."
    if confirm "Put that back?" y; then undo_lowports=1; fi
  fi
  if [[ $mode != domain && ${#added[@]} -gt 0 ]]; then
    say
    say "For your own domain, the installer also added these firewall rules:"
    local r
    for r in "${added[@]}"; do say "  $r"; done
    if [[ $mode == proxy ]]; then
      say "Your proxy may need them: answer n if it serves on these ports."
      if confirm "Remove them?" n; then undo_rules=1; fi
    elif confirm "Remove them?" y; then
      undo_rules=1
    fi
  fi
}

# --- Doing it ---------------------------------------------------------------

# prepare_host SCRIPT: runs setup-host.sh (SCRIPT) for the way chosen, with
# the options, then notes the options and the firewall rules it added.
prepare_host() {
  local script=$1 args=() x before=""
  if [[ $mode == domain ]]; then args+=(--public); fi
  if [[ $mode == cloudflare ]]; then args+=(--cloudflared); fi
  for x in ${allow_list[@]+"${allow_list[@]}"}; do args+=(--allow "$x"); done
  for x in ${dns_list[@]+"${dns_list[@]}"}; do args+=(--dns "$x"); done
  if [[ -n $memory ]]; then args+=(--memory-max "$memory"); fi
  if [[ $mode == domain ]]; then before="$(fw_rules)"; fi
  # (setup-host.sh ends with the manual steps to install Collie; they follow
  # here, so they are left out, with blank lines. It reads the tunnel token
  # from stdin: empty keeps the current one.)
  printf '%s\n' "$token" | bash "$script" ${args[@]+"${args[@]}"} 2>&1 |
    sed -u -e '/^Done\. Next, as the/,$d' -e '/^$/d' ||
    die "preparing the server failed (see above). Fix that and run this again."
  if [[ $mode == domain ]]; then note_added "$before" "$(fw_rules)"; fi
  s_allow=(${allow_list[@]+"${allow_list[@]}"}) s_dns=(${dns_list[@]+"${dns_list[@]}"}) s_memory=$memory
  save_settings
}

# undo_old: takes away what another way set up, as chosen.
undo_old() {
  if [[ $undo_tunnel == 1 ]]; then
    if systemctl disable --now collie-tunnel.service >/dev/null 2>&1; then
      say "Stopped collie-tunnel and turned it off. Its token stays in"
      say "$tunnel_token_file (docs/cloudflare.md#turning-it-off)."
    else
      warn "couldn't stop collie-tunnel (systemctl status collie-tunnel)"
    fi
  fi
  if [[ $undo_lowports == 1 ]]; then
    undo_lowports
    say "Only root may listen on ports below 1024 again."
  fi
  if [[ $undo_rules == 1 ]]; then remove_added; fi
  if [[ $undo_lowports == 1 ]]; then
    local old
    old="$(old_public_rules)"
    if [[ -n $old ]]; then
      say "These firewall rules may be from an earlier install for your own domain,"
      say "which didn't note what it added, so they stay. If nothing else here needs"
      say "them, remove them:"
      local r
      while IFS= read -r r; do say "  sudo $(undo_cmd "$r")"; done <<<"$old"
      [[ $old != *firewalld* ]] || say "  sudo firewall-cmd --reload"
    fi
  fi
}

# fetch_script NAME DIR: deploy/NAME of release $tag, into DIR. Always by the
# tag's full name (refs/tags/…): a short one can also mean a branch.
fetch_script() {
  curl -fsSL ${retry[@]+"${retry[@]}"} -o "$2/$1" "https://raw.githubusercontent.com/$repo/refs/tags/$tag/deploy/$1" ||
    die "couldn't download deploy/$1 of $tag"
}

# installed_tag: the release tag of the Collie installed, if it is one.
installed_tag() {
  local v=${installed#v}
  if valid_tag "v$v" && ! [[ $v =~ -[0-9]+-g[0-9a-f]+(-dirty)?$ ]]; then printf 'v%s' "$v"; fi
}

# setup_host_again: --setup-host, setup-host.sh of the version installed
# with the last run's options, without reinstalling Collie.
setup_host_again() {
  [[ -z $mode ]] || die "--setup-host keeps how Collie is reached. To change that, run this without --setup-host."
  mode=$s_mode
  if [[ -z $mode ]]; then
    # (Installed before the installer kept its answers: what setup-host.sh
    # set up says.)
    if lowports_set; then mode=domain; fi
    if tunnel_running; then mode=cloudflare; fi
  fi
  if [[ -z $tag ]]; then
    tag="$(printf '%s\n' "$s_version" "$(installed_tag)" | awk 'NF' | sort -V | tail -n 1)"
  fi
  [[ -n $tag ]] || die "no Collie release is installed here: run this without --setup-host (or give --version)"
  valid_tag "$tag" || die "not a release tag: $tag"
  if [[ $mode == cloudflare && -n $token_file ]]; then
    token="$(tunnel_token "$(cat "$token_file")")" || die "--tunnel-token-file: no tunnel token (eyJ…) in $token_file"
  fi
  local k
  k="$(kept_options all)"
  say
  say "${bold}Ready to prepare the server again${off}, with deploy/setup-host.sh of Collie ${tag#v}:"
  say "  - Podman, nftables and git, from your distribution's packages"
  say "  - the user '$user', its firewall rule and its memory cap"
  [[ $mode != domain ]] || say "  - ports 80 and up for every user, and 80, 443, 8443-8446 in ufw or firewalld"
  [[ $mode != cloudflare ]] || say "  - the Cloudflare Tunnel service collie-tunnel${token:+, with the new token}"
  [[ -z $k ]] || say "  - with $k"
  say "Collie itself stays as it is."
  say
  if [[ $assume_yes == 0 ]] && ! confirm "Continue?" y; then
    say "Nothing was changed."
    exit 1
  fi
  local tmp
  tmp="$(mktemp -d /tmp/collie-install.XXXXXX)"
  # shellcheck disable=SC2064
  trap "rm -rf '$tmp'" EXIT
  step "Preparing the server"
  fetch_script setup-host.sh "$tmp"
  prepare_host "$tmp/setup-host.sh"
  say
  say "Done. If Collie warns about its firewall, tap Check again in the warning."
}

main() {
  init_state
  parse_args "$@"

  case "$(uname -s)" in
    Linux) ;;
    Darwin) die "on a Mac, install from the source: https://github.com/$repo/blob/main/docs/setup.md#on-a-mac" ;;
    *) die "this installer is for Linux servers" ;;
  esac
  [[ $EUID -eq 0 ]] || die "run it with sudo:  sudo bash -c \"\$(curl -fsSL https://raw.githubusercontent.com/$repo/main/deploy/get.sh)\""
  [[ -d /run/systemd/system ]] || die "Collie runs as a systemd service, and this system doesn't run systemd"
  local arch
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) die "there are release builds for x86-64 and arm64, not $(uname -m); build from the source (docs/setup.md)" ;;
  esac
  command -v curl >/dev/null 2>&1 || die "install curl and run this again"
  # GitHub now and then answers a download with an odd error (HTTP 618, seen
  # twice in a row on a fresh server), which plain --retry doesn't retry.
  retry=(--retry 4 --retry-delay 2)
  curl --help all 2>/dev/null | grep -q -- --retry-all-errors && retry+=(--retry-all-errors)

  load_settings
  use_saved

  # Questions come from the terminal: this script itself may be arriving on
  # stdin (curl … | sudo bash). Nothing it runs reads the rest of it.
  interactive=0
  local piped_into_sudo=0
  if { : </dev/tty; } 2>/dev/null; then
    if foreground; then
      interactive=1
      exec </dev/tty
    else
      piped_into_sudo=1
    fi
  fi
  if [[ $interactive == 0 ]]; then
    exec </dev/null
    if [[ -z $mode && $host_only == 0 && ! ( $assume_yes == 1 && -n $def_mode ) ]]; then
      if [[ $piped_into_sudo == 1 ]]; then
        {
          say "Piped into sudo (curl … | sudo bash), this can't read your answers."
          say "Run it like this instead:"
          say
          say "  sudo bash -c \"\$(curl -fsSL https://raw.githubusercontent.com/$repo/main/deploy/get.sh)\""
          say
          say "or choose without questions:  curl … | sudo bash -s -- --serve  (see --help)"
        } >&2
        exit 1
      fi
      usage >&2
      [[ -z $def_mode ]] || die "no terminal to ask on: add --yes to do as the last run did, or choose with --serve, --funnel, --domain, --proxy, --cloudflare or --http"
      die "no terminal to ask on: choose with --serve, --funnel, --domain, --proxy, --cloudflare or --http"
    fi
    assume_yes=1
  fi

  say "${bold}Collie installer${off}"
  if [[ $host_only == 0 ]]; then
    say "This sets Collie up on this server, as a service of the user '$user'."
  fi

  if id "$user" >/dev/null 2>&1; then
    home="$(getent passwd "$user" | cut -d: -f6)"
    if [[ -x "$home/.local/bin/collie" ]]; then
      # (As that user: its agents can write to that file, so root must
      # never run it.)
      installed="$(runuser -u "$user" -- "$home/.local/bin/collie" --version 2>/dev/null || echo "unknown version")"
      if [[ $host_only == 0 ]]; then
        say
        say "Collie $installed is already installed here. This replaces it with the"
        say "latest release and sets it up with the choices below. If its address"
        say "changes, passkeys made on the old one stop working, see"
        say "https://github.com/$repo/blob/main/docs/setup.md#moving-to-another-address"
      fi
    fi
  fi

  if [[ $host_only == 1 ]]; then
    setup_host_again
    return
  fi

  if [[ $interactive == 1 && $assume_yes == 0 && -n $def_mode ]]; then
    say
    say "The last run's answers are the defaults: Enter keeps one. (--fresh starts over.)"
  fi
  choose

  # Tailscale has to be installed and signed in before setup-host.sh, which
  # lets the user 'collie' publish Collie on it.
  local get_tailscale=0 login_tailscale=0
  if [[ $mode == serve || $mode == funnel ]]; then
    if ! command -v tailscale >/dev/null 2>&1; then
      say
      say "Tailscale isn't installed on this server."
      if [[ $interactive == 1 ]] && confirm "Install it with Tailscale's script (tailscale.com/install.sh)?" y; then
        get_tailscale=1 login_tailscale=1
      else
        die "install Tailscale (https://tailscale.com/download), sign in with 'sudo tailscale up', then run this again"
      fi
    elif ! tailscale_up; then
      [[ $interactive == 1 ]] || die "Tailscale isn't signed in: run 'sudo tailscale up', then this again"
      login_tailscale=1
    fi
  fi

  # The release: the latest unless --version says otherwise. GitHub leaves
  # pre-releases out of "latest".
  if [[ -z $tag ]]; then
    tag="$(curl -fsSL "${retry[@]}" -o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest")" ||
      die "couldn't reach GitHub to find the latest release"
    tag="${tag##*/}"
  fi
  valid_tag "$tag" || die "not a release tag: $tag"

  local free
  free="$(df -Pk "${home:-/home}" 2>/dev/null | awk 'NR == 2 {print int($4 / 1048576)}' || true)"
  if (( ${free:-99} < 10 )); then
    warn "only ${free} GB free under ${home:-/home}. The agent image alone takes"
    warn "about 5 GB, and projects need room too."
  fi

  # Building the agent image (npm installing Claude Code, Codex and
  # Playwright) runs out of memory on a 1 GB server, and agents at work need
  # more than that too.
  local mem_gb mem_mb swap_mb swap=0
  mem_mb="$(awk '/^MemTotal:/ {print int($2 / 1024)}' /proc/meminfo 2>/dev/null || true)"
  swap_mb="$(awk '/^SwapTotal:/ {print int($2 / 1024)}' /proc/meminfo 2>/dev/null || true)"
  if (( ${mem_mb:-9999} + ${swap_mb:-0} < 1800 )); then
    mem_gb="$(awk -v m="$mem_mb" 'BEGIN {printf "%.1f", m / 1024}')"
    say
    if [[ -e /swapfile ]]; then
      warn "this server has $mem_gb GB of memory, and /swapfile exists but isn't on."
      warn "Building the agent image will likely fail: turn that swap on"
      warn "(swapon /swapfile) or give the server 2 GB of memory or more."
    else
      say "This server has $mem_gb GB of memory and ${swap_mb:-0} MB of swap. Building the agent"
      say "image needs more, and so do agents at work. A 2 GB swap file makes up"
      say "for it."
      if confirm "Add a 2 GB swap file (/swapfile)?" y; then
        swap=1
      else
        warn "without it, building the agent image will likely fail."
      fi
    fi
  fi

  local url
  case "$mode" in
    serve|funnel) url="https://<this machine>.<your tailnet>.ts.net" ;;
    domain) url="https://$domain" ;;
    proxy) url="$proxy" ;;
    cloudflare) url="$cf_url" ;;
    http) url="http://<this server>:7878" ;;
  esac
  local kept
  kept="$(kept_options)"
  say
  say "${bold}Ready to install:${off}"
  say "  - Collie ${tag#v}, after checking its signature"
  [[ $get_tailscale == 1 ]] && say "  - Tailscale, from tailscale.com"
  [[ $login_tailscale == 1 ]] && say "  - signing this server in to Tailscale (with a link to open)"
  [[ $swap == 1 ]] && say "  - a 2 GB swap file, /swapfile"
  say "  - Podman, nftables and git, from your distribution's packages"
  say "  - the user '$user', which runs Collie and every agent, away from your files"
  say "  - a firewall rule: agents reach the internet, not your LAN or this server"
  if [[ $mode == domain ]]; then
    say "  - letting every user here listen on ports 80 and up, so Collie can serve"
    say "    HTTPS; ports 80, 443 and 8443-8446 opened in ufw or firewalld, if on"
  fi
  if [[ $mode == cloudflare ]]; then
    say "  - cloudflared, from Cloudflare's package repository, running your tunnel"
    say "    as a user of its own"
  fi
  [[ $undo_tunnel == 1 ]] && say "  - stopping the Cloudflare tunnel service collie-tunnel, and turning it off"
  [[ $undo_lowports == 1 ]] && say "  - only root listening on ports below 1024 again"
  [[ $undo_rules == 1 ]] && say "  - removing the firewall rules the installer added for your own domain"
  say "  - the agent container image (this takes a few minutes)"
  say "  - Collie as a service at $url"
  if [[ $preview_url == :* ]]; then
    say "    with previews at $url$preview_url"
  elif [[ -n $preview_url ]]; then
    say "    with previews at $preview_url"
  fi
  if [[ -n $kept ]]; then
    say "  - the last run's options: $kept"
    say "    (give an option again to change it, or - to drop it: --allow -)"
  fi
  say
  if [[ $assume_yes == 0 ]] && ! confirm "Continue?" y; then
    say "Nothing was installed."
    exit 1
  fi

  local tmp
  tmp="$(mktemp -d /tmp/collie-install.XXXXXX)"
  # shellcheck disable=SC2064
  trap "rm -rf '$tmp'" EXIT

  if ! command -v openssl >/dev/null 2>&1; then
    step "Installing openssl (to check the release's signature)"
    pkg_install openssl
  fi
  # (Ed25519 signatures need OpenSSL 3's pkeyutl -rawin.)
  local ossl
  ossl="$(openssl version | awk '{print $2}')"
  (( ${ossl%%.*} >= 3 )) 2>/dev/null || die "checking the release's signature needs OpenSSL 3 or later, this is $ossl"

  step "Downloading Collie ${tag#v}"
  mkdir -p "$tmp/dl" "$tmp/bin" "$tmp/deploy"
  local f base="https://github.com/$repo/releases/download/$tag"
  for f in "collie-linux-$arch" SHA256SUMS SHA256SUMS.sig; do
    curl -fsSL "${retry[@]}" -o "$tmp/dl/$f" "$base/$f" || die "couldn't download $base/$f"
  done
  verify "$tmp/dl" "$tag" "$arch" ||
    die "the download of $tag doesn't match Collie's release signature. Nothing was installed."
  say "Signature OK."
  install -m 755 "$tmp/dl/collie-linux-$arch" "$tmp/bin/collie"
  for f in setup-host.sh install.sh; do
    fetch_script "$f" "$tmp/deploy"
  done
  # The user '$user' runs install.sh from here.
  chmod -R a+rX "$tmp"
  if [[ $mode == cloudflare ]] && ! grep -q -- '--cloudflared' "$tmp/deploy/setup-host.sh"; then
    die "Collie ${tag#v} can't set up a Cloudflare Tunnel yet: that comes with a later release. Nothing was installed."
  fi

  if [[ $swap == 1 ]]; then
    step "Adding a 2 GB swap file"
    if add_swap 2048; then
      say "/swapfile is on."
    else
      warn "couldn't add a swap file here. Building the agent image will"
      warn "likely fail: give the server 2 GB of memory or more."
    fi
  fi

  if [[ $get_tailscale == 1 ]]; then
    step "Installing Tailscale"
    curl -fsSL https://tailscale.com/install.sh | sh
  fi
  if [[ $login_tailscale == 1 ]]; then
    step "Signing this server in to Tailscale"
    say "Open the link below and sign in. Use the same account on your phone"
    say "and computer."
    tailscale up || die "Tailscale didn't sign in. Run 'sudo tailscale up', then this again."
  fi

  step "Preparing the server"
  prepare_host "$tmp/deploy/setup-host.sh"

  step "Installing Collie as '$user'"
  home="$(getent passwd "$user" | cut -d: -f6)"
  local uid
  uid="$(id -u "$user")"
  # install.sh needs the user's systemd instance (lingering, from
  # setup-host.sh, keeps it running).
  systemctl start "user@$uid.service"
  for _ in $(seq 1 30); do
    [[ -S /run/user/$uid/bus ]] && break
    sleep 1
  done
  [[ -S /run/user/$uid/bus ]] || die "the systemd user instance of '$user' didn't start (systemctl status user@$uid.service)"

  local inst_args=()
  case "$mode" in
    serve) inst_args=(--serve) ;;
    funnel) inst_args=(--funnel) ;;
    domain) inst_args=(--domain "$domain") ;;
    proxy) inst_args=(--proxy "$proxy") ;;
    cloudflare) inst_args=(--cloudflare "$cf_url" --cf-access-team-domain "$cf_team" --cf-access-aud "$cf_aud") ;;
  esac
  [[ -n $preview_url ]] && inst_args+=(--preview-url "$preview_url")
  # A login shell of the user, so the service gets the PATH that user's
  # shell has (with mise, if installed).
  (cd "$home" && runuser -u "$user" -- env -i \
    HOME="$home" USER="$user" LOGNAME="$user" SHELL=/bin/bash \
    PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin TERM="${TERM:-dumb}" LANG="${LANG:-C.UTF-8}" \
    XDG_RUNTIME_DIR="/run/user/$uid" DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$uid/bus" \
    bash -lc 'exec bash "$@"' install.sh "$tmp/deploy/install.sh" ${inst_args[@]+"${inst_args[@]}"}) ||
    die "installing Collie failed (see above). Fix that and run this again."

  if [[ $undo_tunnel == 1 || $undo_lowports == 1 || $undo_rules == 1 ]]; then
    step "Taking down what the earlier way set up"
    undo_old
  fi

  # The answers a run again offers (after --fresh, only this run's).
  if [[ $fresh == 1 ]]; then s_url="" s_cf_team="" s_cf_aud=""; fi
  s_mode=$mode s_preview=$preview_url s_version=$tag
  case "$mode" in
    domain) s_url="https://$domain" ;;
    proxy) s_url=$proxy ;;
    cloudflare) s_url=$cf_url s_cf_team=$cf_team s_cf_aud=$cf_aud ;;
  esac
  save_settings

  say
  say "${bold}Next:${off}"
  case "$mode" in
    serve)
      say "  1. Open the link above on a phone or computer on your tailnet (install"
      say "     Tailscale there and sign in with the same account) and create a"
      say "     passkey. You become the admin." ;;
    cloudflare)
      say "  1. Open the link above on your phone or computer. Cloudflare Access asks"
      say "     for your email address and a one-time PIN first. Then create a"
      say "     passkey: you become the admin." ;;
    http)
      say "  1. Open the link above on a device on the same network. Over plain HTTP"
      say "     the link is how you sign in, so keep it to yourself. Opened at"
      say "     http://localhost:7878 on this machine (or on Windows, from WSL),"
      say "     Collie can use a passkey instead: press Create passkey at the top,"
      say "     and the link stops working." ;;
    *)
      say "  1. Open the link above on your phone or computer and create a passkey."
      say "     You become the admin." ;;
  esac
  say "  2. Under Settings → Agent accounts, connect Claude Code or Codex."
  if [[ $mode == http ]]; then
    if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
      say "  ufw is on: let the link through with 'sudo ufw allow 7878:7882/tcp'."
    elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
      say "  firewalld is on: let the link through with"
      say "  'sudo firewall-cmd --add-port=7878-7882/tcp'."
    fi
  fi
  say "${dim}Settings → Updates keeps Collie up to date. To change how it's reached, run"
  say "this again: it offers today's answers. To only prepare the server again"
  say "(firewall, memory cap), add --setup-host. Setup in detail:"
  say "https://github.com/$repo/blob/main/docs/setup.md${off}"
}

# Sourced (by tests): only the functions above.
if (return 0 2>/dev/null); then return 0; fi
# All on one line: bash has read it in full before main switches stdin to
# the terminal.
main "$@"; exit $?
