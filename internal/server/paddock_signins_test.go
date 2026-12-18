package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// My agents' sign-ins for a paddock, over the same routes as my own under
// /api/paddocks/{paddock}/: they are kept apart from mine and from those
// for my other paddocks, a group's members each have their own there, and
// nobody else reaches them.
func TestPaddockSignInsAPI(t *testing.T) {
	s := newPaddockServer(t)
	sb := s.m.Sandbox()
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	dave, _ := s.users.CreateUser("dave", "", false)
	me, asCarol, asDave := s.signIn(t, bob.ID), s.signIn(t, carol.ID), s.signIn(t, dave.ID)
	g, _ := s.users.CreateGroup("team", bob.ID)
	if err := s.users.SetMember(g.ID, dave.ID, "member"); err != nil {
		t.Fatal(err)
	}
	paddock := func(body string) model.Paddock {
		t.Helper()
		w := s.do("POST", "/api/paddocks", body, me)
		var pd model.Paddock
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &pd) != nil || pd.ID == "" {
			t.Fatalf("paddock %s: %d %s", body, w.Code, w.Body.String())
		}
		return pd
	}
	acme, other, team := paddock(`{"name":"Acme"}`), paddock(`{"name":"Other"}`), paddock(`{"name":"Team","group":"`+g.ID+`"}`)
	base := func(pd string) string {
		if pd == "" {
			return "/api/me"
		}
		return "/api/paddocks/" + pd
	}
	status := func(as reqOpt, pd string) signInsStatus {
		t.Helper()
		var st signInsStatus
		for _, k := range []string{"codex", "antigravity", "opencode"} {
			w := s.do("GET", base(pd)+"/"+k, "", as)
			if w.Code != http.StatusOK {
				t.Fatalf("GET %s/%s: %d %s", base(pd), k, w.Code, w.Body.String())
			}
			var err error
			switch k {
			case "codex":
				err = json.Unmarshal(w.Body.Bytes(), &st.Codex)
			case "antigravity":
				err = json.Unmarshal(w.Body.Bytes(), &st.Antigravity)
			default:
				err = json.Unmarshal(w.Body.Bytes(), &st.OpenCode)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		return st
	}
	empty := func(what string, st signInsStatus) {
		t.Helper()
		if st.Codex == nil || st.Codex.Login != nil || st.Antigravity == nil || st.Antigravity.Login != nil || st.OpenCode == nil || len(st.OpenCode.Providers) != 0 {
			t.Errorf("%s: not empty: codex %+v, antigravity %+v, opencode %+v", what, st.Codex, st.Antigravity, st.OpenCode)
		}
	}
	signedIn := func(what string, st signInsStatus) {
		t.Helper()
		if st.Codex == nil || st.Codex.Login == nil || st.Codex.Login.Kind != "apiKey" || st.Antigravity == nil || st.Antigravity.Login == nil ||
			st.OpenCode == nil || len(st.OpenCode.Providers) != 1 || st.OpenCode.Providers[0].ID != "openrouter" {
			t.Errorf("%s: not signed in: codex %+v, antigravity %+v, opencode %+v", what, st.Codex, st.Antigravity, st.OpenCode)
		}
	}
	signIn := func(as reqOpt, pd string) {
		t.Helper()
		for _, c := range []struct{ path, body string }{
			{"/codex/key", `{"key":"sk-proj-secret123"}`},
			{"/antigravity/key", `{"key":"AIzaSecret123"}`},
			{"/opencode/key", `{"provider":"openrouter","key":"sk-or-Secret123"}`},
		} {
			w := s.do("PUT", base(pd)+c.path, c.body, as)
			if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "ecret123") {
				t.Fatalf("PUT %s%s: %d %s", base(pd), c.path, w.Code, w.Body.String())
			}
		}
	}

	// Signed in for Acme only.
	signIn(me, acme.ID)
	signedIn("Acme", status(me, acme.ID))
	empty("mine outside paddocks", status(me, ""))
	empty("Other", status(me, other.ID))
	empty("Team", status(me, team.ID))
	if _, ok := sb.CodexLoginFor(sandbox.SignIns{User: bob.ID}); ok {
		t.Error("the Codex login for Acme is bob's own")
	}
	if _, ok := sb.CodexLoginFor(sandbox.SignIns{User: bob.ID, Paddock: acme.ID}); !ok {
		t.Error("no Codex login for Acme")
	}
	files := func(dir string) (n int) {
		filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() && !strings.HasSuffix(d.Name(), ".lock") {
				n++
			}
			return nil
		})
		return n
	}
	for _, d := range []string{"codex-auth", "antigravity-auth", "opencode-auth"} {
		if n := files(filepath.Join(sb.UserDir(bob.ID), d)); n > 0 {
			t.Errorf("%s: %d file(s) in bob's own", d, n)
		}
		if n := files(filepath.Join(sb.UserDir(bob.ID), "paddocks", acme.ID, d)); n == 0 {
			t.Errorf("%s: nothing in Acme's", d)
		}
	}

	// All of it in one, as the paddock's page reads it.
	w := s.do("GET", "/api/paddocks/"+acme.ID+"/sign-ins", "", me)
	var all signInsStatus
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &all) != nil {
		t.Fatalf("sign-ins: %d %s", w.Code, w.Body.String())
	}
	signedIn("sign-ins", all)
	if strings.Contains(w.Body.String(), "ecret123") {
		t.Errorf("a key in the answer: %s", w.Body.String())
	}

	// A group's paddock: dave, a member, has his own there; bob's isn't his.
	signIn(me, team.ID)
	empty("dave in Team", status(asDave, team.ID))
	signIn(asDave, team.ID)
	if w := s.do("DELETE", base(team.ID)+"/codex", "", asDave); w.Code != http.StatusOK {
		t.Fatalf("dave signs out: %d %s", w.Code, w.Body.String())
	}
	signedIn("bob in Team, after dave signed out", status(me, team.ID))

	// Signing out of Acme leaves mine and Team's.
	signIn(me, "")
	for _, c := range []string{"/codex", "/antigravity", "/opencode/provider?id=openrouter"} {
		if w := s.do("DELETE", base(acme.ID)+c, "", me); w.Code != http.StatusOK {
			t.Fatalf("DELETE %s: %d %s", c, w.Code, w.Body.String())
		}
	}
	empty("Acme, signed out", status(me, acme.ID))
	signedIn("mine, after Acme's sign-out", status(me, ""))
	signedIn("Team, after Acme's sign-out", status(me, team.ID))

	// Nobody else reaches them, nor a paddock that isn't there.
	signIn(me, acme.ID)
	for _, as := range []struct {
		who string
		opt reqOpt
		pd  string
	}{{"carol", asCarol, acme.ID}, {"dave", asDave, acme.ID}, {"carol", asCarol, team.ID}, {"bob", me, "nope"}} {
		for _, c := range []struct{ method, path, body string }{
			{"GET", "/sign-ins", ""},
			{"GET", "/codex", ""},
			{"PUT", "/codex/key", `{"key":"sk-proj-planted"}`},
			{"DELETE", "/codex", ""},
			{"POST", "/codex/login", ""},
			{"GET", "/antigravity", ""},
			{"PUT", "/antigravity/key", `{"key":"AIzaPlanted"}`},
			{"DELETE", "/antigravity", ""},
			{"POST", "/antigravity/login", ""},
			{"GET", "/opencode", ""},
			{"PUT", "/opencode/key", `{"provider":"openai","key":"sk-planted"}`},
			{"DELETE", "/opencode/provider?id=openrouter", ""},
		} {
			if w := s.do(c.method, "/api/paddocks/"+as.pd+c.path, c.body, as.opt); w.Code != http.StatusNotFound {
				t.Errorf("%s: %s %s in %s: %d %s", as.who, c.method, c.path, as.pd, w.Code, w.Body.String())
			}
		}
	}
	signedIn("Acme, after the others tried", status(me, acme.ID))
	if l, ok := sb.CodexLoginFor(sandbox.SignIns{User: carol.ID, Paddock: acme.ID}); ok {
		t.Errorf("carol has a Codex login for Acme: %+v", l)
	}

	// A sign-in under way is reached where it was started only: not as
	// one of bob's own, of another paddock or of one that isn't there.
	for _, k := range []string{"codex", "antigravity"} {
		w := s.do("POST", base(acme.ID)+"/"+k+"/login", "", me)
		var l struct{ ID string }
		if json.Unmarshal(w.Body.Bytes(), &l) != nil || l.ID == "" {
			t.Fatalf("%s sign-in: %d %s", k, w.Code, w.Body.String())
		}
		for _, b := range []string{base(""), base(other.ID), "/api/paddocks/nope"} {
			if w := s.do("GET", b+"/"+k+"/login/"+l.ID, "", me); w.Code != http.StatusNotFound {
				t.Errorf("%s sign-in for Acme under %s: %d %s", k, b, w.Code, w.Body.String())
			}
			if w := s.do("DELETE", b+"/"+k+"/login/"+l.ID, "", me); w.Code == http.StatusOK && k == "codex" {
				if w := s.do("GET", base(acme.ID)+"/"+k+"/login/"+l.ID, "", me); w.Code != http.StatusOK {
					t.Errorf("%s sign-in for Acme cancelled under %s", k, b)
				}
			}
		}
		if k == "antigravity" {
			if w := s.do("POST", base(other.ID)+"/antigravity/login/"+l.ID+"/code", `{"code":"4/abc"}`, me); w.Code != http.StatusNotFound {
				t.Errorf("a code for Acme's sign-in under Other: %d %s", w.Code, w.Body.String())
			}
		}
		if w := s.do("GET", base(acme.ID)+"/"+k+"/login/"+l.ID, "", asCarol); w.Code != http.StatusNotFound {
			t.Errorf("carol sees bob's %s sign-in: %d", k, w.Code)
		}
		if w := s.do("GET", base(acme.ID)+"/"+k+"/login/"+l.ID, "", me); w.Code != http.StatusOK {
			t.Errorf("%s sign-in for Acme under Acme: %d %s", k, w.Code, w.Body.String())
		}
		s.do("DELETE", base(acme.ID)+"/"+k+"/login/"+l.ID, "", me)
	}

	// The audit log says which paddock's, and whose.
	var inAcme, outside int
	for _, e := range s.entries(t, audit.Filter{About: bob.ID}) {
		if e.Action != audit.CodexSignIn && e.Action != audit.AntigravitySignIn && e.Action != audit.OpenCodeKey {
			continue
		}
		switch e.Detail["paddock"] {
		case acme.ID:
			inAcme++
			if e.Detail["paddockName"] != "Acme" {
				t.Errorf("no paddock name: %+v", e)
			}
		case nil:
			outside++
		}
	}
	if inAcme != 6 || outside != 3 {
		t.Errorf("audit: %d entries for Acme (want 6), %d outside paddocks (want 3)", inAcme, outside)
	}
}
