#!/bin/bash
# Waits until jobs of this run of the Release workflow have succeeded:
#
#   GH_TOKEN=... tools/release/wait.sh [-m MINUTES] JOB...
#   GH_TOKEN=... tools/release/wait.sh build
#   GH_TOKEN=... tools/release/wait.sh 'mac-app|mac-app-2' publish
#
# Of jobs joined by "|", one is enough: later ones do the work of the
# earlier ones when those couldn't. It fails as soon as one of the JOBs can't
# succeed any more (it, or each of those joined, has ended in another way),
# or after MINUTES (90). For jobs that must start before the ones they wait
# for are done, which `needs` can't say. (The token must be allowed to read
# Actions.)
set -euo pipefail
minutes=90
if [ "${1:-}" = -m ]; then minutes="$2"; shift 2; fi
last=''
until [ "$SECONDS" -ge $((minutes * 60)) ]; do
  # This attempt's jobs: re-running failed jobs lists those that had
  # succeeded before as well. A job isn't listed before it can start. When
  # GitHub doesn't answer, the next round asks again.
  jobs="$(gh api "repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/attempts/$GITHUB_RUN_ATTEMPT/jobs?per_page=100" \
    --jq '.jobs[] | "\(.name)=\(.status)/\(.conclusion)"')" || jobs=
  now='' done=true
  for job in "$@"; do
    succeeded='' open='' states=''
    IFS='|' read -ra any <<<"$job"
    for j in "${any[@]}"; do
      state="$(grep -m1 "^$j=" <<<"$jobs" || echo "$j=not started")"
      states="$states $state"
      case "${state#*=}" in
        completed/success) succeeded=1 ;;
        completed/null) open=1 ;; # (its result isn't there yet)
        completed/*) ;;
        *) open=1 ;;
      esac
    done
    now="$now$states"
    [ -z "$succeeded" ] || continue
    done=false
    [ -n "$open" ] || { echo "::error::ended without success:$states"; exit 1; }
  done
  [ "$now" = "$last" ] || echo "$(date -u +%T)$now"
  last="$now"
  [ "$done" = false ] || exit 0
  sleep "${WAIT_INTERVAL:-10}" # (shorter in its test)
done
echo "::error::still waiting after $minutes minutes:$last"
exit 1
