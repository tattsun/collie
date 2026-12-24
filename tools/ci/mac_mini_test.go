// Package ci holds the scripts of the macOS checks, which also run outside
// the workflows, and the tests of those that decide where the checks run.
package ci

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// github is what happens over there, on GitHub's Mac and on ours.
type github struct {
	Theirs  []at // how GitHub's job stands, and from when; before that: none
	Ours    []at // how ours does, from when it is asked for
	Refuses bool // to ask our Mac
	Deaf    bool // our Mac can't be let go
	// From when to when nothing answers about GitHub's job, or about ours.
	Down, OursDown [2]int
	Log            string // our job's
	NoLog          bool
	App            []byte // what is in the artifact's Collie-macos.zip; nil: none
}

type at struct {
	From  int
	State string
}

const (
	start = 1_800_000_000 // when each test begins
	never = 1 << 30
)

// The states, as GitHub's API has them.
var (
	theirs = map[string]string{ // status/conclusion
		"queued": "queued/", "waits for its group": "pending/", "started": "in_progress/",
		"passed": "completed/success", "failed": "completed/failure", "timed out": "completed/timed_out",
		"cancelled": "completed/cancelled", "stale": "completed/stale",
	}
	ours = map[string][]string{ // status, then the steps that aren't waiting
		"queued":          {"queued"},
		"gets ready":      {"in_progress", "This repository/completed/success"},
		"testing":         {"in_progress", "This repository/completed/success", "Collie/in_progress/"},
		"passed":          {"completed", "Collie/completed/success", "Result: passed/completed/success", "Result: failed/completed/skipped"},
		"failed":          {"completed", "Collie/completed/success", "Result: passed/completed/skipped", "Result: failed/completed/success"},
		"not ready":       {"completed", "This repository/completed/failure", "Collie/completed/skipped"},
		"ran out of time": {"completed", "Collie/completed/cancelled", "Result: passed/completed/skipped", "Result: failed/completed/skipped"},
		"cancelled":       {"completed"},
	}
)

// The PATH's gh, date and sleep: a GitHub whose clock runs as fast as the
// script sleeps, or FASTER times as fast, for fewer rounds.
const (
	fakeSleep = `#!/bin/bash
echo $(($(< "$FAKE/clock") + FASTER * $1)) > "$FAKE/clock"
`
	fakeDate = `#!/bin/bash
if [ "$1" = +%s ]; then cat "$FAKE/clock"; else echo "at $(($(< "$FAKE/clock") - START))"; fi
`
	fakeGH = `#!/bin/bash
cd "$FAKE" || exit
at=$(($(< clock) - START))
echo "$at $*" >> calls
fail() { echo "gh: $*" >&2; exit 1; }
stands() { # <file with "<from> <state>" lines> <when>
  local state=none from what
  while read -r from what; do [ "$from" -gt "$2" ] || state=$what; done < "$1"
  echo "$state"
}
here=repos/tattsun/collie/actions
ci=repos/bettalab-me/collie-ci/actions
# Each token only opens its own.
case "$*" in
  *"$here"*)
    [ "$GH_TOKEN" = here ] || fail "not this token"
    [ "$at" -lt "$DOWN" ] || [ "$at" -ge "$UP" ] || fail "error connecting to api.github.com"
    state=$(stands theirs "$at") ;;
  *) [ "$GH_TOKEN" = secret ] || fail "no token" ;;
esac
case "$*" in
  "api $here/workflows/$FILE/runs?event=pull_request&head_sha=$COMMIT&per_page=20")
    if [ "$state" = none ]; then cat other-runs.json; else cat runs.json; fi
    exit ;;
  "api $here/runs/41/jobs?per_page=100") cat "theirs-$state.json"; exit ;;
  "api $here/runs/41 --jq .status") [ "$state" = none ] && echo in_progress || echo completed; exit ;;
  "api -X POST $ci/workflows/macos.yml/dispatches "*)
    [ "$REFUSES" = false ] || fail "Bad credentials (HTTP 401)"
    n=$(($(cat asked 2> /dev/null | wc -l) + 77))
    echo "$at" >> asked
    case "$*" in *" -F return_run_details=true "*" --jq .workflow_run_id") echo "$n" ;; esac
    exit ;;
esac
[ "$at" -lt "$OURS_DOWN" ] || [ "$at" -ge "$OURS_UP" ] || fail "error connecting to api.github.com"
[[ "$*" =~ /runs/(7[0-9])(/| |$) ]] || run=
run=${BASH_REMATCH[1]:-77}
since=$(sed -n "$((run - 76))p" asked 2> /dev/null)
state=$(stands ours $((at - ${since:-0})))
[ "$state" != none ] || state=queued
[ ! -e "cancelled-$run" ] || state=cancelled
case "$*" in
  "api -X POST $ci/runs/7"[0-9]"/cancel") [ "$DEAF" = true ] || touch "cancelled-$run" ;;
  "api -X DELETE $ci/artifacts/5") ;;
  "api $ci/runs/7"[0-9]" --jq .status") jq -r .jobs[0].status "ours-$state.json" ;;
  "api $ci/runs/7"[0-9]"/jobs") cat "ours-$state.json" ;;
  "api $ci/jobs/88/logs"|"api $ci/artifacts/5/zip")
    fail "the response contains terminal escape sequences; pass --allow-escape-sequences to output it anyway" ;;
  "api --allow-escape-sequences $ci/jobs/88/logs") cat job.log 2> /dev/null || fail "not found (HTTP 404)" ;;
  "api $ci/runs/7"[0-9]"/artifacts") cat artifacts.json ;;
  "api --allow-escape-sequences $ci/artifacts/5/zip") cat app.zip ;;
  *) fail "not expected: $*" ;;
esac
`
)

