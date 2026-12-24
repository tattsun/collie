package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/store"
)

func opts(ids ...string) []model.ModelOpt {
	out := make([]model.ModelOpt, len(ids))
	for i, id := range ids {
		out[i] = model.ModelOpt{ID: id, Label: id}
	}
	return out
}

func TestVersionLess(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"2.1.9", "2.1.10", true}, {"2.1.10", "2.1.9", false}, {"2.1.353", "2.1.353", false},
		{"2.0.99", "2.1.0", true}, {"3.0.0", "2.9.9", false}, {"", "2.1.0", true},
		{"", "", false}, {"2.1.0", "", false}, {"2.1.0", "weird", false}, {"weird", "2.1.0", false},
		{"2.1.353-beta", "2.1.354", true},
	} {
		if got := versionLess(c.a, c.b); got != c.want {
			t.Errorf("versionLess(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// The probe of a newer Claude Code stands in for a user's list only when
// it loses nothing the user could choose: Anthropic's API lists the same
// IDs for every account, Bedrock and Vertex list their own.
func TestAgentCapsForNewerProbe(t *testing.T) {
	m, _ := newTestManager(t)
	newer := []model.ModelOpt{{ID: "default", Label: "Default (recommended)"}, {ID: "opus", Label: "Opus 5.6"}, {ID: "fable", Label: "Fable 5.2"}, {ID: "sonnet", Label: "Sonnet 5.5"}, {ID: "haiku", Label: "Haiku 5.5"}}
	m.probed = map[string]model.Caps{"claude": {Models: newer, Version: "2.1.400"}}
	cmds := []model.Command{{Name: "my-cmd"}}
	m.reportCaps("sub", "claude", model.Caps{Models: opts("default", "opus", "sonnet", "haiku"), Commands: cmds, Version: "2.1.353"})
	m.reportCaps("same", "claude", model.Caps{Models: opts("default", "opus", "sonnet"), Version: "2.1.400"})
	m.reportCaps("ahead", "claude", model.Caps{Models: opts("default", "opus"), Version: "2.1.401"})
	m.reportCaps("legacy", "claude", model.Caps{Models: opts("opus", "sonnet")})
	m.reportCaps("bedrock", "claude", model.Caps{Models: opts("default", "jp.anthropic.claude-opus-5-5", "haiku"), Version: "2.1.353"})
	m.reportCaps("vertex", "claude", model.Caps{Models: opts("default", "claude-opus-5-5"), Version: "2.1.353"})
	m.reportCaps("custom", "claude", model.Caps{Models: opts("default", "opus", "my-gateway-model"), Version: "2.1.353"})

	for uid, probe := range map[string]bool{"sub": true, "legacy": true, "nobody": true, "same": false, "ahead": false, "bedrock": false, "vertex": false, "custom": false} {
		got := m.AgentCapsFor(uid)["claude"]
		if isProbe := len(got.Models) == len(newer) && got.Models[1].Label == "Opus 5.6"; isProbe != probe {
			t.Errorf("%s: shown the probe's list %v, want %v (%+v)", uid, isProbe, probe, got.Models)
		}
		if probe && uid != "nobody" && got.Version != "2.1.400" {
			t.Errorf("%s: version %q", uid, got.Version)
		}
	}
	// The user's own commands stay theirs.
	if got := m.AgentCapsFor("sub")["claude"].Commands; len(got) != 1 || got[0].Name != "my-cmd" {
		t.Errorf("commands %+v", got)
	}
	// A probe that says no version stands in for nothing (Codex's).
	m.probed["codex"] = model.Caps{Models: opts("gpt-6")}
	m.reportCaps("sub", "codex", model.Caps{Models: opts("gpt-5")})
	if got := m.AgentCapsFor("sub")["codex"].Models; len(got) != 1 || got[0].ID != "gpt-5" {
		t.Errorf("codex %+v", got)
	}
}

// fakeClaudeBin is a claude that says the version in dir/version, answers
// a probe as that version (or fails while dir/fail exists), and counts
// the probes in dir/probes.
func fakeClaudeBin(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "claude")
	script := `#!/bin/sh
d='` + dir + `'
v=$(cat "$d/version")
if [ "$1" = --version ]; then echo "$v (Claude Code)"; exit 0; fi
echo x >> "$d/probes"
env > "$d/env"
cat > "$d/stdin"
[ -e "$d/fail" ] && { echo 'Error: broken' >&2; exit 1; }
printf '%s\n' '{"type":"control_response","response":{"subtype":"success","request_id":"collie-models","response":{"models":[{"value":"default","displayName":"Default (recommended)","description":"x"},{"value":"opus","displayName":"Opus","description":"Opus '"$v"' · For complex work"}],"claude_code_version":"'"$v"'"}}}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func setFile(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func probes(dir string) int {
	b, _ := os.ReadFile(filepath.Join(dir, "probes"))
	return strings.Count(string(b), "x")
}

// Where agents run on this machine (the desktop app, a Mac), Collie asks
// its Claude Code for the models, and again once it says it is another
// version; everyone's clients hear of it.
func TestProbeClaudeOnThisMachine(t *testing.T) {
	m, _ := newTestManager(t)
	dir := t.TempDir()
	m.cfg.ClaudeBin = fakeClaudeBin(t, dir)
	setFile(t, filepath.Join(dir, "version"), "5.5.0")
	t.Setenv("ANTHROPIC_API_KEY", "sk-must-not-reach-the-probe")
	alice := NewClient("alice", "h", func() {})
	m.hub.Add(alice)

	m.probeClaude()
	got := m.AgentCapsFor("alice")["claude"]
	if got.Version != "5.5.0" || len(got.Models) != 2 || got.Models[1].Label != "Opus 5.5.0" {
		t.Fatalf("after the probe: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "env")); strings.Contains(string(b), "sk-must-not") {
		t.Error("the probe got the API key")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "stdin")); string(b) != agent.ClaudeProbeInput {
		t.Errorf("the probe was sent %q", b)
	}
	var saved map[string]model.Caps
	b, _ := os.ReadFile(m.probedPath())
	if json.Unmarshal(b, &saved) != nil || saved["claude"].Version != "5.5.0" {
		t.Errorf("probed-caps.json: %s", b)
	}
	if s := drainClient(alice); !strings.Contains(s, `"agentcaps"`) || !strings.Contains(s, "Opus 5.5.0") {
		t.Errorf("alice's client: %s", s)
	}

	// The same version: only asked its version.
	m.checkClaude()
	if n := probes(dir); n != 1 {
		t.Errorf("%d probes for one version", n)
	}
	// Updated: asked again, and alice's older list of her own gives way.
	m.reportCaps("alice", "claude", model.Caps{Models: opts("default", "opus"), Version: "5.5.0"})
	setFile(t, filepath.Join(dir, "version"), "5.6.0")
	m.checkClaude()
	if got := m.AgentCapsFor("alice")["claude"]; probes(dir) != 2 || got.Version != "5.6.0" || got.Models[1].Label != "Opus 5.6.0" {
		t.Errorf("after the update (%d probes): %+v", probes(dir), got)
	}
	// A version whose probe fails is not asked again and again.
	setFile(t, filepath.Join(dir, "version"), "5.7.0")
	setFile(t, filepath.Join(dir, "fail"), "")
	m.checkClaude()
	m.checkClaude()
	if n := probes(dir); n != 3 {
		t.Errorf("%d probes, want 3", n)
	}
	if got := m.AgentCapsFor("alice")["claude"]; got.Version != "5.6.0" {
		t.Errorf("after a failed probe: %+v", got)
	}
	// Not installed: nothing.
	m.cfg.ClaudeBin = filepath.Join(dir, "none")
	m.probeClaude()
	m.checkClaude()
}

func drainClient(c *Client) string {
	var all []string
	for len(c.Send) > 0 {
		all = append(all, string(<-c.Send))
	}
	return strings.Join(all, "\n")
}

// podmanForProbe is a podman whose agent image exists unless dir/no-image
// does, and whose `run` records its arguments and input and prints
// dir/answer.
func podmanForProbe(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "podman")
	script := `#!/bin/sh
d='` + dir + `'
while [ $# -gt 0 ]; do case "$1" in --*) shift ;; *) break ;; esac; done
case "$1 $2" in
"image exists") [ -e "$d/no-image" ] && exit 1; exit 0 ;;
esac
case "$*" in *collie-opencode-providers-*) exit 1 ;; esac # (Collie's other probe)
if [ "$1" = run ]; then
  printf '%s\n' "$@" > "$d/run-args"
  cat > "$d/stdin"
  cat "$d/answer"
fi
exit 0
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func probeAnswer(version, opus string) string {
	return `{"type":"control_response","response":{"subtype":"success","request_id":"collie-models","response":{"models":[{"value":"opus","displayName":"Opus","description":"` + opus + ` · x"}],"claude_code_version":"` + version + `"}}}` + "\n"
}

// Where agents run in containers, Collie asks the agent image's Claude
// Code when it starts and after each build of the image, in a throwaway
// container without network, mounts or anyone's variables.
func TestProbeClaudeInImage(t *testing.T) {
	dir := t.TempDir()
	setFile(t, filepath.Join(dir, "answer"), probeAnswer("2.1.353", "Opus 5.5"))
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sb := sandbox.New(sandbox.Config{Podman: podmanForProbe(t, dir), DataDir: st.Dir()})
	if !sb.Available() {
		t.Skip("isolation is not supported here")
	}
	m := NewManager(Config{ClaudeBin: "/nonexistent/claude", CodexBin: "/nonexistent/codex", ProjectRoot: t.TempDir()}, st, NewHub(), sb)
	closeAtEnd(t, m)
	waitVersion := func(want string) model.Caps {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			got := m.AgentCapsFor("alice")["claude"]
			if got.Version == want || time.Now().After(deadline) {
				return got
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if got := waitVersion("2.1.353"); len(got.Models) != 1 || got.Models[0].Label != "Opus 5.5" {
		t.Fatalf("at start: %+v", got)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "run-args"))
	args := string(b)
	for _, want := range []string{"--network\nnone\n", "\nclaude \"$@\"\n", "\n-p\n", "\n--input-format\nstream-json\n", "HOME=/tmp/collie-models\n", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1\n"} {
		if !strings.Contains(args, want) && !strings.Contains(args, strings.TrimPrefix(want, "\n")) {
			t.Errorf("no %q in podman run's arguments:\n%s", want, args)
		}
	}
	for _, bad := range []string{"--env-file", "\n-v\n", "--mount", "pasta", "slirp"} {
		if strings.Contains(args, bad) {
			t.Errorf("%q in podman run's arguments:\n%s", bad, args)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "stdin")); string(b) != agent.ClaudeProbeInput {
		t.Errorf("the probe was sent %q", b)
	}
	// Rebuilt with a newer Claude Code.
	setFile(t, filepath.Join(dir, "answer"), probeAnswer("2.1.400", "Opus 5.6"))
	if sb.OnBuilt == nil {
		t.Fatal("no OnBuilt")
	}
	sb.OnBuilt()
	if got := waitVersion("2.1.400"); got.Models[0].Label != "Opus 5.6" {
		t.Errorf("after the build: %+v", got)
	}
}

// Before the image is built there is nothing to ask (its build does, when
// it is done).
func TestProbeClaudeWaitsForTheImage(t *testing.T) {
	dir := t.TempDir()
	setFile(t, filepath.Join(dir, "no-image"), "")
	m, _ := newTestManager(t)
	m.sb = sandbox.New(sandbox.Config{Podman: podmanForProbe(t, dir), DataDir: m.st.Dir()})
	if !m.sb.Available() {
		t.Skip("isolation is not supported here")
	}
	m.cfg.ClaudeBin = fakeClaudeBin(t, dir) // (not this machine's: agents run in containers)
	setFile(t, filepath.Join(dir, "version"), "9.9.9")
	m.probeClaude()
	m.checkClaude()
	if _, err := os.Stat(filepath.Join(dir, "run-args")); err == nil {
		t.Error("probed an image that isn't built")
	}
	if n := probes(dir); n != 0 {
		t.Errorf("probed this machine's claude %d times", n)
	}
	if got := m.AgentCapsFor("alice")["claude"]; len(got.Models) > 0 {
		t.Errorf("models %+v", got)
	}
}
