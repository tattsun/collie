package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/session"
)

// Renaming a subscription account (without its token) tells the user's
// open pages their plan usage again, under the new name.
func TestRenameShowsTheUsageUnderTheNewName(t *testing.T) {
	s := newAuditedServer(t, Options{})
	bob, _ := s.users.CreateUser("bob", "", false)
	me := s.signIn(t, bob.ID)
	for _, body := range []string{
		`{"token":"sk-ant-oat01-personal","name":"Personal","new":true}`,
		`{"token":"sk-ant-oat01-work","name":"Work","new":true}`,
	} {
		if w := s.do("POST", "/api/me/claude/token", body, me); w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	v, _ := s.m.Sandbox().Accounts(bob.ID)
	personal := v.Accounts[0].ID
	key := session.UsageKey("claude", personal)
	s.m.UsageElsewhere(bob.ID, key, model.Usage{UpdatedAt: model.NowMs(), Windows: []model.UsageWindow{{ID: "five_hour", Pct: 40}}})

	page := session.NewClient(bob.ID, "", func() {})
	s.m.Hub().Add(page)
	defer s.m.Hub().Remove(page)
	if w := s.do("POST", "/api/me/claude/token", `{"id":"`+personal+`","name":"Home plan"}`, me); w.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	for len(page.Send) > 0 {
		var m struct {
			T     string                       `json:"t"`
			Usage map[string]session.PlanUsage `json:"usage"`
		}
		if json.Unmarshal(<-page.Send, &m) == nil && m.T == "usages" {
			if u := m.Usage[key]; u.Name != "Home plan" || len(u.Windows) != 1 {
				t.Fatalf("usage after the rename: %+v", m.Usage)
			}
			return
		}
	}
	t.Fatal("the page did not hear the usage again")
}
