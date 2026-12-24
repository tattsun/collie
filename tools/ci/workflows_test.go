package ci

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// These read the workflows as text: Collie has no use for YAML otherwise.
// They rely on how the files are indented, and say so when that changes.

const workflows = "../../.github/workflows"

func readWorkflow(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(workflows, name))
	if err != nil {
		t.Fatal(err)
	}
	return expand(t, string(b))
}

// expand puts what a job's `key: &name` holds where another has
// `key: *name`, so that each job has all of its own.
func expand(t *testing.T, text string) string {
	t.Helper()
	blocks := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^    [\w-]+: &([\w-]+)\n((?:      .*\n|\n)*)`).FindAllStringSubmatch(text, -1) {
		blocks[m[1]] = m[2]
	}
	return regexp.MustCompile(`(?m)^(    [\w-]+:) \*([\w-]+)\n`).ReplaceAllStringFunc(text, func(s string) string {
		key, name, _ := strings.Cut(strings.TrimSpace(s), ": *")
		if blocks[name] == "" {
			t.Fatalf("what is *%s?", name)
		}
		return "    " + key + ":\n" + blocks[name]
	})
}

// jobsOf cuts a workflow into its jobs, comments left out.
func jobsOf(t *testing.T, name string) map[string]string {
	t.Helper()
	_, text, ok := strings.Cut(readWorkflow(t, name), "\njobs:\n")
	if !ok {
		t.Fatalf("%s: no jobs", name)
	}
	jobs := map[string]string{}
	job := ""
	for line := range strings.Lines(text) {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if m := regexp.MustCompile(`^  ([a-z0-9-]+):\n$`).FindStringSubmatch(line); m != nil {
			job = m[1]
			continue
		}
		jobs[job] += line
	}
	return jobs
}

// key is the value of a job's own key, "" without it, a folded one in one
// line.
func key(job, name string) string {
	m := regexp.MustCompile(`(?m)^    ` + name + `:(?: (.*))?\n((?:      .*\n)*)`).FindStringSubmatch(job)
	if m == nil {
		return ""
	}
	if m[1] != "" && m[1] != ">-" && m[1][0] != '&' {
		return m[1]
	}
	return strings.Join(strings.Fields(m[2]), " ")
}

// eval is the value of one of GitHub's expressions: what these workflows
// use of them. An unknown name is null, as there.
func eval(t *testing.T, expr string, names map[string]any) any {
	t.Helper()
	expr = strings.TrimSpace(expr)
	if in, ok := strings.CutPrefix(expr, "${{"); ok {
		expr = strings.TrimSuffix(in, "}}")
	}
	tokens := regexp.MustCompile(`'[^']*'|&&|\|\||==|!=|[!(),<]|\d+|[A-Za-z_][\w.-]*|\S`).FindAllString(expr, -1)
	next := func() string {
		if len(tokens) == 0 {
			return ""
		}
		return tokens[0]
	}
	take := func(want string) string {
		got := next()
		if got == "" || want != "" && got != want {
			t.Fatalf("%s: %q, want %q", expr, got, want)
		}
		tokens = tokens[1:]
		return got
	}
	truth := func(v any) bool { return v != nil && v != false && v != "" }
	text := func(v any) string {
		if v == nil {
			return ""
		}
		return strings.ToLower(fmt.Sprint(v)) // (GitHub ignores case)
	}
	var or func() any
	value := func() any {
		switch tok := take(""); {
		case tok == "(":
			v := or()
			take(")")
			return v
		case tok[0] == '\'':
			return strings.Trim(tok, "'")
		case next() == "(":
			take("(")
			var args []any
			for next() != ")" {
				args = append(args, or())
				if next() == "," {
					take(",")
				}
			}
			take(")")
			switch tok {
			case "contains":
				return slices.ContainsFunc(args[0].([]any), func(v any) bool { return text(v) == text(args[1]) })
			case "fromJSON":
				var v any
				if err := json.Unmarshal([]byte(args[0].(string)), &v); err != nil {
					t.Fatal(err)
				}
				return v
			case "format":
				v := args[0].(string)
				for i, a := range args[1:] {
					v = strings.ReplaceAll(v, fmt.Sprintf("{%d}", i), fmt.Sprint(a))
				}
				return v
			}
			t.Fatalf("%s: what is %s()?", expr, tok)
			return nil
		case tok[0] >= '0' && tok[0] <= '9':
			return tok
		default:
			if !regexp.MustCompile(`^(github|vars|needs|steps|secrets)\.`).MatchString(tok) {
				t.Fatalf("%s: what is %q?", expr, tok)
			}
			return names[tok]
		}
	}
	var not func() any
	not = func() any {
		if next() == "!" {
			take("!")
			return !truth(not())
		}
		return value()
	}
	compare := func() any {
		v := not()
		for next() == "==" || next() == "!=" || next() == "<" {
			if op := take(""); op == "<" {
				v = text(v) < text(not()) // (of one digit each)
			} else {
				v = (text(v) == text(not())) == (op == "==")
			}
		}
		return v
	}
	and := func() any {
		v := compare()
		for next() == "&&" {
			take("&&")
			if w := compare(); truth(v) {
				v = w
			}
		}
		return v
	}
	or = func() any {
		v := and()
		for next() == "||" {
			take("||")
			if w := and(); !truth(v) {
				v = w
			}
		}
		return v
	}
	v := or()
	if len(tokens) != 0 {
		t.Fatalf("%s: %q is left", expr, tokens)
	}
	return v
}

