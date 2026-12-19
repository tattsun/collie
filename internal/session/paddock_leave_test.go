package session

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
)

// leaveFixture: bob, a member of team, has a Home in the team's paddock
// (pdT) with a conversation, a note in its workspace, Claude Code's memory
// and a Codex login in its container's home; and, for the paddock, his
// own variables, sign-ins, pins and choices, copies of its secrets, GitHub
// choices, answer rules and schedules his Home made there. ptT is the
// team's project there.
type leaveFixture struct {
	m    *Manager
	g    *github.Service
	home model.Project
	conn string
}

func newLeaveFixture(t *testing.T) leaveFixture {
	t.Helper()
	m := paddockFixture(t)
	withPodman(t, m)
	withAudit(t, m)
	tok := "github_pat_" + strings.Repeat("b", 40)
	g := withGitHub(t, m, standInGitHub(t, map[string][]string{tok: {"team-client/app"}}))
	m.st.PutProject(model.Project{ID: "ptT", Name: "client app", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container", Paddock: "pdT"})
	bob := Actor{ID: "bob", Name: "bob"}
	h, err := m.EnsureHomeIn(bob, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.closeToolSockets(h.ID) })
	write(t, filepath.Join(h.Path, "notes.md"), "client plans")
	m.st.PutSession(model.Session{ID: "bob-home", ProjectID: h.ID, Owner: "bob", Title: "client chat", Status: model.StatusIdle})
	if err := m.st.AppendItem("bob-home", &model.Item{ID: "u1", Kind: model.KindUser, Text: "what did the client say?", By: "bob"}); err != nil {
		t.Fatal(err)
	}
	f, err := m.saveSessionFile("bob-home", "minutes.txt", []byte("the minutes"))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.st.AppendItem("bob-home", &model.Item{ID: "m1", Kind: model.KindMedia, Files: []model.File{f}, Done: true}); err != nil {
		t.Fatal(err)
	}
	ch := m.sb.HomeDir(h.ID, "bob")
	write(t, filepath.Join(ch, ".claude/projects/-workspace/memory/MEMORY.md"), "the client prefers mornings")
	write(t, filepath.Join(ch, ".claude/projects/-workspace/session.jsonl"), `{"raw":"transcript"}`)
	write(t, filepath.Join(ch, ".codex/auth.json"), `{"tokens":"bob-codex-login"}`)
	write(t, filepath.Join(ch, ".config/gh/hosts.yml"), "github.com:\n  oauth_token: gho_bob")

	ud := m.sb.UserDir("bob")
	for _, name := range []string{"env", "bring.json", "plugin-pins.json", "codex-auth/auth.json", "opencode-auth/auth.json", "antigravity-auth/oauth_creds.json"} {
		write(t, filepath.Join(ud, "paddocks", "pdT", name), "bob's "+name)
	}
	write(t, filepath.Join(ud, "paddock-env", "pdT", "ptT.secrets.env"), "CLIENT_API_KEY=client-secret-123456\n")
	write(t, filepath.Join(ud, "paddock-env", "pdT", h.ID+".secrets.env"), "CLIENT_API_KEY=client-secret-123456\n")
	c, _, err := g.AddTokenAs(t.Context(), "bob", tok, github.KindToken, github.TokenOpts{Label: "client"})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.SetPaddock("bob", "pdT", c.ID); err != nil {
		t.Fatal(err)
	}
	if err := g.SetProject("bob", "ptT", c.ID); err != nil {
		t.Fatal(err)
	}
	if err := g.SetProject("bob", "pt", c.ID); err != nil { // (not the paddock's)
		t.Fatal(err)
	}
	rules, _ := json.Marshal(map[string]any{"rules": []AnswerRule{
		{ID: "r1", Text: "say yes to tests", Paddock: "pdT"},
		{ID: "r2", Text: "say yes to lint"},
	}})
	write(t, filepath.Join(m.st.Dir(), "users", "bob", "home-answers.json"), string(rules))
	m.st.PutSchedule(model.Schedule{ID: "s-from-home", Owner: "bob", ProjectID: "ptT", FromHome: true, Paddock: "pdT", Cron: "0 3 * * *", TZ: "UTC"})
	m.st.PutSchedule(model.Schedule{ID: "s-in-home", Owner: "bob", ProjectID: h.ID, Cron: "0 4 * * *", TZ: "UTC"})
	m.st.PutSchedule(model.Schedule{ID: "s-own", Owner: "bob", ProjectID: "pt", Cron: "0 5 * * *", TZ: "UTC"})
	return leaveFixture{m: m, g: g, home: h, conn: c.ID}
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func there(path string) bool { _, err := os.Lstat(path); return err == nil }

// leave takes bob out of team, as the auth store's change does.
func (f leaveFixture) leave() {
	f.m.SetAccess(fakeAccess{"team": {"alice": "owner"}})
	f.m.EnforceAccess()
}

func (f leaveFixture) rejoin() {
	f.m.SetAccess(fakeAccess{"team": {"alice": "owner", "bob": "member"}})
	f.m.EnforceAccess()
}

// Someone who leaves a group no longer sees their Home in its paddock,
// also once they join again; and what else Collie kept for them there is
// gone, never to come back.
func TestLeavingHoldsTheHome(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	// His Home's agent holds a connection to its tools socket.
	if _, err := m.toolSocket(toolScope{uid: "bob", paddock: "pdT"}); err != nil {
		t.Fatal(err)
	}
	tc, err := net.Dial("unix", filepath.Join(m.toolDir(toolScope{uid: "bob", paddock: "pdT"}), toolSockName))
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close()
	f.leave()

	p := mustProject(t, m, h.ID)
	if p.Left == nil || p.Left.Group != "team" || p.Left.PaddockName != "Team client" {
		t.Fatalf("not held: %+v", p.Left)
	}
	if m.ProjectVisible("bob", p) || slices.ContainsFunc(m.VisibleProjects("bob"), func(x model.Project) bool { return x.ID == h.ID }) {
		t.Error("bob still sees the Home he left")
	}
	if s, _ := m.st.Session("bob-home"); m.SessionVisible("bob", s) {
		t.Error("bob still sees its conversation")
	}
	// Its workspace is away from his folders, which his containers mount.
	if p.Path != filepath.Join(m.heldDir(h.ID), "folder") || !there(filepath.Join(p.Path, "notes.md")) {
		t.Errorf("its workspace: %s", p.Path)
	}
	ud := m.sb.UserDir("bob")
	for _, gone := range []string{filepath.Join(ud, "paddocks", "pdT"), filepath.Join(ud, "paddock-env", "pdT")} {
		if there(gone) {
			t.Errorf("kept: %s", gone)
		}
	}
	// The sign-ins in its container's home go; the memory stays (for the
	// admins).
	ch := m.sb.HomeDir(h.ID, "bob")
	if there(filepath.Join(ch, ".codex/auth.json")) || there(filepath.Join(ch, ".config/gh/hosts.yml")) {
		t.Error("the sign-ins in its container's home were kept")
	}
	if !there(filepath.Join(ch, ".claude/projects/-workspace/memory/MEMORY.md")) {
		t.Error("its memory went")
	}
	// GitHub: his choices for the paddock and its project, not elsewhere.
	if g := f.g.PaddockChoice("bob", "pdT"); g != "" {
		t.Errorf("his GitHub choice for the paddock: %q", g)
	}
	if slices.Contains(f.g.PaddockUsers("pdT", []string{"ptT"}), "bob") {
		t.Error("his GitHub choice for the paddock's project was kept")
	}
	if !slices.Contains(f.g.PaddockUsers("x", []string{"pt"}), "bob") {
		t.Error("his choice for a project outside the paddock went")
	}
	rules := m.ownAnswerRules("bob")
	if len(rules) != 1 || rules[0].ID != "r2" {
		t.Errorf("his answer rules: %+v", rules)
	}
	for id, want := range map[string]bool{"s-from-home": false, "s-in-home": false, "s-own": true} {
		if _, ok := m.st.Schedule(id); ok != want {
			t.Errorf("schedule %s kept: %v", id, ok)
		}
	}
	m.homeMu.Lock()
	_, open := m.toolLn[toolScope{uid: "bob", paddock: "pdT"}.key()]
	m.homeMu.Unlock()
	if open {
		t.Error("his Home's tools socket there is still open")
	}
	_ = tc.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := tc.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Errorf("the connection his Home's agent held goes on: %v", err)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.HomeHeld}})
	if len(got) != 1 || got[0].User != "bob" || got[0].Scope != audit.ScopeUsers || got[0].Detail["home"] != h.ID {
		t.Errorf("audit: %+v", got)
	}

	// The paddock's owner changes its secrets: no copy of them is made
	// for him again.
	alice := Actor{ID: "alice", Name: "alice"}
	if _, err := m.SetPaddockSecrets(alice, "pdT", PaddockSecretsReq{Set: map[string]string{"CLIENT_API_KEY": "client-secret-654321"}, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if there(filepath.Join(ud, "paddock-env", "pdT")) {
		t.Error("copies of the paddock's secrets came back")
	}

	// He joins again: the Home stays held, and he gets a new one, with
	// nothing of the old.
	f.rejoin()
	if m.ProjectVisible("bob", mustProject(t, m, h.ID)) {
		t.Fatal("joining again gave the Home back")
	}
	h2, err := m.EnsureHomeIn(Actor{ID: "bob"}, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.closeToolSockets(h2.ID) })
	if h2.ID == h.ID || there(filepath.Join(h2.Path, "notes.md")) {
		t.Errorf("the new Home: %+v", h2)
	}
	if there(filepath.Join(m.sb.HomeDir(h2.ID, "bob"), ".claude")) {
		t.Error("the new Home's container home has the old one's memory")
	}
	if m.toolSessionOK(toolScope{uid: "bob", paddock: "pdT"}, "bob-home") {
		t.Error("the new Home's socket serves the held Home's conversation")
	}
	for _, name := range []string{"env", "bring.json", "plugin-pins.json", "codex-auth"} {
		if there(filepath.Join(ud, "paddocks", "pdT", name)) {
			t.Errorf("%s came back", name)
		}
	}
	if f.g.PaddockChoice("bob", "pdT") != "" {
		t.Error("his GitHub choice came back")
	}
	// Still one held Home: settling again holds nothing more.
	f.rejoin()
	if hs, _ := m.HeldHomes(Actor{ID: "root"}); len(hs) != 1 || !hs[0].Member || !hs[0].HasHome {
		t.Errorf("held: %+v", hs)
	}
}

