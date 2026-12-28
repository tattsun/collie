package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// openCodeSays makes the fake podman's OpenCode answer Collie's question
// about its models (a hook: a line of JSON, or a failure when empty), and
// count how often it was asked, and where.
func openCodeSays(f podmanFake, answer string) {
	say := "echo '" + answer + "'"
	if answer == "" {
		say = "echo 'no such thing' >&2; exit 1"
	}
	f.set("hook", `case "$*" in
*openCodeVersion*) read -r l; case "$l" in
  *'"do":"models"'*) case "$*" in *BUN_BE_BUN=1*) echo "$l" >> "$d/asked" ;; esac; `+say+` ;;
  *) echo '{"version":"2.6.7","v2":true}' ;;
  esac; exit 0 ;;
esac`)
}

func ocAnswer(ids ...string) string {
	var ms []string
	for _, id := range ids {
		by, name, _ := strings.Cut(id, "/")
		ms = append(ms, fmt.Sprintf(`{"id":%q,"label":%q,"provider":%q,"efforts":["low","high","default"],"in":0.5,"out":2,"context":200000}`, id, strings.ToUpper(name), strings.ToUpper(by)))
	}
	return `{"version":"2.6.7","v2":true,"default":"` + ids[0] + `","total":` + fmt.Sprint(len(ids)) + `,"models":[` + strings.Join(ms, ",") + `]}`
}

func modelIDs(l OpenCodeModelList) string {
	var ids []string
	for _, mo := range l.Models {
		ids = append(ids, mo.ID)
	}
	return strings.Join(ids, " ")
}

// ocList is the user's list for the project once it isn't being asked for.
func ocList(t *testing.T, m *Manager, uid, pid string, refresh bool) OpenCodeModelList {
	t.Helper()
	l, err := m.OpenCodeModels(Actor{ID: uid}, pid, "", true, refresh)
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); l.Asking; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("OpenCode is still being asked")
		}
		if l, err = m.OpenCodeModels(Actor{ID: uid}, pid, "", true, false); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

func asked(f podmanFake) int {
	if s := f.get("asked"); s != "" {
		return len(strings.Split(s, "\n"))
	}
	return 0
}

// The models are there before any session: Collie asks the user's own
// OpenCode, once, and again when their keys, the image or the project's
// settings change. A page that has the list gets no other.
func TestOpenCodeModelsWithoutASession(t *testing.T) {
	m, p, f := isolatedWithPodman(t, "exited")
	alice := NewClient("alice", "h", func() {})
	m.hub.Add(alice)
	openCodeSays(f, ocAnswer("a/one", "b/two"))
	if l, err := m.OpenCodeModels(Actor{ID: "alice"}, p.ID, "", false, false); err != nil || l.Asking || asked(f) != 0 {
		t.Errorf("only looked at: %+v, %v", l, err)
	}
	l, err := m.OpenCodeModels(Actor{ID: "alice"}, p.ID, "", true, false)
	if err != nil || !l.Asking || len(l.Models) != 0 {
		t.Fatalf("at first: %+v, %v", l, err)
	}
	l = ocList(t, m, "alice", p.ID, false)
	if modelIDs(l) != "a/one b/two" || l.Default != "a/one" || l.Cut != 0 || l.Stand || l.Listed == 0 {
		t.Fatalf("the list: %+v", l)
	}
	if mo := l.Models[0]; mo.Label != "ONE" || mo.Provider != "A" || fmt.Sprint(mo.Efforts) != "[low high]" || mo.Price == nil || mo.Price.Out != 2 || mo.Context != 200000 {
		t.Errorf("a model: %+v", mo)
	}
	if got := f.get("asked"); got != `{"dir":"/home/agent","do":"models"}` {
		t.Errorf("asked %s: a repository's settings mustn't be read before the user ran OpenCode in it", got)
	}
	waitUntil(t, "the page to hear of it", func() bool {
		return strings.Contains(drainClient(alice), `{"project":"p1","t":"models"}`)
	})
	if same, _ := m.OpenCodeModels(Actor{ID: "alice"}, p.ID, l.Tag, true, false); !same.Same || same.Models != nil || same.Asking {
		t.Errorf("a page that has it: %+v", same)
	}
	if ocList(t, m, "alice", p.ID, false); asked(f) != 1 {
		t.Errorf("asked %d times for one list", asked(f))
	}

	// A key of theirs, a rebuilt image, and a session in the project.
	openCodeSays(f, ocAnswer("a/one", "c/three"))
	if err := m.sb.SaveOpenCodeKeyFor(sandbox.SignIns{User: "alice"}, "c", "k", nil); err != nil {
		t.Fatal(err)
	}
	if l = ocList(t, m, "alice", p.ID, false); modelIDs(l) != "a/one c/three" || asked(f) != 2 {
		t.Errorf("after a new key: %s, asked %d times", modelIDs(l), asked(f))
	}
	time.Sleep(2 * time.Millisecond)
	m.openCodeBuilt()
	if ocList(t, m, "alice", p.ID, false); asked(f) != 3 {
		t.Errorf("after a build: asked %d times", asked(f))
	}
	m.st.PutSession(model.Session{ID: "s1", ProjectID: p.ID, Owner: "alice", Agent: "opencode", Cwd: p.Path})
	setFile(t, filepath.Join(p.Path, "opencode.json"), "{}")
	ocList(t, m, "alice", p.ID, false)
	if got := f.get("asked"); asked(f) != 4 || !strings.HasSuffix(got, `{"dir":"`+p.Path+`","do":"models"}`) {
		t.Errorf("with settings of the project's: %s", got)
	}
	if ocList(t, m, "alice", p.ID, true); asked(f) != 5 {
		t.Errorf("when told to: asked %d times", asked(f))
	}

	// Kept, for after a restart.
	m.ocLists, m.ocTries = nil, nil
	if l = ocList(t, m, "alice", p.ID, false); modelIDs(l) != "a/one c/three" || asked(f) != 5 {
		t.Errorf("after a restart: %s, asked %d times", modelIDs(l), asked(f))
	}
	if _, err := m.OpenCodeModels(Actor{ID: "bob"}, p.ID, "", true, false); err == nil {
		t.Error("bob asked in alice's project")
	}
}

