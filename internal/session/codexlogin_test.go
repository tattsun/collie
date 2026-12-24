package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// OpenAI refusing a Codex agent's login marks that login refused, and
// only that one: a login written since the agent started is another, and
// the agent starts again with it before its next message.
func TestCodexRefusedAndRenewed(t *testing.T) {
	m := newHomeTestManager(t)
	m.sb = sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: m.st.Dir()})
	changed := 0
	m.CodexChanged = func(string) { changed++ }
	auth := filepath.Join(m.sb.CodexAuthDir("alice"), "auth.json")
	rewrite := func(key string, at time.Time) int64 {
		t.Helper()
		if err := m.sb.SaveCodexAPIKey("alice", key); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(auth, at, at); err != nil {
			t.Fatal(err)
		}
		return m.codexLoginAt(sandbox.SignIns{User: "alice"})
	}

	if n := m.codexRefused(sandbox.SignIns{User: "alice"}, 0); n != noticeCodexNotSignedIn || changed != 0 {
		t.Fatalf("no login: %q", n)
	}
	t0 := time.Now().Add(-time.Hour)
	at := rewrite("sk-old", t0)
	if n := m.codexRefused(sandbox.SignIns{User: "alice"}, at); n != "" || changed != 1 {
		t.Fatalf("refused: %q, %d", n, changed)
	}
	if l, _ := m.sb.CodexLoginOf("alice"); !l.Refused {
		t.Fatal("not marked")
	}
	// Signed in again while an agent kept the old login.
	now := rewrite("sk-new", t0.Add(time.Minute))
	if n := m.codexRefused(sandbox.SignIns{User: "alice"}, at); n != noticeCodexChanged || changed != 1 {
		t.Fatalf("an agent's old login: %q, %d", n, changed)
	}
	if l, _ := m.sb.CodexLoginOf("alice"); l.Refused {
		t.Fatal("the new login marked refused")
	}

	m.st.PutSession(model.Session{ID: "s1", ProjectID: "p", Owner: "alice", Agent: "codex", Status: model.StatusIdle})
	r := newRuntime(m, "s1")
	if r.renewForCodex() {
		t.Fatal("not one of Codex's in a container")
	}
	r.codexOwn, r.codexAt = true, now
	if r.renewForCodex() {
		t.Fatal("the login it has")
	}
	r.codexAt = at
	m.updateSession("s1", func(s *model.Session) { s.Status = model.StatusRunning })
	if r.renewForCodex() {
		t.Fatal("while it works")
	}
	m.updateSession("s1", func(s *model.Session) { s.Status = model.StatusIdle })
	if !r.renewForCodex() {
		t.Fatal("not renewed for the new login")
	}
	if err := m.sb.CodexLogout("alice"); err != nil {
		t.Fatal(err)
	}
	r.codexAt = now
	if !r.renewForCodex() {
		t.Fatal("not renewed after signing out")
	}
}

// In a paddock, a Codex agent with no login there, or whose login OpenAI
// refused, is told to sign in on the paddock's page; the refusal marks the
// login for that paddock only.
func TestCodexRefusedInPaddock(t *testing.T) {
	m := newHomeTestManager(t)
	m.sb = sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: m.st.Dir()})
	own, inA, inB := sandbox.SignIns{User: "alice"}, sandbox.SignIns{User: "alice", Paddock: "pdA"}, sandbox.SignIns{User: "alice", Paddock: "pdB"}
	if err := m.sb.SaveCodexAPIKeyFor(own, "sk-own"); err != nil {
		t.Fatal(err)
	}
	if n := m.codexRefused(inA, 0); n != noticeCodexNotSignedInIn {
		t.Fatalf("no login in pdA (alice has her own): %q", n)
	}
	for _, s := range []sandbox.SignIns{inA, inB} {
		if err := m.sb.SaveCodexAPIKeyFor(s, "sk-"+s.Paddock); err != nil {
			t.Fatal(err)
		}
	}
	if n := m.codexRefused(inA, m.codexLoginAt(inA)); n != noticeCodexRefusedIn {
		t.Fatalf("refused in pdA: %q", n)
	}
	if l, _ := m.sb.CodexLoginFor(inA); !l.Refused {
		t.Error("pdA's login not marked")
	}
	for _, s := range []sandbox.SignIns{own, inB} {
		if l, _ := m.sb.CodexLoginFor(s); l.Refused {
			t.Errorf("%q's login marked refused for pdA's", s.Paddock)
		}
	}
	if n := m.codexRefused(own, m.codexLoginAt(own)); n != "" {
		t.Errorf("refused outside paddocks: %q", n)
	}
	if l, _ := m.sb.CodexLoginFor(inB); l.Refused {
		t.Error("pdB's login marked refused for alice's own")
	}
}
