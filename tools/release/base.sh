#!/bin/bash
# Prints the base of the agent image that a release pins, as
# ghcr.io/<owner>/collie-agent-base@sha256:…: the one recorded in
# internal/sandbox/base.pin, never what a tag in the registry points to.
#
#   tools/release/base.sh [OWNER]     (default: tattsun)
#
# It fails unless the record is for today's base/Containerfile, and the
# image is there for both architectures.
set -euo pipefail
cd "$(dirname "$0")/../.."
file=internal/sandbox/image/base/Containerfile
pin=internal/sandbox/base.pin
repo="ghcr.io/$(tr '[:upper:]' '[:lower:]' <<<"${1:-tattsun}")/collie-agent-base"

[[ "$(grep -v '^#' "$pin")" =~ ^([0-9a-f]{12})\ (sha256:[0-9a-f]{64})$ ]] ||
  { echo "::error::$pin must hold one line: <hash> sha256:<digest>" >&2; exit 1; }
hash="${BASH_REMATCH[1]}" digest="${BASH_REMATCH[2]}"
got="$({ sha256sum "$file" 2>/dev/null || shasum -a 256 "$file"; } | cut -c1-12)" # (Macs have shasum)
[ "$got" = "$hash" ] ||
  { echo "::error::$pin is for another $file ($hash, now $got): build a new base first (docs/releasing.md, "A new base")" >&2; exit 1; }

image="$repo@$digest"
for try in 1 2 3 4 5; do
  # (GHCR sometimes doesn't answer.)
  manifest="$(docker buildx imagetools inspect "$image" --format '{{json .Manifest}}')" && break
  [ "$try" != 5 ] || { echo "::error::can't read $image" >&2; exit 1; }
  sleep $((try * 5))
done
[ "$(jq -r .digest <<<"$manifest")" = "$digest" ] || { echo "::error::$image has another digest" >&2; exit 1; }
platforms="$(jq -r '[.manifests[].platform | select(.os != "unknown") | "\(.os)/\(.architecture)"] | sort | join(" ")' <<<"$manifest")"
[ "$platforms" = "linux/amd64 linux/arm64" ] || { echo "::error::$image has platforms: $platforms" >&2; exit 1; }
echo "$image"
