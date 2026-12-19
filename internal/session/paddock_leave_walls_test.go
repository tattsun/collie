package session

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/sandbox"
)

// writable makes the folders below dir writable again at the end, for
// t.TempDir's cleanup, should the test stop before Collie did.
func writable(t *testing.T, dir string) {
	t.Cleanup(func() {
		_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
			if err == nil && fi.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
	})
}

// L-9: an agent that makes the Home's workspace read-only before its user
// leaves doesn't keep it from being held, deleted, or from staying away
// from the new Home they get on joining again.
func TestReadOnlyWorkspaceIsHeldAndDeleted(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	write(t, filepath.Join(h.Path, "client", "contract.txt"), "the contract")
	writable(t, m.st.Dir())
	if err := os.Chmod(filepath.Join(h.Path, "client"), 0o500); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(h.Path, 0o500); err != nil {
		t.Fatal(err)
	}
	f.leave()
	p := mustProject(t, m, h.ID)
	if p.Left == nil || !m.kept(p) {
		t.Fatalf("not held away from his folder: %+v", p)
	}
	if v, _ := m.HeldHomes(Actor{ID: "root"}); len(v) != 1 || v[0].NotMoved {
		t.Errorf("held: %+v", v)
	}
	if err := m.DeleteHeldHome(Actor{ID: "root", Name: "root"}, h.ID); err != nil {
		t.Fatal(err)
	}
	if there(m.heldDir(h.ID)) {
		t.Error("its files outlived its deletion")
	}
	f.rejoin()
	nh, err := m.EnsureHomeIn(Actor{ID: "bob", Name: "bob"}, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.closeToolSockets(nh.ID) })
	if there(filepath.Join(nh.Path, "notes.md")) || there(filepath.Join(nh.Path, "client")) {
		t.Error("the new Home got the deleted one's workspace")
	}
}

// L-9: when Collie can't move a held Home's workspace away from its
// user's folder, the admins are told (an alert, the audit log, the list),
// and deleting it deletes the workspace where it is.
func TestHoldThatCouldntMoveIsShownAndDeleted(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	held := filepath.Join(m.st.Dir(), "held")
	if err := os.MkdirAll(held, 0o700); err != nil {
		t.Fatal(err)
	}
	writable(t, held)
	if err := os.Chmod(held, 0o500); err != nil { // (nothing can go in)
		t.Fatal(err)
	}
	var mu sync.Mutex
	var alerts []ops.Event
	unsub := ops.Subscribe(func(e ops.Event) {
		if e.Kind == "home.hold_incomplete" {
			mu.Lock()
			alerts = append(alerts, e)
			mu.Unlock()
		}
	})
	defer unsub()
	f.leave()
	p := mustProject(t, m, h.ID)
	if p.Left == nil || m.kept(p) {
		t.Fatalf("held: %+v", p)
	}
	mu.Lock()
	if len(alerts) != 1 || !alerts[0].Alert || alerts[0].Attrs["home"] != h.ID {
		t.Errorf("alerts: %+v", alerts)
	}
	mu.Unlock()
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.HomeHeld}})
	if len(got) != 1 || got[0].Detail["workspaceNotMoved"] != true {
		t.Errorf("audit: %+v", got)
	}
	if v, _ := m.HeldHomes(Actor{ID: "root"}); len(v) != 1 || !v[0].NotMoved {
		t.Errorf("held: %+v", v)
	}
	if err := m.DeleteHeldHome(Actor{ID: "root", Name: "root"}, h.ID); err != nil {
		t.Fatal(err)
	}
	if there(filepath.Join(p.Path, "notes.md")) {
		t.Error("its workspace outlived its deletion")
	}
	f.rejoin()
	nh, err := m.EnsureHomeIn(Actor{ID: "bob", Name: "bob"}, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.closeToolSockets(nh.ID) })
	if b, err := os.ReadFile(filepath.Join(nh.Path, "notes.md")); err == nil {
		t.Errorf("the new Home has the deleted one's workspace: %q", b)
	}
}

// L-9: deleting the paddock of a held Home whose workspace Collie couldn't
// move away leaves that workspace where it is, for the admins.
func TestDeletedPaddockKeepsHeldWorkspace(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	held := filepath.Join(m.st.Dir(), "held")
	if err := os.MkdirAll(held, 0o700); err != nil {
		t.Fatal(err)
	}
	writable(t, held)
	if err := os.Chmod(held, 0o500); err != nil {
		t.Fatal(err)
	}
	f.leave()
	p := mustProject(t, m, h.ID)
	if m.kept(p) {
		t.Fatal("moved after all")
	}
	pd, _ := m.st.Paddock("pdT")
	m.paddockMu.Lock()
	m.removePaddock(pd)
	m.paddockMu.Unlock()
	if b, err := os.ReadFile(filepath.Join(p.Path, "notes.md")); err != nil || string(b) != "client plans" {
		t.Errorf("the held workspace went with the paddock: %q %v", b, err)
	}
	if err := m.DeleteHeldHome(Actor{ID: "root", Name: "root"}, h.ID); err != nil {
		t.Fatal(err)
	}
	if there(p.Path) {
		t.Error("its workspace outlived its deletion")
	}
}