// answers are the files the stand-in for gh answers with.
func (g github) answers(job string) map[string]any {
	type m = map[string]any
	run := func(id int, repo string) m { return m{"id": id, "head_repository": m{"full_name": repo}} }
	artifacts := []m{{"id": 4, "name": "other", "size_in_bytes": 1}}
	if g.App != nil {
		artifacts = append(artifacts, m{"id": 5, "name": "Collie-macos", "size_in_bytes": 1000})
	}
	files := map[string]any{
		"other-runs.json": m{"workflow_runs": []m{run(99, "someone/collie")}},
		"runs.json":       m{"workflow_runs": []m{run(99, "someone/collie"), run(41, "tattsun/collie"), run(40, "tattsun/collie")}},
		"artifacts.json":  m{"artifacts": artifacts},
	}
	name := map[string]string{"test": "Go tests on macOS", "desktop": "Build the Mac app"}[job]
	for state, is := range theirs {
		status, conclusion, _ := strings.Cut(is, "/")
		files["theirs-"+state+".json"] = m{"jobs": []m{
			{"name": "Build the Windows app", "status": "completed", "conclusion": "success"},
			{"name": name, "status": status, "conclusion": conclusion},
			{"name": name + " too", "status": "completed", "conclusion": "failure"}}}
	}
	for state, is := range ours {
		var steps []m
		for _, s := range is[1:] {
			f := strings.Split(s, "/")
			steps = append(steps, m{"name": f[0], "status": f[1], "conclusion": f[2]})
		}
		if is[0] == "in_progress" {
			steps = append(steps, m{"name": "Collie", "status": "pending"})
		}
		files["ours-"+state+".json"] = m{"jobs": []m{{"id": 88, "status": is[0], "steps": steps}}}
	}
	return files
}

func timeline(states []at) []byte {
	var b strings.Builder
	for _, s := range states {
		fmt.Fprintf(&b, "%d %s\n", s.From, s.State)
	}
	return []byte(b.String())
}

func clock(dir string) int {
	b, _ := os.ReadFile(filepath.Join(dir, "clock"))
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

func setClock(dir string, t int) {
	os.WriteFile(filepath.Join(dir, "clock"), []byte(strconv.Itoa(t)+"\n"), 0o600)
}

type miniRun struct {
	t   *testing.T
	dir string
	env []string
}

func newMini(t *testing.T, job string, g github) *miniRun {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("our-mac.yml runs the script on Linux only, and this starts thousands of processes")
	}
	for _, tool := range []string{"jq", "unzip", "shasum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("needs " + tool)
		}
	}
	dir := t.TempDir()
	for name, v := range g.answers(job) {
		b, _ := json.Marshal(v)
		os.WriteFile(filepath.Join(dir, name), b, 0o600)
	}
	os.WriteFile(filepath.Join(dir, "theirs"), timeline(g.Theirs), 0o600)
	os.WriteFile(filepath.Join(dir, "ours"), timeline(g.Ours), 0o600)
	if !g.NoLog {
		os.WriteFile(filepath.Join(dir, "job.log"), []byte(g.Log), 0o600)
	}
	if g.App != nil {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for name, body := range map[string][]byte{"Collie-macos.zip": g.App, "../other": []byte("x")} {
			w, _ := z.Create(name)
			w.Write(body)
		}
		z.Close()
		os.WriteFile(filepath.Join(dir, "app.zip"), b.Bytes(), 0o600)
	}
	setClock(dir, start)
	bin := filepath.Join(dir, "bin")
	os.Mkdir(bin, 0o700)
	for name, script := range map[string]string{"gh": fakeGH, "date": fakeDate, "sleep": fakeSleep} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return &miniRun{t, dir, []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + dir, "RUNNER_TEMP=" + dir,
		"FAKE=" + dir, "FASTER=1", fmt.Sprintf("START=%d", start), fmt.Sprintf("REFUSES=%v", g.Refuses), fmt.Sprintf("DEAF=%v", g.Deaf),
		fmt.Sprintf("DOWN=%d", g.Down[0]), fmt.Sprintf("UP=%d", g.Down[1]), fmt.Sprintf("OURS_DOWN=%d", g.OursDown[0]), fmt.Sprintf("OURS_UP=%d", g.OursDown[1]),
		"FILE=" + map[string]string{"test": "test-macos.yml", "desktop": "desktop.yml"}[job],
		"GITHUB_OUTPUT=" + filepath.Join(dir, "output"), "GITHUB_RUN_ID=4242", "GITHUB_RUN_ATTEMPT=2",
		"GITHUB_REPOSITORY=tattsun/collie", "GITHUB_EVENT_NAME=pull_request",
		"GH_TOKEN=secret", "HERE_TOKEN=here", "COMMIT=" + strings.Repeat("a", 40), "PULL_REQUEST=12",
	}}
}

