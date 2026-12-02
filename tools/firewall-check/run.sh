#!/usr/bin/env bash
# Loads deploy/setup-host.sh's firewall into a real kernel and checks what
# it does: in a throwaway container (a network namespace of its own) with
# nftables, as the uid the rules filter. Also checks that a ruleset that
# doesn't load leaves the one in force, and what Collie's firewall check
# says under this ruleset, under the previous setup-host.sh's, and with
# none. Needs Podman and the internet (the container installs nftables).
#
#   tools/firewall-check/run.sh [OLD_REF]
#
# OLD_REF: the git ref whose deploy/setup-host.sh is "the previous one"
# (default: HEAD~1).
set -euo pipefail
cd "$(dirname "$0")/../.."
work="$(mktemp -d "${TMPDIR:-/tmp}/collie-firewall-check.XXXXXX")"
trap 'rm -rf "$work"' EXIT
CGO_ENABLED=0 go build -o "$work/collie" .
CGO_ENABLED=0 go test -c -o "$work/sandbox.test" ./internal/sandbox
cp deploy/setup-host.sh tools/firewall-check/inner.sh "$work/"
git show "${1:-HEAD~1}:deploy/setup-host.sh" > "$work/old-setup-host.sh"
chmod -R a+rX "$work"
podman run --rm --cap-add NET_ADMIN -v "$work:/t:ro" docker.io/library/alpine:3 \
  sh -c 'apk add --no-cache -q nftables bash iproute2 socat >/dev/null && exec bash /t/inner.sh'
