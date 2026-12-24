#!/bin/bash
# Has a commit tested by whichever Mac starts first: one of GitHub's, which
# "Test on macOS" and "Desktop app" ask for as ever, or our own, where the
# private repository bettalab-me/collie-ci runs the same steps
# (macos-test.sh, macos-desktop.sh beside this script).
#
# For our-mac.yml, which says how that goes together. Its jobs run:
#
#   mac-mini.sh race test|desktop   looks at GitHub's job, and when that
#                                   hasn't started after 2 minutes, asks our
#                                   Mac too. When GitHub's is the first, it
#                                   takes ours back, and ends as that job
#                                   does. When ours is, it ends there, with
#                                   this for $GITHUB_OUTPUT: first=ours,
#                                   asked=<collie-ci's run>,
#                                   attempt=<of this run>, and
#                                   run=<the run of GitHub's job, to cancel>
#   mac-mini.sh wait test|desktop   waits for our Mac, with that `asked` and
#                                   `attempt` in ASKED and ASKED_IN. Then
#                                   passed=true or passed=false; it fails
#                                   when the commit wasn't tested
#   mac-mini.sh app                 fetches the app that was built there, to
#                                   Collie-macos.zip; app=true
#   mac-mini.sh result              prints the output of the tests, and
#                                   fails if they did
#   mac-mini.sh cancel              takes back what was asked for
#   mac-mini.sh rest desktop        waits for the other jobs of GitHub's
#                                   workflow, whose run is RUN, and fails if
#                                   one of them did
#
# `race` succeeds only when our Mac has begun, or GitHub's has passed the
# commit, or "Desktop app" has nothing to build for it. Without the secret,
# or when our Mac can't test the commit, it goes by GitHub's.
#
# With GH_TOKEN (the secret COLLIE_CI_DISPATCH: it can start, stop and read
# runs of collie-ci, and nothing else), HERE_TOKEN (the workflow's own, to
# read this repository's runs), COMMIT and PULL_REQUEST (its number; empty on
# main).
set -euo pipefail
ci=repos/bettalab-me/collie-ci/actions
here=repos/${GITHUB_REPOSITORY:-}/actions
state=${RUNNER_TEMP:-/tmp}/mac-mini
out=${GITHUB_OUTPUT:-/dev/stdout}
attempt=${GITHUB_RUN_ATTEMPT:-0}

every=60          # seconds between two looks: all of the repository's
                  # workflows share one limit an hour for asking GitHub
alone=120         # so long only GitHub's Mac is asked
longest=7200      # given up when neither has started by then,
hopeless=600      # or nobody has been asked any more for so long,
unreachable=900   # or GitHub hasn't answered for so long

now() { date +%s; }
say() { echo "$(date -u +%T) $*"; }
fail() { # <title> <text>
  echo "::error title=$1::$2"
  exit 1
}

# ---- our Mac

# Asks for the job. Sets `run`; fails when it can't be asked.
request() { # <job>
  local said keep=false
  run=''
  if [ -z "${GH_TOKEN:-}" ]; then
    echo "::warning title=Only GitHub's Mac::there is no secret COLLIE_CI_DISPATCH here"
    return 1
  fi
  [ "$1" = test ] || keep=true
  if ! said=$(gh api -X POST "$ci/workflows/macos.yml/dispatches" -f ref=main -F return_run_details=true \
    -f "inputs[job]=$1" -f "inputs[commit]=$COMMIT" -f "inputs[pull-request]=${PULL_REQUEST:-}" \
    -f "inputs[asked-by]=${GITHUB_RUN_ID:-0}-$attempt" -f "inputs[keep-app]=$keep" --jq .workflow_run_id 2>&1) ||
    [[ ! $said =~ ^[0-9]+$ ]]; then
    echo "::warning title=Only GitHub's Mac::our own could not be asked: $(tr '\n' ' ' <<< "$said")"
    return 1
  fi
  run=$said
  mkdir -p "$state"
  echo "$run" > "$state/run"
  say "our Mac is asked too: https://github.com/bettalab-me/collie-ci/actions/runs/$run (private)"
}

# How `run` stands: "<state> <its job's number>". The names of its steps say
# so, which nothing that runs in them can imitate.
#   waiting          (or it gets ready)
#   testing          the commit's own steps have begun
#   passed, failed
#   over             it ended, and doesn't say how the commit did
ours() {
  gh api "$ci/runs/$run/jobs" | jq -r '
    def did($step): any(.steps[]?; .name == $step and .conclusion == "success");
    .jobs[0] // {} | "\(
      if did("Result: passed") then "passed" elif did("Result: failed") then "failed"
      elif .status == "completed" then "over"
      elif any(.steps[]?; .name == "Collie" and (.status == "in_progress" or .status == "completed")) then "testing"
      else "waiting" end) \(.id // 0)"'
}

cancel_run() { gh api -X POST "$ci/runs/$1/cancel" > /dev/null 2>&1 || true; }