// with is the environment of the job after `race`, which gets its output.
func (r *miniRun) with(env ...string) { r.env = append(r.env, env...) }

func (r *miniRun) output(name string) string {
	value := ""
	for line := range strings.Lines(r.read("output")) {
		if v, ok := strings.CutPrefix(line, name+"="); ok {
			value = strings.TrimSpace(v)
		}
	}
	return value
}

// run runs one step, and returns its output and whether it succeeded.
func (r *miniRun) run(args ...string) (string, bool) {
	r.t.Helper()
	script, _ := filepath.Abs("mac-mini.sh")
	if _, err := os.ReadFile(script); err != nil { // (so that go test sees when it changes)
		r.t.Fatal(err)
	}
	cmd := exec.Command("/bin/bash", append([]string{script}, args...)...)
	cmd.Env, cmd.Dir = r.env, r.dir
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

func (r *miniRun) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(r.dir, name))
	return string(b)
}

// calls are those that change something, with their times.
func (r *miniRun) calls() []string {
	var out []string
	for line := range strings.Lines(r.read("calls")) {
		if strings.Contains(line, " -X ") {
			out = append(out, strings.TrimSpace(strings.ReplaceAll(line, "repos/bettalab-me/collie-ci/actions/", "")))
		}
	}
	return out
}

func ciLog(lines ...string) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("2026-12-23T19:21:07.1551770Z " + l + "\n")
	}
	return b.String()
}

