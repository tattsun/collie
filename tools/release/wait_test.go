package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// wait.sh, as the Release workflow's jobs run it, with a gh that gives one
// answer after another: what GitHub says about the run's jobs, round by
// round. The last one stays.
func TestWaitScript(t *testing.T) {
	const mac = "mac-app|mac-app-2|mac-app-3"
	tests := []struct {
		name   string
		args   []string
		rounds []string // "job=status/conclusion job=…"; "error": no answer
		waits  int      // rounds it takes
		fails  string   // what it says when it fails; "": it succeeds
	}{
		{"built while waiting", []string{"build"}, []string{
			"",
			"build=queued/null",
			"build=in_progress/null",
			"build=completed/null",
			"build=completed/success",
		}, 5, ""},
		{"the build fails", []string{"build"}, []string{
			"build=in_progress/null",
			"build=completed/failure",
		}, 2, "build=completed/failure"},
		{"the build never starts, as what it needs failed", []string{"build"}, []string{
			"build=completed/skipped",
		}, 1, "build=completed/skipped"},
		{"GitHub doesn't answer for a while", []string{"build"}, []string{
			"build=in_progress/null", "error", "error", "build=completed/success",
		}, 4, ""},
		{"a job of a similar name", []string{"build"}, []string{
			"build-2=completed/success rebuild=completed/failure",
			"build=completed/success",
		}, 2, ""},

		{"the first Mac app", []string{mac, "publish"}, []string{
			"mac-app=in_progress/null publish=in_progress/null",
			"mac-app=in_progress/null publish=completed/success",
			"mac-app=completed/success publish=completed/success",
		}, 3, ""},
		{"no Mac for the first two", []string{mac, "publish"}, []string{
			"mac-app=queued/null publish=completed/success",
			"mac-app=completed/cancelled publish=completed/success",
			"mac-app=completed/cancelled mac-app-2=queued/null publish=completed/success",
			"mac-app=completed/cancelled mac-app-2=completed/cancelled publish=completed/success",
			"mac-app=completed/cancelled mac-app-2=completed/cancelled mac-app-3=in_progress/null publish=completed/success",
			"mac-app=completed/cancelled mac-app-2=completed/cancelled mac-app-3=completed/success publish=completed/success",
		}, 6, ""},
		{"no Mac at all", []string{mac, "publish"}, []string{
			"mac-app=completed/cancelled mac-app-2=completed/cancelled publish=completed/success",
			"mac-app=completed/cancelled mac-app-2=completed/cancelled mac-app-3=queued/null publish=completed/success",
			"mac-app=completed/cancelled mac-app-2=completed/cancelled mac-app-3=completed/cancelled publish=completed/success",
		}, 3, "mac-app-3=completed/cancelled"},
		{"the Mac app doesn't build", []string{mac, "publish"}, []string{
			"mac-app=in_progress/null publish=completed/success",
			"mac-app=completed/failure publish=completed/success",
			"mac-app=completed/failure mac-app-2=completed/skipped publish=completed/success",
			"mac-app=completed/failure mac-app-2=completed/skipped mac-app-3=completed/skipped publish=completed/success",
		}, 4, "mac-app=completed/failure"},
		{"the second Mac app doesn't build", []string{mac, "publish"}, []string{
			"mac-app=completed/cancelled mac-app-2=in_progress/null publish=completed/success",
			"mac-app=completed/cancelled mac-app-2=completed/failure mac-app-3=completed/skipped publish=completed/success",
		}, 2, "mac-app-2=completed/failure"},
		{"the release isn't published", []string{mac, "publish"}, []string{
			"mac-app=in_progress/null publish=in_progress/null",
			"mac-app=in_progress/null publish=completed/failure",
		}, 2, "publish=completed/failure"},

		{"run again: the app is there from before", []string{mac, "publish"}, []string{
			"mac-app=completed/cancelled mac-app-2=completed/success mac-app-3=completed/skipped publish=completed/success mac-sign=in_progress/null",
		}, 1, ""},
		{"run again: the app isn't", []string{mac, "publish"}, []string{
			"mac-app=completed/cancelled mac-app-2=completed/cancelled mac-app-3=completed/cancelled publish=completed/success mac-sign=in_progress/null",
		}, 1, "mac-app=completed/cancelled"},
		{"run again with the app", []string{mac, "publish"}, []string{
			"mac-app=queued/null publish=completed/success mac-sign=in_progress/null",
			"mac-app=in_progress/null publish=completed/success mac-sign=in_progress/null",
			"mac-app=completed/success mac-app-2=completed/skipped mac-app-3=completed/skipped publish=completed/success mac-sign=in_progress/null",
		}, 3, ""},

		{"the time is up", []string{"-m", "0", "build"}, []string{
			"build=in_progress/null",
		}, 0, "still waiting after 0 minutes"},
	}
	script, _ := filepath.Abs("wait.sh")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for i, r := range tt.rounds {
				os.WriteFile(filepath.Join(dir, fmt.Sprint(i+1)), []byte(strings.ReplaceAll(r, " ", "\n")+"\n"), 0o600)
			}
			gh := fmt.Sprintf(`#!/bin/bash
case "$*" in *repos/o/r/actions/runs/7/attempts/3/jobs*) ;; *) echo "asked for $*" >&2; exit 9 ;; esac
echo . >> %[1]s/asked
n="$(grep -c . %[1]s/asked)"
[ "$n" -le %[2]d ] || n=%[2]d
if [ "$(cat "%[1]s/$n")" = error ]; then echo "HTTP 502" >&2; exit 1; fi
cat "%[1]s/$n"
`, dir, len(tt.rounds))
			if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(gh), 0o700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("/bin/bash", append([]string{script}, tt.args...)...)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "WAIT_INTERVAL=0",
				"GITHUB_REPOSITORY=o/r", "GITHUB_RUN_ID=7", "GITHUB_RUN_ATTEMPT=3")
			out, err := cmd.CombinedOutput()
			asked, _ := os.ReadFile(filepath.Join(dir, "asked"))
			if n := strings.Count(string(asked), "\n"); n != tt.waits {
				t.Errorf("asked %d times, want %d", n, tt.waits)
			}
			if tt.fails == "" && err != nil {
				t.Errorf("failed: %v", err)
			}
			if tt.fails != "" && (err == nil || !strings.Contains(string(out), "::error::") || !strings.Contains(string(out), tt.fails)) {
				t.Errorf("want it to fail and say %q, got %v", tt.fails, err)
			}
			if t.Failed() {
				t.Logf("%s", out)
			}
		})
	}
}
