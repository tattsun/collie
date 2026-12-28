package session

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Each member's own variables for a paddock: only theirs, only for a
// paddock they see, recorded by name, and gone with the paddock.
func TestPaddockEnv(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	withAudit(t, m)
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	if err := m.SetUserEnv("alice", "OPENAI_API_KEY=sk-1\nBETA_TOKEN=b\n"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPaddockEnv(alice, "pdA", "ACME_TOKEN=a\n", nil); err != nil {
		t.Fatal(err)
	}
	v, err := m.PaddockEnv(alice, "pdA")
	if err != nil || v.Env != "ACME_TOKEN=a\n" || !slices.Equal(v.FromMine, []string{"OPENAI_API_KEY"}) {
		t.Errorf("alice's for Acme: %+v %v", v, err)
	}
	// What of her Claude account stays out is listed (a custom account
	// may hold anything).
	if v.AccountLeft == nil || len(v.AccountLeft) != 0 {
		t.Errorf("no account, nothing left out: %#v", v.AccountLeft)
	}
	if _, err := m.sb.SaveAccount("alice", sandbox.AccountInput{Name: "gateway", Kind: sandbox.KindCustom,
		Raw: "ANTHROPIC_API_KEY=sk-ant-x\nNPM_TOKEN=npm_x\nAWS_ACCESS_KEY_ID=AKIAX\n"}); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.PaddockEnv(alice, "pdA"); !slices.Equal(v.AccountLeft, []string{"AWS_ACCESS_KEY_ID", "NPM_TOKEN"}) {
		t.Errorf("left out of alice's account: %v", v.AccountLeft)
	}
	// Bob doesn't see alice's paddock; in the group's, his are his own.
	if err := m.SetPaddockEnv(bob, "pdA", "X=1\n", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob set variables for alice's paddock: %v", err)
	}
	if _, err := m.PaddockEnv(bob, "pdA"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob read alice's paddock's: %v", err)
	}
	if err := m.SetPaddockEnv(bob, "pdT", "TEAM_X=1\n", nil); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.PaddockEnv(alice, "pdT"); v.Env != "" {
		t.Errorf("alice sees bob's variables for the group's paddock: %q", v.Env)
	}
	if err := m.SetPaddockEnv(alice, "pdA", "not a line\n", nil); err == nil {
		t.Error("a line without =")
	}
	// Nor what would point the agents elsewhere on disk, past what the
	// paddock lets in (its policy, say).
	for _, k := range []string{"CLAUDE_CODE_MANAGED_SETTINGS_PATH", "CLAUDE_CODE_PLUGIN_DIRS", "ENABLE_CLAUDEAI_MCP_SERVERS", "OPENCODE_CONFIG"} {
		if err := m.SetPaddockEnv(alice, "pdA", "ACME_TOKEN=a\n"+k+"=/tmp/x\n", nil); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s: %v", k, err)
		}
	}
	if v, _ := m.PaddockEnv(alice, "pdA"); v.Env != "ACME_TOKEN=a\n" {
		t.Errorf("after refusals: %q", v.Env)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockEnv}})
	if len(got) != 2 || got[1].Actor != "alice" || got[1].Scope != audit.ScopePersonal || got[1].User != "alice" || strings.Contains(fmtDetail(got[1]), "=a") {
		t.Errorf("entries: %+v", got)
	}
	// Gone with the paddock.
	pd, err := m.CreatePaddock(alice, PaddockReq{Name: ptr("Gamma")})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetPaddockEnv(alice, pd.ID, "G=1\n", nil); err != nil {
		t.Fatal(err)
	}
	if err := m.DeletePaddock(alice, pd.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.sb.PaddockEnvPath("alice", pd.ID)); !os.IsNotExist(err) {
		t.Errorf("Gamma's variables after it was deleted: %v", err)
	}
}

func fmtDetail(e audit.Entry) string {
	var b strings.Builder
	for k, v := range e.Detail {
		b.WriteString(k)
		b.WriteString("=")
		switch x := v.(type) {
		case []any:
			for _, y := range x {
				b.WriteString(y.(string) + ",")
			}
		default:
			b.WriteString("?")
		}
	}
	return b.String()
}

// adminsAccess is fakeAccess with admin as the admin.
type adminsAccess struct {
	fakeAccess
	admin string
}

func (a adminsAccess) IsAdmin(u string) bool { return u == a.admin }