// Which Mac tests the commit: whichever starts first. GitHub's is asked
// before (by its own workflow), ours after 2 minutes.
func TestWhicheverMacStartsFirst(t *testing.T) {
	const (
		oursFirst = "first=ours\nasked=77\nattempt=2\nrun=41\n"
		ask       = "api -X POST workflows/macos.yml/dispatches"
		letGo     = "api -X POST runs/77/cancel"
	)
	queued, quick := []at{{0, "queued"}}, []at{{0, "queued"}, {20, "gets ready"}, {50, "testing"}, {240, "passed"}}
	tests := []struct {
		name   string
		job    string
		g      github
		ok     bool
		output string // $GITHUB_OUTPUT
		ends   int    // seconds until it knows, at least; at most 75 more
		calls  string // what it asks our Mac, and from when
		says   string
	}{
		{"GitHub's starts at once", "test", github{Theirs: []at{{0, "queued"}, {20, "started"}, {200, "passed"}}, Ours: quick},
			true, "", 200, "", "It passed on GitHub's Mac: https://github.com/tattsun/collie/actions/runs/41"},
		{"and the commit fails there", "test", github{Theirs: []at{{0, "queued"}, {20, "started"}, {200, "failed"}}, Ours: quick},
			false, "", 200, "", "::error title=Failed on GitHub's Mac::See https://github.com/tattsun/collie/actions/runs/41."},
		{"GitHub's starts within 2 minutes", "test", github{Theirs: []at{{0, "queued"}, {115, "started"}, {300, "passed"}}, Ours: quick},
			true, "", 300, "", ""},
		{"GitHub's has passed it before", "test", github{Theirs: []at{{-900, "passed"}}, Ours: quick}, true, "", 0, "", ""},
		{"its run isn't there yet", "test", github{Theirs: []at{{30, "queued"}, {50, "started"}, {200, "passed"}}, Ours: quick},
			true, "", 200, "", ""},

		{"ours starts first", "test", github{Theirs: []at{{0, "queued"}, {900, "started"}, {1100, "passed"}}, Ours: quick},
			true, oursFirst, 170, "120 " + ask, "our Mac is the first"},
		{"for the desktop app", "desktop", github{Theirs: []at{{0, "waits for its group"}}, Ours: quick},
			true, oursFirst, 170, "120 " + ask, ""},
		{"ours is done before anyone looks", "test", github{Theirs: queued, Ours: []at{{0, "queued"}, {5, "testing"}, {55, "failed"}}},
			true, oursFirst, 170, "120 " + ask, ""},
		{"ours starts first, late", "test", github{Theirs: []at{{0, "queued"}, {900, "cancelled"}, {930, "queued"}}, Ours: []at{{0, "queued"}, {2000, "testing"}}},
			true, oursFirst, 2120, "120 " + ask, ""},
		{"GitHub finds no Mac", "test", github{Theirs: []at{{0, "queued"}, {60, "cancelled"}, {2000, "queued"}}, Ours: quick},
			true, oursFirst, 110, "60 " + ask, ""},
		{"there is no run on GitHub's", "test", github{Ours: quick}, true, strings.Replace(oursFirst, "41", "", 1), 170, "120 " + ask, ""},

		{"GitHub's starts while ours is asked", "test", github{Theirs: []at{{0, "queued"}, {400, "started"}, {600, "passed"}}, Ours: queued},
			true, "", 600, "120 " + ask + "; 420 " + letGo, "our Mac is let go"},
		{"or gets ready", "test", github{Theirs: []at{{0, "queued"}, {400, "started"}, {600, "failed"}}, Ours: []at{{0, "queued"}, {250, "gets ready"}, {301, "testing"}}},
			false, "", 600, "120 " + ask + "; 420 " + letGo, ""},
		{"both at the same moment", "test", github{Theirs: []at{{0, "queued"}, {170, "started"}, {400, "passed"}}, Ours: quick},
			true, "", 400, "120 " + ask + "; 180 " + letGo, ""},
		{"ours can't be let go", "test", github{Theirs: []at{{0, "queued"}, {170, "started"}, {400, "passed"}}, Ours: queued, Deaf: true},
			true, "", 400, "120 " + ask + strings.Repeat("; 180 "+letGo, 1), "::warning::our Mac could not be let go"},
		{"GitHub's starts, and is cancelled", "test", github{Theirs: []at{{0, "queued"}, {170, "started"}, {300, "cancelled"}}, Ours: []at{{0, "queued"}, {90, "testing"}}},
			true, strings.Replace(oursFirst, "77", "78", 1), 390, "120 " + ask + "; 180 " + letGo + "; 310 " + ask, ""},

		{"ours can't be asked", "test", github{Theirs: []at{{0, "queued"}, {900, "started"}, {1100, "passed"}}, Refuses: true},
			true, "", 1100, "120 " + ask, "our own could not be asked: gh: Bad credentials"},
		{"nor fails the commit then", "test", github{Theirs: []at{{0, "queued"}, {900, "started"}, {1100, "failed"}}, Refuses: true},
			false, "", 1100, "120 " + ask, ""},
		{"ours could not get ready", "test", github{Theirs: []at{{0, "queued"}, {900, "started"}, {1100, "passed"}}, Ours: []at{{0, "queued"}, {90, "not ready"}}},
			true, "", 1100, "120 " + ask, "our own could not test the commit"},
		{"nobody is left to test it", "test", github{Theirs: []at{{0, "queued"}, {900, "cancelled"}}, Ours: []at{{90, "not ready"}}},
			false, "", 1440, "120 " + ask, "::error title=Not tested::No Mac has tested the commit, and none is asked to. Run Test on macOS again."},
		{"GitHub looks for one again", "test", github{Theirs: []at{{0, "queued"}, {900, "cancelled"}, {960, "queued"}, {1500, "started"}, {1700, "passed"}}, Refuses: true},
			true, "", 1700, "120 " + ask, ""},
		{"neither starts", "test", github{Theirs: queued, Ours: queued},
			false, "", 7200, "360 " + ask + "; 7200 " + letGo, "No Mac has started in 2 hours"},

		{"nothing to build", "desktop", github{Ours: quick}, true, "", 120, "", "Desktop app has nothing to build for this commit"},
		{"the desktop app fails", "desktop", github{Theirs: []at{{0, "started"}, {200, "timed out"}}, Ours: quick}, false, "", 200, "", ""},

		{"GitHub is away for a while", "test", github{Theirs: []at{{0, "queued"}, {20, "started"}, {1000, "passed"}}, Down: [2]int{30, 850}},
			true, "", 1000, "", "GitHub's Mac: unknown"},
		{"GitHub is away for long", "test", github{Theirs: []at{{0, "queued"}, {900, "passed"}}, Ours: queued, Down: [2]int{130, never}},
			false, "", 1020, "120 " + ask + "; 1020 " + letGo, "::error title=Not known::"},
		{"from the start", "desktop", github{Down: [2]int{-1, never}}, false, "", 900, "", "::error title=Not known::"},
		{"nothing is known about ours", "test", github{Theirs: []at{{0, "queued"}, {900, "started"}, {1100, "passed"}}, Ours: quick, OursDown: [2]int{121, 1000}},
			true, "", 1100, "120 " + ask + "; 900 " + letGo, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newMini(t, tt.job, tt.g)
			slack := 75
			if tt.ends > 3600 { // (fewer rounds)
				r.with("FASTER=6")
				slack *= 6
			}
			out, ok := r.run("race", tt.job)
			if ok != tt.ok {
				t.Errorf("succeeds: %v, want %v\n%s", ok, tt.ok, out)
			}
			if got := r.read("output"); got != tt.output {
				t.Errorf("output %q, want %q\n%s", got, tt.output, out)
			}
			if ends := clock(r.dir) - start; ends < tt.ends || ends > tt.ends+slack {
				t.Errorf("ends after %d seconds, want about %d\n%s", ends, tt.ends, out)
			}
			if !strings.Contains(out, tt.says) {
				t.Errorf("doesn't say %q:\n%s", tt.says, out)
			}
			// (Letting go is tried again: only the first try counts here.)
			var calls []string
			for _, c := range r.calls() {
				when, what, _ := strings.Cut(c, " ")
				if what, inputs, ok := strings.Cut(what, " -f ref=main "); ok {
					want := fmt.Sprintf("-F return_run_details=true -f inputs[job]=%s -f inputs[commit]=%s -f inputs[pull-request]=12 -f inputs[asked-by]=4242-2 -f inputs[keep-app]=%v --jq .workflow_run_id",
						tt.job, strings.Repeat("a", 40), tt.job == "desktop")
					if inputs != want {
						t.Errorf("asks with\n%s, want\n%s", inputs, want)
					}
					calls = append(calls, when+" "+what)
				} else if len(calls) == 0 || !strings.HasSuffix(calls[len(calls)-1], what) {
					calls = append(calls, c)
				}
			}
			if got := strings.Join(calls, "; "); got != tt.calls {
				t.Errorf("calls\n%s, want\n%s", got, tt.calls)
			}
		})
	}
}