func event(name string) map[string]any {
	switch name {
	case "push":
		return map[string]any{"github.event_name": "push", "github.repository": "tattsun/collie", "github.sha": "main's"}
	case "pull request":
		return map[string]any{"github.event_name": "pull_request", "github.repository": "tattsun/collie", "github.sha": "merged",
			"github.event.pull_request.head.repo.full_name": "tattsun/collie", "github.event.pull_request.head.sha": "head"}
	case "fork":
		return map[string]any{"github.event_name": "pull_request", "github.repository": "tattsun/collie", "github.sha": "merged",
			"github.event.pull_request.head.repo.full_name": "someone/collie", "github.event.pull_request.head.sha": "head"}
	}
	return nil
}

// What each of the two workflows for GitHub's Mac has, and the jobs of
// our-mac.yml that go with it.
var pairs = []struct {
	file, workflow, job, name string
	steps                     []string // what GitHub's Mac runs
	kind, waits, ours         string   // in our-mac.yml
	values                    string   // of MAC_MINI
}{
	{"test-macos.yml", "Test on macOS", "macos", "Go tests on macOS",
		[]string{"tools/ci/macos-test.sh build", "tools/ci/macos-test.sh test"},
		"test", "wait-test", "ours-test", "test on"},
	{"desktop.yml", "Desktop app", "build", "Build the Mac app",
		[]string{"tools/ci/macos-desktop.sh build", "tools/ci/macos-desktop.sh test", "tools/ci/macos-desktop.sh pack"},
		"desktop", "wait-desktop", "ours-desktop", "on"},
}