// A project that runs on the server gets everything the server has: none
// goes into a paddock, is made there, or runs there.
func TestPaddockRefusesHostRun(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	admin := Actor{ID: "alice", Name: "alice", Admin: true}
	m.st.PutProject(model.Project{ID: "ph", Name: "onhost", Path: t.TempDir(), OwnerUser: "alice", Runtime: "host"})
	if mv, err := m.PaddockMovePreview(admin, "ph", "pdA"); err != nil || !slices.Contains(mv.Blocked, errPaddockHost) {
		t.Errorf("the preview of a host-run project's move: %+v %v", mv.Blocked, err)
	}
	if _, err := m.MoveToPaddock(admin, "ph", "pdA", MoveReq{}); err == nil {
		t.Error("a host-run project moved into Acme")
	}
	if _, err := m.CreateProject(admin, CreateProjectReq{Kind: "empty", Name: "h2", Paddock: "pdA", Runtime: "host"}); !errors.Is(err, errPaddockHostRun) {
		t.Errorf("a host-run project made in Acme: %v", err)
	}
	if _, err := m.PatchProject(admin, "pb", PatchProjectReq{Runtime: ptr("host")}); !errors.Is(err, errPaddockHostRun) {
		t.Errorf("beta, in Acme, made to run on the server: %v", err)
	}
	// One already there (from before) runs nothing until it runs in a
	// container, or leaves.
	m.st.PutProject(model.Project{ID: "pold", Name: "old", Path: t.TempDir(), OwnerUser: "alice", Runtime: "host", Paddock: "pdA"})
	if _, err := m.createSession(admin, CreateSessionReq{ProjectID: "pold", Agent: "claude"}, ""); !errors.Is(err, errPaddockHostRun) {
		t.Errorf("a session in a host-run project in Acme: %v", err)
	}
	// Nor does a session made there before.
	m.st.PutSession(model.Session{ID: "sold", ProjectID: "pold", Owner: "alice", Agent: "claude"})
	if err := m.Send(admin, "sold", "hello", nil, nil); !errors.Is(err, errPaddockHostRun) {
		t.Errorf("an old session in a host-run project in Acme: %v", err)
	}
	m.SetAccess(adminsAccess{fakeAccess{"team": {"alice": "owner"}}, "alice"})
	r, err := m.runtime("sold")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.startDriver(false); !errors.Is(err, errPaddockHostRun) {
		t.Errorf("an old session's agent in a host-run project in Acme: %v", err)
	}
	// Nor a clone that failed there.
	m.st.PutProject(model.Project{ID: "pcl", Name: "clone", Path: t.TempDir(), OwnerUser: "alice", Runtime: "host", Paddock: "pdA",
		Status: model.ProjectCloneFailed, CloneURL: "https://github.com/octocat/Hello-World.git"})
	if _, err := m.RetryClone(admin, "pcl", ""); !errors.Is(err, errPaddockHostRun) {
		t.Errorf("a failed clone of a host-run project in Acme tried again: %v", err)
	}
	if !m.PaddockHostRun(mustProject(t, m, "pold")) || m.PaddockHostRun(mustProject(t, m, "ph")) || m.PaddockHostRun(mustProject(t, m, "pb")) {
		t.Error("PaddockHostRun")
	}
	if _, err := m.PatchProject(admin, "pold", PatchProjectReq{Runtime: ptr("container")}); err != nil {
		t.Errorf("into a container: %v", err)
	}
}

// A move stops what runs in the project's containers (it has what
// reached in where the project was), and the next start makes a
// container for the paddock it went to.
func TestPaddockMoveRestarts(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	alice := Actor{ID: "alice"}
	pa := mustProject(t, m, "pa")
	if err := m.ensureContainer(pa, "alice", nil); err != nil {
		t.Fatal(err)
	}
	if f.get("paddock") != "" {
		t.Errorf("a default paddock's container is labelled %q", f.get("paddock"))
	}
	f.set("ps", `[{"Id":"c1","Names":["x"],"State":"running","Labels":{"collie.project":"pa","collie.user":"alice"}}]`)
	if mv, err := m.PaddockMovePreview(alice, "pa", "pdA"); err != nil || mv.Running != 1 {
		t.Errorf("the preview: %d %v", mv.Running, err)
	}
	f.set("log", "")
	if _, err := m.MoveToPaddock(alice, "pa", "pdA", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if f.count("stop") == 0 && f.count("kill") == 0 {
		t.Errorf("the move stopped nothing:\n%s", f.get("log"))
	}
	// Its home was made anew, the container with it.
	if f.count("rm") == 0 {
		t.Errorf("the move left the container:\n%s", f.get("log"))
	}
	f.set("log", "")
	if err := m.ensureContainer(mustProject(t, m, "pa"), "alice", nil); err != nil {
		t.Fatal(err)
	}
	if f.count("run") == 0 || f.get("paddock") != "pdA/2" {
		t.Errorf("the next start didn't make a container for Acme (label %q):\n%s", f.get("paddock"), f.get("log"))
	}
	// A container that doesn't stop is killed: it doesn't go on in the
	// paddock the project went to with what it had.
	f.set("stop-fails", "")
	f.set("log", "")
	if _, err := m.MoveToPaddock(alice, "pa", "", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if f.count("kill") == 0 || f.get("state") == "running" {
		t.Errorf("a container that didn't stop went on (%s):\n%s", f.get("state"), f.get("log"))
	}
}

// Making a project run on the server waits for a move into a paddock that
// is under way, and then sees where it went.
func TestPaddockHostRunWaitsForMove(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	admin := Actor{ID: "alice", Name: "alice", Admin: true}
	m.paddockMu.Lock()
	done := make(chan error, 1)
	go func() {
		_, err := m.PatchProject(admin, "pa", PatchProjectReq{Runtime: ptr("host")})
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("it didn't wait for the move: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	p := mustProject(t, m, "pa")
	p.Paddock = "pdA" // the move, as it lands
	m.st.PutProject(p)
	m.paddockMu.Unlock()
	if err := <-done; !errors.Is(err, errPaddockHostRun) {
		t.Errorf("made to run on the server in Acme: %v", err)
	}
}
