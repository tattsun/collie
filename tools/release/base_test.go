package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// base.sh, with a docker that gives one answer after another about the image
// it is asked for (the last one stays).
func TestBaseScript(t *testing.T) {
	needs(t, "jq")
	const definition = "FROM ubuntu\n"
	sum := sha256.Sum256([]byte(definition))
	hash := hex.EncodeToString(sum[:])[:12]
	digest := "sha256:" + strings.Repeat("a", 64)
	image := "ghcr.io/acme/collie-agent-base@" + digest
	index := func(digest string, archs ...string) string {
		var m []string
		for _, a := range archs {
			m = append(m, `{"platform":{"os":"linux","architecture":"`+a+`"}}`)
		}
		return `{"digest":"` + digest + `","manifests":[` + strings.Join(m, ",") + `]}`
	}
	good := index(digest, "arm64", "amd64")
	for _, tt := range []struct {
		name    string
		pin     string
		answers []string // "": none
		asked   int
		fails   string // what it says when it fails; "": it prints the image
	}{
		{"recorded", "# about it\n" + hash + " " + digest + "\n", []string{good}, 1, ""},
		{"the registry answers later", hash + " " + digest, []string{"", "", good}, 3, ""},
		{"the registry doesn't answer", hash + " " + digest, []string{""}, 5, "can't read " + image},
		{"recorded for another definition", "0123456789ab " + digest, []string{good}, 0, "build a new base first"},
		{"no digest", hash + " latest", []string{good}, 0, "must hold one line"},
		{"two lines", hash + " " + digest + "\n" + hash + " " + digest, []string{good}, 0, "must hold one line"},
		{"nothing", "# about it\n", []string{good}, 0, "must hold one line"},
		{"another image", hash + " " + digest, []string{index("sha256:"+strings.Repeat("b", 64), "amd64", "arm64")}, 1, "another digest"},
		{"one architecture", hash + " " + digest, []string{index(digest, "amd64")}, 1, "has platforms: linux/amd64"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, bin := t.TempDir(), t.TempDir()
			script, err := os.ReadFile("base.sh")
			if err != nil {
				t.Fatal(err)
			}
			for name, content := range map[string]string{
				"tools/release/base.sh":                     string(script),
				"internal/sandbox/base.pin":                 tt.pin,
				"internal/sandbox/image/base/Containerfile": definition,
			} {
				p := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for i, a := range tt.answers {
				os.WriteFile(filepath.Join(bin, fmt.Sprint(i+1)), []byte(a), 0o600)
			}
			fake(t, bin, "docker", fmt.Sprintf(`[ "$*" = "buildx imagetools inspect %s --format {{json .Manifest}}" ] || { echo "asked: $*" >&2; exit 9; }
echo . >> %[2]s/asked
n="$(grep -c . %[2]s/asked)"
[ "$n" -le %[3]d ] || n=%[3]d
[ -s "%[2]s/$n" ] || { echo "HTTP 502" >&2; exit 1; }
cat "%[2]s/$n"
`, image, bin, len(tt.answers)))
			fake(t, bin, "sleep", "")
			cmd := exec.Command("/bin/bash", filepath.Join(dir, "tools/release/base.sh"), "Acme")
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
			var stderr strings.Builder
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			asked, _ := os.ReadFile(filepath.Join(bin, "asked"))
			if n := strings.Count(string(asked), "\n"); n != tt.asked {
				t.Errorf("asked %d times, want %d", n, tt.asked)
			}
			if tt.fails == "" && (err != nil || string(out) != image+"\n") {
				t.Errorf("got %q, %v", out, err)
			}
			if tt.fails != "" && (err == nil || len(out) > 0 || !strings.Contains(stderr.String(), tt.fails)) {
				t.Errorf("want it to fail and say %q, got %q, %v", tt.fails, out, err)
			}
			if t.Failed() {
				t.Logf("%s", stderr.String())
			}
		})
	}
}

// fake puts a bash script named name into dir, for a script's PATH.
func fake(t *testing.T, dir, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/bash\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
}

// needs skips a test of a script where a program it uses isn't installed.
// The Release workflow's runners have them.
func needs(t *testing.T, programs ...string) {
	t.Helper()
	for _, p := range programs {
		if _, err := exec.LookPath(p); err != nil {
			t.Skipf("%s isn't installed", p)
		}
	}
}
