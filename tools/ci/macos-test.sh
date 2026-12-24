#!/bin/bash
# The steps of the "Test on macOS" workflow, so that they can also be run
# elsewhere than in the workflow. They need a Mac with mise.
#
#   tools/ci/macos-test.sh          every step, in this order, up to the
#                                   first that fails
#   tools/ci/macos-test.sh build    one step
#   tools/ci/macos-test.sh steps    the steps' names
set -euo pipefail
cd "$(dirname "$0")/../.."
steps="build test"

step_build() {
  mise run build
}

# The tests' temporary folders go to /private/tmp: under a CI runner's usual
# one (/var/folders/…), the paths of the Unix sockets they make pass macOS's
# limit of 104 bytes, and /var is a link to /private/var, so git names the
# folders differently from the tests.
step_test() {
  export TMPDIR=/private/tmp
  mise exec -- go vet ./...
  mise exec -- go test ./...
}

case "${1:-}" in
  "") for step in $steps; do "tools/ci/$(basename "$0")" "$step"; done ;;
  steps) echo "$steps" ;;
  build | test) "step_$1" ;;
  *) echo "not a step: $1 ($steps)" >&2; exit 2 ;;
esac