// Nothing succeeds for a commit that no Mac has passed, however it goes on
// GitHub's Mac and on ours, and a Mac's failure isn't lost.
func TestNoSuccessWithoutAPass(t *testing.T) {
	type mac struct {
		scenario string
		states   []at
		how      string // what it says of the commit, "" nothing
		github   func(*github)
	}
	theirsAll := []mac{
		{scenario: "never starts", states: []at{{0, "queued"}}},
		{scenario: "isn't found", states: []at{{0, "queued"}, {900, "cancelled"}}},
		{scenario: "has no run"},
		{scenario: "passes at once", states: []at{{0, "started"}, {200, "passed"}}, how: "passed"},
		{scenario: "fails at once", states: []at{{0, "started"}, {200, "failed"}}, how: "failed"},
		{scenario: "passes late", states: []at{{0, "queued"}, {400, "started"}, {600, "passed"}}, how: "passed"},
		{scenario: "fails late", states: []at{{0, "queued"}, {400, "started"}, {600, "failed"}}, how: "failed"},
		{scenario: "is stopped at work", states: []at{{0, "queued"}, {400, "started"}, {600, "cancelled"}}},
		{scenario: "runs out of time", states: []at{{0, "queued"}, {400, "started"}, {2200, "timed out"}}, how: "failed"},
	}
	oursAll := []mac{
		{scenario: "never starts", states: []at{{0, "queued"}}},
		{scenario: "passes", states: []at{{30, "testing"}, {200, "passed"}}, how: "passed"},
		{scenario: "fails", states: []at{{30, "testing"}, {200, "failed"}}, how: "failed"},
		{scenario: "can't get ready", states: []at{{30, "gets ready"}, {90, "not ready"}}},
		{scenario: "runs out of time", states: []at{{30, "testing"}, {900, "ran out of time"}}},
		{scenario: "is stopped", states: []at{{30, "testing"}, {300, "cancelled"}}},
		{scenario: "is lost", states: []at{{30, "testing"}}},
		{scenario: "can't be asked", github: func(g *github) { g.Refuses = true }},
		{scenario: "can't be let go", states: []at{{300, "testing"}, {500, "passed"}}, how: "passed", github: func(g *github) { g.Deaf = true }},
		{scenario: "isn't heard of any more", states: []at{{30, "testing"}, {400, "passed"}}, github: func(g *github) { g.OursDown = [2]int{250, never} }},
	}
	for _, job := range []string{"test", "desktop"} {
		for _, a := range theirsAll {
			if job == "desktop" && a.states != nil {
				continue // (nothing else is different for it)
			}
			for _, b := range oursAll {
				t.Run(job+": GitHub's "+a.scenario+", ours "+b.scenario, func(t *testing.T) {
					t.Parallel()
					g := github{Theirs: a.states, Ours: b.states}
					if b.github != nil {
						b.github(&g)
					}
					r := newMini(t, job, g)
					r.with("FASTER=2")
					if len(a.states) < 3 && a.how == "" {
						r.with("FASTER=8") // (it takes hours)
					}
					out, ok := r.run("race", job)
					first, says := "GitHub's", a.how
					if r.output("first") == "ours" {
						if !ok {
							t.Errorf("fails, though ours is first:\n%s", out)
						}
						r.with("ASKED="+r.output("asked"), "ASKED_IN="+r.output("attempt"), "FASTER=16")
						waited, tested := r.run("wait", job)
						out += waited
						first, says, ok = "our", b.how, tested
						if tested {
							var result string
							result, ok = r.run("result")
							out += result
						} else if says != "" {
							t.Errorf("doesn't find out that ours %s:\n%s", b.scenario, out)
						}
						if (r.output("passed") == "true") != ok {
							t.Errorf("passed=%s, and succeeds: %v", r.output("passed"), ok)
						}
					}
					want := says == "passed" || a.states == nil && job == "desktop"
					if ok != want {
						t.Errorf("%s Mac was first, and says %q; succeeds: %v\n%s", first, says, ok, out)
					}
				})
			}
		}
	}
}