// A container in use keeps the OpenCode it has when the image gets another
// (1, say, which can't be asked): once it is made anew, that one is asked.
func TestOpenCodeModelsOfANewContainer(t *testing.T) {
	m, p, f := isolatedWithPodman(t, "running")
	m.st.PutSession(model.Session{ID: "s1", ProjectID: p.ID, Owner: "alice", Title: "work", Cwd: p.Path, Status: model.StatusIdle})
	running(t, m, "s1")
	m.setStatus("s1", model.StatusRunning)
	p, _ = m.st.UpdateProject(p.ID, func(x *model.Project) { x.Memory = "8g" })
	openCodeSays(f, `{"version":"1.19.0"}`)
	if l := ocList(t, m, "alice", p.ID, false); !l.V1 || len(l.Models) != 0 || !m.sb.Stale(p.ID, "alice") {
		t.Fatalf("OpenCode 1 in the container in use: %+v, stale %v", l, m.sb.Stale(p.ID, "alice"))
	}
	n := asked(f)
	if ocList(t, m, "alice", p.ID, false); asked(f) != n {
		t.Errorf("asked %d times in the same container", asked(f))
	}
	openCodeSays(f, ocAnswer("a/one"))
	m.ctrMu.Lock()
	m.ctrEnsured[p.ID+"/alice"] = time.Now().Add(-time.Minute) // (not started just now)
	m.ctrMu.Unlock()
	// podman takes a while to say that it stopped the container. Until then,
	// Collie answers for the one that was in use.
	f.set("hook", f.get("hook")+`
if [ "$1" = stop ]; then echo exited > "$d/state"; while [ ! -e "$d/stopped" ]; do sleep 0.01; done; fi`)
	var applied sync.WaitGroup
	applied.Go(func() {
		m.setStatus("s1", model.StatusIdle)
		m.ApplyPending()
	})
	waitUntil(t, "the container to stop", func() bool { return f.get("state") == "exited" })
	if l := ocList(t, m, "alice", p.ID, false); !l.V1 || asked(f) != n {
		t.Errorf("as it stops: %+v, asked %d times, want %d", l, asked(f), n)
	}
	f.set("stopped", "")
	applied.Wait()
	waitUntil(t, "Collie to know of it", func() bool { return !m.sb.Stale(p.ID, "alice") })
	if l := ocList(t, m, "alice", p.ID, false); l.V1 || modelIDs(l) != "a/one" {
		t.Errorf("in the new container: %+v", l)
	}
}

