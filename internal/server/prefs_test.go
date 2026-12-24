package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/session"
)

// Preferences for new sessions are per user: changed and seen only by them.
func TestSessionPrefsArePerUser(t *testing.T) {
	s := newTestServer(t, Options{})
	bob, err := s.users.CreateUser("bob", "Bob", false)
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(uid string) reqOpt {
		secret, err := s.users.NewSession(uid, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		return cookie(sessionCookie, secret)
	}
	admin, member := signIn(s.owner), signIn(bob.ID)
	prefs := func(as reqOpt) session.SessionPrefs {
		t.Helper()
		w := s.do("GET", "/api/state", "", as)
		var st struct {
			Prefs   session.SessionPrefs `json:"prefs"`
			Efforts map[string][]string  `json:"efforts"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != http.StatusOK {
			t.Fatalf("state: %d %s", w.Code, w.Body.String())
		}
		if len(st.Efforts["claude"]) == 0 {
			t.Errorf("state lists no efforts: %v", st.Efforts)
		}
		return st.Prefs
	}

	w := s.do("PATCH", "/api/me/session-prefs", `{"agents":{"claude":{"model":"opus","effort":"max"}},"instructions":"Admin's secret rules"}`, admin)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"instructions":"Admin's secret rules"`) {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	if p := prefs(admin); p.Instructions != "Admin's secret rules" || p.Agents["claude"].Effort != "max" {
		t.Errorf("admin's state: %+v", p)
	}
	if p := prefs(member); p.Instructions != "" || len(p.Agents) != 0 {
		t.Errorf("bob sees the admin's preferences: %+v", p)
	}
	if w := s.do("PATCH", "/api/me/session-prefs", `{"instructions":"Bob's"}`, member); w.Code != http.StatusOK {
		t.Fatalf("bob's patch: %d %s", w.Code, w.Body.String())
	}
	if p := prefs(admin); p.Instructions != "Admin's secret rules" {
		t.Errorf("bob's patch changed the admin's: %+v", p)
	}
	if w := s.do("PATCH", "/api/me/session-prefs", `{"agents":{"codex":{"effort":"max"}}}`, member); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), `unknown effort \"max\" for codex`) {
		t.Errorf("codex effort max: %d %s", w.Code, w.Body.String())
	}
	// What bob chose in a project of his is his too, and only for a project he sees.
	s.m.Store().PutProject(model.Project{ID: "pb", Name: "bobs", Path: t.TempDir(), OwnerUser: bob.ID, Runtime: "container"})
	choose := `{"projects":{"pb":{"modes":{"claude":"bypassPermissions"},"noWorktree":true}}}`
	if w := s.do("PATCH", "/api/me/session-prefs", choose, admin); w.Code != http.StatusNotFound {
		t.Errorf("the admin chose for a project of bob's: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("PATCH", "/api/me/session-prefs", choose, member); w.Code != http.StatusOK {
		t.Fatalf("bob's choices: %d %s", w.Code, w.Body.String())
	}
	if p := prefs(member).Projects["pb"]; p.Modes["claude"] != "bypassPermissions" || !p.NoWorktree {
		t.Errorf("bob's choices in his state: %+v", p)
	}
	if p := prefs(admin).Projects; len(p) != 0 {
		t.Errorf("the admin sees bob's choices: %+v", p)
	}
	if w := s.do("PATCH", "/api/me/session-prefs", `{"instructions":"x"}`); w.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", w.Code)
	}
}

// The web UI's theme is kept with the user's preferences: theirs alone, kept
// when other preferences change, and "system" goes back to the default.
func TestThemePreference(t *testing.T) {
	s := newTestServer(t, Options{})
	bob, err := s.users.CreateUser("bob", "Bob", false)
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(uid string) reqOpt {
		secret, err := s.users.NewSession(uid, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		return cookie(sessionCookie, secret)
	}
	admin, member := signIn(s.owner), signIn(bob.ID)
	theme := func(as reqOpt) string {
		t.Helper()
		var st struct {
			Prefs session.SessionPrefs `json:"prefs"`
		}
		w := s.do("GET", "/api/state", "", as)
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != http.StatusOK {
			t.Fatalf("state: %d %s", w.Code, w.Body.String())
		}
		return st.Prefs.Theme
	}
	patch := func(body string, want int) {
		t.Helper()
		if w := s.do("PATCH", "/api/me/session-prefs", body, member); w.Code != want {
			t.Fatalf("patch %s: %d %s", body, w.Code, w.Body.String())
		}
	}

	patch(`{"theme":"harbor"}`, http.StatusOK)
	if got := theme(member); got != "harbor" {
		t.Errorf("theme = %q, want harbor", got)
	}
	if got := theme(admin); got != "" {
		t.Errorf("the owner got bob's theme: %q", got)
	}
	patch(`{"instructions":"Be brief"}`, http.StatusOK)
	if got := theme(member); got != "harbor" {
		t.Errorf("changing the instructions changed the theme to %q", got)
	}
	for _, bad := range []string{`"Harbor"`, `"../x"`, `"a very long name that is not any theme at all"`, `"<b>"`} {
		patch(`{"theme":`+bad+`}`, http.StatusBadRequest)
	}
	if got := theme(member); got != "harbor" {
		t.Errorf("a refused theme changed it to %q", got)
	}
	patch(`{"theme":"system"}`, http.StatusOK)
	if got := theme(member); got != "" {
		t.Errorf("system kept %q", got)
	}
}

// The room's character a user picks for their agents is theirs to set, and
// everyone sees it in the user directory.
func TestAvatarInDirectory(t *testing.T) {
	s := newTestServer(t, Options{})
	bob, err := s.users.CreateUser("bob", "Bob", false)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := s.users.NewSession(bob.ID, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	member := cookie(sessionCookie, secret)
	if w := s.do("PATCH", "/api/me/session-prefs", `{"avatar":"capybara"}`, member); w.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("PATCH", "/api/me/session-prefs", `{"avatar":"../x"}`, member); w.Code != http.StatusBadRequest {
		t.Errorf("odd avatar: %d %s", w.Code, w.Body.String())
	}
	w := s.do("GET", "/api/state", "", member)
	var st struct {
		Users []userInfo `json:"users"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != http.StatusOK {
		t.Fatalf("state: %d %s", w.Code, w.Body.String())
	}
	for _, u := range st.Users {
		if u.ID == bob.ID && u.Avatar != "capybara" {
			t.Errorf("bob's avatar in the directory: %q", u.Avatar)
		}
		if u.ID == s.owner && u.Avatar != "" {
			t.Errorf("the owner's avatar: %q", u.Avatar)
		}
	}
}
