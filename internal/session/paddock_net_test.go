package session

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

func allowlisted(p model.Project) bool { return p.Allowlisted() }

// lastRun is the last `podman run` the fake saw.
func lastRun(f podmanFake) string {
	var run string
	for _, l := range strings.Split(f.get("log"), "\n") {
		if strings.HasPrefix(l, "run ") {
			run = l
		}
	}
	return run
}

// A paddock's owner can put its Homes on the whole internet. That takes a
// passkey check made for it (as adding a host does; taking one off or
// going back to the allowlist doesn't), goes past the build's policy with
// what changes, is audited, and stops its Homes' containers to make them
// anew. On the internet, a Home of the paddock is still walled off from
// what isn't the paddock's: its GitHub connection is the one chosen for
// the paddock and connectors stay off; only its network and its agents'
// own web tools (and so Antigravity) open.
func TestPaddockHomeInternet(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	withAudit(t, m)
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	internet, allowlist := model.PaddockInternet, ""
	var seen []PaddockChange
	m.PaddockPolicy = func(a Actor, c PaddockChange) error {
		seen = append(seen, c)
		return nil
	}

	// Not without a passkey check made for it, nor by anyone but its owner.
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{HomeNet: &internet}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("the whole internet without a fresh passkey check: %v", err)
	}
	if _, err := m.PatchPaddock(bob, "pdA", PaddockReq{HomeNet: &internet, Fresh: true}); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob changed alice's paddock: %v", err)
	}
	bad := "open"
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{HomeNet: &bad, Fresh: true}); err == nil {
		t.Error(`a Home network "open"`)
	}
	if pd, _ := m.st.Paddock("pdA"); pd.HomeNet != "" || len(seen) != 0 {
		t.Fatalf("changed anyway: %+v (%d asked)", pd, len(seen))
	}

	// Its Home on the allowlist, running.
	h := mustProject(t, m, "hA")
	if !m.homeShut(h) || !allowlisted(m.homeNet(h)) {
		t.Fatal("the Acme Home isn't shut off")
	}
	t.Cleanup(func() { m.closeToolSockets("hA") })
	if err := m.ensureContainer(h, "alice", nil); err != nil {
		t.Fatal(err)
	}
	if run := lastRun(f); !strings.Contains(run, "--network none") || !strings.Contains(run, "/walled/claude-code:/etc/claude-code:ro") {
		t.Errorf("the Acme Home on its allowlist: %s", run)
	}
	f.set("ps", `[{"Id":"c1","Names":["x"],"State":"running","Labels":{"collie.project":"hA","collie.user":"alice"}},`+
		`{"Id":"c2","Names":["y"],"State":"running","Labels":{"collie.project":"pb","collie.user":"alice"}}]`)

	// The policy is told; the Homes stop (not its projects').
	f.set("log", "")
	pd, err := m.PatchPaddock(alice, "pdA", PaddockReq{HomeNet: &internet, Fresh: true})
	if err != nil || pd.HomeNet != internet {
		t.Fatalf("the whole internet: %+v %v", pd, err)
	}
	if len(seen) != 1 || seen[0].Op != "change" || !slices.Equal(seen[0].Changed, []string{"homeNet"}) || seen[0].Paddock.HomeNet != internet || seen[0].Was.HomeNet != "" {
		t.Errorf("the policy saw %+v", seen)
	}
	log := f.get("log")
	if !strings.Contains(log, "stop") && !strings.Contains(log, "kill") || strings.Count(log, "stop")+strings.Count(log, "kill") > 1 {
		t.Errorf("what stopped:\n%s", log)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockChange}})
	if len(got) != 1 || got[0].Detail["homeNet"] != internet {
		t.Errorf("audit: %+v", got)
	}

	// On the internet: its own network and web tools, the rest of the wall.
	h = mustProject(t, m, "hA")
	if m.homeShut(h) || !m.homeWalled(h) || !m.walledHome("hA") {
		t.Errorf("shut %v, walled %v", m.homeShut(h), m.homeWalled(h))
	}
	if net := m.homeNet(h); net.Allowlisted() || net.Runtime != "container" {
		t.Errorf("its network: %+v", net)
	}
	f.set("log", "")
	if err := m.ensureContainer(h, "alice", nil); err != nil {
		t.Fatal(err)
	}
	run := lastRun(f)
	if strings.Contains(run, "--network none") || strings.Contains(run, "HTTPS_PROXY=") ||
		!strings.Contains(run, "/walled/paddock-claude-code:/etc/claude-code:ro") || !strings.Contains(run, "/walled/paddock-codex:/etc/codex:ro") ||
		strings.Contains(run, "/walled/claude-code:") {
		t.Errorf("the Acme Home on the internet: %s", run)
	}
	argv, _ := m.sb.Exec("hA", "alice", h.Path, "x", false, nil, []string{"true"})
	for _, want := range []string{"GH_TOKEN=", "GITHUB_TOKEN=", "ENABLE_CLAUDEAI_MCP_SERVERS=false"} {
		if !slices.Contains(argv, want) {
			t.Errorf("a process in the Home on the internet lacks %s: %v", want, argv)
		}
	}
	if _, err := m.createSession(alice, CreateSessionReq{ProjectID: "hA", Agent: "antigravity"}, ""); errors.Is(err, errPaddockAgent) {
		t.Errorf("Antigravity in a Home on the internet: %v", err)
	}
	// The default paddock's Home stays as it is.
	if ha := mustProject(t, m, "ha"); m.homeWalled(ha) || m.homeShut(ha) {
		t.Error("the default Home is walled now")
	}

	// Back to the allowlist: no fresh check needed; shut again.
	seen = nil
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{HomeNet: &allowlist}); err != nil {
		t.Fatal(err)
	}
	if h = mustProject(t, m, "hA"); !m.homeShut(h) || !allowlisted(m.homeNet(h)) {
		t.Error("not shut off again")
	}
	if _, err := m.createSession(alice, CreateSessionReq{ProjectID: "hA", Agent: "antigravity"}, ""); !errors.Is(err, errPaddockAgent) {
		t.Errorf("Antigravity in the Home back on its allowlist: %v", err)
	}

	// A host added takes the check; one taken off doesn't.
	hosts := []string{"api.acme.example"}
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{NetAllow: &hosts}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("a host added without a fresh check: %v", err)
	}
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{NetAllow: &hosts, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	none := []string{}
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{NetAllow: &none}); err != nil {
		t.Errorf("a host taken off: %v", err)
	}
	// Made on the internet: the same check.
	name := "Beta"
	if _, err := m.CreatePaddock(alice, PaddockReq{Name: &name, HomeNet: &internet}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("made on the internet without a fresh check: %v", err)
	}
	if _, err := m.CreatePaddock(alice, PaddockReq{Name: &name, NetAllow: &hosts}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("made with hosts without a fresh check: %v", err)
	}
	if pd, err := m.CreatePaddock(alice, PaddockReq{Name: &name, HomeNet: &internet, Fresh: true}); err != nil || pd.HomeNet != internet {
		t.Errorf("made on the internet: %+v %v", pd, err)
	}
	// The policy can refuse it.
	m.PaddockPolicy = func(a Actor, c PaddockChange) error {
		if c.Paddock.HomeNet == internet {
			return errors.New("not here")
		}
		return nil
	}
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{HomeNet: &internet, Fresh: true}); err == nil || err.Error() != "not here" {
		t.Errorf("past the policy: %v", err)
	}
}