// Removing a member settles at once (the server does, before it
// answers), as the auth store's change would.
func TestSettleLeaversNeedsNoContainer(t *testing.T) {
	f := newLeaveFixture(t)
	f.m.SetAccess(fakeAccess{"team": {"alice": "owner"}})
	if n := f.m.SettleLeavers(); n != 1 {
		t.Errorf("settled %d", n)
	}
	if n := f.m.SettleLeavers(); n != 0 {
		t.Errorf("settled again: %d", n)
	}
	if p := mustProject(t, f.m, f.home.ID); p.Left == nil {
		t.Error("not held")
	}
	// Members stay as they are.
	if _, ok := f.m.homeOf("alice", "pdA"); !ok {
		t.Error("alice's Home in her own paddock")
	}
}

// Only an admin lists, exports, gives back or deletes a held Home: not
// its user, not the group's owner.
func TestHeldHomesAdminsOnly(t *testing.T) {
	f := newLeaveFixture(t)
	f.leave()
	m, id := f.m, f.home.ID
	for _, a := range []Actor{{ID: "bob"}, {ID: "alice"}, {ID: "bob", Admin: true}} {
		if _, err := m.HeldHomes(a); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s lists: %v", a.ID, err)
		}
		if _, err := m.ExportHeldHome(t.Context(), a, id); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s exports: %v", a.ID, err)
		}
		if _, err := m.GiveBackHome(a, id); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s gives back: %v", a.ID, err)
		}
		if err := m.DeleteHeldHome(a, id); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s deletes: %v", a.ID, err)
		}
	}
	// A Home that isn't held is no admin's to export.
	root := Actor{ID: "root"}
	if _, err := m.ExportHeldHome(t.Context(), root, "hA"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an admin exported alice's Home: %v", err)
	}
	if got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.HomeExport, audit.HomeRestore, audit.HomeDelete}}); len(got) != 0 {
		t.Errorf("audit: %+v", got)
	}
}

