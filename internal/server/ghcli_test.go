package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/github"
)

const (
	ghCLIToken = "gho_cli0123456789abcdefghij0123456789"
	patToken   = "ghp_pat0123456789abcdefghij0123456789"
)

// fakeTokenGH answers /user for tokens of the users' own: GitHub CLI's
// (alice's) and a personal access token (alice-corp's), until revoked.
type fakeTokenGH struct {
	*httptest.Server
	mu      sync.Mutex
	revoked map[string]bool
	other   []string // requests to anything else
}

func fakeTokenServer(t *testing.T) *fakeTokenGH {
	f := &fakeTokenGH{revoked: map[string]bool{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.URL.Path != "/user" {
			f.other = append(f.other, r.Method+" "+r.URL.Path)
			http.Error(w, "{}", 404)
			return
		}
		switch {
		case f.revoked[tok]:
			http.Error(w, `{"message":"Bad credentials"}`, 401)
		case tok == ghCLIToken:
			w.Header().Set("X-OAuth-Scopes", "gist, read:org, repo")
			_, _ = w.Write([]byte(`{"login":"alice","id":42,"name":"Alice"}`))
		case tok == patToken:
			w.Header().Set("X-OAuth-Scopes", "repo")
			w.Header().Set("GitHub-Authentication-Token-Expiration", "2027-03-01 09:00:00 UTC")
			_, _ = w.Write([]byte(`{"login":"alice-corp","id":4242}`))
		default:
			http.Error(w, `{"message":"Bad credentials"}`, 401)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeTokenGH) revoke(tok string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked[tok] = true
}

// fakeGHSignIn plays gh: it prints its one-time code, then waits for the
// person (finish) and signs in with ghCLIToken, or gives up (refuse).
type fakeGHSignIn struct {
	finish, refuse chan struct{}
	runs           int
	mu             sync.Mutex
}

func (f *fakeGHSignIn) run(ctx context.Context, out io.Writer) (string, error) {
	f.mu.Lock()
	f.runs++
	f.mu.Unlock()
	fmt.Fprint(out, "\n! First copy your one-time code: ABCD-1234\nOpen this URL to continue in your web browser: https://github.com/login/device\n")
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-f.finish:
		fmt.Fprint(out, "✓ Authentication complete.\n")
		return ghCLIToken, nil
	case <-f.refuse:
		fmt.Fprint(out, "error: access_denied\n")
		return "", &ghExitError{1}
	}
}

func TestGitHubWithoutApp(t *testing.T) {
	gh := fakeTokenServer(t)
	data := t.TempDir()
	var svc *github.Service
	var pmu sync.Mutex
	published := map[string]string{} // uid → the token a project without a choice gets
	svc = github.New(github.Config{DataDir: data, UserDir: func(uid string) string { return filepath.Join(data, "users", uid) },
		Changed: func(uid string) {
			_, tok := svc.ForProject(uid, "any")
			pmu.Lock()
			defer pmu.Unlock()
			published[uid] = tok
		},
		Web: gh.URL, API: gh.URL, Client: gh.Client()})
	pub := func(uid string) string { pmu.Lock(); defer pmu.Unlock(); return published[uid] }
	s := newTestServer(t, Options{GitHub: svc})
	fake := &fakeGHSignIn{finish: make(chan struct{}), refuse: make(chan struct{})}
	s.ghSignIn = fake.run
	member, _ := s.users.CreateUser("member", "", false)
	_ = s.users.AddPasskey(member.ID, webauthn.Credential{ID: []byte("c1")}, "")
	memberSess, _ := s.users.NewSession(member.ID, "iPhone", "")
	other, _ := s.users.CreateUser("other", "", false)
	_ = s.users.AddPasskey(other.ID, webauthn.Credential{ID: []byte("c2")}, "")
	otherSess, _ := s.users.NewSession(other.ID, "iPhone", "")
	origin := header("Origin", "https://collie.example.com")
	app := func(r *http.Request) { origin(r); overHTTPS(r) }
	me, them := cookie(hostSessionCookie, memberSess), cookie(hostSessionCookie, otherSess)

	type view struct {
		App   any                 `json:"app"`
		CLI   bool                `json:"cli"`
		Conns []github.ConnStatus `json:"conns"`
		Conn  *github.ConnStatus  `json:"conn"`
		Def   string              `json:"default"`
	}
	mine := func() view {
		t.Helper()
		w := s.do("GET", "/api/me/github", "", me, app)
		if strings.Contains(w.Body.String(), "_0123456789") {
			t.Errorf("a token reached the page: %s", w.Body.String())
		}
		var v view
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 {
			t.Fatalf("my GitHub: %d %s", w.Code, w.Body.String())
		}
		return v
	}

	// No app: GitHub CLI's sign-in is offered all the same.
	if v := mine(); v.App != nil || !v.CLI || len(v.Conns) != 0 || v.Conn != nil {
		t.Fatalf("before connecting: %+v", v)
	}

	// Signing in takes a recent passkey check.
	s.stalePasskeyCheck(t)
	if w := s.do("POST", "/api/me/github/cli", "", me, app); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "reauth") {
		t.Fatalf("sign-in without a recent passkey check: %d %s", w.Code, w.Body.String())
	}
	_, sess, _ := s.users.SessionUser(memberSess, "")
	_ = s.users.MarkVerified(sess.Hash)

	type signIn struct {
		ID, State, URL, UserCode, Reason, Detail, Login string
		Updated                                         bool
		Conn                                            github.ConnStatus
	}
	poll := func(id string, until func(signIn) bool) signIn {
		t.Helper()
		var l signIn
		waitFor(t, "the sign-in", func() bool {
			w := s.do("GET", "/api/me/github/cli/"+id, "", me, app)
			_ = json.Unmarshal(w.Body.Bytes(), &l)
			return w.Code == 200 && until(l)
		})
		return l
	}
	w := s.do("POST", "/api/me/github/cli", "", me, app)
	var l signIn
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || w.Code != 200 || l.ID == "" {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	l = poll(l.ID, func(l signIn) bool { return l.State == "code" })
	if l.UserCode != "ABCD-1234" || l.URL != "https://github.com/login/device" {
		t.Errorf("code: %+v", l)
	}
	// Nobody else sees it.
	if w := s.do("GET", "/api/me/github/cli/"+l.ID, "", them, app); w.Code != http.StatusNotFound {
		t.Errorf("another user reads the sign-in: %d", w.Code)
	}
	fake.finish <- struct{}{}
	l = poll(l.ID, func(l signIn) bool { return l.State == "done" })
	if l.Login != "alice" || l.Updated || l.Conn.Kind != github.KindGH || l.Conn.TokenType != "oauth" || strings.Join(l.Conn.Scopes, " ") != "gist read:org repo" {
		t.Errorf("signed in: %+v", l)
	}
	v := mine()
	if len(v.Conns) != 1 || v.Conn == nil || v.Conn.Login != "alice" || v.Def != v.Conns[0].ID {
		t.Fatalf("after signing in: %+v", v)
	}
	cliID := v.Conns[0].ID
	if pub(member.ID) != ghCLIToken {
		t.Errorf("projects without a choice get %q", pub(member.ID))
	}

	// Refused on GitHub: gh's last words are shown.
	w = s.do("POST", "/api/me/github/cli", "", me, app)
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	poll(l.ID, func(l signIn) bool { return l.State == "code" })
	fake.refuse <- struct{}{}
	l = poll(l.ID, func(l signIn) bool { return l.State == "error" })
	if l.Reason != "refused" || !strings.Contains(l.Detail, "access_denied") {
		t.Errorf("refused: %+v", l)
	}
	// Cancelled: gh is stopped.
	w = s.do("POST", "/api/me/github/cli", "", me, app)
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	poll(l.ID, func(l signIn) bool { return l.State == "code" })
	if w := s.do("DELETE", "/api/me/github/cli/"+l.ID, "", me, app); w.Code != 200 {
		t.Errorf("cancel: %d", w.Code)
	}
	if w := s.do("GET", "/api/me/github/cli/"+l.ID, "", me, app); w.Code != http.StatusNotFound {
		t.Errorf("a cancelled sign-in is still there: %d", w.Code)
	}

	// A pasted token adds another account; tokens that can't serve are
	// refused.
	for body, want := range map[string]string{
		`{"token":"not a token"}`:                                    "look like",
		`{"token":"ghu_0123456789abcdefghij0123456789"}`:             "hours",
		`{"token":"ghp_unknown456789abcdefghij0123456789"}`:          "accept",
		`{"token":"GH_TOKEN=ghp_unknown456789abcdefghij0123456789"}`: "accept",
	} {
		if w := s.do("POST", "/api/me/github/token", body, me, app); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), want) {
			t.Errorf("paste %s: %d %s", body, w.Code, w.Body.String())
		}
	}
	w = s.do("POST", "/api/me/github/token", `{"token":" `+patToken+`\n"}`, me, app)
	var added struct {
		Conn    github.ConnStatus
		Login   string
		Updated bool
	}
	if err := json.Unmarshal(w.Body.Bytes(), &added); err != nil || w.Code != 200 || added.Login != "alice-corp" || added.Updated {
		t.Fatalf("paste: %d %s", w.Code, w.Body.String())
	}
	if c := added.Conn; c.Kind != github.KindToken || c.TokenType != "classic" || c.Expires == 0 {
		t.Errorf("pasted: %+v", c)
	}
	v = mine()
	if len(v.Conns) != 2 || v.Def != cliID {
		t.Errorf("two accounts, the first the default: %+v", v)
	}
	// A project may choose the other one.
	patID := added.Conn.ID
	if err := svc.SetProject(member.ID, "work", patID); err != nil {
		t.Fatal(err)
	}
	if login, tok := svc.ForProject(member.ID, "work"); login != "alice-corp" || tok != patToken {
		t.Errorf("project work gets %s %q", login, tok)
	}
	// The same account again renews its connection, name kept.
	if w := s.do("PATCH", "/api/me/github/conns/"+patID, `{"label":"Work"}`, me, app); w.Code != 200 {
		t.Fatalf("rename: %d", w.Code)
	}
	w = s.do("POST", "/api/me/github/token", `{"token":"`+patToken+`"}`, me, app)
	_ = json.Unmarshal(w.Body.Bytes(), &added)
	if !added.Updated || added.Conn.Label != "Work" {
		t.Errorf("pasted again: %s", w.Body.String())
	}

	// Revoked on GitHub: checking breaks the connection, and its projects
	// lose the token.
	gh.revoke(ghCLIToken)
	w = s.do("GET", "/api/me/github/conns/"+cliID+"/check", "", me, app)
	var checked struct{ Conn github.ConnStatus }
	if err := json.Unmarshal(w.Body.Bytes(), &checked); err != nil || w.Code != 200 || checked.Conn.Broken == "" {
		t.Errorf("check a revoked token: %d %s", w.Code, w.Body.String())
	}
	if pub(member.ID) != "" {
		t.Error("a revoked token was kept for projects")
	}
	if v := mine(); v.Conn == nil || v.Conn.Login != "alice-corp" {
		t.Errorf("the working connection: %+v", v.Conn)
	}
	// Signing in again mends it.
	w = s.do("POST", "/api/me/github/cli", "", me, app)
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	poll(l.ID, func(l signIn) bool { return l.State == "code" })
	gh.mu.Lock()
	delete(gh.revoked, ghCLIToken)
	gh.mu.Unlock()
	fake.finish <- struct{}{}
	l = poll(l.ID, func(l signIn) bool { return l.State == "done" })
	if !l.Updated || l.Conn.Broken != "" || pub(member.ID) != ghCLIToken {
		t.Errorf("signed in again: %+v", l)
	}

	// Disconnecting forgets the token; only its owner can revoke it on
	// GitHub, so Collie doesn't try.
	w = s.do("DELETE", "/api/me/github/conns/"+cliID, "", me, app)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"revoked":false`) {
		t.Errorf("disconnect: %d %s", w.Code, w.Body.String())
	}
	if pub(member.ID) != "" {
		t.Error("the default's token was kept after disconnecting")
	}
	gh.mu.Lock()
	if len(gh.other) > 0 {
		t.Errorf("GitHub was asked: %q", gh.other)
	}
	gh.mu.Unlock()
}