// L-9: deleting a held Home whose files can't all go keeps it held, so
// that a new Home of its user never takes its workspace.
func TestDeleteHeldHomeThatCantGoKeepsIt(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	held := filepath.Join(m.st.Dir(), "held")
	if err := os.MkdirAll(held, 0o700); err != nil {
		t.Fatal(err)
	}
	writable(t, m.st.Dir())
	if err := os.Chmod(held, 0o500); err != nil {
		t.Fatal(err)
	}
	f.leave()
	p := mustProject(t, m, h.ID)
	// Nor can its workspace be deleted where it is.
	slot := filepath.Dir(p.Path)
	if err := os.Chmod(slot, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteHeldHome(Actor{ID: "root", Name: "root"}, h.ID); err == nil {
		t.Fatal("deleted, files and all?")
	}
	if p := mustProject(t, m, h.ID); p.Left == nil {
		t.Errorf("no longer held: %+v", p)
	}
	// (What could be deleted is gone.) Held, it keeps a new Home of his
	// from taking its folder.
	f.rejoin()
	if nh, err := m.EnsureHomeIn(Actor{ID: "bob", Name: "bob"}, "pdT"); err == nil {
		m.closeToolSockets(nh.ID)
		t.Errorf("a new Home in the held one's folder: %+v", nh)
	}
}

// L-10: leaving takes Claude Code's and Codex's own logins out of the
// container homes too, also from a folder made read-only, and empties a
// sign-in first, so that a hard link to it (in the memory that goes into
// the download) holds nothing.
func TestLeavingTakesAllSignInsOut(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	writable(t, m.st.Dir())
	var files []string
	for _, pid := range []string{"ptT", h.ID} {
		ch := m.sb.HomeDir(pid, "bob")
		for name, body := range map[string]string{
			".claude/.credentials.json":                         `{"claudeAiOauth":{"refreshToken":"bob-claude-refresh"},"mcpOAuth":{"linear":"bob-linear"}}`,
			".codex/.credentials.json":                          `{"linear":"bob-codex-mcp"}`,
			".git-credentials":                                  "https://bob:ghp_bob@github.com",
			".local/share/opencode/auth.json.collie-unmerged-1": `{"bob":"opencode-key"}`,
		} {
			write(t, filepath.Join(ch, name), body)
			files = append(files, filepath.Join(ch, name))
		}
		if err := os.Chmod(filepath.Join(ch, ".claude"), 0o500); err != nil {
			t.Fatal(err)
		}
	}
	mem := filepath.Join(m.sb.HomeDir(h.ID, "bob"), ".claude/projects/-workspace/memory")
	if err := os.Link(filepath.Join(m.sb.HomeDir(h.ID, "bob"), ".codex/.credentials.json"), filepath.Join(mem, "notes.json")); err != nil {
		t.Fatal(err)
	}
	f.leave()
	for _, file := range files {
		if there(file) {
			t.Errorf("still there: %s", file)
		}
	}
	files2 := exportHeld(t, m, h.ID)
	for name, body := range files2 {
		if strings.Contains(body, "bob-codex-mcp") {
			t.Errorf("a sign-in in the download, as %s", name)
		}
	}
	if files2["memory/-workspace/MEMORY.md"] != "the client prefers mornings" {
		t.Errorf("the memory: %v", files2)
	}
}

// L-10: the download leaves out files of the memory with another name
// too, which may be a sign-in kept elsewhere in the container's home.
func TestExportLeavesOutHardLinks(t *testing.T) {
	f := newLeaveFixture(t)
	m, h := f.m, f.home
	ch := m.sb.HomeDir(h.ID, "bob")
	f.leave()
	// One made since, to a file Collie doesn't know as a sign-in.
	write(t, filepath.Join(ch, ".config/other-tool/token"), "bob-other-token")
	if err := os.Link(filepath.Join(ch, ".config/other-tool/token"), filepath.Join(ch, ".claude/projects/-workspace/memory/token.md")); err != nil {
		t.Fatal(err)
	}
	// In the workspace, a file with two names (a package manager's store,
	// cp -al) comes under both: the workspace is a mount of its own in
	// the container, which no hard link to the home crosses.
	p := mustProject(t, m, h.ID)
	write(t, filepath.Join(p.Path, "store", "lib.js"), "shared code")
	if err := os.Link(filepath.Join(p.Path, "store", "lib.js"), filepath.Join(p.Path, "app-lib.js")); err != nil {
		t.Fatal(err)
	}
	files := exportHeld(t, m, h.ID)
	for name, body := range files {
		if strings.Contains(body, "bob-other-token") {
			t.Errorf("a hard link in the download: %s", name)
		}
	}
	if files["folder/store/lib.js"] != "shared code" || files["folder/app-lib.js"] != "shared code" {
		t.Errorf("the workspace's file with two names: %v", files)
	}
}

func exportHeld(t *testing.T, m *Manager, id string) map[string]string {
	t.Helper()
	x, err := m.ExportHeldHome(t.Context(), Actor{ID: "root", Name: "root"}, id)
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
	return files
}

// I-4: the containers of someone who left stop before their sign-ins are
// taken out of them: an agent still at work there could write one again.
func TestLeavingStopsContainersFirst(t *testing.T) {
	f := newLeaveFixture(t)
	m := f.m
	pf := withPodman(t, m)
	cred := filepath.Join(m.sb.HomeDir("ptT", "bob"), ".claude/.credentials.json")
	write(t, cred, `{"bob":"login"}`)
	pf.set("ps", `[{"Id":"c1","Names":["x"],"State":"running","Labels":{"collie.project":"ptT","collie.user":"bob"}}]`)
	pf.set("state", "running")
	pf.set("hook", `case "$1" in stop|kill|rm) [ -e '`+cred+`' ] && echo "$1 $*" >> "$d/order" ;; esac`)
	f.leave()
	if order := pf.get("order"); !strings.Contains(order, sandbox.Name("ptT", "bob")) {
		t.Errorf("his container stopped after his sign-ins went: %q\n%s", order, pf.get("log"))
	}
	if there(cred) {
		t.Error("his sign-in is still there")
	}
}

// I-4: when podman can't say what a Home's container mounts, it is
// stopped, rather than left reading what may no longer be its user's.
func TestHomeReadsLostWhenItCantTell(t *testing.T) {
	m := newHomeTestManager(t)
	home := model.Project{ID: "ha", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container"}
	m.st.PutProject(home)
	m.roMounts = func(string, string) ([]string, error) { return nil, errors.New("podman: it hung") }
	if !m.homeReadsLost("alice", home) {
		t.Error("a Home container whose mounts nobody knows keeps running")
	}
	// One that is gone reads nothing: nothing of its user's is stopped
	// for it.
	m.roMounts = func(string, string) ([]string, error) {
		return nil, errors.New("podman container: Error: no such container collie-ha-alice")
	}
	if m.homeReadsLost("alice", home) {
		t.Error("a Home container that is gone counts as reading what it may not")
	}
}

// I-4, the other way: starting a turn in a Home whose container podman
// can't say the mounts of (it hung a moment) fails, but doesn't kill the
// container, where other conversations may be at work.
func TestHomeStartNoKill(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	t.Cleanup(func() { m.closeToolSockets("hA") })
	h := mustProject(t, m, "hA")
	if err := m.ensureContainer(h, "alice", nil); err != nil {
		t.Fatal(err)
	}
	f.set("log", "")
	m.roMounts = func(string, string) ([]string, error) { return nil, errors.New("podman container: it hung") }
	err := m.ensureContainer(h, "alice", nil)
	if err == nil || !strings.Contains(err.Error(), "try again") {
		t.Errorf("started all the same: %v", err)
	}
	for _, l := range strings.Split(f.get("log"), "\n") {
		if strings.HasPrefix(l, "kill ") || strings.HasPrefix(l, "stop ") || strings.HasPrefix(l, "rm ") {
			t.Errorf("its container went: %s", l)
		}
	}
}

// I-4: when podman can't list the containers, those of someone who left
// stop all the same (by name), before their sign-ins are taken out.
func TestLeavingStopsContainersPodmanCantList(t *testing.T) {
	f := newLeaveFixture(t)
	m := f.m
	pf := withPodman(t, m)
	pf.set("state", "running")
	pf.set("hook", `case "$1" in ps) echo "Error: it hung" >&2; exit 125 ;; esac`)
	f.leave()
	if !strings.Contains(pf.get("log"), "kill "+sandbox.Name("ptT", "bob")) {
		t.Errorf("his container wasn't stopped:\n%s", pf.get("log"))
	}
}
