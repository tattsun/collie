package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	d := filepath.Join(parts...)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

// A Home mounts the user's own folder and their groups' whole, so the
// projects they make while it runs are readable at once; never a folder
// holding anything they may not see.
func TestHomeMountsOwnersFolders(t *testing.T) {
	m, _ := newTestManager(t)
	root := m.cfg.ProjectRoot
	users, groups := filepath.Join(root, "users"), filepath.Join(root, "groups")
	elsewhere := mkdir(t, t.TempDir(), "added-by-admin")
	m.st.PutProject(model.Project{ID: "pe", Path: elsewhere, OwnerUser: "alice"})

	// Folders that aren't there yet are made, and marked as the owner's.
	got := m.homeMounts("alice", "", true)
	want := []string{elsewhere, filepath.Join(groups, "team"), filepath.Join(users, "alice")}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("alice's Home mounts %v, want %v", got, want)
	}
	if owner, _ := readOwner(filepath.Join(users, "alice")); owner != "user:alice" {
		t.Errorf("alice's folder is marked %q", owner)
	}
	if owner, _ := readOwner(filepath.Join(groups, "team")); owner != "group:team" {
		t.Errorf("the team's folder is marked %q", owner)
	}
	// Bob is in the team too, but alice's folder is not his.
	if got := m.homeMounts("bob", "", true); !slices.Equal(got, []string{filepath.Join(groups, "team"), filepath.Join(users, "bob")}) {
		t.Errorf("bob's Home mounts %v", got)
	}
	// A project made in alice's folder later needs no mount of its own.
	m.st.PutProject(model.Project{ID: "pn", Path: mkdir(t, users, "alice", "new"), OwnerUser: "alice"})
	if got2 := m.homeMounts("alice", "", true); !slices.Equal(got2, want) {
		t.Errorf("after a new project: %v", got2)
	}

	// A folder left by a deleted user of the same name: never shown,
	// marked or not. Carol's own projects are then mounted one by one.
	mkdir(t, users, "carol", "left-behind")
	carols := mkdir(t, users, "carol", "mine")
	m.st.PutProject(model.Project{ID: "pc", Path: carols, OwnerUser: "carol"})
	if got := m.homeMounts("carol", "", true); !slices.Equal(got, []string{carols}) {
		t.Errorf("carol's Home mounts %v", got)
	}
	if _, marked := readOwner(filepath.Join(users, "carol")); marked {
		t.Error("a folder with someone else's files was marked")
	}
	mkdir(t, users, "dave")
	if err := markOwner(ownerFolder{filepath.Join(users, "dave"), "user:old-dave-id"}); err != nil {
		t.Fatal(err)
	}
	if got := m.homeMounts("dave", "", true); len(got) != 0 {
		t.Errorf("dave's Home mounts the old dave's folder: %v", got)
	}

	// A folder from before the markers holding only the user's projects
	// is taken as theirs (and marked, when claimed).
	erins := mkdir(t, users, "erin", "proj")
	m.st.PutProject(model.Project{ID: "pr", Path: erins, OwnerUser: "erin"})
	if got := m.homeMounts("erin", "", false); !slices.Equal(got, []string{filepath.Join(users, "erin")}) {
		t.Errorf("erin's Home mounts %v", got)
	}
	if _, marked := readOwner(filepath.Join(users, "erin")); marked {
		t.Error("marked without claiming")
	}
	m.homeMounts("erin", "", true)
	if owner, _ := readOwner(filepath.Join(users, "erin")); owner != "user:erin" {
		t.Errorf("erin's folder is marked %q", owner)
	}

	// A group's folder holding what is left of a deleted project: only
	// its projects are mounted, so whoever joins later doesn't read it.
	m.st.PutProject(model.Project{ID: "pt", Path: mkdir(t, groups, "team", "live"), OwnerGroup: "team"})
	if got := m.homeMounts("bob", "", false); !slices.Contains(got, filepath.Join(groups, "team")) {
		t.Errorf("bob's Home mounts %v", got)
	}
	mkdir(t, groups, "team", "deleted-project")
	if got := m.homeMounts("bob", "", false); slices.Contains(got, filepath.Join(groups, "team")) || !slices.Contains(got, filepath.Join(groups, "team", "live")) {
		t.Errorf("bob's Home mounts %v with a leftover in the team's folder", got)
	}
	// In the user's own folder, what is left of their deleted projects
	// is theirs.
	mkdir(t, users, "bob", "deleted-project")
	if got := m.homeMounts("bob", "", false); !slices.Contains(got, filepath.Join(users, "bob")) {
		t.Errorf("bob's Home mounts %v without his own folder", got)
	}

	// A symlink is not mounted (podman would follow it).
	if err := os.Symlink(elsewhere, filepath.Join(users, "frank")); err != nil {
		t.Fatal(err)
	}
	if got := m.homeMounts("frank", "", true); len(got) != 0 {
		t.Errorf("frank's Home mounts %v", got)
	}

	// An admin adds a folder inside alice's as their own project: her
	// folder is no longer hers alone, so only her projects are mounted.
	adminStuff := mkdir(t, users, "alice", "admin-stuff")
	m.st.PutProject(model.Project{ID: "px", Path: adminStuff, OwnerUser: "root"})
	got = m.homeMounts("alice", "", true)
	if slices.Contains(got, filepath.Join(users, "alice")) || slices.Contains(got, adminStuff) || !slices.Contains(got, filepath.Join(users, "alice", "new")) {
		t.Errorf("alice's Home mounts %v with someone else's project in her folder", got)
	}
}

