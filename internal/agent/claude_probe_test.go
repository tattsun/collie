package agent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What Claude Code 2.1.353 answered a probe, signed in to nothing (its
// commands and most other keys left out).
const probeAnswer = `{"type":"control_response","response":{"subtype":"success","request_id":"collie-models","response":{"commands":[{"name":"compact","description":"Free up context"}],` +
	`"models":[` +
	`{"value":"default","resolvedModel":"claude-opus-5-5","displayName":"Default (recommended)","description":"Use the default model (currently Opus 5.5) · $4/$20 per Mtok","supportedEffortLevels":["low","medium","high","xhigh","max"]},` +
	`{"value":"opus","resolvedModel":"claude-opus-5-5","displayName":"Opus","description":"Opus 5.5 · For complex work and everyday tasks · $4/$20 per Mtok"},` +
	`{"value":"fable","resolvedModel":"claude-fable-5-2","displayName":"Fable","description":"Fable 5.2 · For your toughest challenges · $8/$40 per Mtok"},` +
	`{"value":"sonnet","resolvedModel":"claude-sonnet-5-5","displayName":"Sonnet","description":"Sonnet 5.5 · Most efficient for simpler tasks · $2/$10 per Mtok"},` +
	`{"value":"haiku","resolvedModel":"claude-haiku-5-5","displayName":"Haiku","description":"Haiku 5.5 · Fastest for quick answers · $0.10/$0.50 per Mtok"}],` +
	`"account":{"tokenSource":"none","apiProvider":"firstParty"},"claude_code_version":"2.1.353"}}}`

func TestParseClaudeProbe(t *testing.T) {
	caps, err := ParseClaudeProbe([]byte("not json\n" + `{"type":"control_response","response":{"subtype":"success","request_id":"other","response":{}}}` + "\n" + probeAnswer + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if caps.Version != "2.1.353" || caps.Commands != nil {
		t.Errorf("version %q, commands %v", caps.Version, caps.Commands)
	}
	var got []string
	for _, mo := range caps.Models {
		got = append(got, mo.ID+"="+mo.Label)
	}
	want := []string{"default=Default (recommended)", "opus=Opus 5.5", "fable=Fable 5.2", "sonnet=Sonnet 5.5", "haiku=Haiku 5.5"}
	if !slices.Equal(got, want) {
		t.Errorf("models %v, want %v", got, want)
	}
	for _, bad := range []string{"", "{}\n", `{"type":"control_response","response":{"subtype":"error","request_id":"collie-models","error":"boom"}}`,
		`{"type":"control_response","response":{"subtype":"success","request_id":"collie-models","response":{"models":[]}}}`} {
		if _, err := ParseClaudeProbe([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// The picker shows which model each alias is now; names that aren't a
// family and a version stay as Claude Code gives them.
func TestClaudeModelLabel(t *testing.T) {
	for _, c := range []struct{ name, desc, want string }{
		{"Opus", "Opus 5.5 · For complex work and everyday tasks", "Opus 5.5"},
		{"Opus", "Opus 5.6 · For complex work", "Opus 5.6"},
		{"Haiku", "Haiku 5.5 · Fastest for quick answers · $0.10/$0.50 per Mtok", "Haiku 5.5"},
		{"Default (recommended)", "Opus 5.5 · For complex work and everyday tasks", "Default (recommended)"},
		{"Default (recommended)", "Use the default model (currently Opus 5.5)", "Default (recommended)"},
		{"Opus 4.1", "Opus 4.1 · Legacy", "Opus 4.1"},
		{"Sonnet 4.6 (1M context)", "Sonnet 4.6 for long sessions", "Sonnet 4.6 (1M context)"},
		{"Sonnet 5.5", "Custom Sonnet model (global.anthropic.claude-sonnet-5-5)", "Sonnet 5.5"},
		{"my-gateway-model", "Custom model (my-gateway-model)", "my-gateway-model"},
		{"Opus", "Opus for everything · x", "Opus"},
		{"Opus", "", "Opus"},
		{"", "5.5 · x", ""},
	} {
		if got := claudeModelLabel(c.name, c.desc); got != c.want {
			t.Errorf("%q, %q: %q, want %q", c.name, c.desc, got, c.want)
		}
	}
}

// fakeClaude writes a claude that records its arguments, environment and
// input in dir, then answers with answer (a shell command).
func fakeClaude(t *testing.T, dir, answer string) string {
	t.Helper()
	bin := filepath.Join(dir, "claude")
	script := "#!/bin/sh\nd='" + dir + "'\nprintf '%s\\n' \"$@\" > \"$d/args\"\nenv > \"$d/env\"\npwd > \"$d/pwd\"\ncat > \"$d/stdin\"\n" + answer + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// A probe runs Claude Code signed in to nothing, in a folder of its own it
// removes, and only asks initialize: whatever reaches Claude in Collie's
// environment stays out, and nothing that starts a turn is sent.
func TestProbeClaudeSignedInToNothing(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	for _, k := range []string{"ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_AUTH_TOKEN", "AWS_BEARER_TOKEN_BEDROCK", "AWS_SECRET_ACCESS_KEY"} {
		t.Setenv(k, "secret-"+k)
	}
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "real-claude"))
	dir := t.TempDir()
	bin := fakeClaude(t, dir, "printf '%s\\n' '"+probeAnswer+"'")
	caps, err := ProbeClaude(t.Context(), bin)
	if err != nil {
		t.Fatal(err)
	}
	if len(caps.Models) != 5 || caps.Version != "2.1.353" {
		t.Errorf("caps: %+v", caps)
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}
	if got := strings.Fields(read("args")); !slices.Equal(got, ClaudeProbeArgs) {
		t.Errorf("args %v", got)
	}
	if got := read("stdin"); got != ClaudeProbeInput || strings.Contains(got, `"type":"user"`) {
		t.Errorf("stdin %q", got)
	}
	env := read("env")
	for _, k := range []string{"ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_AUTH_TOKEN", "AWS_BEARER_TOKEN_BEDROCK", "AWS_SECRET_ACCESS_KEY", "CLAUDE_CODE_USE_BEDROCK", "secret-"} {
		if strings.Contains(env, k) {
			t.Errorf("the probe got %s:\n%s", k, env)
		}
	}
	home := ""
	for _, l := range strings.Split(env, "\n") {
		if v, ok := strings.CutPrefix(l, "HOME="); ok {
			home = v
		}
	}
	if !strings.HasPrefix(home, tmp+string(filepath.Separator)) || strings.TrimSpace(read("pwd")) != home {
		t.Errorf("HOME %q, in %q (TMPDIR %s)", home, read("pwd"), tmp)
	}
	for _, want := range []string{"CLAUDE_CONFIG_DIR=" + filepath.Join(home, ".claude"), "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1", "PATH=" + os.Getenv("PATH")} {
		if !strings.Contains(env, want+"\n") {
			t.Errorf("no %s in\n%s", want, env)
		}
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Errorf("the probe's folder is still there: %v", err)
	}
}

func TestProbeClaudeFails(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	bin := fakeClaude(t, t.TempDir(), "echo 'Error: something broke' >&2; exit 3")
	if _, err := ProbeClaude(t.Context(), bin); err == nil || !strings.Contains(err.Error(), "something broke") {
		t.Errorf("err %v", err)
	}
	// One that hangs ends with its context, with what it started.
	bin = fakeClaude(t, t.TempDir(), "sleep 30 & sleep 30")
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := ProbeClaude(ctx, bin); err == nil {
		t.Error("no error")
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %s", d)
	}
}

func TestClaudeVersion(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	dir := t.TempDir()
	bin := fakeClaude(t, dir, "echo '2.1.400 (Claude Code)'")
	v, err := ClaudeVersion(t.Context(), bin)
	if err != nil || v != "2.1.400" {
		t.Errorf("%q, %v", v, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "args")); strings.TrimSpace(string(b)) != "--version" {
		t.Errorf("args %q", b)
	}
	if v, err := ClaudeVersion(t.Context(), fakeClaude(t, t.TempDir(), "echo hello")); err == nil {
		t.Errorf("%q from hello", v)
	}
	for in, want := range map[string]string{"2.1.353 (Claude Code)\n": "2.1.353", "v1.0.0-beta.1": "1.0.0-beta.1", "Claude Code 2.1": ""} {
		if got := ClaudeVersionIn(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