// Without the secret nothing is asked of anybody, and it goes by GitHub's Mac.
func TestOurMacWithoutSecret(t *testing.T) {
	for _, how := range []string{"passed", "failed"} {
		r := newMini(t, "test", github{Theirs: []at{{0, "queued"}, {300, "started"}, {500, how}}, Ours: []at{{10, "testing"}}})
		r.with("GH_TOKEN=")
		out, ok := r.run("race", "test")
		if ok != (how == "passed") || r.read("output") != "" || strings.Contains(r.read("calls"), "collie-ci") {
			t.Errorf("%s: ok %v, output %q, calls %q\n%s", how, ok, r.read("output"), r.read("calls"), out)
		}
		if out, ok := r.run("cancel"); !ok || strings.Contains(r.read("calls"), "collie-ci") {
			t.Errorf("cancel: ok %v, calls %q\n%s", ok, r.read("calls"), out)
		}
	}
}

// waiting is a run with only our Mac to look at, as after `race`.
func waiting(t *testing.T, job string, g github) *miniRun {
	r := newMini(t, job, g)
	r.with("FASTER=3", "ASKED=77", "ASKED_IN=2")
	return r
}

func TestWaitForOurMac(t *testing.T) {
	for _, tt := range []struct {
		name   string
		g      github
		in     string // the attempt that asked
		ok     bool
		output string
		ends   int
		asks   bool
		cancel string
		says   string
	}{
		{"it passes", github{Ours: []at{{0, "testing"}, {200, "passed"}}}, "2", true, "passed=true\n", 200, false, "", "our Mac: passed"},
		{"it fails", github{Ours: []at{{0, "testing"}, {200, "failed"}}}, "2", true, "passed=false\n", 200, false, "", ""},
		{"no log to read", github{Ours: []at{{0, "failed"}}, NoLog: true}, "2", true, "passed=false\n", 0, false, "", ""},
		{"it ran out of time", github{Ours: []at{{0, "testing"}, {900, "ran out of time"}}}, "2", false, "", 900, false, "", "::error title=Our own Mac could not test the commit::"},
		{"it never ends", github{Ours: []at{{0, "testing"}}}, "2", false, "", 2700, false, "77", "::error title=Our own Mac doesn't answer::"},
		{"away for a while", github{Ours: []at{{0, "testing"}, {200, "passed"}}, OursDown: [2]int{100, 600}}, "2", true, "passed=true\n", 600, false, "", ""},
		{"away for long", github{Ours: []at{{0, "testing"}, {200, "passed"}}, OursDown: [2]int{100, never}}, "2", false, "", 690, false, "77", "doesn't answer"},
		// Only this job is run again: what was asked for then is long done.
		{"run again", github{Ours: []at{{600, "testing"}, {800, "passed"}}}, "1", true, "passed=true\n", 800, true, "", ""},
		{"run again, but it can't be asked", github{Refuses: true}, "1", false, "", 0, true, "", "::error title=Not tested::"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := waiting(t, "test", tt.g)
			r.with("ASKED_IN=" + tt.in)
			if tt.asks {
				r.with("ASKED=12") // (not to be looked at)
			}
			out, ok := r.run("wait", "test")
			if ok != tt.ok || r.read("output") != tt.output || !strings.Contains(out, tt.says) {
				t.Errorf("ok %v, output %q\n%s", ok, r.read("output"), out)
			}
			if ends := clock(r.dir) - start; ends < tt.ends || ends > tt.ends+60 {
				t.Errorf("ends after %d seconds, want about %d", ends, tt.ends)
			}
			var asks bool
			var cancel string
			for _, c := range r.calls() {
				if _, id, ok := strings.Cut(c, " api -X POST runs/"); ok {
					cancel = strings.TrimSuffix(id, "/cancel")
				} else {
					asks = true
				}
			}
			if asks != tt.asks || cancel != tt.cancel {
				t.Errorf("calls %q", r.calls())
			}
		})
	}
	for _, asked := range []string{"", "x", "7 7"} {
		r := waiting(t, "test", github{Ours: []at{{0, "passed"}}})
		r.with("ASKED=" + asked)
		if out, ok := r.run("wait", "test"); ok {
			t.Errorf("asked %q: succeeds\n%s", asked, out)
		}
	}
}

