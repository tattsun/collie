package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
)

// Choosing one of my Claude accounts for a paddock takes no passkey check,
// as for a project (adding the account did); nobody else sees or makes the
// choice. Once the account is deleted, my pages hear that Claude Code
// waits for another there.
func TestPaddockClaudeAccountAPI(t *testing.T) {
	s := newPaddockServer(t)
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	me, other := s.signIn(t, bob.ID), s.signIn(t, carol.ID)
	w := s.do("POST", "/api/paddocks", `{"name":"Acme"}`, me)
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	if w.Code != http.StatusOK || pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body.String())
	}
	home, err := s.m.EnsureHomeIn(session.Actor{ID: bob.ID, Name: bob.Name}, pd.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, name := range []string{"Personal", "Acme"} {
		id, err := s.m.Sandbox().SaveAccount(bob.ID, sandbox.AccountInput{Name: name, Kind: sandbox.KindAPIKey, Values: map[string]string{"ANTHROPIC_API_KEY": "sk-" + name}})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
	}
	if _, err := s.m.Sandbox().SaveAccount(carol.ID, sandbox.AccountInput{Name: "Carol's", Kind: sandbox.KindAPIKey, Values: map[string]string{"ANTHROPIC_API_KEY": "sk-carol"}}); err != nil {
		t.Fatal(err)
	}

	setVerifiedAt(t, s, time.Now().Add(-24*time.Hour))
	path := "/api/me/claude/paddocks/" + pd.ID
	if w := s.do("PUT", path, `{"id":"`+ids["Acme"]+`"}`, me); w.Code != http.StatusOK {
		t.Fatalf("choose: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("PUT", path, `{"id":"nope"}`, me); w.Code == http.StatusOK {
		t.Errorf("an account I don't have: %s", w.Body.String())
	}
	if w := s.do("PUT", path, `{"id":""}`, other); w.Code != http.StatusNotFound {
		t.Errorf("carol: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("PUT", "/api/me/claude/projects/"+home.ID, `{"id":"`+ids["Personal"]+`"}`, me); w.Code == http.StatusOK {
		t.Errorf("one for the Home itself: %s", w.Body.String())
	}
	accounts := func(as func(*http.Request)) (v sandbox.AccountsView) {
		t.Helper()
		if w := s.do("GET", "/api/me/claude/accounts", "", as); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatalf("accounts: %d %s", w.Code, w.Body.String())
		}
		return v
	}
	if v := accounts(me); v.Paddocks[pd.ID] != ids["Acme"] {
		t.Errorf("my choice: %+v", v.Paddocks)
	}
	if v := accounts(other); v.Paddocks == nil || len(v.Paddocks) != 0 {
		t.Errorf("carol sees %+v", v.Paddocks)
	}
	if a, _ := s.m.Sandbox().ProjectAccount(home.ID, bob.ID); a.Name != "Acme" {
		t.Errorf("my Home there runs on %q", a.Name)
	}

	page := session.NewClient(bob.ID, "", func() {})
	s.m.Hub().Add(page)
	defer s.m.Hub().Remove(page)
	if w := s.do("DELETE", "/api/me/claude/accounts/"+ids["Acme"], "", me); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	var got struct{ Projects, Lost []string }
	for end := time.After(5 * time.Second); got.Lost == nil; {
		select {
		case b := <-page.Send:
			var m struct {
				T              string
				Projects, Lost []string
			}
			if json.Unmarshal(b, &m) == nil && m.T == "claudeMissing" {
				got.Projects, got.Lost = m.Projects, m.Lost
			}
		case <-end:
			t.Fatal("my page wasn't told")
		}
	}
	if !slices.Equal(got.Lost, []string{home.ID}) || !slices.Equal(got.Projects, []string{home.ID}) {
		t.Errorf("my page was told %+v", got)
	}
	var st struct{ ClaudeLost []string }
	if w := s.do("GET", "/api/state", "", me); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil || !slices.Equal(st.ClaudeLost, []string{home.ID}) {
		t.Errorf("the state: %d %v", w.Code, st.ClaudeLost)
	}
	if es, _ := s.opt.Audit.Query(audit.Filter{Actions: []string{audit.PaddockClaudeAccount}}); len(es) != 1 || es[0].Actor != bob.ID || es[0].Scope != audit.ScopePersonal {
		t.Errorf("audit: %+v", es)
	}
}