# Lets `run` go, trying for a minute. (collie-ci looks at GitHub's job too,
# before it tests anything.)
take_back() {
  local try
  [ -n "$run" ] || return 0
  for try in 1 2 3 4 5 6; do
    cancel_run "$run"
    sleep 10
    if [ "$(gh api "$ci/runs/$run" --jq .status 2> /dev/null)" = completed ]; then
      say "our Mac is let go"
      break
    fi
    [ "$try" != 6 ] || echo "::warning::our Mac could not be let go"
  done
  run=''
  : > "$state/run"
}

# ---- GitHub's

# Sets the `file` of a workflow, and the `name` of its job for the Mac.
which() { # <job>
  case $1 in
    test) file=test-macos.yml name="Go tests on macOS" ;;
    desktop) file=desktop.yml name="Build the Mac app" ;;
  esac
}

# How its job stands. Sets `there`, and `theirs`, the run the job is in:
#   none             there is no such run
#   waiting
#   started
#   passed, failed
#   untested         it was cancelled, or GitHub found no Mac for it
look() { # <job>
  local file name
  which "$1"
  if [ -z "$theirs" ]; then
    theirs=$(GH_TOKEN=$HERE_TOKEN gh api "$here/workflows/$file/runs?event=$GITHUB_EVENT_NAME&head_sha=$COMMIT&per_page=20" |
      jq -r --arg repo "$GITHUB_REPOSITORY" \
        '[.workflow_runs[] | select(.head_repository.full_name == $repo).id] | max // empty') || { theirs=''; return 1; }
    [ -n "$theirs" ] || { there=none; return 0; }
  fi
  there=$(GH_TOKEN=$HERE_TOKEN gh api "$here/runs/$theirs/jobs?per_page=100" | jq -r --arg name "$name" '
    [.jobs[] | select(.name == $name)][0] // {} |
    if .status == "completed" then
      if .conclusion == "success" then "passed"
      elif .conclusion == "failure" or .conclusion == "timed_out" then "failed"
      else "untested" end
    elif .status == "in_progress" then "started" else "waiting" end')
}

race() { # <job>
  local started answered hoped t last='' asked='' our workflow url
  case $1 in test) workflow="Test on macOS" ;; desktop) workflow="Desktop app" ;; esac
  run='' theirs='' there=''
  started=$(now) answered=$started hoped=$started
  while :; do
    t=$(now)
    if look "$1"; then answered=$t; else there=unknown; fi
    [ "$there" = "$last" ] || say "GitHub's Mac: $there"
    last=$there
    url="https://github.com/$GITHUB_REPOSITORY/actions/runs/$theirs"
    case $there in
      passed)
        take_back
        echo "It passed on GitHub's Mac: $url"
        return ;;
      failed)
        take_back
        fail "Failed on GitHub's Mac" "See $url. Once it passes there, this job runs again by itself." ;;
      started)
        take_back
        asked='' hoped=$t ;;
      unknown)
        [ $((t - answered)) -lt "$unreachable" ] ||
          { take_back; fail "Not known" "GitHub doesn't say how it goes on its Mac. Once it passes there, this job runs again by itself."; } ;;
      none | waiting | untested)
        if [ "$there $1" = "none desktop" ] && [ $((t - started)) -ge "$alone" ]; then
          echo "$workflow has nothing to build for this commit"
          return
        fi
        if [ -n "$run" ]; then
          our=$(ours) || our=unknown
          case $our in
            testing* | passed* | failed*)
              say "our Mac is the first"
              printf 'first=ours\nasked=%s\nattempt=%s\nrun=%s\n' "$run" "$attempt" "$theirs" >> "$out"
              return ;;
            over*)
              echo "::warning title=Only GitHub's Mac::our own could not test the commit"
              run='' ;;
          esac
        elif [ -z "$asked" ] && { [ $((t - started)) -ge "$alone" ] || [ "$there" = untested ]; }; then
          asked=yes
          request "$1" || true
        fi
        # (GitHub's job may be run again, which takes a moment.)
        if [ -n "$run" ] || [ "$there" = waiting ]; then hoped=$t; fi
        [ $((t - hoped)) -lt "$hopeless" ] ||
          fail "Not tested" "No Mac has tested the commit, and none is asked to. Run $workflow again."
        [ $((t - started)) -lt "$longest" ] ||
          { take_back; fail "Not tested" "No Mac has started in $((longest / 3600)) hours. Once it passes on GitHub's, this job runs again by itself."; } ;;
    esac
    sleep "$every"
  done
}

