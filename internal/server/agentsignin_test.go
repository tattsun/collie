package server

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestOfficialGoogleLink(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://accounts.google.com/o/oauth2/auth?client_id=x&redirect_uri=https%3A%2F%2Fantigravity.google%2Foauth-callback": true,
		"https://ACCOUNTS.google.com/o/oauth2/v2/auth?redirect_uri=https://antigravity.google/oauth-callback":                  true,
		"https://accounts.google.com/o/oauth2/auth?redirect_uri=https%3A%2F%2Fevil.example%2F":                                 false,
		"https://accounts.google.com/o/oauth2/auth":                                                                            false,
		"https://accounts.google.com/signin?redirect_uri=https://antigravity.google/oauth-callback":                            false,
		"http://accounts.google.com/o/oauth2/auth":                                                                             false,
		"https://accounts.google.com.evil.example/":                                                                            false,
		"https://evil.example/?u=accounts.google.com":                                                                          false,
		"https://user@accounts.google.com/":                                                                                    false,
		"https://accounts.google.com:8443/":                                                                                    false,
		"https://docs.google.com/document/d/1":                                                                                 false,
		"":                                                                                                                     false,
	} {
		if got := officialGoogleLink(raw); got != want {
			t.Errorf("officialGoogleLink(%q) = %v", raw, got)
		}
	}
}

// A Gemini API key pasted in Account is the user's Antigravity sign-in;
// the page sees what kind it is, never the key.
func TestAntigravityKeyFromAccount(t *testing.T) {
	s, as, sb := codexTestServer(t)
	admin := as(s.owner)
	status := func() antigravityStatus {
		t.Helper()
		w := s.do("GET", "/api/me/antigravity", "", admin)
		var st antigravityStatus
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil {
			t.Fatalf("status: %d %s", w.Code, w.Body)
		}
		return st
	}
	if st := status(); st.Login != nil || st.Elsewise {
		t.Fatalf("before: %+v", st)
	}
	for _, bad := range []string{``, `AIza b`, `"AIza"`, strings.Repeat("x", maxAgentKey+1)} {
		if w := s.do("PUT", "/api/me/antigravity/key", `{"key":`+mustQuote(bad)+`}`, admin); w.Code != http.StatusBadRequest {
			t.Errorf("key %q: %d %s", bad, w.Code, w.Body)
		}
	}
	w := s.do("PUT", "/api/me/antigravity/key", `{"key":" GEMINI_API_KEY=AIzaSecret123 "}`, admin)
	if w.Code != 200 || strings.Contains(w.Body.String(), "Secret123") {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if st := status(); st.Login == nil || st.Login.Kind != "apiKey" {
		t.Fatalf("after: %+v", st)
	}
	if l, ok := sb.AntigravityLoginOf(s.owner); !ok || l.Kind != "apiKey" {
		t.Fatal("no sign-in for the agents")
	}
	w = s.do("GET", "/api/me", "", admin)
	if !strings.Contains(w.Body.String(), `"antigravity":{"login":{"kind":"apiKey"`) || strings.Contains(w.Body.String(), "Secret123") {
		t.Fatalf("/api/me: %s", w.Body)
	}
	if w := s.do("DELETE", "/api/me/antigravity", "", admin); w.Code != 200 {
		t.Fatalf("sign out: %d %s", w.Code, w.Body)
	}
	if st := status(); st.Login != nil {
		t.Fatalf("signed out: %+v", st)
	}
}

// Signing in with Google says why it can't start, takes a code only when
// it waits for one, and is its starter's alone.
func TestAntigravitySignInWithoutPodman(t *testing.T) {
	s, as, _ := codexTestServer(t)
	admin := as(s.owner)
	bob, _ := s.users.CreateUser("bob", "Bob", false)
	w := s.do("POST", "/api/me/antigravity/login", "", admin)
	var l struct{ ID, State, Reason, Detail string }
	// The sign-in fails in the background at once: the answer may already
	// say so.
	if json.Unmarshal(w.Body.Bytes(), &l) != nil || l.ID == "" || (l.State != "starting" && l.State != "error") {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	if w := s.do("GET", "/api/me/antigravity/login/"+l.ID, "", as(bob.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("bob sees it: %d", w.Code)
	}
	if w := s.do("POST", "/api/me/antigravity/login/"+l.ID+"/code", `{"code":"x"}`, as(bob.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("bob gives it a code: %d", w.Code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for l.State == "starting" && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		w = s.do("GET", "/api/me/antigravity/login/"+l.ID, "", admin)
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil {
			t.Fatalf("poll: %d %s", w.Code, w.Body)
		}
	}
	if l.State != "error" || l.Reason != "setup" || !strings.Contains(l.Detail, "podman") {
		t.Fatalf("ended: %+v", l)
	}
	if w := s.do("POST", "/api/me/antigravity/login/"+l.ID+"/code", `{"code":"4/0Ab"}`, admin); w.Code != http.StatusConflict {
		t.Fatalf("code after it ended: %d %s", w.Code, w.Body)
	}
	if w := s.do("DELETE", "/api/me/antigravity/login/"+l.ID, "", admin); w.Code != 200 {
		t.Fatalf("cancel: %d", w.Code)
	}
	if w := s.do("GET", "/api/me/antigravity/login/"+l.ID, "", admin); w.Code != http.StatusNotFound {
		t.Fatalf("after cancel: %d", w.Code)
	}
}

// OpenCode's providers: keys added and removed from Account, never shown.
func TestOpenCodeFromAccount(t *testing.T) {
	s, as, sb := codexTestServer(t)
	admin := as(s.owner)
	status := func() openCodeStatus {
		t.Helper()
		w := s.do("GET", "/api/me/opencode", "", admin)
		var st openCodeStatus
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil {
			t.Fatalf("status: %d %s", w.Code, w.Body)
		}
		return st
	}
	if st := status(); len(st.Providers) != 0 || len(st.Env) != 0 {
		t.Fatalf("before: %+v", st)
	}
	for _, bad := range []string{`{"provider":"../x","key":"k1234"}`, `{"provider":"openai","key":""}`, `{"provider":"openai","key":"a b"}`} {
		if w := s.do("PUT", "/api/me/opencode/key", bad, admin); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, w.Code, w.Body)
		}
	}
	w := s.do("PUT", "/api/me/opencode/key", `{"provider":" OpenRouter ","key":"sk-or-Secret123"}`, admin)
	if w.Code != 200 || strings.Contains(w.Body.String(), "Secret123") {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if st := status(); len(st.Providers) != 1 || st.Providers[0].ID != "openrouter" || st.Providers[0].Type != "api" {
		t.Fatalf("after: %+v", st)
	}
	os.MkdirAll(sb.UserDir(s.owner), 0o700)
	os.WriteFile(sb.UserEnvPath(s.owner), []byte("ANTHROPIC_API_KEY=sk-ant-x\n"), 0o600)
	if st := status(); len(st.Env) != 1 || st.Env[0] != "anthropic" {
		t.Fatalf("env: %+v", st)
	}
	if w := s.do("DELETE", "/api/me/opencode/provider?id=openrouter", "", admin); w.Code != 200 {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if st := status(); len(st.Providers) != 0 {
		t.Fatalf("removed: %+v", st)
	}
}
