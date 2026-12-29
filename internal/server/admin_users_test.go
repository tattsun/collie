package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/model"
)

// accounts says who has an account, and of what kind: "alice:admin bob".
func (s *testServer) accounts() string {
	out := []string{}
	for _, u := range s.users.Users() {
		x := u.Name
		if u.Admin {
			x += ":admin"
		}
		if u.Disabled {
			x += ":disabled"
		}
		out = append(out, x)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

const accounts = "admin:admin alice:admin bob carol dave erin:admin"

// What an admin does with the accounts here is theirs alone to do, and to
// see: everybody else hears nothing, whatever they ask for.
func TestUsersByRole(t *testing.T) {
	s, as, gid, ids := groupPeople(t)
	s.ageAdmins(t)
	setVerifiedAt(t, s, time.Now())
	as["nobody"] = func(*http.Request) {}
	if got := s.accounts(); got != accounts {
		t.Fatalf("accounts: %s", got)
	}
	invite := func() string {
		if _, err := s.users.CreateInvite(auth.Invite{Note: "hush-note", Groups: map[string]string{gid: "member"}, CreatedBy: ids["alice"]}, auth.InviteTTL); err != nil {
			t.Fatal(err)
		}
		list := s.users.Invites()
		return list[len(list)-1].Hash
	}
	recovery := func() string {
		req, err := s.users.RequestRecovery(ids["dave"], s.owner)
		if err != nil {
			t.Fatal(err)
		}
		return req.ID
	}
	dave := "/api/admin/users/" + ids["dave"]
	for _, c := range []struct {
		what, method, path, body string
		// then: the accounts once it is done ("": as before).
		then string
		undo func()
	}{
		{what: "read them", method: "GET", path: "/api/admin/users"},
		{what: "read the containers", method: "GET", path: "/api/admin/containers"},
		{what: "read the kept Homes", method: "GET", path: "/api/admin/held-homes"},
		{what: "read what deleting takes", method: "GET", path: dave + "/offboarding"},
		{what: "invite", method: "POST", path: "/api/admin/invites", body: `{"note":"x","groups":{"` + gid + `":"member"}}`},
		{what: "revoke", method: "DELETE", path: "/api/admin/invites/{invite}"},
		{what: "make an admin", method: "PATCH", path: dave, body: `{"admin":true}`, then: strings.Replace(accounts, "dave", "dave:admin", 1), undo: func() { _, _ = s.users.UpdateUser(ids["dave"], nil, new(bool), nil) }},
		{what: "disable", method: "PATCH", path: dave, body: `{"disabled":true}`, then: strings.Replace(accounts, "dave", "dave:disabled", 1), undo: func() {
			_, _ = s.users.UpdateUser(ids["dave"], nil, nil, new(bool))
			as["dave"] = s.signIn(t, ids["dave"])
		}},
		{what: "hand over", method: "POST", path: dave + "/transfer", body: `{"to":"user:` + ids["bob"] + `"}`},
		{what: "a recovery link", method: "POST", path: dave + "/link"},
		{what: "approve one", method: "POST", path: "/api/admin/recoveries/{recovery}/approve"},
		{what: "decline one", method: "DELETE", path: "/api/admin/recoveries/{recovery}"},
	} {
		for _, who := range append([]string{"nobody"}, everybody...) {
			want, then := http.StatusForbidden, accounts
			switch who {
			case "nobody":
				want = http.StatusUnauthorized
			case "alice", "erin":
				want = http.StatusOK
				if c.then != "" {
					then = c.then
				}
			}
			path := c.path
			if strings.Contains(path, "{invite}") {
				path = strings.Replace(path, "{invite}", invite(), 1)
			}
			if strings.Contains(path, "{recovery}") {
				path = strings.Replace(path, "{recovery}", recovery(), 1)
			}
			w := s.do(c.method, path, c.body, as[who])
			if w.Code != want || reauthAsked(w) {
				t.Errorf("%s, %s: %d %s, not %d", c.what, who, w.Code, w.Body, want)
			}
			if got := s.accounts(); got != then {
				t.Errorf("%s, %s: now %s, not %s", c.what, who, got, then)
			}
			if want != http.StatusOK {
				for _, x := range []string{"hush", "alice", "bob", "carol", "invite=", gid} {
					if strings.Contains(w.Body.String(), x) {
						t.Errorf("%s, %s: hears of %s: %s", c.what, who, x, w.Body)
					}
				}
			}
			if c.undo != nil {
				c.undo()
			}
		}
	}
	// Last: whoever is deleted doesn't come back.
	for _, c := range []struct {
		who  string
		want int
	}{{"nobody", 401}, {"bob", 403}, {"carol", 403}, {"dave", 403}, {"alice", 200}} {
		if w := s.do("DELETE", dave, "", as[c.who]); w.Code != c.want {
			t.Errorf("delete, %s: %d %s, not %d", c.who, w.Code, w.Body, c.want)
		}
	}
	if got := s.accounts(); got != strings.Replace(accounts, " dave", "", 1) {
		t.Errorf("deleted: now %s", got)
	}
}

// What takes a passkey check from the last 15 minutes: letting someone in,
// what they may do, and shutting them out. Revoking an invitation and
// declining a recovery link let nobody in, and take none.
func TestUsersPasskey(t *testing.T) {
	s, as, gid, ids := groupPeople(t)
	s.ageAdmins(t)
	dave := "/api/admin/users/" + ids["dave"]
	const quarter = 15 * time.Minute
	for _, c := range []struct {
		what, method, path, body string
		asks                     bool
	}{
		{"invite", "POST", "/api/admin/invites", `{"note":"x"}`, true},
		{"invite an admin into a group", "POST", "/api/admin/invites", `{"admin":true,"groups":{"` + gid + `":"owner"}}`, true},
		{"revoke", "DELETE", "/api/admin/invites/{invite}", "", false},
		{"make an admin", "PATCH", dave, `{"admin":true}`, true},
		{"no admin any more", "PATCH", dave, `{"admin":false}`, true},
		{"disable", "PATCH", dave, `{"disabled":true}`, true},
		{"enable", "PATCH", dave, `{"disabled":false}`, true},
		{"hand over", "POST", dave + "/transfer", `{"to":"user:` + ids["bob"] + `"}`, true},
		{"a recovery link", "POST", dave + "/link", "", true},
		{"approve one", "POST", "/api/admin/recoveries/{recovery}/approve", "", true},
		{"decline one", "DELETE", "/api/admin/recoveries/{recovery}", "", false},
		{"delete", "DELETE", dave, "", true},
	} {
		for _, x := range []struct {
			ago  time.Duration
			asks bool
		}{{24 * time.Hour, c.asks}, {quarter + time.Second, c.asks}, {quarter - time.Minute, false}} {
			if _, err := s.users.CreateInvite(auth.Invite{Note: "x", CreatedBy: ids["erin"]}, auth.InviteTTL); err != nil {
				t.Fatal(err)
			}
			req, err := s.users.RequestRecovery(ids["carol"], ids["erin"])
			if err != nil {
				t.Fatal(err)
			}
			setVerifiedAt(t, s, time.Now().Add(-x.ago))
			before := fmt.Sprint(s.accounts(), len(s.users.Invites()), len(s.users.Recoveries()))
			path := strings.NewReplacer("{invite}", s.users.Invites()[0].Hash, "{recovery}", req.ID).Replace(c.path)
			w := s.do(c.method, path, c.body, as["alice"])
			if reauthAsked(w) != x.asks || !x.asks && w.Code != http.StatusOK {
				t.Errorf("%s, checked %s ago: %d %s", c.what, x.ago, w.Code, w.Body)
			}
			if now := fmt.Sprint(s.accounts(), len(s.users.Invites()), len(s.users.Recoveries())); x.asks && now != before {
				t.Errorf("%s changed something before the check: %s, not %s", c.what, now, before)
			}
		}
	}
}

// The last admin stays one, and nobody deletes themselves.
func TestTheLastAdminStays(t *testing.T) {
	s, as, _, ids := groupPeople(t)
	setVerifiedAt(t, s, time.Now())
	alice := "/api/admin/users/" + ids["alice"]
	if w := s.do("DELETE", alice, "", as["alice"]); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "cannot delete yourself") {
		t.Errorf("deleting oneself: %d %s", w.Code, w.Body)
	}
	if w := s.do("POST", alice+"/link", "", as["alice"]); w.Code != http.StatusBadRequest {
		t.Errorf("a recovery link for oneself: %d %s", w.Code, w.Body)
	}
	for _, uid := range []string{s.owner, ids["erin"]} {
		if w := s.do("PATCH", "/api/admin/users/"+uid, `{"admin":false}`, as["alice"]); w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	for _, body := range []string{`{"admin":false}`, `{"disabled":true}`} {
		if w := s.do("PATCH", alice, body, as["alice"]); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "at least one active admin") {
			t.Errorf("the last admin, %s: %d %s", body, w.Code, w.Body)
		}
	}
	// A disabled admin is none who could stand in.
	if w := s.do("PATCH", "/api/admin/users/"+ids["erin"], `{"admin":true,"disabled":true}`, as["alice"]); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := s.do("PATCH", alice, `{"admin":false}`, as["alice"]); w.Code != http.StatusBadRequest {
		t.Errorf("the last one who isn't disabled: %d %s", w.Code, w.Body)
	}
	// With nobody to approve it, and an admin demoted just now: only on the server.
	if w := s.do("POST", "/api/admin/users/"+ids["bob"]+"/link", "", as["alice"]); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "collie link --user bob") || reauthAsked(w) {
		t.Errorf("a recovery link right after: %d %s", w.Code, w.Body)
	}
	if u, _ := s.users.User(ids["alice"]); !u.Admin || u.Disabled {
		t.Errorf("alice: %+v", u)
	}
}

// An admin reads who has an account here, and nothing of what is theirs:
// their projects, their paddocks and what is in them.
func TestUsersTellNothingOfTheirs(t *testing.T) {
	s, as, _, ids := groupPeople(t)
	s.m.Store().PutProject(model.Project{ID: "own", Name: "own-carol project", Path: t.TempDir(), OwnerUser: ids["carol"], Runtime: "container"})
	for _, path := range []string{"/api/admin/users", "/api/admin/held-homes"} {
		w := s.do("GET", path, "", as["alice"])
		for _, x := range []string{"own-", hush, sesame, "HUSH_", "publicKey", "handle"} {
			if w.Code != http.StatusOK || strings.Contains(w.Body.String(), x) {
				t.Errorf("%s has %s: %d %s", path, x, w.Code, w.Body)
			}
		}
	}
	var d struct {
		Users []struct {
			Name     string `json:"name"`
			Admin    bool   `json:"admin"`
			Passkeys int    `json:"passkeys"`
		} `json:"users"`
	}
	_ = json.Unmarshal(s.do("GET", "/api/admin/users", "", as["alice"]).Body.Bytes(), &d)
	if len(d.Users) != 6 {
		t.Errorf("%+v", d.Users)
	}
}