// Only the group's owners change its paddock's Home network.
func TestPaddockHomeInternetGroup(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	internet := model.PaddockInternet
	if m.role("team", "bob") == "owner" || m.role("team", "bob") == "" {
		t.Skipf("bob is %q in the team", m.role("team", "bob"))
	}
	if _, err := m.PatchPaddock(Actor{ID: "bob"}, "pdT", PaddockReq{HomeNet: &internet, Fresh: true}); !errors.Is(err, ErrForbidden) {
		t.Errorf("a member put the group's paddock on the internet: %v", err)
	}
}

// A project made in a paddock, or moved into one, starts on its allowlist
// with the paddock's hosts (and, cloned, the host it is cloned from),
// whatever it had; moved out, it keeps what it has.
func TestPaddockProjectNetwork(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	withAudit(t, m)
	alice := Actor{ID: "alice", Name: "alice"}
	m.st.UpdatePaddock("pdA", func(x *model.Paddock) { x.NetAllow = []string{"api.acme.example"} })

	p, err := m.CreateProject(alice, CreateProjectReq{Name: "gamma", Paddock: "pdA", Runtime: "container"})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Allowlisted() || !slices.Equal(p.NetAllow, []string{"api.acme.example"}) {
		t.Errorf("made in Acme: %q %v", p.Network, p.NetAllow)
	}
	if n, _ := m.CreateProject(alice, CreateProjectReq{Name: "delta", Runtime: "container"}); n.Allowlisted() {
		t.Errorf("made in the default paddock: %q %v", n.Network, n.NetAllow)
	}
	for url, want := range map[string][]string{
		"https://github.com/acme/api.git":     {"api.acme.example", "github.com", "api.github.com"},
		"https://GitHub.com:443/acme/api":     {"api.acme.example", "github.com:443", "api.github.com"},
		"https://git.acme.example/acme/api":   {"api.acme.example", "git.acme.example"},
		"https://api.acme.example/acme/x.git": {"api.acme.example"},
	} {
		if hosts := paddockNet(model.Paddock{NetAllow: []string{"api.acme.example"}}, url); !slices.Equal(hosts, want) {
			t.Errorf("cloned into Acme from %s: %v", url, hosts)
		}
	}
	if hosts := paddockNet(model.Paddock{NetAllow: []string{"*.github.com"}}, "https://github.com/acme/api.git"); !slices.Equal(hosts, []string{"*.github.com", "github.com"}) {
		t.Errorf("cloned into a paddock that lists GitHub's hosts: %v", hosts)
	}

	// alpha (on the internet) moves in: the preview says, the move does.
	mv, err := m.PaddockMovePreview(alice, "pa", "pdA")
	if err != nil || mv.Network == nil || !mv.Network.FromInternet || !slices.Equal(mv.Network.Hosts, []string{"api.acme.example"}) {
		t.Fatalf("the preview: %+v %v", mv.Network, err)
	}
	if _, err := m.MoveToPaddock(alice, "pa", "pdA", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if pa := mustProject(t, m, "pa"); !pa.Allowlisted() || !slices.Equal(pa.NetAllow, []string{"api.acme.example"}) {
		t.Errorf("moved into Acme: %q %v", pa.Network, pa.NetAllow)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.ProjectNetwork}})
	if len(got) != 1 || !strings.Contains(fmtDetail(got[0]), "hosts=api.acme.example") || got[0].Detail["paddock"] != "pdA" {
		t.Errorf("audit: %+v", got)
	}
	// Its own hosts, set in Acme (a host added there takes a fresh
	// passkey check), are replaced in another paddock.
	if _, err := m.PatchProject(alice, "pa", PatchProjectReq{NetAllow: &[]string{"api.acme.example", "beta.example"}, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	m.st.PutPaddock(model.Paddock{ID: "pdB", Name: "Beta", OwnerUser: "alice", NetAllow: []string{"api.beta.example"}})
	if _, err := m.MoveToPaddock(alice, "pa", "pdB", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if pa := mustProject(t, m, "pa"); !slices.Equal(pa.NetAllow, []string{"api.beta.example"}) {
		t.Errorf("moved from Acme into Beta: %v", pa.NetAllow)
	}
	// Out to the default paddock: nothing opens.
	if mv, _ := m.PaddockMovePreview(alice, "pa", ""); mv.Network != nil {
		t.Errorf("the preview out: %+v", mv.Network)
	}
	if _, err := m.MoveToPaddock(alice, "pa", "", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if pa := mustProject(t, m, "pa"); !pa.Allowlisted() || !slices.Equal(pa.NetAllow, []string{"api.beta.example"}) {
		t.Errorf("moved out: %q %v", pa.Network, pa.NetAllow)
	}
}

// A Home whose paddock Collie can't find (deleted while it ran, say) is
// shut: no internet, no web tools.
func TestPaddockShutUnknown(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	m.st.PutProject(model.Project{ID: "hG", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container", Paddock: "gone"})
	h := mustProject(t, m, "hG")
	if !m.homeWalled(h) || !m.homeShut(h) || m.openHome("hG") || !allowlisted(m.homeNet(h)) {
		t.Errorf("a Home of a paddock that is gone: walled %v, shut %v, open %v, %+v", m.homeWalled(h), m.homeShut(h), m.openHome("hG"), m.homeNet(h))
	}
}

// Two changes to a paddock that overlap (two tabs, two of a group's
// owners) don't undo each other: each is made from the paddock as the one
// before left it. A rename read while the Homes were on the whole internet
// doesn't put them back on it once the owner took them off, with no
// passkey; a list of hosts read before the owner emptied it doesn't bring
// one back.
func TestPaddockPatchOverlaps(t *testing.T) {
	alice := Actor{ID: "alice", Name: "alice"}
	// overlap runs first until the build's policy sees it, then second,
	// then lets first go on. second may wait for first (it should): it
	// is given a moment to come past the policy before first goes on.
	overlap := func(t *testing.T, m *Manager, first, second PaddockReq) {
		t.Helper()
		var once sync.Once
		inFirst, release, inSecond := make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
		m.PaddockPolicy = func(a Actor, c PaddockChange) error {
			held := false
			once.Do(func() { held = true })
			if held {
				close(inFirst)
				<-release
				return nil
			}
			inSecond <- struct{}{}
			return nil
		}
		errs := make(chan error, 2)
		go func() { _, err := m.PatchPaddock(alice, "pdA", first); errs <- err }()
		<-inFirst
		go func() { _, err := m.PatchPaddock(alice, "pdA", second); errs <- err }()
		select {
		case <-inSecond:
		case <-time.After(300 * time.Millisecond):
		}
		close(release)
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
	}

	t.Run("rename and allowlist", func(t *testing.T) {
		m := paddockFixture(t)
		withPodman(t, m)
		m.st.UpdatePaddock("pdA", func(x *model.Paddock) { x.HomeNet = model.PaddockInternet })
		name, allow := "Acme 2", ""
		overlap(t, m, PaddockReq{Name: &name}, PaddockReq{HomeNet: &allow})
		pd, _ := m.st.Paddock("pdA")
		if pd.HomeNet != "" || pd.Name != "Acme 2" {
			t.Fatalf("after a rename and a change to the allowlist that overlapped: %+v", pd)
		}
		if h := mustProject(t, m, "hA"); !m.homeShut(h) {
			t.Fatal("its Home is on the whole internet")
		}
	})

	t.Run("hosts", func(t *testing.T) {
		m := paddockFixture(t)
		withPodman(t, m)
		m.st.UpdatePaddock("pdA", func(x *model.Paddock) { x.NetAllow = []string{"a.example", "b.example"} })
		some, none := []string{"b.example"}, []string{}
		overlap(t, m, PaddockReq{NetAllow: &some}, PaddockReq{NetAllow: &none})
		if pd, _ := m.st.Paddock("pdA"); len(pd.NetAllow) != 0 {
			t.Fatalf("a host came back after the list was emptied, with no passkey: %v", pd.NetAllow)
		}
	})
}

// When Podman can't list what runs, a change of the Homes' network stops
// each of the paddock's Homes' containers all the same (and only theirs):
// none is left running on the network it had.
func TestPaddockHomesStopUnlisted(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	alice := Actor{ID: "alice", Name: "alice"}
	f.set("ps", "not a list")
	f.set("log", "")
	internet := model.PaddockInternet
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{HomeNet: &internet, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	log := f.get("log")
	if !strings.Contains(log, "kill "+sandbox.Name("hA", "alice")) {
		t.Errorf("the Acme Home's container wasn't stopped:\n%s", log)
	}
	if strings.Count(log, "kill ") != 1 {
		t.Errorf("more stopped than the Acme Home's:\n%s", log)
	}
}

// A paddock moved to someone else with its owner's projects comes to them
// with its Homes on the allowlist: the whole internet is theirs to choose.
func TestPaddockTransferShutsHomes(t *testing.T) {
	for _, to := range []TransferReq{{To: "user:carol"}, {To: "group:team", ScheduleOwner: "bob"}} {
		m := leaverFixture(t)
		m.st.PutPaddock(model.Paddock{ID: "pdX", Name: "Acme", OwnerUser: "alice", HomeNet: model.PaddockInternet, NetAllow: []string{"docs.acme.example"}})
		if _, err := m.TransferUser("alice", to); err != nil {
			t.Fatal(err)
		}
		pd, _ := m.st.Paddock("pdX")
		if pd.HomeNet != "" || !slices.Equal(pd.NetAllow, []string{"docs.acme.example"}) || pd.OwnerUser+pd.OwnerGroup == "alice" {
			t.Errorf("moved to %s: %+v", to.To, pd)
		}
	}
}

// Moving a leaver's things (which takes the paddocks, for theirs, and the
// schedules) and making a project run on the server (which stops it with
// the paddocks held, then pauses its schedules) take the two locks in the
// same order: run together, both finish. The fake podman holds the first
// stop until the move has started.
func TestTransferVsHostRunNoDeadlock(t *testing.T) {
	m := leaverFixture(t)
	f := withPodman(t, m)
	script := filepath.Join(f.dir, "podman")
	b, _ := os.ReadFile(script)
	s := strings.Replace(string(b), "stop|kill)\n",
		"stop|kill)\n  if [ \"$1\" = stop ] && [ -e \"$d/block\" ]; then rm \"$d/block\"; while [ ! -e \"$d/go\" ]; do sleep 0.05; done; fi\n", 1)
	if s == string(b) {
		t.Fatal("couldn't change the fake podman")
	}
	if err := os.WriteFile(script, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
	f.set("ps", `[{"Id":"c1","Names":["pc-carol"],"State":"running","Labels":{"collie.project":"pc","collie.user":"carol"}}]`)
	f.set("block", "")
	f.set("log", "")

	carol := Actor{ID: "carol", Name: "carol", Admin: true}
	host := "host"
	toHost, moved := make(chan error, 1), make(chan error, 1)
	go func() { _, err := m.PatchProject(carol, "pc", PatchProjectReq{Runtime: &host}); toHost <- err }()
	for i := 0; !strings.Contains(f.get("log"), "stop") && i < 250; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(f.get("log"), "stop") {
		t.Fatalf("the project didn't come to its stop: %s", f.get("log"))
	}
	go func() { _, err := m.TransferUser("alice", TransferReq{To: "user:carol"}); moved <- err }()
	time.Sleep(300 * time.Millisecond) // the move takes what locks it can
	f.set("go", "")
	for range 2 {
		select {
		case err := <-toHost:
			if err != nil {
				t.Error(err)
			}
		case err := <-moved:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(20 * time.Second):
			// Both wait for good: nothing else of the test can run.
			panic("deadlock: making a project run on the server and moving a leaver's things wait for each other")
		}
	}
}