// The export holds the conversations, the workspace and Claude Code's
// memory: never sign-ins, the agents' raw transcripts, or what a link in
// them leads to.
func TestExportHeldHome(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	f.leave()
	p := mustProject(t, m, h.ID)
	outside := filepath.Join(t.TempDir(), "alice-secret.txt")
	write(t, outside, "alice's secret")
	ch := m.sb.HomeDir(h.ID, "bob")
	for _, l := range []string{filepath.Join(p.Path, "leak"), filepath.Join(ch, ".claude/projects/-workspace/memory/leak")} {
		if err := os.Symlink(outside, l); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("/etc", filepath.Join(ch, ".claude/projects/-etc")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(ch, ".codex/auth.json"), `{"tokens":"written since"}`)
	// A secret the paddock's owner adds later, printed in the conversation
	// before.
	if err := m.st.AppendItem("bob-home", &model.Item{ID: "a1", Kind: model.KindText, Text: "the key is client-secret-777777", Done: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPaddockSecrets(Actor{ID: "alice", Name: "alice"}, "pdT", PaddockSecretsReq{Set: map[string]string{"CLIENT_TOKEN": "client-secret-777777", "CLIENT_REGION": "eu-north-9"}, Fresh: true}); err != nil {
		t.Fatal(err)
	}

	root := Actor{ID: "root", Name: "root"}
	x, err := m.ExportHeldHome(t.Context(), root, h.ID)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	err = x.Write(t.Context(), &buf)
	x.Close()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, zf := range zr.File {
		if strings.HasSuffix(zf.Name, "/") {
			continue
		}
		r, _ := zf.Open()
		b, _ := io.ReadAll(r)
		r.Close()
		files[zf.Name] = string(b)
	}
	for name, want := range map[string]string{
		"folder/notes.md":                      "client plans",
		"memory/-workspace/MEMORY.md":          "the client prefers mornings",
		"conversations/bob-home/1-minutes.txt": "the minutes",
	} {
		if files[name] != want {
			t.Errorf("%s: %q", name, files[name])
		}
	}
	if !strings.Contains(files["conversations/bob-home.json"], "what did the client say?") {
		t.Errorf("the conversation: %s", files["conversations/bob-home.json"])
	}
	if !strings.Contains(files["home.json"], `"paddockName": "Team client"`) {
		t.Errorf("home.json: %s", files["home.json"])
	}
	if there(filepath.Join(m.sb.UserDir("bob"), "paddock-env", "pdT")) {
		t.Error("exporting made copies of the paddock's secrets for him again")
	}
	for name, body := range files {
		if strings.Contains(body, "alice's secret") || strings.Contains(body, "written since") || strings.Contains(body, "transcript") || strings.Contains(body, "client-secret-777777") ||
			strings.Contains(name, "auth") || strings.Contains(name, "passwd") {
			t.Errorf("in the export: %s", name)
		}
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.HomeExport}})
	if len(got) != 1 || got[0].Actor != "root" || got[0].User != "bob" || got[0].Scope != audit.ScopeUsers {
		t.Errorf("audit: %+v", got)
	}
}

// An admin gives a held Home back once its user is in the group again;
// a Home they have there now is held in its place.
func TestGiveBackHome(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	root := Actor{ID: "root", Name: "root"}
	f.leave()
	if _, err := m.GiveBackHome(root, h.ID); !errors.Is(err, errNotMember) {
		t.Errorf("given back to someone not in the group: %v", err)
	}
	f.rejoin()
	h2, err := m.EnsureHomeIn(Actor{ID: "bob"}, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.closeToolSockets(h2.ID) })
	write(t, filepath.Join(h2.Path, "new.md"), "since he came back")
	back, err := m.GiveBackHome(root, h.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.Left != nil || back.Path != m.paddockHomeDir("bob", "pdT") || !there(filepath.Join(back.Path, "notes.md")) || there(m.heldDir(h.ID)) {
		t.Errorf("given back: %+v", back)
	}
	if !m.ProjectVisible("bob", back) {
		t.Error("he doesn't see it")
	}
	if s, _ := m.st.Session("bob-home"); !m.SessionVisible("bob", s) {
		t.Error("he doesn't see its conversation")
	}
	if got, ok := m.homeOf("bob", "pdT"); !ok || got.ID != h.ID {
		t.Errorf("his Home there: %+v", got)
	}
	np := mustProject(t, m, h2.ID)
	if np.Left == nil || m.ProjectVisible("bob", np) || !there(filepath.Join(np.Path, "new.md")) {
		t.Errorf("the one in its place: %+v", np)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.HomeRestore}})
	if len(got) != 1 || got[0].Actor != "root" || got[0].Detail["replaced"] != h2.ID {
		t.Errorf("audit: %+v", got)
	}

	// Deleting a held Home deletes its workspace and conversations.
	if err := m.DeleteHeldHome(root, h2.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.st.Project(h2.ID); ok || there(m.heldDir(h2.ID)) {
		t.Error("kept")
	}
	if got := actions(m, audit.Filter{Actions: []string{audit.HomeDelete}}); len(got) != 1 {
		t.Errorf("audit: %v", got)
	}
}