// The rest of GitHub's workflow, once our Mac has taken its job: there the
// run is over (as this stand-in has it) from its first state on.
func TestTheRestOfTheWorkflow(t *testing.T) {
	for _, tt := range []struct {
		name   string
		others []string // how its other jobs end
		from   int
		down   [2]int
		ok     bool
		ends   int
	}{
		{"all pass", []string{"success", "success", "skipped"}, 0, [2]int{}, true, 0},
		{"one fails", []string{"success", "failure", "skipped"}, 600, [2]int{}, false, 600},
		{"one is cancelled", []string{"success", "cancelled"}, 0, [2]int{}, false, 0},
		{"one runs out of time", []string{"timed_out"}, 0, [2]int{}, false, 0},
		{"GitHub is away for a while", []string{"success"}, 0, [2]int{-1, 500}, true, 500},
		{"it never ends", []string{"success"}, never, [2]int{}, false, 2700},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newMini(t, "desktop", github{Theirs: []at{{tt.from, "cancelled"}}, Down: tt.down})
			jobs := []map[string]string{{"name": "Build the Mac app", "status": "completed", "conclusion": "cancelled"}}
			for i, c := range tt.others {
				jobs = append(jobs, map[string]string{"name": fmt.Sprint("job ", i), "status": "completed", "conclusion": c})
			}
			b, _ := json.Marshal(map[string]any{"jobs": jobs})
			os.WriteFile(filepath.Join(r.dir, "theirs-cancelled.json"), b, 0o600)
			r.with("RUN=41", "GH_TOKEN=")
			out, ok := r.run("rest", "desktop")
			if ends := clock(r.dir) - start; ok != tt.ok || ends < tt.ends || ends > tt.ends+75 {
				t.Errorf("succeeds: %v, after %d seconds\n%s", ok, ends, out)
			}
		})
	}
	r := newMini(t, "desktop", github{})
	r.with("RUN=")
	if out, ok := r.run("rest", "desktop"); !ok || r.read("calls") != "" {
		t.Errorf("without a run: ok %v, calls %q\n%s", ok, r.read("calls"), out)
	}
}

