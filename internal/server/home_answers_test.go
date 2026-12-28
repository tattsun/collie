package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/session"
)

// Everyone has their own rules for what Home may answer, a group's paddock
// or not: nobody is told of another's, or changes one. Adding or widening
// one takes a recent passkey check; deleting or narrowing it doesn't.
func TestHomeAnswersOneByOne(t *testing.T) {
	s := newPaddockServer(t)
	admin, _ := s.users.CreateUser("alice", "", true)
	owner, _ := s.users.CreateUser("bob", "", false)
	member, _ := s.users.CreateUser("carol", "", false)
	stranger, _ := s.users.CreateUser("dave", "", false)
	g, err := s.users.CreateGroup("acme", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.users.SetMember(g.ID, member.ID, auth.RoleMember); err != nil {
		t.Fatal(err)
	}
	w := s.do("POST", "/api/paddocks", `{"name":"Client A","group":"`+g.ID+`"}`, s.signIn(t, owner.ID))
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	if pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body.String())
	}
	for _, p := range []model.Project{
		{ID: "shop", OwnerGroup: g.ID, Runtime: "container"},
		{ID: "client", OwnerGroup: g.ID, Runtime: "container", Paddock: pd.ID},
	} {
		p.Name, p.Path = p.ID, t.TempDir()
		s.m.Store().PutProject(p)
	}
	people := map[string]string{admin.ID: "alice", owner.ID: "bob", member.ID: "carol", stranger.ID: "dave"}
	as := map[string]reqOpt{}
	for uid := range people {
		as[uid] = s.signIn(t, uid)
	}
	type answer struct {
		Rules []session.AnswerRule `json:"rules"`
		Error string               `json:"error"`
		Now   []session.AnswerRule `json:"now"`
	}
	do := func(uid, method, path, body string, want int) answer {
		t.Helper()
		w := s.do(method, "/api/me/home-answers"+path, body, as[uid])
		if w.Code != want {
			t.Fatalf("%s: %s %s: %d %s", people[uid], method, path, w.Code, w.Body.String())
		}
		for other, name := range people {
			if other != uid && strings.Contains(w.Body.String(), "of "+name) {
				t.Errorf("%s's answer has a rule of %s's: %s", people[uid], name, w.Body.String())
			}
		}
		var a answer
		_ = json.Unmarshal(w.Body.Bytes(), &a)
		return a
	}
	inGroup := func(uid string) bool { return uid == owner.ID || uid == member.ID }
	for uid, name := range people {
		do(uid, "POST", "", `{"text":"Ports of `+name+`"}`, 200)
		project, paddock := 400, 404
		if inGroup(uid) {
			project, paddock = 200, 200
		}
		do(uid, "POST", "", `{"text":"Branches of `+name+`","project":"shop"}`, project)
		do(uid, "POST", "", `{"paddock":"`+pd.ID+`","text":"Words of `+name+`"}`, paddock)
	}
	rules := map[string][]session.AnswerRule{}
	for uid := range people {
		rules[uid] = do(uid, "GET", "", "", 200).Rules
		want := 1
		if inGroup(uid) {
			want = 3
		}
		if len(rules[uid]) != want {
			t.Errorf("%s has %+v", people[uid], rules[uid])
		}
	}
	// Not another's: not an admin, not the group's owner.
	theirs := rules[member.ID][0]
	was := `"was":{"text":"` + theirs.Text + `"}`
	for _, uid := range []string{admin.ID, owner.ID, stranger.ID} {
		do(uid, "PUT", "/"+theirs.ID, `{"text":"x",`+was+`}`, 404)
		do(uid, "DELETE", "/"+theirs.ID, "", 404)
	}
	if now := do(member.ID, "GET", "", "", 200).Rules; len(now) != 3 || now[0] != theirs {
		t.Errorf("carol's rules: %+v", now)
	}

	// Without a recent passkey check: only what lets Home answer less.
	s.stalePasskeyCheck(t)
	me := as[member.ID]
	stale := func(method, path, body string) bool {
		t.Helper()
		return reauthAsked(s.do(method, "/api/me/home-answers"+path, body, me))
	}
	shop := rules[member.ID][1]
	if shop.Project != "shop" {
		shop = rules[member.ID][2]
	}
	if !stale("POST", "", `{"text":"One more"}`) || !stale("PUT", "/"+theirs.ID, `{"text":"Ports and hosts",`+was+`}`) ||
		!stale("PUT", "/"+shop.ID, `{"text":"`+shop.Text+`","was":{"text":"`+shop.Text+`","project":"shop"}}`) {
		t.Error("adding a rule, changing one's words or widening it takes no passkey check")
	}
	got := do(member.ID, "PUT", "/"+theirs.ID, `{"text":"`+theirs.Text+`","project":"shop",`+was+`}`, 200)
	if len(got.Rules) != 3 {
		t.Errorf("told of %+v, not of all of mine", got.Rules)
	}
	// The page of another device still has it as it was.
	old := do(member.ID, "PUT", "/"+theirs.ID, `{"text":"`+theirs.Text+`","project":"shop",`+was+`}`, http.StatusConflict)
	if old.Error == "" || len(old.Now) != 3 {
		t.Errorf("changed meanwhile: %+v", old)
	}
	do(member.ID, "DELETE", "/"+theirs.ID, "", 200)
	do(member.ID, "DELETE", "/"+theirs.ID, "", 404)

	// Audited, without the words.
	n := 0
	for _, e := range s.entries(t, audit.Filter{About: member.ID, Actions: []string{audit.HomeRules}}) {
		n++
		if b, _ := json.Marshal(e); strings.Contains(string(b), "of carol") {
			t.Errorf("the audit log has the rule: %s", b)
		}
	}
	if n != 5 {
		t.Errorf("%d changes in the audit log, not 5", n)
	}
}