// title is a workflow's name.
func title(t *testing.T, file string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^name: (.*)$`).FindStringSubmatch(readWorkflow(t, file))
	if m == nil {
		t.Fatalf("%s has no name", file)
	}
	return m[1]
}

// GitHub's Macs are asked for everything, whatever there is about ours.
func TestGitHubsMacKnowsNothingOfOurs(t *testing.T) {
	for _, p := range pairs {
		job := jobsOf(t, p.file)[p.job]
		if title(t, p.file) != p.workflow || key(job, "name") != p.name || key(job, "runs-on") != "macos-latest" || key(job, "needs") != "" || key(job, "if") != "" {
			t.Errorf("%s, %s: name %q, runs-on %q, needs %q, if %q", p.file, p.job, key(job, "name"), key(job, "runs-on"), key(job, "needs"), key(job, "if"))
		}
		for _, word := range []string{"MAC_MINI", "mac-mini", "secrets.", "vars.", "actions: "} {
			if strings.Contains(strings.ReplaceAll(readWorkflow(t, p.file), "our-mac.yml", ""), word) {
				t.Errorf("%s has %s in it", p.file, word)
			}
		}
		var got []string
		for _, m := range regexp.MustCompile(`(?m)^        run: (.*)$`).FindAllStringSubmatch(job, -1) {
			got = append(got, m[1])
		}
		if !slices.Equal(got, p.steps) {
			t.Errorf("%s: GitHub's Mac runs %q, want %q", p.file, got, p.steps)
		}
	}
}

// When our Mac is asked as well: for every value of MAC_MINI, and never for
// a fork. Without the variable, no job of our-mac.yml runs.
func TestWhenOurMacIsAsked(t *testing.T) {
	jobs := jobsOf(t, "our-mac.yml")
	if len(jobs) != 2*len(pairs)+1 {
		t.Errorf("our-mac.yml has %d jobs", len(jobs))
	}
	// Runs when ours has passed, since then the rest is all that is left.
	rest := jobs["rest-desktop"]
	if key(rest, "needs") != "[wait-desktop, ours-desktop]" || key(rest, "if") != "" ||
		!strings.Contains(rest, "RUN: ${{ needs.wait-desktop.outputs.run }}\n        run: tools/ci/mac-mini.sh rest desktop\n") {
		t.Errorf("rest-desktop:\n%s", rest)
	}
	for _, p := range pairs {
		waits, ours := jobs[p.waits], jobs[p.ours]
		if waits == "" || ours == "" {
			t.Fatalf("our-mac.yml has no %s or %s", p.waits, p.ours)
		}
		for _, value := range []any{nil, "", "off", "of", "no", "tests", "test", "on", "ON"} {
			for _, ev := range []string{"push", "pull request", "fork"} {
				names := event(ev)
				names["vars.MAC_MINI"] = value
				v, _ := value.(string)
				want := v != "" && slices.Contains(strings.Fields(p.values), strings.ToLower(v)) && ev != "fork"
				if got := eval(t, key(waits, "if"), names) == true; got != want {
					t.Errorf("%s, MAC_MINI %v, %s: runs %v, want %v", p.waits, value, ev, got, want)
				}
				for _, job := range []string{waits, ours} {
					commit := regexp.MustCompile(`COMMIT: (.*)\n`).FindStringSubmatch(job)[1]
					if got, want := eval(t, commit, names), map[string]string{"push": "main's", "pull request": "head", "fork": "head"}[ev]; got != want {
						t.Errorf("%s: asks for %v, want %v", ev, got, want)
					}
				}
			}
		}
		// The other job runs when ours was first, and only then: not when the
		// first one was skipped or failed.
		if key(ours, "needs") != p.waits || key(ours, "if") != "needs."+p.waits+".outputs.first == 'ours'" {
			t.Errorf("%s: needs %q, if %q", p.ours, key(ours, "needs"), key(ours, "if"))
		}
		for _, job := range []string{waits, ours} {
			if !strings.Contains(job, "    env:\n      JOB: "+p.kind+"\n") {
				t.Errorf("%s is about another job than %s", p.waits, p.kind)
			}
		}
		for _, name := range []string{"first", "asked", "attempt", "run"} {
			if !strings.Contains(waits, "\n      "+name+": ${{ steps.race.outputs."+name+" }}\n") {
				t.Errorf("%s doesn't hand on %q", p.waits, name)
			}
		}
		if !strings.Contains(ours, "\n      ASKED: ${{ needs."+p.waits+".outputs.asked }}\n      ASKED_IN: ${{ needs."+p.waits+".outputs.attempt }}\n") {
			t.Errorf("%s doesn't get what %s asked for", p.ours, p.waits)
		}
		// Trouble in any step fails the job: only the app may be missing.
		for _, job := range []string{waits, ours} {
			for step := range strings.SplitSeq(job[strings.Index(job, "    steps:"):], "\n      - ") {
				if strings.Contains(step, "continue-on-error") && !strings.Contains(step, "mac-mini.sh app\n") && !strings.Contains(step, "Collie-macos.zip\n") {
					t.Errorf("trouble in this step goes unnoticed:\n%s", step)
				}
			}
			for _, word := range []string{"always()", "failure()", "!cancelled()"} {
				if strings.Contains(job, word) {
					t.Errorf("%s has a step that runs in spite of trouble: %s", p.waits, word)
				}
			}
		}
		if !strings.HasSuffix(strings.TrimSpace(ours), "- name: Result\n        run: tools/ci/mac-mini.sh result") {
			t.Errorf("%s doesn't end with the result", p.ours)
		}
	}
	// A pull request's change to what our-mac.yml runs is looked at in
	// "Test on macOS": the script finds the jobs by these names.
	b, err := os.ReadFile("mac-mini.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pairs {
		if want := fmt.Sprintf("%s) file=%s name=%q ;;", p.kind, p.file, p.name); !strings.Contains(string(b), want) {
			t.Errorf("mac-mini.sh doesn't have %s", want)
		}
		if want := fmt.Sprintf("%s) workflow=%q ;;", p.kind, p.workflow); !strings.Contains(string(b), want) {
			t.Errorf("mac-mini.sh doesn't have %s", want)
		}
	}
}

// Who can cancel whom. The job on GitHub's Mac has a group of its own, by the
// number of its run, and only the job that goes with it here gets into it,
// once our Mac was first.
func TestOnlyOurMacCancelsGitHubs(t *testing.T) {
	group := func(job string) (group, cancels string) {
		m := regexp.MustCompile(`(?m)^    concurrency:\n      group: (.*)\n      cancel-in-progress: (.*)\n`).FindStringSubmatch(job)
		if m == nil {
			t.Fatal("a job has no group")
		}
		return m[1], m[2]
	}
	in := func(text string, names map[string]any) string {
		return regexp.MustCompile(`\$\{\{.*?\}\}`).ReplaceAllStringFunc(text, func(s string) string { return fmt.Sprint(eval(t, s, names)) })
	}
	files, _ := filepath.Glob(filepath.Join(workflows, "*.y*ml"))
	var groups []string
	for _, f := range files {
		for _, m := range regexp.MustCompile(`(?m)^ *group: (.*)$`).FindAllStringSubmatch(readWorkflow(t, filepath.Base(f)), -1) {
			if strings.HasPrefix(m[1], "mac-") {
				groups = append(groups, filepath.Base(f))
			} else if !strings.HasPrefix(m[1], "${{ github.workflow }}") && !regexp.MustCompile(`^[\w-]+$`).MatchString(m[1]) {
				t.Errorf("%s: may the group %s be one of GitHub's Macs?", f, m[1])
			}
		}
	}
	slices.Sort(groups)
	if want := []string{"desktop.yml", "our-mac.yml", "our-mac.yml", "test-macos.yml"}; !slices.Equal(groups, want) {
		t.Errorf("groups that begin with mac- are in %q, want %q", groups, want)
	}
	seen := map[string]string{}
	for i, p := range pairs {
		theirs := 5001 + i
		githubs, cancels := group(jobsOf(t, p.file)[p.job])
		githubs = in(githubs, map[string]any{"github.run_id": theirs})
		if githubs != fmt.Sprintf("mac-%d", theirs) || cancels != "false" {
			t.Errorf("%s: group %s, cancels %s", p.file, githubs, cancels)
		}
		ours, cancels := group(jobsOf(t, "our-mac.yml")[p.ours])
		if cancels != "true" {
			t.Errorf("%s: cancels %s", p.ours, cancels)
		}
		for _, tt := range []struct {
			what           string
			asked, attempt any
			run            any
			ownRun         int
			takes          bool
		}{
			{"ours is first", "1", "1", fmt.Sprint(theirs), 6000, true},
			{"and in another attempt", "3", "3", fmt.Sprint(theirs), 6000, true},
			{"only the second job runs again", "1", "2", fmt.Sprint(theirs), 6000, false},
			{"there is no job on GitHub's", "1", "1", "", 6000, false},
			{"ours isn't first", nil, "1", nil, 6000, false},
		} {
			names := map[string]any{"github.run_id": tt.ownRun, "github.run_attempt": tt.attempt,
				"needs." + p.waits + ".outputs.attempt": tt.asked, "needs." + p.waits + ".outputs.run": tt.run}
			got := in(ours, names)
			if (got == githubs) != tt.takes {
				t.Errorf("%s, %s: group %s, GitHub's is %s", p.ours, tt.what, got, githubs)
			}
			if !tt.takes {
				if other := seen[got]; other != "" && other != p.ours {
					t.Errorf("%s and %s cancel each other: %s", p.ours, other, got)
				}
				seen[got] = p.ours
			}
		}
	}
}

// Only GitHub's own machines run this public repository's workflows, where
// anyone's pull request could run its code; and the secret that asks our
// Mac is only where forks don't get to.
func TestWorkflowsStayOnGitHubsMachines(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(workflows, "*.y*ml"))
	if len(files) < 6 {
		t.Fatalf("found %q", files)
	}
	hosted := regexp.MustCompile(`^(ubuntu|macos|windows)-(latest|\d+(\.\d+)?)(-arm|-intel)?$`)
	for _, f := range files {
		name := filepath.Base(f)
		text := readWorkflow(t, name)
		if regexp.MustCompile(`(?m)^\s*pull_request_target\b`).MatchString(text) {
			t.Errorf("%s runs on pull_request_target", name)
		}
		jobs := jobsOf(t, name)
		inJobs := 0
		for id, job := range jobs {
			on := []string{key(job, "runs-on")}
			if m := regexp.MustCompile(`^\$\{\{ matrix\.(\w+) \}\}$`).FindStringSubmatch(on[0]); m != nil {
				on = nil
				for _, v := range regexp.MustCompile(`(?m)^        .*\b`+m[1]+`: ([^ }\n]+)`).FindAllStringSubmatch(job, -1) {
					on = append(on, strings.TrimSuffix(v[1], ","))
				}
			}
			if len(on) == 0 || slices.ContainsFunc(on, func(s string) bool { return !hosted.MatchString(s) }) {
				t.Errorf("%s: %s runs on %q", name, id, on)
			}
			n := strings.Count(job, "COLLIE_CI_DISPATCH")
			inJobs += n
			if n == 0 {
				continue
			}
			if name != "our-mac.yml" {
				t.Errorf("%s: %s has the secret", name, id)
			}
			// It doesn't run for a fork, or needs a job that doesn't.
			first := job
			if needs := key(job, "needs"); needs != "" {
				first = jobs[needs]
			}
			names := event("fork")
			names["vars.MAC_MINI"] = "on"
			if eval(t, key(first, "if"), names) != false {
				t.Errorf("%s: %s runs for forks", name, id)
			}
			// Only for the steps that ask, not for all of the job's.
			steps := strings.Count(job, "\n          GH_TOKEN: ${{ secrets.COLLIE_CI_DISPATCH }}\n")
			if steps != n {
				t.Errorf("%s: the secret is in %d places, %d of them a step's GH_TOKEN", name, n, steps)
			}
		}
		if n := strings.Count(text, "COLLIE_CI_DISPATCH"); n != inJobs {
			t.Errorf("%s: the secret is outside of the jobs", name)
		}
	}
}

// retryScript is what a job of retry-macos.yml runs.
func retryScript(t *testing.T, job string) string {
	t.Helper()
	_, script, ok := strings.Cut(jobsOf(t, "retry-macos.yml")[job], "        run: |\n")
	if !ok {
		t.Fatalf("retry-macos.yml: %s has no script", job)
	}
	return strings.ReplaceAll("\n"+script, "\n          ", "\n")
}

// apiJob is a job as GitHub's API has it.
type apiJob struct {
	ID         int       `json:"id"`
	Conclusion string    `json:"conclusion"`
	Runner     *int      `json:"runner_id"`
	Name       string    `json:"name"`
	Steps      []apiStep `json:"steps,omitempty"`
}

type apiStep struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
}

var zero, one = 0, 1

const (
	noMac      = "The job was not acquired by Runner of type hosted even after multiple attempts"
	takenBack  = "Canceling since a higher priority waiting request for mac-7 exists"
	cancelledI = "The run was canceled by @someone."
)

// retry-macos.yml's `retry`, with a gh that knows one run's jobs.
func TestRetryWhenNoMacWasFound(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("needs jq")
	}
	script := retryScript(t, "retry")
	const all = "runs/7/rerun-failed-jobs"
	none := apiJob{ID: 2, Conclusion: "cancelled", Runner: &zero, Name: "Go tests on macOS"}
	for _, tt := range []struct {
		name string
		jobs []apiJob
		why  string
		want string // what is run again
	}{
		{"none found", []apiJob{none}, noMac, all},
		{"none found, beside other jobs", []apiJob{{ID: 3, Conclusion: "success", Runner: &one, Name: "Build the Windows app"}, none}, noMac, all},
		{"cancelled by hand", []apiJob{none}, cancelledI, ""},
		{"our Mac was first", []apiJob{none}, takenBack, ""},
		{"the tests failed", []apiJob{{ID: 2, Conclusion: "failure", Runner: &one, Name: "Go tests on macOS"}}, noMac, ""},
		{"cancelled at work", []apiJob{{ID: 2, Conclusion: "cancelled", Runner: &one, Name: "Go tests on macOS"}}, noMac, ""},
		{"none found, and another job failed", []apiJob{none, {ID: 3, Conclusion: "failure", Runner: &one, Name: "Build the Windows app"}}, noMac, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			b, _ := json.Marshal(map[string]any{"jobs": tt.jobs})
			os.WriteFile(filepath.Join(dir, "jobs"), b, 0o600)
			b, _ = json.Marshal([]map[string]string{{"message": tt.why}})
			os.WriteFile(filepath.Join(dir, "why"), b, 0o600)
			os.WriteFile(filepath.Join(dir, "gh"), []byte(`#!/bin/bash
