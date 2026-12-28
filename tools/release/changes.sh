#!/bin/bash
# Prints, in Markdown, what a release brings since the last one, for whoever
# approves it: the commits, the files that the jobs with the signing key run
# or that say what goes into the release, and the agent image's base.
#
#   GH_TOKEN=... tools/release/changes.sh v0.4.0
#
# Run in a full clone, at the release's commit. The Release workflow puts it
# into the run's summary.
set -euo pipefail
tag="$1"
pin=internal/sandbox/base.pin
paths=(.github tools mise.toml "$pin" internal/sandbox/image/base internal/update/release.pub desktop/src-tauri/tauri.conf.json)
url="https://github.com/$GITHUB_REPOSITORY"
sha="$(git rev-parse HEAD)"
base() { git show "$1:$pin" 2>/dev/null | sed -n 's/^[0-9a-f]\{12\} //p'; }

echo "## $tag"
echo
echo "Commit [\`${sha:0:12}\`]($url/commit/$sha). It must be the commit GitHub shows at the top of this page."
echo
last="$(gh api "repos/$GITHUB_REPOSITORY/releases/latest" --jq .tag_name)"
from="$(git rev-parse --verify -q "refs/tags/$last^{commit}")"
# (By commits: a tag's short name can also mean a branch.)
echo "**[All changes since $last]($url/compare/$from...$sha)** ($(git rev-list --count "$from..$sha") commits)"
echo
if git diff --quiet "$from" "$sha" -- "${paths[@]}"; then
  echo "None of the files that build, sign or publish the release changed."
else
  echo "Look above all at these files, which build, sign or publish the release:"
  echo
  echo '````'
  git diff --stat=72 "$from" "$sha" -- "${paths[@]}"
  echo '````'
fi
echo
old="$(base "$from" || true)" new="$(base "$sha" || true)"
if [ "$old" = "$new" ]; then
  echo "The agent image's base is the same: \`$new\`"
else
  echo "The agent image's base: \`${old:-not recorded in $last}\` → \`$new\`"
fi