// A held Home outlives its paddock (it is the admins'), and its user: it
// goes with their account.
func TestHeldHomeOutlivesItsPaddock(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	f.leave()
	m.deleteProject("ptT")
	m.GroupGone("team")
	p, ok := m.st.Project(h.ID)
	if !ok || !there(filepath.Join(p.Path, "notes.md")) {
		t.Fatalf("gone with the paddock: %+v", p)
	}
	if _, ok := m.st.Session("bob-home"); !ok {
		t.Error("its conversation went with the paddock")
	}
	hs, _ := m.HeldHomes(Actor{ID: "root"})
	if len(hs) != 1 || !hs[0].PaddockGone || hs[0].PaddockName != "Team client" {
		t.Errorf("held: %+v", hs)
	}
	if _, err := m.GiveBackHome(Actor{ID: "root"}, h.ID); err == nil {
		t.Error("given back into no paddock")
	}
	if pv := m.OffboardingPreview("bob"); pv.HeldHomes != 1 {
		t.Errorf("deleting bob would delete: %+v", pv)
	}
	m.PurgeUser("bob")
	if _, ok := m.st.Project(h.ID); ok || there(m.heldDir(h.ID)) {
		t.Error("kept after its user was deleted")
	}
}

// A held Home whose workspace Collie couldn't move away yet is never a
// new Home's.
func TestNewHomeNeverGetsAHeldWorkspace(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	// As a hold that couldn't move the workspace left it.
	m.st.UpdateProject(h.ID, func(x *model.Project) { x.Left = &model.HomeLeft{At: 1, Group: "team", PaddockName: "Team client"} })
	h2, err := m.EnsureHomeIn(Actor{ID: "bob"}, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.closeToolSockets(h2.ID) })
	if there(filepath.Join(h2.Path, "notes.md")) {
		t.Error("the new Home got the held one's workspace")
	}
	if p := mustProject(t, m, h.ID); !there(filepath.Join(p.Path, "notes.md")) || p.Path == h2.Path {
		t.Errorf("the held one's: %+v", p)
	}
}

