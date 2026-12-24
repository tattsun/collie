package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/auth"
)

// An invite can put the new member in groups, with a role in each.
func TestInviteWithGroups(t *testing.T) {
	s := newTestServer(t, Options{})
	if err := s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c1")}, ""); err != nil {
		t.Fatal(err)
	}
	secret, err := s.users.NewSession(s.owner, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	me := cookie(sessionCookie, secret)
	team, err := s.users.CreateGroup("team", s.owner)
	if err != nil {
		t.Fatal(err)
	}
	ops, err := s.users.CreateGroup("ops", s.owner)
	if err != nil {
		t.Fatal(err)
	}

	for _, body := range []string{`{"groups":{"nope":"member"}}`, `{"groups":{"` + team.ID + `":"admin"}}`} {
		if w := s.do("POST", "/api/admin/invites", body, me); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	w := s.do("POST", "/api/admin/invites", `{"note":"po","groups":{"`+team.ID+`":"member","`+ops.ID+`":"owner"}}`, me)
	if w.Code != http.StatusOK {
		t.Fatalf("invite: %d %s", w.Code, w.Body.String())
	}
	var res struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	u, err := url.Parse(res.URL)
	if err != nil {
		t.Fatal(err)
	}
	code := u.Query().Get("invite")

	// The admin's list says where it leads.
	w = s.do("GET", "/api/admin/overview", "", me)
	var ov struct {
		Invites []struct {
			Groups map[string]string `json:"groups"`
		} `json:"invites"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &ov)
	if len(ov.Invites) != 1 || ov.Invites[0].Groups[team.ID] != "member" || ov.Invites[0].Groups[ops.ID] != "owner" {
		t.Fatalf("overview invites: %s", w.Body.String())
	}
	// The invite page names the groups (signed out).
	w = s.do("GET", "/api/auth/invite?code="+url.QueryEscape(code), "")
	var info struct {
		Groups []string `json:"groups"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &info)
	if !slices.Equal(info.Groups, []string{"ops", "team"}) {
		t.Fatalf("invite info: %s", w.Body.String())
	}

	// Used after one group was deleted: joins the other with its role.
	if err := s.users.DeleteGroup(ops.ID); err != nil {
		t.Fatal(err)
	}
	inv, err := s.users.ConsumeInvite(code)
	if err != nil {
		t.Fatal(err)
	}
	nu, err := s.users.CreateUser("pat", "Pat", false)
	if err != nil {
		t.Fatal(err)
	}
	s.joinInviteGroups(nu, inv)
	if got := s.users.GroupsOf(nu.ID); len(got) != 1 || got[team.ID] != auth.RoleMember {
		t.Fatalf("groups joined: %v", got)
	}
}
