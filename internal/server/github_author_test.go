package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/github"
)

// A connection's commit name and email are set next to its name, each on
// its own, without a fresh passkey check. Only their user sees them, and
// the activity says that they changed, never to what.
func TestGitHubCommitAuthor(t *testing.T) {
	gh := fakeTokenServer(t)
	dir := t.TempDir()
	svc := github.New(github.Config{DataDir: dir, UserDir: func(uid string) string { return filepath.Join(dir, "users", uid) },
		Web: gh.URL, API: gh.URL, Client: gh.Client()})
	s := newAuditedServer(t, Options{GitHub: svc})
	member, _ := s.users.CreateUser("member", "", false)
	other, _ := s.users.CreateUser("other", "", false)
	me, them := s.signIn(t, member.ID), s.signIn(t, other.ID)
	if err := s.m.Sandbox().SeedPersonal(member.ID, "member", "Member Profile"); err != nil {
		t.Fatal(err)
	}
	c, _, err := svc.AddToken(t.Context(), member.ID, patToken, github.KindToken)
	if err != nil {
		t.Fatal(err)
	}
	type view struct {
		Conns  []github.ConnStatus
		Author struct{ Name, Email string }
	}
	mine := func(as reqOpt) (v view) {
		t.Helper()
		w := s.do("GET", "/api/me/github", "", as)
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 {
			t.Fatalf("my GitHub: %d %s", w.Code, w.Body.String())
		}
		return v
	}
	v := mine(me)
	if v.Author.Name != "Member Profile" || v.Author.Email != "member@users.noreply.collie" {
		t.Errorf("the profile's: %+v", v.Author)
	}
	if len(v.Conns) != 1 || v.Conns[0].GitHubID != 4242 || v.Conns[0].AuthorName != "" || v.Conns[0].AuthorEmail != "" {
		t.Errorf("before: %+v", v.Conns)
	}

	path := "/api/me/github/conns/" + c.ID
	s.stalePasskeyCheck(t)
	if w := s.do("PATCH", path, `{"authorName":" Alice Example ","authorEmail":"alice@acme.example"}`, me); w.Code != 200 {
		t.Fatalf("set: %d %s", w.Code, w.Body.String())
	}
	is := func(when, label, name, email string) {
		t.Helper()
		if c := mine(me).Conns[0]; c.Label != label || c.AuthorName != name || c.AuthorEmail != email {
			t.Errorf("%s: %+v", when, c)
		}
	}
	is("set", "alice-corp", "Alice Example", "alice@acme.example")
	// The name of the connection and these are changed apart.
	if w := s.do("PATCH", path, `{"label":"Acme"}`, me); w.Code != 200 {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	is("renamed", "Acme", "Alice Example", "alice@acme.example")
	if w := s.do("PATCH", path, `{"authorName":""}`, me); w.Code != 200 {
		t.Fatalf("no name: %d %s", w.Code, w.Body.String())
	}
	is("no name", "Acme", "", "alice@acme.example")

	// Refused, whole, in words; and another user has no such connection.
	for body, want := range map[string]string{
		`{"authorName":"Al","authorEmail":"alice"}`:                                            "email address",
		`{"authorEmail":"al@acme.example","authorName":"Al\n[core]\n\tsshCommand = touch /x"}`: "one line",
		`{"authorName":"Al <al@acme.example>"}`:                                                "without",
		`{"authorEmail":"al@acme.example\\"}`:                                                  "email address",
		`{"label":"x","authorName":"..."}`:                                                     "letter or digit",
	} {
		if w := s.do("PATCH", path, body, me); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	if w := s.do("PATCH", path, `{"authorName":"Mallory"}`, them); w.Code != http.StatusNotFound {
		t.Errorf("another user: %d %s", w.Code, w.Body.String())
	}
	is("after the refused", "Acme", "", "alice@acme.example")
	if v := mine(them); len(v.Conns) != 0 {
		t.Errorf("another user sees %+v", v.Conns)
	}

	// The same again is no change.
	if w := s.do("PATCH", path, `{"authorName":"","authorEmail":"alice@acme.example"}`, me); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	got := s.entries(t, audit.Filter{About: member.ID, Actions: []string{audit.GitHubAuthor}})
	if len(got) != 2 || got[0].Detail["login"] != "alice-corp" || got[0].Scope != audit.ScopePersonal || got[0].Target != "github:"+c.ID {
		t.Fatalf("activity: %+v", got)
	}
	all, _ := json.Marshal(s.entries(t, audit.Filter{}))
	if strings.Contains(string(all), "acme.example") || strings.Contains(string(all), "Alice Example") {
		t.Errorf("the activity tells the name or address: %s", all)
	}
}
