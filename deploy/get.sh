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
# (the check Admin → Updates makes too) before anything is installed. The
# two scripts above are taken from that release's tag.
#
# Run it again to update, or to change how Collie is reached.
set -euo pipefail

repo=tattsun/collie
user=collie
# Collie's release signing keys: those of internal/update/release.pub
# (internal/update checks), and while the key is being replaced, the old
# one too (docs/releasing.md).
keys="BffezIG/Lbclge/puiXmsnfMYoMCCWGkfN5xwFvwAoY="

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
  --http            plain HTTP on port 7878, for trying it out (no passkeys)

  --yes             don't ask before installing
  --allow CIDR      let the agents reach this LAN range, e.g. a NAS (repeatable)
  --dns IP          the resolver agents' containers use, e.g. 1.1.1.1 (repeatable;
                    default: the one this server asks, never Tailscale's)
  --memory-max SIZE most memory Collie and its containers use together, e.g. 12G
                    (default: the server's memory minus 2 GB; off for no cap)
  --preview-url U   where previews of the agents' servers open (docs/setup.md#previews)
  --version TAG     install this release instead of the latest, e.g. v0.6.3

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

# valid_https URL: an https:// address with a host name (and maybe a port).
valid_https() {
  local hostport="${1#https://}"
  [[ $1 == https://* && $hostport != */* ]] && valid_domain "${hostport%:*}"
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

main() {
  local mode="" domain="" proxy="" tag="" preview_url="" assume_yes=0 allow=() memory=()
  local cf_url="" cf_team="" cf_aud="" token_file="" token="" have_token=0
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
      --allow) allow+=("--allow" "${2:?--allow needs an address range, e.g. 192.168.1.20/32}"); shift 2 ;;
      --dns) allow+=("--dns" "${2:?--dns needs the IP address of a resolver, e.g. 1.1.1.1}"); shift 2 ;;
      --memory-max) memory=("--memory-max" "${2:?--memory-max needs a size such as 12G, or off}"); shift 2 ;;
      --preview-url) preview_url="${2:?--preview-url needs :PORT or a URL, e.g. https://*.preview.example.com}"; shift 2 ;;
      --version) tag="${2:?--version needs a release tag, e.g. v0.6.3}"; shift 2 ;;
      -h|--help) usage; exit 0 ;;
      *) usage >&2; die "unknown option: $1" ;;
    esac
  done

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
  local retry=(--retry 4 --retry-delay 2)
  curl --help all 2>/dev/null | grep -q -- --retry-all-errors && retry+=(--retry-all-errors)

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
    if [[ -z $mode && $piped_into_sudo == 1 ]]; then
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
    [[ -n $mode ]] || { usage >&2; die "no terminal to ask on: choose with --serve, --funnel, --domain, --proxy, --cloudflare or --http"; }
    assume_yes=1
  fi

  say "${bold}Collie installer${off}"
  say "This sets Collie up on this server, as a service of the user '$user'."

  local home="" installed=""
  if id "$user" >/dev/null 2>&1; then
    home="$(getent passwd "$user" | cut -d: -f6)"
    if [[ -x "$home/.local/bin/collie" ]]; then
      # (As that user: its agents can write to that file, so root must
      # never run it.)
      installed="$(runuser -u "$user" -- "$home/.local/bin/collie" --version 2>/dev/null || echo "unknown version")"
      say
      say "Collie $installed is already installed here. This replaces it with the"
      say "latest release and sets it up with the choices below. If its address"
      say "changes, passkeys made on the old one stop working, see"
      say "https://github.com/$repo/blob/main/docs/setup.md#moving-to-another-address"
    fi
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
    local choice
    while true; do
      ask choice "Choose 1-6" 1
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

  case "$mode" in
    domain)
      while true; do
        if [[ -z $domain ]]; then
          [[ $interactive == 1 ]] || die "--domain: give a domain name such as collie.example.com"
          ask domain "Domain name (e.g. collie.example.com)"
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
      ;;
    proxy)
      while true; do
        if [[ -z $proxy ]]; then
          [[ $interactive == 1 ]] || die "--proxy: give the https:// address your proxy serves"
          ask proxy "The address your proxy serves Collie at (e.g. https://collie.example.com)"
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
      ;;
    cloudflare)
      [[ $interactive == 1 ]] && say && say "The tunnel and the Access application come first: docs/cloudflare.md"
      while true; do
        if [[ -z $cf_url ]]; then
          [[ $interactive == 1 ]] || die "--cloudflare: give the https:// address your tunnel serves"
          ask cf_url "The address your tunnel serves Collie at (e.g. https://collie.example.com)"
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
          ask cf_team "Your Zero Trust team domain (e.g. myteam.cloudflareaccess.com)"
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
          ask cf_aud "The Access application's Application Audience (AUD) tag"
        fi
        cf_aud="${cf_aud// /}"
        [[ $cf_aud =~ ^[A-Za-z0-9_-]+(,[A-Za-z0-9_-]+)*$ ]] && break
        say "'$cf_aud' is not an AUD tag."
        [[ $interactive == 1 ]] || exit 2
        cf_aud=""
      done
      [[ -s /etc/cloudflared/collie-tunnel.token ]] && have_token=1
      if [[ -n $token_file ]]; then
        token="$(tunnel_token "$(cat "$token_file")")" || die "--tunnel-token-file: no tunnel token (eyJ…) in $token_file"
      elif [[ $interactive == 1 ]]; then
        say "The tunnel's token: in Cloudflare One, Networks → Connectors → Cloudflare"
        say "Tunnels, your tunnel → the install command, the long part that starts with"
        say "eyJ (pasting the whole command works too). It isn't shown as you paste."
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
      if [[ $interactive == 1 && -z $preview_url ]]; then
        say "To open the agents' dev servers from a session, previews need host names of"
        say "their own, such as https://*.preview.example.com (docs/cloudflare.md#previews)."
        ask preview_url "Their names (Enter to leave previews off for now)"
      fi
      if [[ -n $preview_url && $preview_url != https://\*.* ]]; then
        die "--preview-url: behind Cloudflare Tunnel, give names of their own, e.g. https://*.preview.example.com"
      fi
      ;;
  esac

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
  [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || die "not a release tag: $tag"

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
  say "  - the agent container image (this takes a few minutes)"
  say "  - Collie as a service at $url"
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
    curl -fsSL "${retry[@]}" -o "$tmp/deploy/$f" "https://raw.githubusercontent.com/$repo/$tag/deploy/$f" ||
      die "couldn't download deploy/$f of $tag"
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
  local host_args=()
  [[ $mode == domain ]] && host_args+=(--public)
  [[ $mode == cloudflare ]] && host_args+=(--cloudflared)
  host_args+=(${allow[@]+"${allow[@]}"} ${memory[@]+"${memory[@]}"})
  # (setup-host.sh ends with the manual steps to install Collie; they follow
  # here, so they are left out, with blank lines. It reads the tunnel token
  # from stdin: empty keeps the current one.)
  printf '%s\n' "$token" | bash "$tmp/deploy/setup-host.sh" ${host_args[@]+"${host_args[@]}"} 2>&1 |
    sed -u -e '/^Done\. Next, as the/,$d' -e '/^$/d' ||
    die "preparing the server failed (see above). Fix that and run this again."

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
      say "     there are no passkeys: the link is how you sign in, so keep it to"
      say "     yourself." ;;
    *)
      say "  1. Open the link above on your phone or computer and create a passkey."
      say "     You become the admin." ;;
  esac
  say "  2. Under Account → Agent accounts, connect Claude Code or Codex."
  if [[ $mode == http ]]; then
    if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
      say "  ufw is on: let the link through with 'sudo ufw allow 7878:7882/tcp'."
    elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
      say "  firewalld is on: let the link through with"
      say "  'sudo firewall-cmd --add-port=7878-7882/tcp'."
    fi
  fi
  say "${dim}Admin → Updates keeps Collie up to date. To change how it's reached,"
  say "run this again. Setup in detail:"
  say "https://github.com/$repo/blob/main/docs/setup.md${off}"
}

# All on one line: bash has read it in full before main switches stdin to
# the terminal.
main "$@"; exit $?
