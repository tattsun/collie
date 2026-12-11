package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// An agent of a host-run project gets its starter's Claude account and
// environment from Collie, as in a container, over the server's own; not
// someone else's.
func TestHostRunAgentGetsCollieEnv(t *testing.T) {
	m := newHomeTestManager(t)
	m.SetAccess(allAdmins{})
	m.sb = sandbox.New(sandbox.Config{DataDir: m.st.Dir()})
	log := filepath.Join(t.TempDir(), "env")
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nenv > '"+log+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.cfg.ClaudeBin = bin
	if _, err := m.sb.SaveSubscriptionToken("alice", "", "", "sk-ant-oat01-alice", false); err != nil {
		t.Fatal(err)
	}
	if err := m.SetUserEnv("alice", "GH_TOKEN=github_pat_alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.sb.SaveSubscriptionToken("bob", "", "", "sk-ant-oat01-bob", false); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"alice", "bob"} {
		m.st.PutProject(model.Project{ID: "ph-" + u, Name: "host", Path: t.TempDir(), OwnerUser: u, Runtime: "host"})
	}
	started := func(sid, owner string) string {
		t.Helper()
		_ = os.Remove(log)
		m.st.PutSession(model.Session{ID: sid, ProjectID: "ph-" + owner, Owner: owner, Agent: "claude", Cwd: t.TempDir()})
		r, err := m.runtime(sid)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.startDriver(false); err == nil {
			t.Fatal("the fake agent started")
		}
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatalf("the agent did not run: %v", err)
		}
		return string(b)
	}
	env := started("s-alice", "alice")
	for _, want := range []string{"CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-alice\n", "GH_TOKEN=github_pat_alice\n", "GIT_CONFIG_KEY_0=credential.https://github.com.helper\n", "NO_COLOR=1\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("alice's host-run agent lacks %q:\n%s", want, env)
		}
	}
	if strings.Contains(env, "bob") {
		t.Errorf("alice's agent got bob's account:\n%s", env)
	}
	if env := started("s-bob", "bob"); !strings.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-bob\n") || strings.Contains(env, "alice") {
		t.Errorf("bob's host-run agent:\n%s", env)
	}
}
