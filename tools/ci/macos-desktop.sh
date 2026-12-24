#!/bin/bash
# The steps that build the Mac app in the "Desktop app" workflow, so that
# they can also be run elsewhere than in the workflow. They need a Mac with
# mise and rustup; desktop/rust-toolchain.toml says which Rust.
#
#   tools/ci/macos-desktop.sh          every step, in this order, up to the
#                                      first that fails
#   tools/ci/macos-desktop.sh build    one step
#   tools/ci/macos-desktop.sh steps    the steps' names
#
# `pack` leaves the app, signed ad hoc, in Collie-macos.zip.
set -euo pipefail
cd "$(dirname "$0")/../.."
steps="build test pack"
app=desktop/src-tauri/target/universal-apple-darwin/release/bundle/macos/Collie.app

step_build() {
  mise run desktop --target universal-apple-darwin --unsigned
  local exe
  exe="$(plutil -extract CFBundleExecutable raw "$app/Contents/Info.plist")"
  lipo "$app/Contents/MacOS/$exe" -verify_arch arm64 x86_64
  lipo "$app/Contents/MacOS/collie-server" -verify_arch arm64 x86_64
  # The release signs Collie in the app only after checking it is the
  # release's own, as it was handed to the build.
  cmp desktop/src-tauri/binaries/collie-server-universal-apple-darwin "$app/Contents/MacOS/collie-server"
}

step_test() {
  cd desktop/src-tauri
  cargo test --locked
}

step_pack() {
  codesign --force --sign - "$app/Contents/MacOS/collie-server"
  codesign --force --sign - "$app"
  codesign --verify --strict --deep "$app"
  rm -f Collie-macos.zip
  ditto -c -k --keepParent "$app" Collie-macos.zip
}

case "${1:-}" in
  "") for step in $steps; do "tools/ci/$(basename "$0")" "$step"; done ;;
  steps) echo "$steps" ;;
  build | test | pack) "step_$1" ;;
  *) echo "not a step: $1 ($steps)" >&2; exit 2 ;;
esac