cd "`+dir+`" || exit
case "$*" in
  "api repos/o/r/actions/runs/7/attempts/2/jobs --jq "*) jq -r "$4" jobs ;;
  "api repos/o/r/check-runs/2/annotations --jq "*) jq -r "$4" why ;;
  "api -X POST repos/o/r/actions/"*) echo "${4#repos/o/r/actions/}" >> again ;;
  *) echo "not expected: $*" >&2; exit 1 ;;
esac
`), 0o700)
			// As GitHub runs a step that doesn't name its shell.
			cmd := exec.Command("bash", "-e", "-c", script)
			cmd.Env = []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "GITHUB_REPOSITORY=o/r", "RUN=7", "ATTEMPT=2"}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			got, _ := os.ReadFile(filepath.Join(dir, "again"))
			if strings.TrimSpace(string(got)) != tt.want {
				t.Errorf("runs again %q, want %q\n%s", got, tt.want, out)
			}
		})
	}
}

// Its `again`, when our Mac couldn't tell, with a gh that knows the runs of
// one commit. Jobs 11 and 12 are our-mac.yml's for the tests, 21 and 22 for
// the desktop app; 13 and 23 are GitHub's.
func TestLookAgainWhenOurMacCouldNotTell(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("needs jq")
	}
	script := retryScript(t, "again")
	const mine, others = "o/r", "someone/r"
	type run struct {
		status  string
		attempt int
		jobs    []apiJob
	}
	waits := func(conclusion string) apiJob { return apiJob{11, conclusion, &one, "Wait for a Mac (Go tests)", nil} }
	ours := func(conclusion, result string) apiJob {
		j := apiJob{12, conclusion, &one, "Go tests on our own Mac", []apiStep{{"Wait for our Mac", "success"}}}
		if result != "" {
			j.Steps = append(j.Steps, apiStep{"Result", result})
		}
		return j
	}
	skipped := apiJob{12, "skipped", nil, "Go tests on our own Mac", nil}
	noMachine := apiJob{12, "cancelled", &zero, "Go tests on our own Mac", nil}
	githubs := func(conclusion string, runner *int) apiJob {
		return apiJob{13, conclusion, runner, "Go tests on macOS", nil}
	}
	lost := ours("failure", "skipped")
	appWaits := apiJob{21, "failure", &one, "Wait for a Mac (the Mac app)", nil}
	appOurs := apiJob{22, "skipped", nil, "Build the Mac app on our own Mac", nil}
	app := apiJob{23, "success", &one, "Build the Mac app", nil}
	const look, theirs = "jobs/11/rerun", "jobs/13/rerun"

	for _, tt := range []struct {
		name    string
		ours    run
		test    run
		desktop run
		why     string
		want    string
	}{
		{"our Mac was lost", run{"completed", 1, []apiJob{waits("success"), lost}}, run{"completed", 1, []apiJob{githubs("cancelled", &zero)}}, run{}, takenBack, theirs},
		{"ran out of time", run{"completed", 1, []apiJob{waits("success"), ours("timed_out", "")}}, run{"completed", 1, []apiJob{githubs("cancelled", &zero)}}, run{}, takenBack, theirs},
		{"no machine to wait for it on", run{"completed", 1, []apiJob{waits("success"), noMachine}}, run{"completed", 1, []apiJob{githubs("cancelled", &zero)}}, run{}, noMac, theirs},
		{"cancelled by hand", run{"completed", 1, []apiJob{waits("success"), noMachine}}, run{"completed", 1, []apiJob{githubs("cancelled", &zero)}}, run{}, cancelledI, ""},
		{"cancelled at work", run{"completed", 1, []apiJob{waits("success"), ours("cancelled", "")}}, run{"completed", 1, []apiJob{githubs("cancelled", &zero)}}, run{}, noMac, ""},
		{"GitHub's runs again already", run{"completed", 1, []apiJob{waits("success"), lost}}, run{"queued", 2, []apiJob{githubs("", nil)}}, run{}, takenBack, ""},
		{"it has run 5 times", run{"completed", 1, []apiJob{waits("success"), lost}}, run{"completed", 5, []apiJob{githubs("cancelled", &zero)}}, run{}, noMac, ""},
		{"and has passed", run{"completed", 1, []apiJob{waits("success"), lost}}, run{"completed", 2, []apiJob{githubs("success", &one)}}, run{}, "", look},
		{"or failed", run{"completed", 1, []apiJob{waits("success"), lost}}, run{"completed", 2, []apiJob{githubs("failure", &one)}}, run{}, "", ""},

		{"the commit failed on our Mac", run{"completed", 1, []apiJob{waits("success"), ours("failure", "failure")}}, run{"completed", 1, []apiJob{githubs("cancelled", &zero)}}, run{}, takenBack, ""},
		{"and passed on GitHub's by hand", run{"completed", 1, []apiJob{waits("success"), ours("failure", "failure")}}, run{"completed", 2, []apiJob{githubs("success", &one)}}, run{}, "", ""},
		{"it passed on our Mac", run{"completed", 1, []apiJob{waits("success"), ours("success", "success")}}, run{"completed", 1, []apiJob{githubs("cancelled", &zero)}}, run{}, takenBack, ""},

		{"it failed on GitHub's", run{"completed", 1, []apiJob{waits("failure"), skipped}}, run{"completed", 1, []apiJob{githubs("failure", &one)}}, run{}, "", ""},
		{"and passed the second time", run{"completed", 1, []apiJob{waits("failure"), skipped}}, run{"completed", 2, []apiJob{githubs("success", &one)}}, run{}, "", look},
		{"nobody tested it", run{"completed", 1, []apiJob{waits("failure"), skipped}}, run{"completed", 5, []apiJob{githubs("cancelled", &zero)}}, run{}, noMac, ""},
		{"GitHub's was first and passed", run{"completed", 1, []apiJob{waits("success"), skipped}}, run{"completed", 1, []apiJob{githubs("success", &one)}}, run{}, "", ""},
		{"our own Mac's run goes on", run{"in_progress", 1, []apiJob{waits("failure"), skipped}}, run{"completed", 2, []apiJob{githubs("success", &one)}}, run{}, "", ""},
		{"it has looked 5 times", run{"completed", 5, []apiJob{waits("failure"), skipped}}, run{"completed", 2, []apiJob{githubs("success", &one)}}, run{}, "", ""},
		{"there is no run of our-mac.yml", run{}, run{"completed", 1, []apiJob{githubs("success", &one)}}, run{}, "", ""},
		{"nothing of it ran", run{"completed", 1, []apiJob{{11, "skipped", nil, "Wait for a Mac (Go tests)", nil}, skipped}}, run{"completed", 1, []apiJob{githubs("success", &one)}}, run{}, "", ""},

		{"the desktop app too: one after the other", run{"completed", 1, []apiJob{waits("failure"), skipped, appWaits, appOurs}},
			run{"completed", 2, []apiJob{githubs("success", &one)}}, run{"completed", 2, []apiJob{app}}, "", look},
		{"only the desktop app", run{"completed", 1, []apiJob{waits("success"), skipped, appWaits, appOurs}},
			run{"completed", 1, []apiJob{githubs("success", &one)}}, run{"completed", 2, []apiJob{app}}, "", "jobs/21/rerun"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for id, r := range map[int]struct {
				file string
				run
			}{1: {"our-mac.yml", tt.ours}, 2: {"test-macos.yml", tt.test}, 3: {"desktop.yml", tt.desktop}} {
				of := func(id int, repo string) map[string]any {
					return map[string]any{"id": id, "status": r.status, "run_attempt": r.attempt, "head_repository": map[string]string{"full_name": repo}}
				}
				list := []any{of(90+id, others)}
				if r.status != "" {
					list = append(list, of(id, mine))
				}
				b, _ := json.Marshal(map[string]any{"workflow_runs": list})
				os.WriteFile(filepath.Join(dir, r.file), b, 0o600)
				b, _ = json.Marshal(map[string]any{"jobs": r.jobs})
				os.WriteFile(filepath.Join(dir, fmt.Sprintf("jobs-%d", id)), b, 0o600)
			}
			b, _ := json.Marshal([]map[string]string{{"message": tt.why}})
			os.WriteFile(filepath.Join(dir, "why"), b, 0o600)
			os.WriteFile(filepath.Join(dir, "gh"), []byte(`#!/bin/bash
