package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/store"
	"github.com/tattsun/collie/internal/term"
)

func TestOfficialCodexLink(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://auth.openai.com/codex/device":  true,
		"https://AUTH.openai.com/codex/device":  true,
		"https://chatgpt.com/share/abc":         false,
		"https://community.openai.com/t/1":      false,
		"http://auth.openai.com/codex/device":   false,
		"https://auth.openai.com.evil.example/": false,
		"https://evil.example/?u=openai.com":    false,
		"https://user@auth.openai.com/":         false,
		"https://auth.openai.com:8443/":         false,
		"":                                      false,
	} {
		if got := officialCodexLink(raw); got != want {
			t.Errorf("officialCodexLink(%q) = %v", raw, got)
		}
	}
}

// codexTestServer is a server with containers (and no podman: signing in
// with ChatGPT can't start there).
func codexTestServer(t *testing.T) (s *testServer, as func(uid string) reqOpt, sb *sandbox.Manager) {
	t.Helper()
	data := t.TempDir()
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	users, err := auth.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	owner, _ := users.EnsureBootstrapAdmin("admin")
	sb = sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: data})
	mgr := session.NewManager(session.Config{ClaudeBin: "/nonexistent/claude", CodexBin: "/nonexistent/codex", ProjectRoot: t.TempDir(), HostOwner: owner}, st, session.NewHub(), sb)
	t.Cleanup(mgr.Close)
	mgr.SetAccess(users)
	s = &testServer{Server: New(mgr, term.NewManager(), users, Options{Owner: owner, Token: "t"}), users: users, data: data, owner: owner}
	as = func(uid string) reqOpt {
		secret, err := users.NewSession(uid, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		return cookie(sessionCookie, secret)
	}
	return s, as, sb
}

// An OpenAI API key pasted in Account is the user's Codex login; the page
// sees what kind of login it is, never the key.
func TestCodexAPIKeyFromAccount(t *testing.T) {
	s, as, sb := codexTestServer(t)
	admin := as(s.owner)
	status := func() codexStatus {
		t.Helper()
		w := s.do("GET", "/api/me/codex", "", admin)
		var st codexStatus
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil {
			t.Fatalf("status: %d %s", w.Code, w.Body)
		}
		return st
	}
	if st := status(); st.Login != nil || st.Elsewise {
		t.Fatalf("before: %+v", st)
	}
	for _, bad := range []string{``, `sk-a b`, `"sk-x"`, strings.Repeat("x", maxCodexKey+1)} {
		if w := s.do("PUT", "/api/me/codex/key", `{"key":`+mustQuote(bad)+`}`, admin); w.Code != http.StatusBadRequest {
			t.Errorf("key %q: %d %s", bad, w.Code, w.Body)
		}
	}
	w := s.do("PUT", "/api/me/codex/key", `{"key":" OPENAI_API_KEY=sk-proj-secret123 "}`, admin)
	if w.Code != 200 || strings.Contains(w.Body.String(), "secret123") {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if st := status(); st.Login == nil || st.Login.Kind != "apiKey" {
		t.Fatalf("after: %+v", st)
	}
	if !sb.CodexLoggedIn(s.owner) {
		t.Fatal("no login for the agents")
	}
	w = s.do("GET", "/api/me", "", admin)
	if !strings.Contains(w.Body.String(), `"codexLoggedIn":true`) || !strings.Contains(w.Body.String(), `"kind":"apiKey"`) || strings.Contains(w.Body.String(), "secret123") {
		t.Fatalf("/api/me: %s", w.Body)
	}
	if w := s.do("DELETE", "/api/me/codex", "", admin); w.Code != 200 {
		t.Fatalf("sign out: %d %s", w.Code, w.Body)
	}
	if st := status(); st.Login != nil {
		t.Fatalf("signed out: %+v", st)
	}
}

// Signing in with ChatGPT says why it can't start, and is its starter's
// alone.
func TestCodexSignInWithoutPodman(t *testing.T) {
	s, as, _ := codexTestServer(t)
	admin := as(s.owner)
	bob, _ := s.users.CreateUser("bob", "Bob", false)
	w := s.do("POST", "/api/me/codex/login", "", admin)
	var l struct{ ID, State, Reason, Detail string }
	// The sign-in fails in the background at once: the answer may already
	// say so.
	if json.Unmarshal(w.Body.Bytes(), &l) != nil || l.ID == "" || (l.State != "starting" && l.State != "error") {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	if w := s.do("GET", "/api/me/codex/login/"+l.ID, "", as(bob.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("bob sees it: %d", w.Code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for l.State == "starting" && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		w = s.do("GET", "/api/me/codex/login/"+l.ID, "", admin)
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil {
			t.Fatalf("poll: %d %s", w.Code, w.Body)
		}
	}
	if l.State != "error" || l.Reason != "setup" || !strings.Contains(l.Detail, "podman") {
		t.Fatalf("ended: %+v", l)
	}
	if w := s.do("DELETE", "/api/me/codex/login/"+l.ID, "", admin); w.Code != 200 {
		t.Fatalf("cancel: %d", w.Code)
	}
	if w := s.do("GET", "/api/me/codex/login/"+l.ID, "", admin); w.Code != http.StatusNotFound {
		t.Fatalf("after cancel: %d", w.Code)
	}
}

func mustQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
