package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// changes.sh, in a repository whose last release is v0.3.0.
func TestChangesScript(t *testing.T) {
	script, _ := filepath.Abs("changes.sh")
	if _, err := os.ReadFile(script); err != nil { // (go test's cache follows what the test itself reads)
		t.Fatal(err)
	}
	const pin = "internal/sandbox/base.pin"
	a, b := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	for _, tt := range []struct {
		name  string
		files map[string]string // changed since v0.3.0
		last  string            // the last release GitHub knows; "": it doesn't answer
		has   []string
		not   []string
		fails bool
	}{
		{"the app only", map[string]string{"main.go": "2"}, "v0.3.0",
			[]string{"None of the files", "base is the same: `" + a}, []string{"main.go"}, false},
		{"the workflow", map[string]string{".github/workflows/release.yml": "2", "main.go": "2"}, "v0.3.0",
			[]string{"Look above all", ".github/workflows/release.yml", "base is the same"}, []string{"main.go", "None of"}, false},
		{"the base", map[string]string{pin: "0123456789ab " + b + "\n"}, "v0.3.0",
			[]string{"Look above all", pin, "`" + a + "` → `" + b + "`"}, nil, false},
		{"GitHub doesn't answer", nil, "", nil, nil, true},
		{"no such tag here", nil, "v0.2.9", nil, nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, bin := t.TempDir(), t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@example.com", "-c", "commit.gpgsign=false"}, args...)...)
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			commit := func(files map[string]string) string {
				t.Helper()
				for name, content := range files {
					p := filepath.Join(dir, name)
					os.MkdirAll(filepath.Dir(p), 0o700)
					if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				git("add", "-A")
				git("commit", "-q", "--allow-empty", "-m", "x")
				return git("rev-parse", "HEAD")
			}
			git("init", "-q")
			from := commit(map[string]string{"main.go": "1", ".github/workflows/release.yml": "1", pin: "# about it\n0123456789ab " + a + "\n"})
			git("tag", "v0.3.0")
			to := commit(tt.files)
			// The tag counts, not a branch of its name.
			git("branch", "v0.3.0")
			gh := "exit 1"
			if tt.last != "" {
				gh = `[ "$*" = "api repos/acme/collie/releases/latest --jq .tag_name" ] && echo ` + tt.last
			}
			fake(t, bin, "gh", gh)
			cmd := exec.Command("/bin/bash", script, "v0.4.0")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "GITHUB_REPOSITORY=acme/collie")
			b, err := cmd.Output()
			out := string(b)
			if (err != nil) != tt.fails {
				t.Fatalf("err %v\n%s", err, out)
			}
			if !strings.Contains(out, "## v0.4.0\n") || !strings.Contains(out, "/commit/"+to+")") {
				t.Errorf("doesn't name the release and its commit")
			}
			if !tt.fails && !strings.Contains(out, "[All changes since v0.3.0](https://github.com/acme/collie/compare/"+from+"..."+to+")** (1 commits)") {
				t.Errorf("doesn't link to the changes")
			}
			for _, s := range tt.has {
				if !strings.Contains(out, s) {
					t.Errorf("doesn't say %q", s)
				}
			}
			for _, s := range tt.not {
				if strings.Contains(out, s) {
					t.Errorf("says %q", s)
				}
			}
			if t.Failed() {
				t.Log(out)
			}
		})
	}
}