// The instructions for all sessions: a page that has them as they were
// before another device changed them doesn't save over that. One that says
// nothing of it does, as pages did before.
func TestInstructionsChangedMeanwhile(t *testing.T) {
	s := newAuditedServer(t, Options{})
	bob, _ := s.users.CreateUser("bob", "", false)
	me := s.signIn(t, bob.ID)
	patch := func(body string) (int, string, string) {
		t.Helper()
		w := s.do("PATCH", "/api/me/session-prefs", body, me)
		var v struct {
			Instructions string               `json:"instructions"`
			Now          session.SessionPrefs `json:"now"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v.Instructions, v.Now.Instructions
	}
	for _, c := range []struct {
		body string
		code int
		now  string
	}{
		{`{"instructions":"One","instructionsWas":""}`, 200, "One"},
		{`{"instructions":"Two","instructionsWas":"One"}`, 200, "Two"},
		{`{"instructions":"Mine","instructionsWas":"One"}`, 409, "Two"},
		{`{"instructions":"","instructionsWas":"One"}`, 409, "Two"},
		// Typed the same, or with other spaces around: nothing is lost.
		{`{"instructions":"Two","instructionsWas":"One"}`, 200, "Two"},
		{`{"instructions":"Three","instructionsWas":" Two\r\n"}`, 200, "Three"},
		{`{"theme":"dark","instructionsWas":"One"}`, 200, "Three"},
		{`{"instructions":"Four"}`, 200, "Four"},
	} {
		code, saved, now := patch(c.body)
		if code != c.code || saved+now != c.now || s.m.SessionPrefs(bob.ID).Instructions != c.now {
			t.Errorf("%s: %d, %q %q, and kept is %q", c.body, code, saved, now, s.m.SessionPrefs(bob.ID).Instructions)
		}
	}
	s.stalePasskeyCheck(t)
	if w := s.do("PATCH", "/api/me/session-prefs", `{"instructions":"Five","instructionsWas":"Four"}`, me); !reauthAsked(w) {
		t.Errorf("no passkey check: %d %s", w.Code, w.Body.String())
	}
}