// Deleting a group deletes its paddocks' Homes, as deleting a paddock
// does: settling leavers, which the change of groups starts too, doesn't
// keep them as if their users had left it.
func TestDeletingTheGroupDeletesItsHomes(t *testing.T) {
	t.Run("settled first", func(t *testing.T) {
		f := newLeaveFixture(t)
		m, h := f.m, f.home
		m.deleteProject("ptT")
		m.SetAccess(fakeAccess{}) // (the group is gone from the users' store)
		m.EnforceAccess()
		if p, ok := m.st.Project(h.ID); ok && p.Left != nil {
			t.Fatal("held, as if bob had left the group")
		}
		m.GroupGone("team")
		deletedWithTheGroup(t, m, h)
	})
	t.Run("in one go", func(t *testing.T) {
		f := newLeaveFixture(t)
		m, h := f.m, f.home
		m.deleteProject("ptT")
		if err := m.DeleteGroup("team", func() error { m.SetAccess(fakeAccess{}); return nil }); err != nil {
			t.Fatal(err)
		}
		m.EnforceAccess()
		deletedWithTheGroup(t, m, h)
	})
}

func deletedWithTheGroup(t *testing.T, m *Manager, h model.Project) {
	t.Helper()
	if _, ok := m.st.Project(h.ID); ok || there(m.heldDir(h.ID)) {
		t.Error("bob's Home outlived the group")
	}
	if _, ok := m.st.Paddock("pdT"); ok {
		t.Error("the paddock outlived the group")
	}
	if got := actions(m, audit.Filter{Actions: []string{audit.HomeHeld}}); len(got) != 0 {
		t.Errorf("audit: %v", got)
	}
}