// A list is its user's, and a paddock's: in a group's project each member
// has the models of their own keys, and nothing of another's shows.
func TestOpenCodeModelsStayApart(t *testing.T) {
	m, _, f := isolatedWithPodman(t, "missing")
	put := func(id, paddock string) {
		m.st.PutProject(model.Project{ID: id, Name: id, Path: t.TempDir(), OwnerGroup: "team", Runtime: "container", Paddock: paddock})
	}
	put("g1", "")
	put("g2", "")
	openCodeSays(f, ocAnswer("alices/one"))
	if l := ocList(t, m, "alice", "g1", false); modelIDs(l) != "alices/one" {
		t.Fatalf("alice's: %+v", l)
	}
	openCodeSays(f, "")
	if l := ocList(t, m, "bob", "g1", false); len(l.Models) != 0 || l.Error == "" {
		t.Errorf("bob has alice's list: %+v", l)
	}
	openCodeSays(f, ocAnswer("bobs/one"))
	if l := ocList(t, m, "bob", "g1", true); modelIDs(l) != "bobs/one" || l.Error != "" {
		t.Errorf("bob's: %+v", l)
	}
	if l := ocList(t, m, "alice", "g1", false); modelIDs(l) != "alices/one" {
		t.Errorf("alice's, after bob's: %+v", l)
	}
	// Another project of hers: her newest stands in for it.
	openCodeSays(f, "")
	if l := ocList(t, m, "alice", "g2", false); modelIDs(l) != "alices/one" || !l.Stand || l.Error == "" {
		t.Errorf("alice's in g2: %+v", l)
	}
	// Not in a paddock, whose keys are others.
	m.st.PutPaddock(model.Paddock{ID: "pdB", Name: "Beta", OwnerGroup: "team"})
	put("g3", "pdB")
	if l := ocList(t, m, "alice", "g3", false); len(l.Models) != 0 {
		t.Errorf("alice's of the default paddock in another: %+v", l)
	}
	// Nor in a project that moved to one.
	m.st.UpdateProject("g1", func(p *model.Project) { p.Paddock = "pdB" })
	if l := ocList(t, m, "alice", "g1", false); len(l.Models) != 0 {
		t.Errorf("alice's of before g1 moved: %+v", l)
	}
	if fi, err := os.Stat(m.openCodeListPath("alice", "g1")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("kept as %v, %v", fi, err)
	}
	m.sb.Remove("g1")
	if left, _ := filepath.Glob(filepath.Join(m.st.Dir(), "users/*/opencode-models/g1.json")); len(left) > 0 {
		t.Errorf("left of a deleted project: %v", left)
	}
}

// OpenCode 1 can't be asked, nor one that fails: the sessions' list stays,
// and Collie doesn't try again with every look at it.
func TestOpenCodeModelsAsBefore(t *testing.T) {
	m, p, f := isolatedWithPodman(t, "running")
	sess := model.Session{ID: "s1", ProjectID: p.ID, Owner: "alice", Agent: "opencode", Cwd: p.Path}
	m.st.PutSession(sess)
	r, err := m.runtime("s1")
	if err != nil {
		t.Fatal(err)
	}
	s := newSink(r, r.gen)
	list := func(current string, efforts []string, ids ...string) {
		ms := opts(ids...)
		c := model.Caps{Models: ms}
		for i := range ms {
			if ms[i].ID == current {
				ms[i].Efforts = efforts
				c.Model = &ms[i]
			}
		}
		s.Caps(c)
	}
	for _, c := range []struct {
		answer string
		v1     bool
	}{{`{"version":"1.19.0","v2":false}`, true}, {"", false}, {`{"version":"9.0.0","v2":true,"mod`, false}} {
		f.set("asked", "")
		m.ocLists, m.ocTries = nil, nil
		_ = os.RemoveAll(filepath.Dir(m.openCodeListPath("alice", p.ID)))
		openCodeSays(f, c.answer)
		list("p/big", []string{"low", "high"}, "p/big", "p/small")
		list("p/small", []string{}, "p/big", "p/small")
		l := ocList(t, m, "alice", p.ID, false)
		if modelIDs(l) != "p/big p/small" || fmt.Sprint(l.Models[0].Efforts) != "[low high]" || l.Models[1].Efforts == nil || l.V1 != c.v1 || (l.Error == "") != c.v1 {
			t.Errorf("%s: %+v", c.answer, l)
		}
		ocList(t, m, "alice", p.ID, false)
		list("p/new", nil, "p/big", "p/new")
		if l = ocList(t, m, "alice", p.ID, false); modelIDs(l) != "p/new p/big" && modelIDs(l) != "p/big p/new" {
			t.Errorf("%s: as the next session lists it: %+v", c.answer, l)
		}
		if n := asked(f); n != 1 {
			t.Errorf("%s: asked %d times", c.answer, n)
		}
	}
	// The session's page has the model it runs with, not thousands.
	if c := r.caps; len(c.Models) != 0 || c.Model == nil || c.Model.ID != "p/new" {
		t.Errorf("the session's: %+v", c)
	}
	if c := m.ClientCapsFor("alice")["opencode"]; len(c.Models) > 0 {
		t.Errorf("sent with the state: %+v", c)
	}
}

