package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// groupPeople are paddockPeople (carol owns acme; bob is in it; erin is in it
// and an admin; alice is an admin and not in it; dave is neither), with acme's
// id and everybody's.
func groupPeople(t *testing.T) (s *testServer, as map[string]reqOpt, gid string, ids map[string]string) {
	t.Helper()
	s, as = paddockPeople(t)
	ids = map[string]string{}
	for _, name := range everybody {
		u, _ := s.users.UserByName(name)
		ids[name] = u.ID
	}
	for id := range s.users.GroupsOf(ids["carol"]) {
		gid = id
	}
	return s, as, gid, ids
}

// roles says who is in the group, as "bob:member carol:owner".
func (s *testServer) roles(gid string) string {
	g, ok := s.users.Group(gid)
	if !ok {
		return "gone"
	}
	out := []string{}
	for uid, role := range g.Members {
		u, _ := s.users.User(uid)
		out = append(out, u.Name+":"+role)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

const acme = "bob:member carol:owner erin:member"

// restore puts acme's members back as groupPeople has them.
func (s *testServer) restore(t *testing.T, gid string, ids map[string]string) {
	t.Helper()
	for name, role := range map[string]string{"carol": "owner", "bob": "member", "erin": "member", "alice": "", "dave": ""} {
		if err := s.users.SetMember(gid, ids[name], role); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.roles(gid); got != acme {
		t.Fatalf("restored: %s", got)
	}
}

// A group's settings are its owners' to change, and the admins'. Whoever is
// in it reads them; whoever isn't hears that there is no such group.
func TestGroupSettingsByRole(t *testing.T) {
	s, as, gid, ids := groupPeople(t)
	setVerifiedAt(t, s, time.Now())
	as["nobody"] = func(*http.Request) {}
	at := "/api/groups/" + gid
	manages := func(who string) bool { return who == "carol" || who == "erin" || who == "alice" }
	plugins := `{"plugins":{"enabledPlugins":{"hush-three@m1":true}}}`
	for _, c := range []struct {
		what, method, path, body string
		// then: who is in it once it is done ("": as before).
		then string
		// refused: also to its owners, with this.
		refused string
	}{
		{what: "add someone", method: "POST", path: at + "/members", body: `{"user":"` + ids["dave"] + `","role":"member","was":""}`, then: "bob:member carol:owner dave:member erin:member"},
		{what: "make an owner", method: "POST", path: at + "/members", body: `{"user":"` + ids["bob"] + `","role":"owner","was":"member"}`, then: "bob:owner carol:owner erin:member"},
		{what: "remove someone", method: "DELETE", path: at + "/members/" + ids["bob"], then: "carol:owner erin:member"},
		{what: "the only owner made a member", method: "POST", path: at + "/members", body: `{"user":"` + ids["carol"] + `","role":"member","was":"owner"}`, refused: "at least one owner"},
		{what: "the only owner removed", method: "DELETE", path: at + "/members/" + ids["carol"], refused: "at least one owner"},
		{what: "no such role", method: "POST", path: at + "/members", body: `{"user":"` + ids["bob"] + `","role":"admin"}`, refused: "role must be"},
		{what: "its plugins", method: "PUT", path: at + "/plugins", body: plugins},
		{what: "delete it, with projects", method: "DELETE", path: at, refused: "projects first"},
	} {
		for _, who := range append([]string{"nobody"}, everybody...) {
			want, then := http.StatusOK, c.then
			switch {
			case who == "nobody":
				want = http.StatusUnauthorized
			case who == "bob" && c.what == "remove someone": // leaving
			case who == "bob":
				want = http.StatusForbidden
			case !manages(who):
				want = http.StatusNotFound
			case c.refused != "":
				want = http.StatusBadRequest
			}
			if want != http.StatusOK || then == "" {
				then = acme
			}
			w := s.do(c.method, c.path, c.body, as[who])
			if w.Code != want || want == http.StatusBadRequest && !strings.Contains(w.Body.String(), c.refused) {
				t.Errorf("%s, %s: %d %s, not %d", c.what, who, w.Code, w.Body, want)
			}
			if got := s.roles(gid); got != then {
				t.Errorf("%s, %s: now %s, not %s", c.what, who, got, then)
			}
			s.restore(t, gid, ids)
		}
	}

	// Its plugins: whoever is in it reads them, and hears whether they may change them.
	for who, want := range map[string]string{"nobody": "401", "dave": "404", "bob": "200 false", "carol": "200 true", "erin": "200 true", "alice": "200 true"} {
		w := s.do("GET", at+"/plugins", "", as[who])
		got := fmt.Sprint(w.Code)
		if w.Code == http.StatusOK {
			var v pluginsReply
			_ = json.Unmarshal(w.Body.Bytes(), &v)
			got += fmt.Sprint(" ", v.CanEdit)
			if !v.Plugins.EnabledPlugins["hush-three@m1"] {
				t.Errorf("%s reads %s", who, w.Body)
			}
		}
		if got != want {
			t.Errorf("%s reads its plugins: %s, not %s", who, got, want)
		}
	}

	// Only admins say who may make groups.
	for who, want := range map[string]int{"nobody": 401, "dave": 403, "bob": 403, "carol": 403, "erin": 200, "alice": 200} {
		if w := s.do("PATCH", "/api/admin/settings", `{"adminGroups":true}`, as[who]); w.Code != want {
			t.Errorf("%s says who makes groups: %d %s", who, w.Code, w.Body)
		}
	}
	for who, want := range map[string]int{"nobody": 401, "dave": 403, "carol": 403, "alice": 200} {
		if w := s.do("POST", "/api/groups", `{"name":"of-`+who+`"}`, as[who]); w.Code != want {
			t.Errorf("%s makes a group, which only admins may: %d %s", who, w.Code, w.Body)
		}
	}
}

// Leaving a group is one's own to do, without a check, but for its only
// owner. Whoever isn't in it can't leave it, and leaves no trace of trying.
func TestLeaveGroup(t *testing.T) {
	s, as, gid, ids := groupPeople(t)
	leave := func(who string) (int, string) {
		w := s.do("DELETE", "/api/groups/"+gid+"/members/"+ids[who], "", as[who])
		return w.Code, w.Body.String()
	}
	setVerifiedAt(t, s, time.Now().Add(-24*time.Hour))
	if code, body := leave("dave"); code != http.StatusNotFound {
		t.Errorf("someone who isn't in it: %d %s", code, body)
	}
	if got := s.entries(t, audit.Filter{Scopes: audit.AdminScopes, Actions: []string{audit.GroupMemberRemove}}); len(got) != 0 {
		t.Errorf("recorded: %+v", got)
	}
	if code, body := leave("carol"); code != http.StatusBadRequest || !strings.Contains(body, "at least one owner") {
		t.Errorf("the only owner: %d %s", code, body)
	}
	if got := s.roles(gid); got != acme {
		t.Fatalf("now %s", got)
	}
	for _, x := range []struct{ who, then string }{{"bob", "carol:owner erin:member"}, {"erin", "carol:owner"}} {
		if code, body := leave(x.who); code != http.StatusOK || s.roles(gid) != x.then {
			t.Errorf("%s: %d %s, now %s", x.who, code, body, s.roles(gid))
		}
	}
	// With another owner there, an owner may go.
	if err := s.users.SetMember(gid, ids["bob"], auth.RoleOwner); err != nil {
		t.Fatal(err)
	}
	if code, body := leave("carol"); code != http.StatusOK || s.roles(gid) != "bob:owner" {
		t.Errorf("one of two owners: %d %s, now %s", code, body, s.roles(gid))
	}
	// Out of it, there is nothing of it for them any more.
	if w := s.do("GET", "/api/state", "", as["carol"]); strings.Contains(w.Body.String(), gid) || strings.Contains(w.Body.String(), hush) {
		t.Errorf("having left: %s", w.Body)
	}
	got := s.entries(t, audit.Filter{Scopes: audit.AdminScopes, Actions: []string{audit.GroupMemberRemove}})
	if len(got) != 3 {
		t.Fatalf("recorded: %+v", got)
	}
	for _, e := range got {
		if e.Detail["left"] != true || e.Detail["asAdmin"] != nil {
			t.Errorf("recorded: %+v", e)
		}
	}
}

// Who is in a group, its plugins, and deleting it with its paddocks take a
// passkey check from the last 15 minutes; one's own leaving, making a group
// and an owner's deleting one that has no paddocks take none. An admin who
// isn't in it is always asked: whether they are doesn't tell what it has.
func TestGroupSettingsPasskey(t *testing.T) {
	s, as, gid, ids := groupPeople(t)
	at := "/api/groups/" + gid
	const quarter = 15 * time.Minute
	for _, c := range []struct {
		who, what, method, path, body string
		asks                          bool
	}{
		{"carol", "add", "POST", at + "/members", `{"user":"` + ids["dave"] + `","role":"member","was":""}`, true},
		{"alice", "add, as an admin", "POST", at + "/members", `{"user":"` + ids["dave"] + `","role":"member","was":""}`, true},
		{"carol", "make an owner", "POST", at + "/members", `{"user":"` + ids["bob"] + `","role":"owner","was":"member"}`, true},
		{"carol", "a role, as it is", "POST", at + "/members", `{"user":"` + ids["bob"] + `","role":"member","was":"member"}`, true},
		{"carol", "remove", "DELETE", at + "/members/" + ids["bob"], "", true},
		{"bob", "leave", "DELETE", at + "/members/" + ids["bob"], "", false},
		{"carol", "plugins", "PUT", at + "/plugins", `{"plugins":{}}`, true},
		{"alice", "who makes them", "PATCH", "/api/admin/settings", `{"adminGroups":true}`, true},
		{"alice", "everyone makes them", "PATCH", "/api/admin/settings", `{"adminGroups":false}`, true},
	} {
		for _, x := range []struct {
			ago  time.Duration
			asks bool
		}{{24 * time.Hour, c.asks}, {quarter + time.Second, c.asks}, {quarter - time.Minute, false}} {
			setVerifiedAt(t, s, time.Now().Add(-x.ago))
			w := s.do(c.method, c.path, c.body, as[c.who])
			if reauthAsked(w) != x.asks || !x.asks && w.Code != http.StatusOK {
				t.Errorf("%s: %s, checked %s ago: %d %s", c.who, c.what, x.ago, w.Code, w.Body)
			}
			if x.asks && s.roles(gid) != acme {
				t.Errorf("%s: %s changed something before the check: %s", c.who, c.what, s.roles(gid))
			}
			s.restore(t, gid, ids)
		}
	}

	// Deleting it: with its projects gone, a paddock is what takes a check.
	s.m.Store().DeleteProject("shop")
	for _, who := range []string{"carol", "alice"} {
		setVerifiedAt(t, s, time.Now().Add(-quarter-time.Second))
		if w := s.do("DELETE", at, "", as[who]); !reauthAsked(w) || s.roles(gid) != acme {
			t.Errorf("%s deletes it with a paddock: %d %s, now %s", who, w.Code, w.Body, s.roles(gid))
		}
		if _, there := s.m.Store().Paddock("team"); !there {
			t.Fatal("its paddock is gone")
		}
	}
	setVerifiedAt(t, s, time.Now().Add(-quarter+time.Minute))
	if w := s.do("DELETE", at, "", as["carol"]); w.Code != http.StatusOK || s.roles(gid) != "gone" {
		t.Errorf("deleted with a check: %d %s, now %s", w.Code, w.Body, s.roles(gid))
	}
	if _, there := s.m.Store().Paddock("team"); there {
		t.Error("its paddock is still there")
	}
	setVerifiedAt(t, s, time.Now().Add(-24*time.Hour))
	w := s.do("POST", "/api/groups", `{"name":"plain"}`, as["carol"])
	var g groupInfo
	if _ = json.Unmarshal(w.Body.Bytes(), &g); w.Code != http.StatusOK || g.MyRole != auth.RoleOwner {
		t.Fatalf("a new one: %d %s", w.Code, w.Body)
	}
	if w := s.do("DELETE", "/api/groups/"+g.ID, "", as["alice"]); !reauthAsked(w) || s.roles(g.ID) != "carol:owner" || strings.Contains(w.Body.String(), "paddock") {
		t.Errorf("one without paddocks, by an admin who isn't in it: %d %s, now %s", w.Code, w.Body, s.roles(g.ID))
	}
	if w := s.do("DELETE", "/api/groups/"+g.ID, "", as["carol"]); w.Code != http.StatusOK {
		t.Errorf("one without paddocks: %d %s", w.Code, w.Body)
	}
	// One who is in it sees that it has none.
	w = s.do("POST", "/api/groups", `{"name":"plain"}`, as["carol"])
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	if err := s.users.SetMember(g.ID, ids["erin"], auth.RoleMember); err != nil {
		t.Fatal(err)
	}
	if w := s.do("DELETE", "/api/groups/"+g.ID, "", as["erin"]); w.Code != http.StatusOK {
		t.Errorf("one without paddocks, by an admin who is in it: %d %s", w.Code, w.Body)
	}
}

// What a page of a while ago says doesn't undo what was done since: someone
// taken out isn't put back by a new role, and an owner isn't made a member by
// being added.
func TestGroupSettingsChangedMeanwhile(t *testing.T) {
	s, as, gid, ids := groupPeople(t)
	setVerifiedAt(t, s, time.Now())
	at := "/api/groups/" + gid
	role := func(who, role, was string) *struct {
		Error string
		Now   *string
	} {
		t.Helper()
		w := s.do("POST", at+"/members", fmt.Sprintf(`{"user":%q,"role":%q,"was":%q}`, ids[who], role, was), as["carol"])
		if w.Code == http.StatusOK {
			return nil
		}
		if w.Code != http.StatusConflict {
			t.Fatalf("%s %s %s: %d %s", who, role, was, w.Code, w.Body)
		}
		var v struct {
			Error string
			Now   *string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Now == nil {
			t.Fatalf("%s %s %s: %s", who, role, was, w.Body)
		}
		return &v
	}
	refused := func(what, who, to, was, now string) {
		t.Helper()
		before := s.roles(gid)
		if v := role(who, to, was); v == nil || *v.Now != now || s.roles(gid) != before {
			t.Errorf("%s: %+v, now %s", what, v, s.roles(gid))
		}
	}
	refused("a role for someone who is out by now", "dave", "owner", "member", "")
	refused("adding someone who is an owner by now", "carol", "member", "", "owner")
	if err := s.users.SetMember(gid, ids["dave"], auth.RoleOwner); err != nil {
		t.Fatal(err)
	}
	refused("adding someone who was made an owner", "dave", "member", "", "owner")
	// (As it is to be already, whoever did it.)
	if v := role("dave", "owner", "member"); v != nil {
		t.Errorf("an owner already: %+v", v)
	}
	if v := role("bob", "member", ""); v != nil {
		t.Errorf("in it already: %+v", v)
	}
	// Without was, as scripts send it: as before.
	if w := s.do("POST", at+"/members", `{"user":"dave","role":"member"}`, as["carol"]); w.Code != http.StatusOK || s.roles(gid) != acme+"" && !strings.Contains(s.roles(gid), "dave:member") {
		t.Errorf("without was: %d %s, now %s", w.Code, w.Body, s.roles(gid))
	}
	s.restore(t, gid, ids)

	// Two at once: one of them, and never both.
	both := func(n int, send func(i int) int) (ok int) {
		var wg sync.WaitGroup
		codes := make([]int, n)
		for i := range n {
			wg.Go(func() { codes[i] = send(i) })
		}
		wg.Wait()
		for _, c := range codes {
			switch c {
			case http.StatusOK:
				ok++
			case http.StatusConflict:
			default:
				t.Errorf("codes %v", codes)
			}
		}
		return ok
	}
	for range 10 {
		if ok := both(2, func(i int) int {
			return s.do("POST", at+"/members", fmt.Sprintf(`{"user":%q,"role":%q,"was":""}`, ids["dave"], []string{"owner", "member"}[i]), as["carol"]).Code
		}); ok != 1 {
			t.Fatalf("%d of 2 added dave, now %s", ok, s.roles(gid))
		}
		s.restore(t, gid, ids)
	}
	set := func(name string) string { return `{"enabledPlugins":{"` + name + `@m1":true}}` }
	now := `{"enabledPlugins":{"hush-one@m1":true,"hush-two@m1":true}}`
	w := s.do("PUT", at+"/plugins", `{"plugins":`+set("mine")+`,"was":`+set("another")+`}`, as["carol"])
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"now":`+now) {
		t.Errorf("plugins changed meanwhile: %d %s", w.Code, w.Body)
	}
	for i := range 10 {
		if ok := both(4, func(j int) int {
			return s.do("PUT", at+"/plugins", fmt.Sprintf(`{"plugins":%s,"was":%s}`, set(fmt.Sprintf("p%d-%d", i, j)), now), as["carol"]).Code
		}); ok != 1 {
			t.Fatalf("%d of 4 saved the plugins", ok)
		}
		got, err := sandbox.ReadPluginSet(s.m.Sandbox().GroupPluginsPath(gid))
		if err != nil || len(got.EnabledPlugins) != 1 {
			t.Fatalf("plugins %+v %v", got, err)
		}
		b, _ := json.Marshal(got)
		now = string(b)
	}
	// Mine and the server's, too.
	for _, path := range []string{"/api/me/plugins", "/api/shared/plugins"} {
		if w := s.do("PUT", path, `{"plugins":`+set("one")+`,"was":{}}`, as["alice"]); w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
		if w := s.do("PUT", path, `{"plugins":`+set("two")+`,"was":{}}`, as["alice"]); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"now":`+set("one")) {
			t.Errorf("%s changed meanwhile: %d %s", path, w.Code, w.Body)
		}
	}
}

// Of a group, those who aren't in it hear nothing; an admin who isn't hears
// its name and who is in it, and nothing of its projects and paddocks.
func TestGroupSettingsTellNobody(t *testing.T) {
	s, as, gid, ids := groupPeople(t)
	setVerifiedAt(t, s, time.Now())
	at := "/api/groups/" + gid
	s.m.Store().PutProject(model.Project{ID: "own", Name: "own-carol project", Path: t.TempDir(), OwnerUser: ids["carol"], Runtime: "container"})
	asks := []struct{ method, path, body string }{
		{"GET", "/api/state", ""},
		{"GET", at + "/plugins", ""},
		{"POST", at + "/members", `{"user":"` + ids["bob"] + `","role":"owner","was":""}`},
		{"POST", at + "/members", `{"user":"` + ids["carol"] + `","role":"member","was":"owner"}`},
		{"DELETE", at + "/members/" + ids["carol"], ""},
		{"DELETE", at, ""},
		{"PUT", at + "/plugins", `{"plugins":{},"was":{}}`},
	}
	for who, never := range map[string][]string{
		"dave": {gid, "acme", hush, sesame, "own-carol", "own-bob"},
		// (Its plugins are an admin's to change: they read their names.)
		"alice": {"hush client", "hush shop", "hush.example", "hush-org", "HUSH_", sesame, "own-carol", "own-bob"},
	} {
		for _, c := range asks {
			w := s.do(c.method, c.path, c.body, as[who])
			for _, x := range never {
				if strings.Contains(w.Body.String(), x) {
					t.Errorf("%s: %s %s tells %s: %d %s", who, c.method, c.path, x, w.Code, w.Body)
				}
			}
		}
	}
	// Those in it hear nobody's own.
	for _, c := range asks[:2] {
		if w := s.do(c.method, c.path, c.body, as["bob"]); strings.Contains(w.Body.String(), "own-carol") || strings.Contains(w.Body.String(), sesame) {
			t.Errorf("bob: %s tells what is carol's: %s", c.path, w.Body)
		}
	}
	if got := s.roles(gid); got != acme {
		t.Errorf("now %s", got)
	}
}
