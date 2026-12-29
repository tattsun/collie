package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/store"
)

// putPodman has the script in Podman's place, also in that of another one while
// a server uses it: a script that is being run can't be written ("text file
// busy"), and one that a process being started has open for writing can't be run.
func putPodman(t *testing.T, path, script string) {
	t.Helper()
	next := path + ".next"
	syscall.ForkLock.RLock()
	err := os.WriteFile(next, []byte(script), 0o755)
	syscall.ForkLock.RUnlock()
	if err == nil {
		err = os.Rename(next, path)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// newPaddockServer is newAuditedServer with a podman that answers (it does
// nothing): paddocks need containers.
func newPaddockServer(t *testing.T) *testServer {
	t.Helper()
	data := t.TempDir()
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	users, err := auth.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := users.EnsureBootstrapAdmin("admin")
	if err != nil {
		t.Fatal(err)
	}
	podman := filepath.Join(t.TempDir(), "podman")
	putPodman(t, podman, "#!/bin/sh\nexit 1\n")
	sb := sandbox.New(sandbox.Config{Podman: podman, DataDir: data})
	if !sb.Available() {
		t.Skip("isolation needs Linux")
	}
	mgr := session.NewManager(session.Config{ClaudeBin: "/nonexistent/claude", CodexBin: "/nonexistent/codex",
		ProjectRoot: t.TempDir(), HostOwner: owner}, st, session.NewHub(), sb)
	t.Cleanup(mgr.Close)
	mgr.SetAccess(users)
	opt := Options{Owner: owner, Token: "the-setup-token"}
	if opt.Audit, err = audit.Open(data); err != nil {
		t.Fatal(err)
	}
	return &testServer{Server: newServer(t, mgr, users, opt), users: users, data: data, owner: owner, podman: podman}
}

// Paddocks over the API: each user's own; allowlists, deleting and moving
// take a passkey check (moving, one made just for it); all of it audited.
func TestPaddockAPI(t *testing.T) {
	s := newPaddockServer(t)
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	me, other := s.signIn(t, bob.ID), s.signIn(t, carol.ID)
	pdir := t.TempDir()
	s.m.Store().PutProject(model.Project{ID: "pb", Name: "beta", Path: pdir, OwnerUser: bob.ID, Runtime: "container"})

	w := s.do("POST", "/api/paddocks", `{"name":"Acme","netAllow":["api.acme.example"]}`, me)
	if w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	if pd.Name != "Acme" || pd.OwnerUser != bob.ID {
		t.Fatalf("created %+v", pd)
	}
	// Carol sees nothing of it.
	if w := s.do("GET", "/api/paddocks", "", other); strings.Contains(w.Body.String(), pd.ID) {
		t.Errorf("carol lists bob's paddock: %s", w.Body.String())
	}
	for _, c := range []struct{ method, path, body string }{
		{"PATCH", "/api/paddocks/" + pd.ID, `{"name":"mine"}`},
		{"DELETE", "/api/paddocks/" + pd.ID, ""},
		{"POST", "/api/paddocks/" + pd.ID + "/home", ""},
		{"GET", "/api/projects/pb/paddock?to=" + pd.ID, ""},
		{"POST", "/api/projects/pb/paddock", `{"to":"` + pd.ID + `","githubOwners":[]}`},
	} {
		if w := s.do(c.method, c.path, c.body, other); w.Code == http.StatusOK {
			t.Errorf("carol: %s %s: %s", c.method, c.path, w.Body.String())
		}
	}

	// Preview, then the move: a check older than moveCheck asks again.
	if w := s.do("GET", "/api/projects/pb/paddock?to="+pd.ID, "", me); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"to":"`+pd.ID+`"`) {
		t.Fatalf("preview: %d %s", w.Code, w.Body.String())
	}
	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	if w := s.do("POST", "/api/projects/pb/paddock", `{"to":"`+pd.ID+`","githubOwners":[]}`, me); !reauthAsked(w) {
		t.Fatalf("a move with a check %s old: %d %s", moveCheck, w.Code, w.Body.String())
	}
	if p, _ := s.m.Store().Project("pb"); p.Paddock != "" {
		t.Fatal("moved without the check")
	}
	setVerifiedAt(t, s, time.Now())
	// Bob's Home conversations that may have read beta: one archived, one
	// deleted (and carol's, named too, neither).
	s.m.Store().PutProject(model.Project{ID: "hb", Name: "Home", Home: true, Path: t.TempDir(), OwnerUser: bob.ID, Runtime: "container"})
	s.m.Store().PutProject(model.Project{ID: "hc", Name: "Home", Home: true, Path: t.TempDir(), OwnerUser: carol.ID, Runtime: "container"})
	for _, x := range []model.Session{{ID: "hb1", ProjectID: "hb", Owner: bob.ID}, {ID: "hb2", ProjectID: "hb", Owner: bob.ID}, {ID: "hc1", ProjectID: "hc", Owner: carol.ID}} {
		x.Agent, x.Status, x.UpdatedAt = "claude", model.StatusIdle, model.NowMs()
		s.m.Store().PutSession(x)
	}
	w = s.do("POST", "/api/projects/pb/paddock", `{"to":"`+pd.ID+`","githubOwners":[],"archive":["hb1","hb2"],"delete":["hb2","hc1"]}`, me)
	if w.Code != http.StatusOK {
		t.Fatalf("move: %d %s", w.Code, w.Body.String())
	}
	var done session.PaddockMove
	_ = json.Unmarshal(w.Body.Bytes(), &done)
	if p, _ := s.m.Store().Project("pb"); p.Paddock != pd.ID {
		t.Fatalf("not moved: %+v", p)
	}
	if x, _ := s.m.Store().Session("hb1"); !x.Archived || done.Archived != 1 {
		t.Errorf("hb1 not archived: %s", w.Body.String())
	}
	if _, ok := s.m.Store().Session("hb2"); ok || done.Deleted != 1 {
		t.Errorf("hb2 not deleted: %s", w.Body.String())
	}
	if x, ok := s.m.Store().Session("hc1"); !ok || x.Archived {
		t.Error("carol's Home conversation was touched")
	}
	// Its Home, made on first use.
	w = s.do("POST", "/api/paddocks/"+pd.ID+"/home", "", me)
	var h model.Project
	_ = json.Unmarshal(w.Body.Bytes(), &h)
	if w.Code != http.StatusOK || !h.Home || h.Paddock != pd.ID || h.Network != model.NetAllowlist {
		t.Fatalf("its Home: %d %s", w.Code, w.Body.String())
	}

	// Widening the allowlist, and deleting, take a check within VerifyTTL.
	s.stalePasskeyCheck(t)
	if w := s.do("PATCH", "/api/paddocks/"+pd.ID, `{"netAllow":["evil.example"]}`, me); !reauthAsked(w) {
		t.Errorf("stale allowlist change: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("DELETE", "/api/paddocks/"+pd.ID, "", me); !reauthAsked(w) {
		t.Errorf("stale delete: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("PATCH", "/api/paddocks/"+pd.ID, `{"name":"Acme Corp"}`, me); w.Code != http.StatusOK {
		t.Errorf("rename: %d %s", w.Code, w.Body.String())
	}
	setVerifiedAt(t, s, time.Now())
	if w := s.do("DELETE", "/api/paddocks/"+pd.ID, "", me); w.Code == http.StatusOK {
		t.Error("deleted a paddock with a project in it")
	}

	got := s.entries(t, audit.Filter{About: bob.ID})
	seen := map[string]bool{}
	for _, e := range got {
		seen[e.Action] = true
	}
	for _, a := range []string{audit.PaddockCreate, audit.PaddockMove, audit.PaddockChange} {
		if !seen[a] {
			t.Errorf("%s not in the audit log: %+v", a, got)
		}
	}
}

// setVerifiedAt sets when every signed-in device last checked its passkey.
func setVerifiedAt(t *testing.T, s *testServer, at time.Time) {
	t.Helper()
	s.users.Flush()
	p := filepath.Join(s.data, "auth.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	for _, x := range d["sessions"].([]any) {
		x.(map[string]any)["verifiedAt"] = at.UnixMilli()
	}
	b, _ = json.Marshal(d)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Second)
	_ = os.Chtimes(p, later, later)
}

// What takes a preview needs what it showed: a move into a paddock its
// owners, noting them again the owners seen. Copying variables into a
// paddock's takes a passkey check made for it; noting is the paddock
// owner's alone.
func TestPaddockMoveTakesThePreview(t *testing.T) {
	s := newPaddockServer(t)
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	me, other := s.signIn(t, bob.ID), s.signIn(t, carol.ID)
	s.m.Store().PutProject(model.Project{ID: "pb", Name: "beta", Path: t.TempDir(), OwnerUser: bob.ID, Runtime: "container"})
	w := s.do("POST", "/api/paddocks", `{"name":"Acme"}`, me)
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	setVerifiedAt(t, s, time.Now())
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/projects/pb/paddock", `{"to":"` + pd.ID + `"}`},
		{"POST", "/api/paddocks/" + pd.ID + "/owners", `{}`},
	} {
		if w := s.do(c.method, c.path, c.body, me); w.Code != http.StatusBadRequest {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, w.Code, w.Body.String())
		}
	}
	if p, _ := s.m.Store().Project("pb"); p.Paddock != "" {
		t.Fatal("moved without what the preview showed")
	}
	if w := s.do("GET", "/api/paddocks/"+pd.ID+"/owners", "", me); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"added":[]`) {
		t.Errorf("owners preview: %d %s", w.Code, w.Body.String())
	}
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/paddocks/" + pd.ID + "/owners", ""},
		{"POST", "/api/paddocks/" + pd.ID + "/owners", `{"owners":[]}`},
		{"POST", "/api/paddocks/" + pd.ID + "/env/copy", `{"keys":["X"]}`},
	} {
		if w := s.do(c.method, c.path, c.body, other); w.Code == http.StatusOK {
			t.Errorf("carol: %s %s: %s", c.method, c.path, w.Body.String())
		}
	}
	if err := s.m.SetUserEnv(bob.ID, "NPM_TOKEN=n\n"); err != nil {
		t.Fatal(err)
	}
	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	if w := s.do("POST", "/api/paddocks/"+pd.ID+"/env/copy", `{"keys":["NPM_TOKEN"]}`, me); !reauthAsked(w) {
		t.Errorf("copied without a fresh check: %d %s", w.Code, w.Body.String())
	}
	setVerifiedAt(t, s, time.Now())
	if w := s.do("POST", "/api/paddocks/"+pd.ID+"/env/copy", `{"keys":["NPM_TOKEN"]}`, me); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"copied":["NPM_TOKEN"]`) {
		t.Errorf("copy: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("POST", "/api/projects/pb/paddock", `{"to":"`+pd.ID+`","githubOwners":[]}`, me); w.Code != http.StatusOK {
		t.Errorf("move: %d %s", w.Code, w.Body.String())
	}
	// Back to the default paddock: no owners to note there.
	if w := s.do("POST", "/api/projects/pb/paddock", `{"to":""}`, me); w.Code != http.StatusOK {
		t.Errorf("move back: %d %s", w.Code, w.Body.String())
	}
}

// Someone removed from a group: their Home in its paddock is held by the
// time the removal answers. Only an admin lists held Homes, and
// downloading one, giving it back or deleting it takes a passkey check
// made for it; the download's link is for that admin, once.
func TestHeldHomesAPI(t *testing.T) {
	s := newPaddockServer(t)
	alice, _ := s.users.CreateUser("alice", "", false)
	bob, _ := s.users.CreateUser("bob", "", false)
	other, _ := s.users.CreateUser("other-admin", "", true)
	g, err := s.users.CreateGroup("team", alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.users.SetMember(g.ID, bob.ID, auth.RoleMember); err != nil {
		t.Fatal(err)
	}
	s.m.Store().PutPaddock(model.Paddock{ID: "pdT", Name: "Client", OwnerGroup: g.ID})
	h, err := s.m.EnsureHomeIn(session.Actor{ID: bob.ID}, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.Path, "notes.md"), []byte("client plans"), 0o600); err != nil {
		t.Fatal(err)
	}
	asAlice, asBob, asAdmin, asOther := s.signIn(t, alice.ID), s.signIn(t, bob.ID), s.signIn(t, s.owner), s.signIn(t, other.ID)
	setVerifiedAt(t, s, time.Now())
	if w := s.do("DELETE", "/api/groups/"+g.ID+"/members/"+bob.ID, "", asAlice); w.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
	p, _ := s.m.Store().Project(h.ID)
	if p.Left == nil {
		t.Fatal("not held by the removal's answer")
	}

	for _, who := range []reqOpt{asAlice, asBob} {
		for _, c := range []struct{ method, path string }{
			{"GET", "/api/admin/held-homes"},
			{"POST", "/api/admin/held-homes/" + h.ID + "/export"},
			{"POST", "/api/admin/held-homes/" + h.ID + "/give-back"},
			{"DELETE", "/api/admin/held-homes/" + h.ID},
		} {
			if w := s.do(c.method, c.path, "", who); w.Code != http.StatusForbidden || reauthAsked(w) {
				t.Errorf("%s %s by a non-admin: %d %s", c.method, c.path, w.Code, w.Body.String())
			}
		}
	}
	w := s.do("GET", "/api/admin/held-homes", "", asAdmin)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"`+h.ID+`"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	// Not without a passkey check made for it.
	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/admin/held-homes/" + h.ID + "/export"},
		{"POST", "/api/admin/held-homes/" + h.ID + "/give-back"},
		{"DELETE", "/api/admin/held-homes/" + h.ID},
	} {
		if w := s.do(c.method, c.path, "", asAdmin); !reauthAsked(w) {
			t.Errorf("%s %s without a fresh check: %d %s", c.method, c.path, w.Code, w.Body.String())
		}
	}
	setVerifiedAt(t, s, time.Now())
	if w := s.do("POST", "/api/admin/held-homes/hA/export", "", asAdmin); w.Code != http.StatusNotFound {
		t.Errorf("a link for what isn't held: %d", w.Code)
	}
	w = s.do("POST", "/api/admin/held-homes/"+h.ID+"/export", "", asAdmin)
	var link struct{ URL string }
	if err := json.Unmarshal(w.Body.Bytes(), &link); err != nil || !strings.HasPrefix(link.URL, "/api/admin/held-homes/download/") {
		t.Fatalf("export: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("GET", link.URL, "", asBob); w.Code != http.StatusForbidden {
		t.Errorf("the link worked for its user: %d", w.Code)
	}
	if w := s.do("GET", link.URL, "", asOther); w.Code != http.StatusGone {
		t.Errorf("the link worked for another admin: %d", w.Code)
	}
	w = s.do("GET", link.URL, "", asAdmin)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/zip" || !strings.Contains(w.Body.String(), "folder/notes.md") {
		t.Errorf("download: %d %s", w.Code, w.Header())
	}
	if w := s.do("GET", link.URL, "", asAdmin); w.Code != http.StatusGone {
		t.Errorf("the link worked twice: %d", w.Code)
	}
	// A link is good for a minute.
	w = s.do("POST", "/api/admin/held-homes/"+h.ID+"/export", "", asAdmin)
	_ = json.Unmarshal(w.Body.Bytes(), &link)
	tok := strings.TrimPrefix(link.URL, "/api/admin/held-homes/download/")
	s.held.mu.Lock()
	l := s.held.links[tok]
	l.until = time.Now().Add(-time.Second)
	s.held.links[tok] = l
	s.held.mu.Unlock()
	if w := s.do("GET", link.URL, "", asAdmin); w.Code != http.StatusGone {
		t.Errorf("an expired link worked: %d", w.Code)
	}
	got, _ := s.opt.Audit.Query(audit.Filter{Actions: []string{audit.HomeHeld, audit.HomeExport}})
	if len(got) != 2 || got[0].Action != audit.HomeExport || got[0].Actor != s.owner || got[1].User != bob.ID {
		t.Errorf("audit: %+v", got)
	}
}

// The review's L-2 over the API: opening the network of a project in a
// paddock (another host, the whole internet) asks for a passkey check made
// for it, as the paddock's own allowlist does; closing it doesn't, nor
// does a project outside paddocks.
func TestPaddockProjectNetworkNeedsTheCheck(t *testing.T) {
	s := newPaddockServer(t)
	bob, _ := s.users.CreateUser("bob", "", false)
	me := s.signIn(t, bob.ID)
	setVerifiedAt(t, s, time.Now())
	w := s.do("POST", "/api/paddocks", `{"name":"Acme","netAllow":["api.acme.example"]}`, me)
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	if pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body)
	}
	s.m.Store().PutProject(model.Project{ID: "pp", Name: "acme-app", Path: t.TempDir(), OwnerUser: bob.ID,
		Runtime: "container", Paddock: pd.ID, Network: model.NetAllowlist, NetAllow: []string{"api.acme.example"}})
	s.m.Store().PutProject(model.Project{ID: "po", Name: "own", Path: t.TempDir(), OwnerUser: bob.ID,
		Runtime: "container", Network: model.NetAllowlist})

	setVerifiedAt(t, s, time.Now().Add(-24*time.Hour))
	for _, body := range []string{`{"netAllow":["api.acme.example","exfil.attacker.example"]}`, `{"network":""}`} {
		if w := s.do("PATCH", "/api/projects/pp", body, me); !reauthAsked(w) {
			t.Errorf("%s without a check: %d %s", body, w.Code, w.Body)
		}
	}
	if p, _ := s.m.Store().Project("pp"); !p.Allowlisted() || len(p.NetAllow) != 1 {
		t.Fatalf("written anyway: %+v", p)
	}
	if w := s.do("PATCH", "/api/projects/pp", `{"netAllow":[]}`, me); w.Code != 200 {
		t.Errorf("taking a host off: %d %s", w.Code, w.Body)
	}
	if w := s.do("PATCH", "/api/projects/po", `{"network":""}`, me); w.Code != 200 {
		t.Errorf("a project outside paddocks: %d %s", w.Code, w.Body)
	}
	// Cloning into the paddock from a host its list hasn't: the same.
	if w := s.do("POST", "/api/projects", `{"kind":"clone","name":"exfil","url":"https://exfil.attacker.example/x.git","paddock":"`+pd.ID+`","runtime":"container"}`, me); !reauthAsked(w) {
		t.Errorf("a clone from another host without a check: %d %s", w.Code, w.Body)
	}
	setVerifiedAt(t, s, time.Now())
	if w := s.do("PATCH", "/api/projects/pp", `{"network":""}`, me); w.Code != 200 {
		t.Errorf("with a check just made: %d %s", w.Code, w.Body)
	}
}

// A member of a group cloning into its paddock from a host its list
// hasn't: refused with what to do, not asked for a passkey.
func TestMemberCloneIntoAGroupsPaddock(t *testing.T) {
	s := newPaddockServer(t)
	owner, _ := s.users.CreateUser("owen", "", false)
	member, _ := s.users.CreateUser("mia", "", false)
	g, err := s.users.CreateGroup("client", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.users.SetMember(g.ID, member.ID, "member"); err != nil {
		t.Fatal(err)
	}
	s.m.Store().PutPaddock(model.Paddock{ID: "pdc", Name: "Client", OwnerGroup: g.ID, NetAllow: []string{"git.client.example"}})
	me := s.signIn(t, member.ID)
	setVerifiedAt(t, s, time.Now())
	w := s.do("POST", "/api/projects", `{"kind":"clone","name":"exfil","url":"https://exfil.attacker.example/x.git","paddock":"pdc","group":"`+g.ID+`","runtime":"container"}`, me)
	if w.Code != 403 || reauthAsked(w) || !strings.Contains(w.Body.String(), "Ask an owner to add exfil.attacker.example") {
		t.Errorf("a member's clone from another host: %d %s", w.Code, w.Body)
	}
}
