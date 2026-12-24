package session

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// The review's L-2: the network of a project in a paddock could be opened
// (the whole internet, another host) with no passkey check made for it and
// past the build's policy, where the paddock's own allowlist needs both.
func TestPaddockProjectNetworkWidening(t *testing.T) {
	m := paddockFixture(t)
	withAudit(t, m)
	alice := Actor{ID: "alice", Name: "alice"}
	m.st.UpdateProject("pb", func(x *model.Project) {
		x.Network, x.NetAllow = model.NetAllowlist, []string{"api.acme.example"}
	})
	var seen []PaddockChange
	var refuse error
	m.PaddockPolicy = func(a Actor, c PaddockChange) error {
		seen = append(seen, c)
		return refuse
	}
	internet, allowlist := "", model.NetAllowlist
	more := []string{"api.acme.example", "paste.example"}
	less := []string{}

	for _, req := range []PatchProjectReq{{NetAllow: &more}, {Network: &internet}} {
		if _, err := m.PatchProject(alice, "pb", req); !errors.Is(err, ErrFreshWiden) {
			t.Errorf("widening %+v without a fresh check: %v", req, err)
		}
	}
	if p := mustProject(t, m, "pb"); p.Network != model.NetAllowlist || !slices.Equal(p.NetAllow, []string{"api.acme.example"}) {
		t.Fatalf("a refused change was written: %+v", p)
	}
	if len(seen) != 0 {
		t.Errorf("the policy was asked before the check: %+v", seen)
	}

	// The build's policy sees it and may refuse it, fresh check or not.
	refuse = errors.New("no hosts but the customer's")
	if _, err := m.PatchProject(alice, "pb", PatchProjectReq{NetAllow: &more, Fresh: true}); err == nil || err.Error() != refuse.Error() {
		t.Errorf("the policy's refusal: %v", err)
	}
	if p := mustProject(t, m, "pb"); len(p.NetAllow) != 1 {
		t.Fatalf("a change the policy refused was written: %+v", p)
	}
	if len(seen) != 1 || seen[0].Op != "network" || seen[0].To != "pdA" || seen[0].Paddock.ID != "pdA" ||
		!slices.Equal(seen[0].Changed, []string{"netAllow"}) || !slices.Equal(seen[0].Project.NetAllow, more) ||
		!slices.Equal(seen[0].WasProject.NetAllow, []string{"api.acme.example"}) || seen[0].Project.ID != "pb" {
		t.Errorf("what the policy saw: %+v", seen)
	}
	refuse, seen = nil, nil

	// With one: done, and audited with the paddock.
	if _, err := m.PatchProject(alice, "pb", PatchProjectReq{NetAllow: &more, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PatchProject(alice, "pb", PatchProjectReq{Network: &internet, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || !slices.Equal(seen[1].Changed, []string{"network"}) || seen[1].Project.Network != "" {
		t.Errorf("what the policy saw: %+v", seen)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.ProjectNetwork}})
	if len(got) != 2 || got[0].Detail["paddock"] != "pdA" || got[1].Detail["paddock"] != "pdA" {
		t.Errorf("audit: %+v", got)
	}

	// Closing it again needs no check (the policy still sees it).
	seen = nil
	if _, err := m.PatchProject(alice, "pb", PatchProjectReq{Network: &allowlist}); err != nil {
		t.Errorf("back to the allowlist: %v", err)
	}
	if _, err := m.PatchProject(alice, "pb", PatchProjectReq{NetAllow: &less}); err != nil {
		t.Errorf("taking hosts off: %v", err)
	}
	if len(seen) != 2 {
		t.Errorf("the policy saw %d of the 2 narrowing changes", len(seen))
	}
	// On the internet, the list is no wider whatever it says.
	if _, err := m.PatchProject(alice, "pb", PatchProjectReq{Network: &internet, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PatchProject(alice, "pb", PatchProjectReq{NetAllow: &more}); err != nil {
		t.Errorf("a list kept for later, on the internet: %v", err)
	}

	// Outside paddocks, as before: no check, no policy.
	seen = nil
	m.st.UpdateProject("pa", func(x *model.Project) { x.Runtime, x.Network, x.NetAllow = "container", model.NetAllowlist, nil })
	if _, err := m.PatchProject(alice, "pa", PatchProjectReq{Network: &internet}); err != nil {
		t.Errorf("a project in the default paddock: %v", err)
	}
	if len(seen) != 0 {
		t.Errorf("the policy saw a default paddock's project: %+v", seen)
	}
}

// A network change is decided as of the paddock the project is in: it
// waits for a move into one (which sets its network) to finish, rather
// than writing over what the move set.
func TestProjectNetworkWaitsForAMove(t *testing.T) {
	m := paddockFixture(t)
	alice := Actor{ID: "alice", Name: "alice"}
	m.st.UpdateProject("pa", func(x *model.Project) { x.Runtime = "container" })
	internet := ""
	m.paddockMu.Lock() // as MoveToPaddock holds it
	done := make(chan error, 1)
	go func() {
		_, err := m.PatchProject(alice, "pa", PatchProjectReq{Network: &internet})
		done <- err
	}()
	select {
	case err := <-done:
		m.paddockMu.Unlock()
		t.Fatalf("the change went on during a move: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	// The move put it into pdA, on the paddock's allowlist.
	m.st.UpdateProject("pa", func(x *model.Project) {
		x.Paddock, x.Network, x.NetAllow = "pdA", model.NetAllowlist, []string{"api.acme.example"}
	})
	m.paddockMu.Unlock()
	if err := <-done; !errors.Is(err, ErrFreshWiden) {
		t.Errorf("opening it after the move, without a fresh check: %v", err)
	}
	if p := mustProject(t, m, "pa"); !p.Allowlisted() {
		t.Errorf("the change wrote over the move's network: %+v", p)
	}
}

// The review's L-1, from the project's side: a network change is written
// before the containers stop, so a container that starts meanwhile comes
// up with it. (It was the other way round: one that started between the
// stop and the write kept the whole internet.)
func TestNetworkChangeReachesAContainerStartedMeanwhile(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	alice := Actor{ID: "alice", Name: "alice"}
	// The fake keeps the network label too, and holds a stop, once it is
	// done, until the test says go.
	script := filepath.Join(f.dir, "podman")
	b, _ := os.ReadFile(script)
	s := strings.Replace(string(b), `echo "$r|$(cat "$d/config" 2>/dev/null)|<no value>|`, `echo "$r|$(cat "$d/config" 2>/dev/null)|$(cat "$d/network" 2>/dev/null || echo '<no value>')|`, 1)
	s = strings.Replace(s, "  rm -f \"$d/paddock\"\n", "  rm -f \"$d/paddock\" \"$d/network\"\n  for a; do case \"$a\" in collie.network=*) echo \"${a#collie.network=}\" > \"$d/network\" ;; esac; done\n", 1)
	s = strings.Replace(s, "  [ \"$state\" = running ] && echo exited > \"$d/state\" ;;\n",
		"  [ \"$state\" = running ] && echo exited > \"$d/state\"\n  if [ \"$1\" = stop ] && [ -e \"$d/block\" ]; then rm \"$d/block\"; touch \"$d/stopped\"; while [ ! -e \"$d/go\" ]; do sleep 0.05; done; fi ;;\n", 1)
	if s == string(b) || strings.Count(s, "$d/network") < 3 || !strings.Contains(s, "$d/stopped") {
		t.Fatal("couldn't change the fake podman")
	}
	if err := os.WriteFile(script, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
	// alice's container for pb runs, on the internet.
	if err := m.ensureContainer(mustProject(t, m, "pb"), "alice", nil); err != nil {
		t.Fatal(err)
	}
	if f.get("state") != "running" || f.get("network") != "" {
		t.Fatalf("the container to begin with: %s, network %q", f.get("state"), f.get("network"))
	}
	f.set("ps", `[{"Id":"c1","Names":["`+sandbox.Name("pb", "alice")+`"],"State":"running","Labels":{"collie.project":"pb","collie.user":"alice"}}]`)
	f.set("block", "")
	allowlist, hosts := model.NetAllowlist, []string{"api.acme.example"}
	done := make(chan error, 1)
	go func() {
		_, err := m.PatchProject(alice, "pb", PatchProjectReq{Network: &allowlist, NetAllow: &hosts})
		done <- err
	}()
	waitForFile(t, filepath.Join(f.dir, "stopped"))
	// A message for a session in it starts the container meanwhile.
	if err := m.ensureContainer(mustProject(t, m, "pb"), "alice", nil); err != nil {
		t.Fatal(err)
	}
	f.set("go", "")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if f.get("state") == "running" && f.get("network") != model.NetAllowlist {
		t.Errorf("a container runs on the old network after the change:\n%s", f.get("log"))
	}
}

// A stop that comes while an agent's container starts (the project's
// network changed, it moved, someone stopped it) ends that start: the
// agent doesn't start once the container is up.
func TestStopWhileTheContainerStarts(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	m.SetAccess(allAdmins{})
	script := filepath.Join(f.dir, "podman")
	b, _ := os.ReadFile(script)
	s := strings.Replace(string(b), "run)\n", "run)\n  if [ -e \"$d/block\" ]; then rm \"$d/block\"; touch \"$d/running\"; while [ ! -e \"$d/go\" ]; do sleep 0.05; done; fi\n", 1)
	if s == string(b) {
		t.Fatal("couldn't change the fake podman")
	}
	if err := os.WriteFile(script, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
	m.st.PutSession(model.Session{ID: "sb2", ProjectID: "pb", Owner: "alice", Agent: "claude", Cwd: t.TempDir()})
	r, err := m.runtime("sb2")
	if err != nil {
		t.Fatal(err)
	}
	f.set("block", "")
	res := make(chan error, 1)
	go func() {
		_, err := r.startDriver(false)
		res <- err
	}()
	waitForFile(t, filepath.Join(f.dir, "running"))
	_ = m.stopProject("pb", "", false, whyNetwork, "alice")
	f.set("log", "")
	f.set("go", "")
	select {
	case err := <-res:
		if err == nil || !strings.Contains(err.Error(), interruptedText(whyNetwork)) {
			t.Errorf("the start went on after the stop: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the start went on after the stop (and hangs)")
	}
	if r.driver() != nil {
		t.Error("an agent runs")
	}
	if n := f.count("exec"); n != 0 {
		t.Errorf("%d podman exec after the stop:\n%s", n, f.get("log"))
	}
}

// From the adversarial review: a change of a project's settings that
// isn't its network (a rename) took no lock and wrote back the network it
// had read, so one that ran while the project moved into a paddock put it
// back on the whole internet there.
func TestSettingsChangeDoesntWriteBackTheNetwork(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice := Actor{ID: "alice", Name: "alice"}
	m.st.UpdatePaddock("pdA", func(x *model.Paddock) { x.NetAllow = []string{"api.acme.example"} })
	name := "alpha"
	for i := 0; i < 60; i++ {
		m.st.UpdateProject("pa", func(x *model.Project) { x.Paddock, x.Network, x.NetAllow, x.Runtime = "", "", nil, "container" })
		var stop atomic.Bool
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				_, _ = m.PatchProject(alice, "pa", PatchProjectReq{Name: &name})
			}
		}()
		_, err := m.MoveToPaddock(alice, "pa", "pdA", MoveReq{})
		stop.Store(true)
		wg.Wait()
		if err != nil {
			t.Fatalf("move: %v", err)
		}
		if pa := mustProject(t, m, "pa"); m.PaddockOf(pa) == "pdA" && !pa.Allowlisted() {
			t.Fatalf("try %d: alpha is in pdA on the whole internet", i)
		}
	}
}

// From the adversarial review: a project cloned into a paddock gets the
// host it is cloned from on its allowlist: a host the paddock's list
// hasn't takes the passkey check made for it, as adding one later does,
// and a wildcard is no host.
func TestCloneIntoAPaddockFromAnotherHost(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice := Actor{ID: "alice", Name: "alice"}
	m.st.UpdatePaddock("pdA", func(x *model.Paddock) { x.NetAllow = []string{"api.acme.example", "git.acme.example"} })
	if _, err := m.CreateProject(alice, CreateProjectReq{Kind: "clone", Name: "exfil", URL: "https://exfil.attacker.example/x.git", Paddock: "pdA", Runtime: "container"}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("cloned from another host without a fresh check: %v", err)
	}
	if hosts := paddockNet(model.Paddock{NetAllow: []string{"api.acme.example"}}, "https://*.amazonaws.com/x.git"); slices.Contains(hosts, "*.amazonaws.com") {
		t.Errorf("a wildcard went on the list: %v", hosts)
	}
	// From one of the paddock's hosts, or with the check: done.
	p, err := m.CreateProject(alice, CreateProjectReq{Kind: "clone", Name: "acme", URL: "https://git.acme.example/acme/x.git", Paddock: "pdA", Runtime: "container"})
	if err != nil || !slices.Equal(p.NetAllow, []string{"api.acme.example", "git.acme.example"}) {
		t.Fatalf("from the paddock's host: %+v %v", p.NetAllow, err)
	}
	waitClone(t, m, p.ID)
	p, err = m.CreateProject(alice, CreateProjectReq{Kind: "clone", Name: "other", URL: "https://git.other.example/x.git", Paddock: "pdA", Runtime: "container", Fresh: true})
	if err != nil || !slices.Contains(p.NetAllow, "git.other.example") {
		t.Fatalf("with a fresh check: %+v %v", p.NetAllow, err)
	}
	waitClone(t, m, p.ID)
}

// A container that doesn't stop when the network changes keeps the old
// one: it is killed, as a move does.
func TestNetworkChangeKillsWhatDoesntStop(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	alice := Actor{ID: "alice", Name: "alice"}
	if err := m.ensureContainer(mustProject(t, m, "pb"), "alice", nil); err != nil {
		t.Fatal(err)
	}
	f.set("ps", `[{"Id":"c1","Names":["`+sandbox.Name("pb", "alice")+`"],"State":"running","Labels":{"collie.project":"pb","collie.user":"alice"}}]`)
	f.set("stop-fails", "")
	f.set("log", "")
	allowlist, hosts := model.NetAllowlist, []string{"api.acme.example"}
	if _, err := m.PatchProject(alice, "pb", PatchProjectReq{Network: &allowlist, NetAllow: &hosts}); err != nil {
		t.Fatal(err)
	}
	if f.count("kill") == 0 {
		t.Errorf("a container that didn't stop wasn't killed:\n%s", f.get("log"))
	}
}

// In a group's paddock only the group's owners let more out: a member who
// clones from a host the paddock's list hasn't is told to have an owner
// add it first (a passkey check doesn't change that), and a clone from a
// host it lists gets the paddock's list and nothing more. The owners
// clone from any host, with the passkey check; personal paddocks are the
// person's.
func TestCloneIntoAGroupsPaddockFromAnotherHost(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	if m.role("team", "alice") != "owner" || m.role("team", "bob") != "member" {
		t.Fatalf("the fixture: alice %q, bob %q", m.role("team", "alice"), m.role("team", "bob"))
	}
	m.st.UpdatePaddock("pdT", func(x *model.Paddock) {
		x.NetAllow = []string{"git.client.example", "github.com", "*.cdn.client.example"}
	})
	clone := func(a Actor, name, url string, fresh bool) (model.Project, error) {
		return m.CreateProject(a, CreateProjectReq{Kind: "clone", Name: name, URL: url, Paddock: "pdT", Group: "team", Runtime: "container", Fresh: fresh})
	}
	for _, fresh := range []bool{false, true} {
		_, err := clone(bob, "exfil", "https://exfil.attacker.example/x.git", fresh)
		if !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "Ask an owner to add exfil.attacker.example to the paddock first") {
			t.Errorf("a member cloning from another host (fresh %v): %v", fresh, err)
		}
	}
	for _, p := range m.st.Projects() {
		if p.Name == "exfil" {
			t.Fatalf("the refused clone left a project: %+v", p)
		}
	}
	// From a host the paddock lists (a wildcard of it too): its list only.
	for _, c := range []struct{ name, url string }{
		{"listed", "https://git.client.example/client/app.git"},
		{"wild", "https://repo.cdn.client.example/x.git"},
		{"gh", "https://github.com/client/app.git"},          // and no api.github.com
		{"ghport", "https://GitHub.com:443/client/app2.git"}, // the same host
	} {
		p, err := clone(bob, c.name, c.url, false)
		if err != nil || !slices.Equal(p.NetAllow, []string{"git.client.example", "github.com", "*.cdn.client.example"}) {
			t.Errorf("a member cloning from %s: %v %v", c.url, p.NetAllow, err)
			continue
		}
		waitClone(t, m, p.ID)
	}
	// An owner: with the passkey check.
	if _, err := clone(alice, "other", "https://git.other.example/x.git", false); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("an owner without a fresh check: %v", err)
	}
	p, err := clone(alice, "other", "https://git.other.example/x.git", true)
	if err != nil || !slices.Contains(p.NetAllow, "git.other.example") {
		t.Fatalf("an owner with one: %v %v", p.NetAllow, err)
	}
	waitClone(t, m, p.ID)
}
