#!/bin/bash
# Builds the Windows app (desktop/, docs/desktop.md) into its installer,
# desktop/src-tauri/target/release/bundle/nsis/Collie_<version>_x64-setup.exe.
# Run it on Windows, in Git Bash, with Rust and Node.js installed.
#
#   tools/desktop-windows.sh [--only STEP] [COLLIE [VERSION]]
#
# The app carries the Linux build of Collie (amd64), which it puts into WSL:
# COLLIE, of VERSION (by default the one in COLLIE.version, as CI writes it
# next to the binary), or else one built here with Go (the web UI must be
# built first: npm ci && npm run build in web/).
#
# --only builds in two steps, as the release does: `--only compile ""
# VERSION` compiles the app, before the Collie it is to carry is there, and
# `--only bundle COLLIE VERSION` makes the installer of that app and COLLIE.
set -euo pipefail
only=
[ "${1:-}" != --only ] || { only="${2:-}"; shift 2; }
collie="${1:-}"
version="${2:-}"
case "$only" in
  "") ;;
  compile) [ -n "$version" ] || { echo "--only compile needs the version" >&2; exit 1; } ;;
  bundle) [ -n "$collie" ] || { echo "--only bundle needs the Collie to carry" >&2; exit 1; } ;;
  *) echo "not a step: $only (compile, bundle)" >&2; exit 1 ;;
esac
# (A path from where you are, before going to the checkout's top.)
[ -z "$collie" ] || collie="$(cd "$(dirname "$collie")" && pwd)/$(basename "$collie")"
cd "$(dirname "$0")/.."
bin=desktop/src-tauri/binaries/collie-linux
mkdir -p desktop/src-tauri/binaries
if [ "$only" = compile ]; then
  # (Tauri doesn't compile without the file.)
  echo "no Collie yet" > "$bin"
elif [ -n "$collie" ]; then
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
if [ "$only" = bundle ]; then
  npx tauri bundle --bundles nsis --config "{\"version\": \"$app\"}"
  exit
fi
bundles=(--bundles nsis)
[ "$only" != compile ] || bundles=(--no-bundle)
npm ci --no-audit --no-fund
# (--locked: the Rust crates in desktop/src-tauri/Cargo.lock, no others)
npx tauri build "${bundles[@]}" --config "{\"version\": \"$app\"}" -- --locked
