#!/bin/bash
# Builds the Windows app (desktop/, docs/desktop.md) into its installer,
# desktop/src-tauri/target/release/bundle/nsis/Collie_<version>_x64-setup.exe.
# Run it on Windows, in Git Bash, with Rust and Node.js installed.
#
#   tools/desktop-windows.sh [COLLIE [VERSION]]
#
# The app carries the Linux build of Collie (amd64), which it puts into WSL:
# COLLIE, of VERSION (by default the one in COLLIE.version, as CI writes it
# next to the binary), or else one built here with Go (the web UI must be
# built first: npm ci && npm run build in web/).
set -euo pipefail
collie="${1:-}"
version="${2:-}"
# (A path from where you are, before going to the checkout's top.)
[ -z "$collie" ] || collie="$(cd "$(dirname "$collie")" && pwd)/$(basename "$collie")"
cd "$(dirname "$0")/.."
bin=desktop/src-tauri/binaries/collie-linux
mkdir -p desktop/src-tauri/binaries
if [ -n "$collie" ]; then
  cp "$collie" "$bin"
  [ -n "$version" ] || version="$(cat "$collie.version")"
else
  GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(./tools/ldflags.sh)" -o "$bin" .
  version="$(./tools/version.sh)"
fi
printf '%s\n' "${version#v}" > "$bin.version"
# The app's version is the release's (0.7.47 also for 0.7.47-3-gabc1234);
# 0.0.0 for other builds.
app="${version#v}"
app="${app%%-*}"
case "$app" in [0-9]*.[0-9]*.[0-9]*) ;; *) app=0.0.0 ;; esac
# Only a build of a release itself updates itself (appupdate.rs).
COLLIE_APP_UPDATES=
[ "${version#v}" = "$app" ] && [ "$app" != 0.0.0 ] && COLLIE_APP_UPDATES=1
export COLLIE_APP_UPDATES
cd desktop
npm ci --no-audit --no-fund
# (--locked: the Rust crates in desktop/src-tauri/Cargo.lock, no others)
npx tauri build --bundles nsis --config "{\"version\": \"$app\"}" -- --locked