// A give-back that can't be done changes nothing: the Home they have
// there now stays theirs, and the held one held.
func TestGiveBackThatFailsChangesNothing(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	root := Actor{ID: "root", Name: "root"}
	f.leave()
	f.rejoin()
	// While an admin gives one back, he opens none there.
	m.homeMu.Lock()
	m.givingBack = map[string]bool{"bob/pdT": true}
	m.homeMu.Unlock()
	if h, err := m.EnsureHomeIn(Actor{ID: "bob"}, "pdT"); err == nil {
		t.Errorf("a new Home while giving one back: %+v", h)
	}
	m.homeMu.Lock()
	m.givingBack = nil
	m.homeMu.Unlock()
	h2, err := m.EnsureHomeIn(Actor{ID: "bob"}, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.closeToolSockets(h2.ID) })
	write(t, filepath.Join(h2.Path, "new.md"), "since he came back")
	// Where its workspace would go, something is in the way.
	write(t, m.heldDir(h2.ID), "in the way")
	if _, err := m.GiveBackHome(root, h.ID); err == nil {
		t.Fatal("given back")
	}
	now := mustProject(t, m, h2.ID)
	if now.Left != nil || now.Path != m.paddockHomeDir("bob", "pdT") || !there(filepath.Join(now.Path, "new.md")) || !m.ProjectVisible("bob", now) {
		t.Errorf("the Home he has now: %+v", now)
	}
	if p := mustProject(t, m, h.ID); p.Left == nil || !there(filepath.Join(p.Path, "notes.md")) {
		t.Errorf("the held one: %+v", p)
	}
	if got, err := m.EnsureHomeIn(Actor{ID: "bob"}, "pdT"); err != nil || got.ID != h2.ID {
		t.Errorf("his Home there: %+v %v", got, err)
	}
	if got := actions(m, audit.Filter{Actions: []string{audit.HomeHeld, audit.HomeRestore}}); len(got) != 1 {
		t.Errorf("audit: %v", got) // (bob's leaving only)
	}
	// Once nothing is in the way, it goes.
	if _, err := m.GiveBackHome(root, h.ID); err != nil {
		t.Fatal(err)
	}
	if np := mustProject(t, m, h2.ID); np.Left == nil || !there(filepath.Join(np.Path, "new.md")) {
		t.Errorf("the one in its place: %+v", np)
	}
	held, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.HomeHeld}})
	if len(held) != 2 || held[0].Detail["for"] != h.ID && held[1].Detail["for"] != h.ID {
		t.Errorf("audit: %+v", held)
	}
}

// A held Home's workspace leaves bob's folder only whole: with something
// already where it goes, it stays held there, and no new Home gets it.
func TestHeldWorkspaceMovesOnlyWhole(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	write(t, filepath.Join(m.heldDir(h.ID), "folder", "stray"), "in the way")
	f.leave()
	p := mustProject(t, m, h.ID)
	if p.Left == nil || p.Path != m.paddockHomeDir("bob", "pdT") || !there(filepath.Join(p.Path, "notes.md")) {
		t.Fatalf("held: %+v", p)
	}
	f.rejoin()
	if h2, err := m.EnsureHomeIn(Actor{ID: "bob"}, "pdT"); err == nil {
		t.Cleanup(func() { m.closeToolSockets(h2.ID) })
		t.Errorf("a new Home where the held one's workspace is: %+v", h2)
	}
}
