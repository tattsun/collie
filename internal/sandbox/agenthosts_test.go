package sandbox

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/egress"
	"github.com/tattsun/collie/internal/model"
)

// Google's names reach every Google service through its front (Cloud
// Storage among them), so only a container whose user has Antigravity or
// Vertex AI set up gets them; a walled Home off the internet only while
// an Antigravity sign-in runs there.
func TestGoogleHostsOnlyWhereGoogleIsUsed(t *testing.T) {
	m := newTestManager(t)
	m.egress = egress.NewProxy()
	m.SetNetRules(nil)
	google := func(pid, uid string) bool {
		return egress.Allowed(m.egress.Extra(pid, uid), "oauth2.googleapis.com", 443)
	}
	if google("p1", "u1") {
		t.Fatal("Google's names without Antigravity")
	}
	if err := m.SaveAntigravityKey("u1", "AIza-test-key-123456"); err != nil {
		t.Fatal(err)
	}
	if !google("p1", "u1") || google("p1", "u2") {
		t.Errorf("Antigravity with a key: u1 %v, u2 %v", google("p1", "u1"), google("p1", "u2"))
	}
	if egress.Allowed(m.egress.Extra("p1", "u1"), "storage.googleapis.com", 443) {
		t.Error("Cloud Storage by name")
	}
	// The key is for the default paddock: not a project in another one.
	m.SetPaddockOf(func(pid string) string {
		if pid == "pa" || pid == "ha" {
			return "pdA"
		}
		return ""
	})
	if google("pa", "u1") {
		t.Error("another paddock's project got Google's names for the default paddock's sign-in")
	}
	// Claude Code on Vertex AI, or a Gemini key in the environment.
	for _, env := range []string{"CLAUDE_CODE_USE_VERTEX=1\n", "GEMINI_API_KEY=x\n"} {
		dir := filepath.Dir(m.UserEnvPath("u3"))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(m.UserEnvPath("u3"))
		if err := os.WriteFile(m.UserEnvPath("u3"), []byte(env), 0o600); err != nil {
			t.Fatal(err)
		}
		if !google("p1", "u3") {
			t.Errorf("%s: no Google names", strings.TrimSpace(env))
		}
	}
	// A walled Home off the internet: only while a sign-in runs there.
	if err := m.SaveAntigravityKeyFor(SignIns{User: "u1", Paddock: "pdA"}, "AIza-test-key-654321"); err != nil {
		t.Fatal(err)
	}
	m.SetWalled(func(pid string) bool { return pid == "ha" })
	if !google("pa", "u1") || google("ha", "u1") {
		t.Errorf("pdA's sign-in: project %v, walled Home %v", google("pa", "u1"), google("ha", "u1"))
	}
	agyLoginsMu.Lock()
	agyLogins["ha/u1"] = time.Now() // (as ReadyAntigravityLogin notes it)
	agyLoginsMu.Unlock()
	t.Cleanup(func() { m.endAntigravityLogin("ha", "u1") })
	if !google("ha", "u1") || google("ha", "u2") {
		t.Errorf("during a sign-in: u1 %v, u2 %v", google("ha", "u1"), google("ha", "u2"))
	}
	m.endAntigravityLogin("ha", "u1")
	if google("ha", "u1") {
		t.Error("after the sign-in ended")
	}
}

// Containers on an allowlist get the browsers' policy that turns off
// Encrypted Client Hello (which the proxy refuses, decoy or not),
// read-only where Chrome for Testing, Chrome and Chromium look.
func TestBrowserPolicyOnAnAllowlist(t *testing.T) {
	m := newTestManager(t)
	m.egress = egress.NewProxy()
	p := model.Project{ID: "pl", Path: t.TempDir(), Runtime: "container", Network: model.NetAllowlist}
	sp := Spec{Project: p, UserID: "u1", CollieBin: "/bin/true"}
	if err := m.prepareNetwork(&sp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.egress.Close("pl", "") })
	args := strings.Join(m.networkArgs(p, "u1"), " ")
	for _, d := range browserPolicyMounts {
		if !strings.Contains(args, m.walledPolicyDir("browser")+":"+d+":ro") {
			t.Errorf("no policy at %s: %s", d, args)
		}
	}
	b, err := os.ReadFile(filepath.Join(m.walledPolicyDir("browser"), "collie.json"))
	if err != nil || !strings.Contains(string(b), `"EncryptedClientHelloEnabled": false`) {
		t.Errorf("policy: %q %v", b, err)
	}
	if args := m.networkArgs(model.Project{ID: "pi"}, "u1"); slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "policies/managed") }) {
		t.Errorf("a container on the internet got the browser policy: %v", args)
	}
}
