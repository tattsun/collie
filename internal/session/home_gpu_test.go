package session

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

const (
	gpu0   = "nvidia.com/gpu=0"
	gpuAll = "nvidia.com/gpu=all"
)

// withGPUs has the server's CDI specs describe these GPUs of NVIDIA's (by
// their names, none: no spec), for the test, and returns the spec's file.
func withGPUs(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	was := sandbox.CDIDirs
	sandbox.CDIDirs = []string{dir}
	t.Cleanup(func() { sandbox.CDIDirs = was })
	spec := filepath.Join(dir, "nvidia.yaml")
	if len(names) > 0 {
		setFile(t, spec, "kind: nvidia.com/gpu\ndevices:\n- name: "+strings.Join(names, "\n- name: ")+"\n")
	}
	return spec
}

// A GPU is for an admin to give their own Home, here or in a paddock, and
// nobody else's. Nothing else of a Home that is fixed changes along with it.
// Whoever's Home has one may take it away, admin or not.
func TestHomeGPU(t *testing.T) {
	withGPUs(t, "0", "all")
	m, _ := newTestManager(t)
	m.st.PutPaddock(model.Paddock{ID: "pd", Name: "Client A", OwnerUser: "root"})
	homes := map[string]model.Project{}
	for id, p := range map[string]model.Project{
		"roots":  {OwnerUser: "root", Runtime: "container"},
		"roots2": {OwnerUser: "root", Runtime: "container", Paddock: "pd", Network: model.NetAllowlist},
		"alices": {OwnerUser: "alice", Runtime: "container"},
		"hosts":  {OwnerUser: "root", Runtime: "host"},
	} {
		p.ID, p.Name, p.Path, p.Home = id, "Home", t.TempDir(), true
		homes[id] = p
		m.st.PutProject(p)
	}
	now := func(id string) model.Project { p, _ := m.st.Project(id); return p }
	ptr := func(s string) *string { return &s }
	root, alice := Actor{ID: "root", Name: "root", Admin: true}, Actor{ID: "alice", Name: "alice"}

	for _, id := range []string{"roots", "roots2"} {
		if p, err := m.PatchProject(root, id, PatchProjectReq{GPU: ptr(gpu0)}); err != nil || p.GPU != gpu0 {
			t.Errorf("an admin's own Home %s: GPU %q, %v", id, p.GPU, err)
		}
		if p, err := m.PatchProject(root, id, PatchProjectReq{GPU: ptr("nvidia.com/gpu=3")}); err == nil || now(id).GPU != gpu0 {
			t.Errorf("%s took a GPU the server doesn't have: %q", id, p.GPU)
		}
		if p, err := m.PatchProject(root, id, PatchProjectReq{GPU: ptr("")}); err != nil || p.GPU != "" {
			t.Errorf("taking it away from %s: GPU %q, %v", id, p.GPU, err)
		}
	}
	for _, c := range []struct {
		what string
		as   Actor
		id   string
	}{
		{"a member, their own", alice, "alices"},
		{"a member, an admin's", alice, "roots"},
		{"an admin, someone else's", root, "alices"},
		{"an admin, one that runs on the server itself", root, "hosts"},
	} {
		if _, err := m.PatchProject(c.as, c.id, PatchProjectReq{GPU: ptr(gpu0)}); err == nil || now(c.id).GPU != "" {
			t.Errorf("%s: GPU %q, %v", c.what, now(c.id).GPU, err)
		}
	}
	// What is fixed stays so, also next to a GPU (or its removal).
	on := true
	for what, req := range map[string]PatchProjectReq{
		"name":     {Name: ptr("x")},
		"runtime":  {Runtime: ptr("host")},
		"nested":   {Nested: &on},
		"network":  {Network: ptr("")},
		"netAllow": {NetAllow: &[]string{"example.com"}},
		"image":    {Image: ptr("standard")},
	} {
		for _, gpu := range []string{gpu0, ""} {
			req.GPU = ptr(gpu)
			for _, id := range []string{"roots", "roots2"} {
				if _, err := m.PatchProject(root, id, req); !errors.Is(err, errHomeFixed) {
					t.Errorf("%s of %s with the GPU %q: %v", what, id, gpu, err)
				}
			}
		}
	}
	if _, err := m.PatchProject(root, "roots", PatchProjectReq{GPU: ptr(gpu0), CheckCommand: ptr("make")}); err == nil {
		t.Error("Home got a check along with a GPU")
	}
	for _, id := range []string{"roots", "roots2"} {
		if p, was := now(id), homes[id]; p.GPU != "" || p.Name != was.Name || p.Runtime != was.Runtime || p.Nested || p.Network != was.Network || len(p.NetAllow) != 0 || p.Image != "" || p.CheckCommand != "" {
			t.Errorf("%s became %+v", id, p)
		}
	}

	// alice was an admin when she gave hers the GPU, and is none now: she can
	// take it away, but not choose another or raise a limit with it, and
	// nobody else sees it.
	m.st.UpdateProject("alices", func(p *model.Project) { p.GPU = gpu0 })
	for what, req := range map[string]PatchProjectReq{
		"another GPU":                {GPU: ptr(gpuAll)},
		"the same GPU":               {GPU: ptr(gpu0)},
		"more memory with it off":    {GPU: ptr(""), Memory: ptr("64g")},
		"more CPUs with it off":      {GPU: ptr(""), CPUs: ptr("64")},
		"containers inside, and off": {GPU: ptr(""), Nested: &on},
	} {
		if _, err := m.PatchProject(alice, "alices", req); err == nil {
			t.Errorf("no admin any more, but chose %s", what)
		}
	}
	if _, err := m.PatchProject(root, "alices", PatchProjectReq{GPU: ptr("")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("an admin with someone else's Home: %v", err)
	}
	if p := now("alices"); p.GPU != gpu0 || p.Memory != "" || p.CPUs != "" || p.Nested {
		t.Fatalf("alice's Home became %+v", p)
	}
	if p, err := m.PatchProject(alice, "alices", PatchProjectReq{GPU: ptr(""), Was: &ProjectWas{GPU: ptr(gpu0)}}); err != nil || p.GPU != "" {
		t.Errorf("taking away her own Home's GPU: %q, %v", p.GPU, err)
	}
	// (A project's stays the admins'.)
	m.st.PutProject(model.Project{ID: "pa", OwnerUser: "alice", Runtime: "container", GPU: gpu0})
	if _, err := m.PatchProject(alice, "pa", PatchProjectReq{GPU: ptr("")}); err == nil {
		t.Error("a member changed their project's GPU")
	}
}

// A Home at work isn't stopped for its GPU: its container restarts once
// nothing is at work in it, comes up with the GPU, and the conversation goes
// on where it was. Taken away, it is gone from the next one. Without a GPU
// its container is as it always was.
func TestHomeGPUComesWithTheNextRestart(t *testing.T) {
	spec := withGPUs(t, "0")
	m, _, f := isolatedWithPodman(t, "missing")
	root := Actor{ID: "root", Name: "root", Admin: true}
	h, err := m.EnsureHome(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.closeToolSockets(h.ID) })
	// Claude Code, as podman runs it in the container: it says how it was
	// started, and answers. Told to "wait", it does until "go" is there.
	setFile(t, filepath.Join(f.dir, "claude"), `d='`+f.dir+`' ref=
for a; do
  case "$prev" in --session-id | --resume) ref=$a; echo "$prev $a" >> "$d/started" ;; esac
  prev=$a
done
id() { printf '%s' "$1" | sed -n 's/.*"request_id":"\([^"]*\)".*/\1/p'; }
while IFS= read -r line; do
  case "$line" in
  *'"type":"control_request"'*) echo '{"type":"control_response","response":{"subtype":"success","request_id":"'$(id "$line")'","response":{}}}' ;;
  *'"type":"user"'*)
    echo '{"type":"system","subtype":"init","session_id":"'$ref'","model":"claude-opus-5-5"}'
    case "$line" in *wait*) while [ ! -e "$d/go" ]; do sleep 0.05; done ;; esac
    echo '{"type":"result","subtype":"success","is_error":false,"num_turns":1,"result":"Done."}' ;;
  esac
done
`)
	f.set("hook", `case "$1 $*" in "exec "*--session-id* | "exec "*--resume*) exec sh "$d/claude" "$@" ;; esac`)
	m.st.PutSession(model.Session{ID: "h1", ProjectID: h.ID, Owner: "root", Agent: "claude", Mode: "default", Title: "chat", Cwd: h.Path, Status: model.StatusStopped})
	runs := func() []string {
		var out []string
		for _, l := range strings.Split(f.get("log"), "\n") {
			if strings.HasPrefix(l, "run ") && strings.Contains(l, " "+sandbox.Name(h.ID, "root")+" ") {
				out = append(out, l)
			}
		}
		return out
	}
	say := func(text, then string) {
		t.Helper()
		if err := m.Send(root, "h1", text, nil, nil); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, text+": "+then, func() bool { return status(m, "h1") == then })
	}
	settled := func() { // not started only just now
		m.ctrMu.Lock()
		m.ctrEnsured[h.ID+"/root"] = time.Now().Add(-time.Minute)
		m.ctrMu.Unlock()
	}
	give := func(gpu string) {
		t.Helper()
		if _, err := m.PatchProject(root, h.ID, PatchProjectReq{GPU: &gpu}); err != nil {
			t.Fatal(err)
		}
	}
	pending := func() bool { p, _ := m.st.Project(h.ID); return slices.Contains(p.Pending, "root") }

	say("hello", model.StatusIdle)
	if r := runs(); len(r) != 1 || strings.Contains(r[0], "--device") {
		t.Fatalf("without a GPU, Home ran with %q", r)
	}
	settled()
	say("wait", model.StatusRunning)
	give(gpu0)
	waitUntil(t, "Home's container to wait for its restart", pending)
	if f.get("state") != "running" || status(m, "h1") != model.StatusRunning || len(runs()) != 1 {
		t.Fatalf("Home was at work: its container is %s, the conversation %s", f.get("state"), status(m, "h1"))
	}
	f.set("go", "")
	waitUntil(t, "Home's container to stop once it was free", func() bool { return !pending() && f.get("state") == "exited" })
	if it := lastItem(t, m, "h1"); it.Kind == model.KindError {
		t.Errorf("the conversation ends with %+v", it)
	}

	say("go on", model.StatusIdle)
	if r := runs(); len(r) != 2 || strings.Count(r[1], "--device "+gpu0+" ") != 1 {
		t.Fatalf("with the GPU, Home ran with %q", r)
	}
	ref := session(m, "h1").AgentRef
	if got := strings.Fields(f.get("started")); !slices.Equal(got, []string{"--session-id", ref, "--resume", ref}) {
		t.Errorf("Claude Code started with %q, for the conversation %s", got, ref)
	}

	// Nothing at work: it restarts at once, without the GPU.
	settled()
	give("")
	waitUntil(t, "Home's idle container to stop", func() bool { return f.get("state") == "exited" })
	say("and on", model.StatusIdle)
	if r := runs(); len(r) != 3 || strings.Contains(r[2], "--device") {
		t.Fatalf("with the GPU taken away, Home ran with %q", r)
	}

	// The server's spec is gone: Home says so, and where to turn it off.
	settled()
	give(gpu0)
	waitUntil(t, "Home's idle container to stop", func() bool { return f.get("state") == "exited" })
	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	_ = m.Send(root, "h1", "still there?", nil, nil)
	waitUntil(t, "the start to fail", func() bool { return status(m, "h1") == model.StatusError })
	if it := lastItem(t, m, "h1"); !strings.Contains(it.Text, "Home's GPU "+gpu0+" is not on this server") || !strings.Contains(it.Text, "Settings → How agents work → GPU for Home") || len(runs()) != 3 {
		t.Errorf("without the spec: %+v", it)
	}
	give("")
	say("and now?", model.StatusIdle)
}