// homeReadsLost: what drops a running Home container.
func TestHomeReadsLostOwnersFolders(t *testing.T) {
	m, acc := newTestManager(t)
	root := m.cfg.ProjectRoot
	alices, team := filepath.Join(root, "users", "alice"), filepath.Join(root, "groups", "team")
	m.st.PutProject(model.Project{ID: "ha", Name: "Home", Path: filepath.Join(m.st.Dir(), "users", "alice", "home"), OwnerUser: "alice", Home: true, Runtime: "container"})
	old := mkdir(t, alices, "old")
	m.st.PutProject(model.Project{ID: "po", Path: old, OwnerUser: "alice"})
	var have []string
	m.roMounts = func(string, string) ([]string, error) { return have, nil }
	home, _ := m.st.Project("ha")

	// A container from before: the project on its own, now covered by her
	// folder, which is fine.
	have = []string{old, "/etc/hosts", "/run/collie"}
	if m.homeReadsLost("alice", home) {
		t.Error("a project mount covered by her folder counts as lost")
	}
	have = m.homeMounts("alice", "", true)
	if m.homeReadsLost("alice", home) {
		t.Errorf("lost with what it should mount: %v", have)
	}
	// Out of the team: its folder must go.
	delete(acc["team"], "alice")
	if !m.homeReadsLost("alice", home) {
		t.Errorf("still mounts %s after leaving the team", team)
	}
	acc["team"]["alice"] = "owner"
	// Someone else's project inside her folder.
	m.st.PutProject(model.Project{ID: "px", Path: mkdir(t, alices, "x"), OwnerUser: "bob"})
	if !m.homeReadsLost("alice", home) {
		t.Error("her folder holds bob's project and is still mounted")
	}
}

func TestListProjectsSaysWhatHomeCantReadYet(t *testing.T) {
	m := newHomeTestManager(t)
	root := m.cfg.ProjectRoot
	inside := mkdir(t, root, "users", "alice", "fresh")
	outside := mkdir(t, t.TempDir(), "elsewhere")
	m.st.PutProject(model.Project{ID: "ha", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container"})
	m.st.PutProject(model.Project{ID: "p1", Name: "fresh", Path: inside, OwnerUser: "alice", Runtime: "container"})
	m.st.PutProject(model.Project{ID: "p2", Name: "elsewhere", Path: outside, OwnerUser: "alice", Runtime: "container"})
	m.roMounts = func(pid, uid string) ([]string, error) {
		if pid != "ha" || uid != "alice" {
			t.Errorf("mounts of %s/%s", pid, uid)
		}
		return []string{filepath.Join(root, "users", "alice"), "/etc/hosts"}, nil
	}
	text, isErr := call(t, m, "alice", "list_projects", nil)
	var list []map[string]any
	if err := json.Unmarshal([]byte(text), &list); isErr || err != nil {
		t.Fatalf("%v %s", err, text)
	}
	for _, p := range list {
		readable, said := p["readable"]
		switch p["name"] {
		case "fresh":
			if said {
				t.Errorf("fresh: %v", p)
			}
		case "elsewhere":
			if readable != false || !strings.Contains(p["note"].(string), "Not mounted") {
				t.Errorf("elsewhere: %v", p)
			}
		}
	}
	// The tool says what readable false means.
	tools := rpc(t, m, "alice", "tools/list", nil)["result"].(map[string]any)["tools"].([]any)
	for _, x := range tools {
		if d := x.(map[string]any); d["name"] == "list_projects" && !strings.Contains(d["description"].(string), "`readable: false`") {
			t.Errorf("list_projects: %s", d["description"])
		}
	}
}

// The folder Collie makes for a user's first project is marked as theirs,
// so a leftover from a project they delete doesn't keep it from Home.
func TestNewOwnerFolderIsMarked(t *testing.T) {
	m, _ := newTestManager(t)
	root := Actor{ID: "root", Name: "root", Admin: true}
	p, err := m.CreateProject(root, CreateProjectReq{Name: "first", Runtime: "host"})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(p.Path)
	if owner, _ := readOwner(dir); owner != "user:root" {
		t.Fatalf("%s is marked %q", dir, owner)
	}
	if err := m.DeleteProject(root, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Path); err != nil {
		t.Fatal("the deleted project's folder is gone; this test wants it left behind")
	}
	if got := m.homeMounts("root", "", false); !slices.Equal(got, []string{dir}) {
		t.Errorf("root's Home mounts %v, want its folder", got)
	}
}