cd "`+dir+`" || exit
a=repos/o/r/actions
case "$*" in
  "api $a/workflows/"*"/runs?event=push&head_sha=abc&per_page=20 --jq "*) f=${2#*/workflows/}; jq -r "$4" "${f%%/*}" ;;
  "api $a/runs/"[123]"/jobs?per_page=100 --jq "*) f=${2#*/runs/}; jq -r "$4" "jobs-${f%%/*}" ;;
  "api repos/o/r/check-runs/12/annotations --jq "*) jq -r "$4" why ;;
  "api -X POST $a/"*) echo "${4#"$a"/}" >> again ;;
  *) echo "not expected: $*" >&2; echo "$*" >> wrong; exit 1 ;;
esac
`), 0o700)
			cmd := exec.Command("bash", "-e", "-c", script)
			cmd.Env = []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "GITHUB_REPOSITORY=" + mine, "COMMIT=abc", "EVENT=push"}
			out, err := cmd.CombinedOutput()
			if wrong, _ := os.ReadFile(filepath.Join(dir, "wrong")); err != nil || len(wrong) > 0 {
				t.Fatalf("%v, %s\n%s", err, wrong, out)
			}
			got, _ := os.ReadFile(filepath.Join(dir, "again"))
			if strings.TrimSpace(string(got)) != tt.want {
				t.Errorf("runs again %q, want %q\n%s", got, tt.want, out)
			}
		})
	}
}

// When the two run, and by which names they find the jobs.
func TestWhatRetryMacOSLooksAt(t *testing.T) {
	jobs := jobsOf(t, "retry-macos.yml")
	if names := slices.Sorted(maps.Keys(jobs)); !slices.Equal(names, []string{"again", "retry"}) {
		t.Errorf("it has the jobs %q", names)
	}
	flows := []string{title(t, "our-mac.yml")}
	mac := jobsOf(t, "our-mac.yml")
	for _, p := range pairs {
		flows = append(flows, p.workflow)
		row := fmt.Sprintf("%s|%s|%s|%s\n", p.file, p.name, key(mac[p.waits], "name"), key(mac[p.ours], "name"))
		if !strings.Contains(retryScript(t, "again"), "\n"+row) {
			t.Errorf("again doesn't know\n%s", row)
		}
	}
	m := regexp.MustCompile(`(?m)^    workflows: \[(.*)\]$`).FindStringSubmatch(readWorkflow(t, "retry-macos.yml"))
	if m == nil {
		t.Fatal("it looks at no workflow")
	}
	got := strings.Split(m[1], ", ")
	slices.Sort(got)
	slices.Sort(flows)
	if !slices.Equal(got, flows) {
		t.Errorf("it looks at %q, want %q", got, flows)
	}
	for _, flow := range flows {
		for _, conclusion := range []string{"success", "failure", "cancelled", "skipped", "timed_out"} {
			for _, attempt := range []string{"1", "4", "5"} {
				for _, value := range []any{nil, "off", "test", "on"} {
					for _, repo := range []string{"tattsun/collie", "someone/collie"} {
						names := map[string]any{"vars.MAC_MINI": value, "github.repository": "tattsun/collie",
							"github.event.workflow_run.name": flow, "github.event.workflow_run.conclusion": conclusion,
							"github.event.workflow_run.run_attempt": attempt, "github.event.workflow_run.head_repository.full_name": repo}
						ours := flow == "Our own Mac"
						if got, want := eval(t, key(jobs["retry"], "if"), names) == true, !ours && conclusion != "success" && attempt != "5"; got != want {
							t.Errorf("retry, %v: runs %v, want %v", names, got, want)
						}
						want := (value == "test" || value == "on") && repo == "tattsun/collie" && ours == (conclusion != "success")
						if got := eval(t, key(jobs["again"], "if"), names) == true; got != want {
							t.Errorf("again, %v: runs %v, want %v", names, got, want)
						}
					}
				}
			}
		}
	}
}