func TestOurMacsResult(t *testing.T) {
	log := ciLog(
		"\x1b[36;1mran on somewhere at 10.0.0.1\x1b[0m", "collie-ci: log begins", "| what a test printed", "collie-ci: log ends",
		"collie-ci: result=failed step=forged",
		"collie-ci: log begins", "| == test", "| ", "| ::error::not a command", "| 2026-12-23T00:00:00Z kept", "|", "not for here",
		"| collie-ci: log ends", "| --- FAIL: TestX", "collie-ci: log ends", "| after the end",
		"collie-ci: result=failed step=test", "collie-ci: app-sha256="+strings.Repeat("0", 64), "cleaning up on somewhere")
	want := "== test\n\n::error::not a command\n2026-12-23T00:00:00Z kept\n\ncollie-ci: log ends\n--- FAIL: TestX\n== failed: test\n"
	for _, verdict := range []string{"passed", "failed"} {
		r := waiting(t, "test", github{Ours: []at{{0, verdict}}, Log: log})
		if out, ok := r.run("wait", "test"); !ok || strings.Contains(out, "TestX") || strings.Contains(out, "somewhere") {
			t.Fatalf("ok %v\n%s", ok, out)
		}
		out, ok := r.run("result")
		if ok != (verdict == "passed") {
			t.Errorf("%s: succeeds: %v\n%s", verdict, ok, out)
		}
		first, rest, _ := strings.Cut(out, "\n")
		token, found := strings.CutPrefix(first, "::stop-commands::")
		if !found || len(token) != 32 {
			t.Fatalf("begins with %q", first)
		}
		body, after, _ := strings.Cut(rest, "::"+token+"::\n")
		if body != want {
			t.Errorf("shows\n%s\nwant\n%s", body, want)
		}
		if strings.Contains(after, "::error::") != (verdict == "failed") {
			t.Errorf("%s: then %q", verdict, after)
		}
	}

	long := []string{"collie-ci: log begins"}
	for range 5000 {
		long = append(long, "| "+strings.Repeat("x", 198))
	}
	r := waiting(t, "test", github{Ours: []at{{0, "passed"}}, Log: ciLog(append(long, "collie-ci: log ends")...)})
	r.run("wait", "test")
	if out, ok := r.run("result"); !ok || len(out) < 290_000 || len(out) > 310_000 {
		t.Errorf("a long log: ok %v, %d bytes", ok, len(out))
	}
	r = waiting(t, "test", github{Ours: []at{{0, "failed"}}, NoLog: true})
	r.run("wait", "test")
	if out, ok := r.run("result"); ok || !strings.Contains(out, "\n(its output could not be read)\n") || !strings.Contains(out, "::error::Failed on our own Mac") {
		t.Errorf("without a log: ok %v\n%s", ok, out)
	}
}

func TestOurMacsApp(t *testing.T) {
	app := []byte("an app")
	sum := fmt.Sprintf("%x", sha256.Sum256(app))
	for _, tt := range []struct {
		name string
		app  []byte
		log  []string
		ok   bool
		want bool
	}{
		{"there", app, []string{"collie-ci: app-sha256=" + strings.Repeat("0", 64), "collie-ci: app-sha256=" + sum}, true, true},
		{"another one", app, []string{"collie-ci: app-sha256=" + sum, "collie-ci: app-sha256=" + strings.Repeat("0", 64)}, false, false},
		{"not said which", app, []string{"| collie-ci: app-sha256=" + sum}, true, false},
		{"not kept", nil, []string{"collie-ci: app-sha256=" + sum}, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := waiting(t, "desktop", github{Ours: []at{{0, "passed"}}, App: tt.app, Log: ciLog(tt.log...)})
			if out, ok := r.run("wait", "desktop"); !ok {
				t.Fatal(out)
			}
			out, ok := r.run("app")
			if ok != tt.ok || (r.output("app") == "true") != tt.want {
				t.Errorf("ok %v, output %q\n%s", ok, r.read("output"), out)
			}
			if got := []byte(r.read("Collie-macos.zip")); tt.want && !bytes.Equal(got, app) || !tt.want && len(got) != 0 {
				t.Errorf("Collie-macos.zip: %q", got)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(r.dir), "other")); err == nil {
				t.Error("unpacked another file")
			}
			if tt.want && !slices.ContainsFunc(r.calls(), func(s string) bool { return strings.HasSuffix(s, "-X DELETE artifacts/5") }) {
				t.Errorf("not deleted over there: %q", r.calls())
			}
		})
	}
}

// A run that is stopped takes back what it asked for, whichever job it was in.
func TestOurMacIsLetGo(t *testing.T) {
	r := newMini(t, "test", github{})
	if out, ok := r.run("cancel"); !ok || r.read("calls") != "" {
		t.Errorf("nothing asked for yet: ok %v, calls %q\n%s", ok, r.read("calls"), out)
	}
	r.with("ASKED=77") // (the second job, before its first look)
	if out, ok := r.run("cancel"); !ok || !slices.Equal(r.calls(), []string{"0 api -X POST runs/77/cancel"}) {
		t.Errorf("ok %v, calls %q\n%s", ok, r.calls(), out)
	}
	// What was asked for by this job comes before what the other one did.
	os.MkdirAll(filepath.Join(r.dir, "mac-mini"), 0o700)
	os.WriteFile(filepath.Join(r.dir, "mac-mini", "run"), []byte("78\n"), 0o600)
	if out, ok := r.run("cancel"); !ok || !slices.Contains(r.calls(), "0 api -X POST runs/78/cancel") {
		t.Errorf("ok %v, calls %q\n%s", ok, r.calls(), out)
	}

	r = newMini(t, "test", github{Theirs: []at{{0, "queued"}, {130, "started"}, {200, "passed"}}})
	r.run("race", "test")
	before := len(r.calls())
	if out, ok := r.run("cancel"); !ok || len(r.calls()) != before {
		t.Errorf("what was taken back is taken back again: %q\n%s", r.calls(), out)
	}
}