# (The run isn't over before all of its jobs are, also those that others need
# to be done.)
rest() { # <job>
  local file name t started answer url
  which "$1"
  url="https://github.com/$GITHUB_REPOSITORY/actions/runs/${RUN:-}"
  [ -n "${RUN:-}" ] || { echo "There is no such run"; return; }
  started=$(now)
  while ! answer=$(GH_TOKEN=$HERE_TOKEN gh api "$here/runs/$RUN" --jq .status) || [ "$answer" != completed ]; do
    t=$(now)
    [ $((t - started)) -lt 2700 ] || fail "Not known" "The other jobs aren't done: $url"
    sleep "$every"
  done
  answer=$(GH_TOKEN=$HERE_TOKEN gh api "$here/runs/$RUN/jobs?per_page=100" | jq -r --arg name "$name" '
    [.jobs[] | select(.name != $name and .conclusion != "success" and .conclusion != "skipped")] | length')
  [ "$answer" = 0 ] || fail "Another job failed" "Jobs that failed or were cancelled: $answer. See $url"
  echo "Its other jobs have passed: $url"
}

# ---- our Mac is the first

wait_for() { # <job>
  local started seen t answer state_now job last='' untested="It isn't known whether the commit passes: GitHub's Mac is asked again."
  run=${ASKED:-}
  mkdir -p "$state"
  # (Only this job runs again: the one asked for then is long done.)
  if [ "${ASKED_IN:-}" != "$attempt" ]; then
    request "$1" || fail "Not tested" "$untested"
  fi
  [[ $run =~ ^[0-9]+$ ]] || fail "Not tested" "$untested"
  echo "$run" > "$state/run"
  echo "https://github.com/bettalab-me/collie-ci/actions/runs/$run (private)"
  started=$(now) seen=$started
  while :; do
    t=$(now)
    if answer=$(ours); then
      seen=$t
      read -r state_now job <<< "$answer"
      [ "$state_now" = "$last" ] || say "our Mac: $state_now"
      last=$state_now
      case $state_now in passed | failed) break ;; over) fail "Our own Mac could not test the commit" "$untested" ;; esac
    fi
    if [ $((t - seen)) -ge 600 ] || [ $((t - started)) -ge 2700 ]; then
      cancel_run "$run"
      fail "Our own Mac doesn't answer" "$untested"
    fi
    sleep 15
  done
  # (Without the flag, gh refuses a log with colors in it. What `report` takes
  # from it has none.)
  gh api --allow-escape-sequences "$ci/jobs/$job/logs" > "$state/raw" || : > "$state/raw"
  report < "$state/raw" > "$state/log"
  [ -s "$state/log" ] || echo "(its output could not be read)" > "$state/log"
  echo "$state_now" > "$state/verdict"
  echo "passed=$([ "$state_now" = passed ] && echo true || echo false)" >> "$out"
}

# What collie-ci's log has for this one: the lines after `| ` between the
# last two marks. Its other lines stay there. No more than 300 KB.
report() {
  awk '
    { sub(/\r$/, ""); sub(/^[^ ]*[0-9]Z /, "") }
    $0 == "collie-ci: log begins" { on = 1; n = size = 0; next }
    $0 == "collie-ci: log ends" { on = 0; next }
    on && /^\|( |$)/ && size < 300000 { line[++n] = substr($0, 3); size += length($0) }
    !on && /^collie-ci: result=failed step=[a-z0-9-]+$/ { failed = substr($0, 31) }
    END { for (i = 1; i <= n; i++) print line[i]; if (failed != "") print "== failed: " failed }'
}

result() {
  local token
  token=$(od -An -N 16 -tx1 /dev/urandom | tr -d ' \n')
  # (In between, GitHub takes nothing in the output for a command to itself.)
  echo "::stop-commands::$token"
  cat "$state/log"
  echo "::$token::"
  [ "$(cat "$state/verdict")" = passed ] || { echo "::error::Failed on our own Mac: its output is above"; exit 1; }
}

app() {
  local run id want
  run=$(cat "$state/run")
  want=$(sed -nE 's/^[^ ]*Z collie-ci: app-sha256=([0-9a-f]{64})\r?$/\1/p' "$state/raw" | tail -n 1)
  id=$(gh api "$ci/runs/$run/artifacts" |
    jq -r '[.artifacts[] | select(.name == "Collie-macos" and .size_in_bytes < 300000000)][0].id // empty')
  [ -n "$want" ] && [ -n "$id" ] || { echo "::warning::our Mac's Collie.app isn't there to try"; exit 0; }
  gh api --allow-escape-sequences "$ci/artifacts/$id/zip" > "$state/app.zip"
  # (It isn't kept over there.)
  gh api -X DELETE "$ci/artifacts/$id" > /dev/null || true
  unzip -p "$state/app.zip" Collie-macos.zip > "$state/Collie-macos.zip"
  [ "$(shasum -a 256 < "$state/Collie-macos.zip" | cut -c 1-64)" = "$want" ] ||
    { echo "::warning::our Mac's Collie.app isn't the one it built"; exit 1; }
  mv "$state/Collie-macos.zip" .
  echo "app=true" >> "$out"
}

cancel() {
  local run=''
  [ ! -s "$state/run" ] || run=$(cat "$state/run")
  [ -n "$run" ] || run=${ASKED:-}
  [ -z "${GH_TOKEN:-}" ] || [ -z "$run" ] || cancel_run "$run"
}

case "${1:-} ${2:-}" in
  "race test" | "race desktop") race "$2" ;;
  "wait test" | "wait desktop") wait_for "$2" ;;
  "rest desktop") rest "$2" ;;
  "app " | "cancel " | "result ") "$1" ;;
  *) echo "usage: see $0" >&2; exit 2 ;;
esac