// What a session lists doesn't take from a list Collie just asked for: a
// session doesn't say prices, and may not know all models yet as it starts.
func TestSessionAddsToOpenCodeModels(t *testing.T) {
	m, p, f := isolatedWithPodman(t, "running")
	sess := model.Session{ID: "s1", ProjectID: p.ID, Owner: "alice", Agent: "opencode", Cwd: p.Path}
	m.st.PutSession(sess)
	openCodeSays(f, ocAnswer("a/one", "gateway/two"))
	ocList(t, m, "alice", p.ID, false)
	models := opts("a/one", "a/new")
	models[0].Efforts = []string{"max"}
	m.openCodeListed(sess, model.Caps{Models: models})
	l := ocList(t, m, "alice", p.ID, false)
	if modelIDs(l) != "a/new a/one gateway/two" || l.Models[1].Price == nil || fmt.Sprint(l.Models[1].Efforts) != "[max]" || asked(f) != 1 {
		t.Errorf("%+v, asked %d times", l, asked(f))
	}
	tag := l.Tag
	m.openCodeListed(sess, model.Caps{Models: models})
	if l = ocList(t, m, "alice", p.ID, false); l.Tag != tag {
		t.Error("the same list again is another")
	}
	// Once the keys changed, it is what the session says.
	if err := m.sb.SaveOpenCodeKeyFor(sandbox.SignIns{User: "alice"}, "c", "k", nil); err != nil {
		t.Fatal(err)
	}
	m.openCodeListed(sess, model.Caps{Models: opts("a/one", "c/three")})
	m.ocMu.Lock()
	kept := m.openCodeListLocked("alice", p.ID)
	m.ocMu.Unlock()
	if got := modelIDs(OpenCodeModelList{Models: kept.Models}); got != "c/three a/one" {
		t.Errorf("after the keys changed: %s", got)
	}
}

// All the models OpenCode knows fit; what doesn't is counted, not dropped
// in silence.
func TestOpenCodeModelsCut(t *testing.T) {
	m, p, f := isolatedWithPodman(t, "running")
	c := openCodeCaps(model.Caps{Models: manyModels(11000)})
	if len(c.Models) != 11000 || c.Cut != 0 {
		t.Errorf("%d models, %d cut", len(c.Models), c.Cut)
	}
	c = openCodeCaps(model.Caps{Models: append(manyModels(maxOpenCodeModels+3), model.ModelOpt{ID: "not an ID"})})
	if len(c.Models) != maxOpenCodeModels || c.Cut != 4 {
		t.Errorf("%d models, %d cut", len(c.Models), c.Cut)
	}
	if c = openCodeCaps(c); c.Cut != 4 {
		t.Errorf("cut, as kept: %d", c.Cut)
	}
	openCodeSays(f, strings.Replace(ocAnswer("a/one", "a/two words"), `"total":2`, `"total":10`, 1))
	l := ocList(t, m, "alice", p.ID, false)
	if modelIDs(l) != "a/one" || l.Cut != 9 {
		t.Errorf("%+v", l)
	}
	m.st.PutProject(model.Project{ID: "h1", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container"})
	if text, _ := call(t, m, "alice", "list_models", map[string]any{"agent": "opencode"}); !strings.Contains(text, "9 more that Collie doesn't list") || !strings.Contains(text, "- a/one (effort low, high)") {
		t.Errorf("list_models: %s", text)
	}
}

// Only OpenCode's effort can change once its session exists.
func TestPatchEffort(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "p1", Name: "work", Path: t.TempDir(), OwnerUser: "root"})
	root := Actor{ID: "root", Admin: true}
	for _, a := range []string{"opencode", "claude"} {
		s, err := m.CreateSession(root, CreateSessionReq{ProjectID: "p1", Agent: a, Effort: "low"})
		if err != nil {
			t.Fatal(err)
		}
		got, err := m.Patch(root, s.ID, PatchSessionReq{Effort: new("high"), Model: new("p/other")})
		if a == "claude" {
			if err == nil {
				t.Error("claude's effort changed")
			}
			continue
		}
		if err != nil || got.Effort != "high" || got.Model != "p/other" {
			t.Errorf("%s: %+v, %v", a, got, err)
		}
		if _, err := m.Patch(root, s.ID, PatchSessionReq{Effort: new("turbo")}); err == nil {
			t.Error("an effort there isn't")
		}
		if got, err = m.Patch(root, s.ID, PatchSessionReq{Effort: new("default")}); err != nil || got.Effort != "" {
			t.Errorf("back to the default: %+v, %v", got, err)
		}
	}
}
