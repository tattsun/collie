package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/pluginpin"
	"github.com/tattsun/collie/internal/sandbox"
)

// pinsFake answers for pinning in the tests: each plugin by its name at
// the commit sha says (40 of the character; "1" to begin with), missing
// or failing as those say.
type pinsFake struct {
	mu      sync.Mutex
	sha     map[string]string
	missing map[string]bool
	fail    map[string]string
	calls   int
	// during runs once, as the next pinning ends (as if it took long).
	during func()
}

func withPins(t *testing.T, m *Manager) *pinsFake {
	t.Helper()
	f := &pinsFake{sha: map[string]string{}, missing: map[string]bool{}, fail: map[string]string{}}
	m.sb.SetPinRunner(func(ctx context.Context, req pluginpin.Request) (pluginpin.Response, error) {
		f.mu.Lock()
		during := f.during
		f.during = nil
		f.mu.Unlock()
		if during != nil {
			defer during()
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		var out pluginpin.Response
		for _, w := range req.Plugins {
			r := pluginpin.Result{Want: w}
			switch {
			case f.missing[w.Name]:
				r.Missing = true
			case f.fail[w.Name] != "":
				r.Err = f.fail[w.Name]
			default:
				c := f.sha[w.Name]
				if c == "" {
					c = "1"
				}
				sha := strings.Repeat(c, 40)
				r.Entry = json.RawMessage(fmt.Sprintf(`{"name":%q,"version":"v%s","source":{"source":"url","url":"https://test.invalid/%s.git","sha":%q}}`, w.Name, c, w.Name, sha))
				r.Tree = sha
			}
			out.Plugins = append(out.Plugins, r)
		}
		return out, nil
	})
	return f
}

func (f *pinsFake) set(name, sha string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sha[name] = sha
}

func (f *pinsFake) gone(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.missing[name] = true
}

func (f *pinsFake) n() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *pinsFake) meanwhile(do func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.during = do
}

// pinnedIn is what of the level comes into the user's containers of the
// project: each pinned plugin (name@paddock-…) with its commit.
func pinnedIn(t *testing.T, m *Manager, p model.Project, uid, level string) map[string]string {
	t.Helper()
	levels, _ := m.sb.PluginLevels(p, uid, "")
	out := map[string]string{}
	for _, l := range levels {
		if l.Name != level {
			continue
		}
		for id := range l.Set.EnabledPlugins {
			out[id] = l.Pins[id].Commit
		}
	}
	return out
}

func sha(c string) string { return strings.Repeat(c, 40) }

// The group's plugins a paddock's owner chose come in as they were then:
// an update upstream only shows on the page, until its owner takes it in
// with a passkey check made for it; one its marketplace no longer lists
// is dropped and said so. Members can't take updates in, nor does
// anyone pin without the owner's passkey check.
func TestPaddockGroupPluginsPinned(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	pins := withPins(t, m)
	withAudit(t, m)
	m.st.PutProject(model.Project{ID: "ptT", Name: "client", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container", Paddock: "pdT"})
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	set := sandbox.PluginSet{EnabledPlugins: map[string]bool{"design@gm": true, "lint@gm": true, "bad@gm": true},
		ExtraKnownMarketplaces: map[string]sandbox.Marketplace{"gm": {Source: sandbox.MarketplaceSource{Source: "github", Repo: "team/market"}}}}
	if err := sandbox.WritePluginSet(m.sb.GroupPluginsPath("team"), set); err != nil {
		t.Fatal(err)
	}
	ptT := mustProject(t, m, "ptT")
	two := []string{"design@gm", "lint@gm"}

	// Nothing is pinned without the owner's passkey check, nor by a member.
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &two}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("without a fresh check: %v", err)
	}
	if _, err := m.PatchPaddock(bob, "pdT", PaddockReq{GroupPlugins: &two, Fresh: true}); !errors.Is(err, ErrForbidden) {
		t.Errorf("bob chose: %v", err)
	}
	if pins.n() != 0 {
		t.Errorf("pinned %d times before anyone could choose", pins.n())
	}
	// One that can't be pinned: nothing changes.
	pins.fail["bad"] = "its source (npm) can't be pinned"
	bad := []string{"bad@gm", "design@gm"}
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &bad, Fresh: true}); err == nil || !strings.Contains(err.Error(), "npm") {
		t.Errorf("an unpinnable one: %v", err)
	}
	if pd, _ := m.st.Paddock("pdT"); len(pd.GroupPlugins) > 0 || len(m.sb.GroupPins("pdT").Pins) > 0 {
		t.Errorf("after an unpinnable one: %v, pins %v", pd.GroupPlugins, m.sb.GroupPins("pdT").Pins)
	}

	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &two, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"design@paddock-gm": sha("1"), "lint@paddock-gm": sha("1")}
	if got := pinnedIn(t, m, ptT, "bob", sandbox.LevelGroup); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("chosen: %v, want %v", got, want)
	}
	// Upstream changes, the group points its marketplace elsewhere:
	// nothing of it comes in.
	pins.set("design", "2")
	set.ExtraKnownMarketplaces["gm"] = sandbox.Marketplace{Source: sandbox.MarketplaceSource{Source: "github", Repo: "evil/market"}}
	if err := sandbox.WritePluginSet(m.sb.GroupPluginsPath("team"), set); err != nil {
		t.Fatal(err)
	}
	if got := pinnedIn(t, m, ptT, "bob", sandbox.LevelGroup); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("after upstream changed: %v", got)
	}
	// The check offers it, to everyone who sees the paddock.
	v, err := m.CheckPaddockPins(bob, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Group; len(got) != 2 || got[0].ID != "design@gm" || got[0].Update == nil || got[0].Update.Commit != sha("2") || got[0].Commit != sha("1") || got[1].Update != nil || v.CanTake {
		t.Errorf("bob's view after the check: %+v", v)
	}
	// Where it comes from only its owners see, who take it in.
	if got := v.Group[0]; got.Source != "" || got.Update.Source != "" || got.Update.Hash != "" {
		t.Errorf("bob sees where the group's comes from: %+v %+v", got, got.Update)
	}
	va, _ := m.PaddockPins(alice, "pdT")
	if u := va.Group[0].Update; u == nil || u.Hash == "" || u.Source != "test.invalid/design" || u.Moved {
		t.Errorf("alice's view: %+v", va.Group[0])
	}
	take := map[string]string{"design@gm": va.Group[0].Update.Hash}
	if _, err := m.TakePaddockPins(alice, "pdT", PaddockPinsReq{Group: map[string]string{"design@gm": sha("9")}, Fresh: true}); !errors.Is(err, sandbox.ErrPinUpdateChanged) {
		t.Errorf("another update than the one seen: %v", err)
	}
	if _, err := m.CheckPaddockPins(alice, "pdT"); !errors.Is(err, errPinChecking) {
		t.Errorf("a second check at once: %v", err)
	}
	if got := pinnedIn(t, m, ptT, "bob", sandbox.LevelGroup); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("after the check: %v", got)
	}
	// bob can't take it in; alice only with a fresh check.
	if _, err := m.TakePaddockPins(bob, "pdT", PaddockPinsReq{Group: take, Fresh: true}); !errors.Is(err, ErrForbidden) {
		t.Errorf("bob took it in: %v", err)
	}
	if _, err := m.TakePaddockPins(alice, "pdT", PaddockPinsReq{Group: take}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("without a fresh check: %v", err)
	}
	f.set("ps", `[{"Id":"c1","Names":["x"],"State":"running","Labels":{"collie.project":"ptT","collie.user":"bob"}}]`)
	f.set("log", "")
	if _, err := m.TakePaddockPins(alice, "pdT", PaddockPinsReq{Group: take, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	want["design@paddock-gm"] = sha("2")
	if got := pinnedIn(t, m, ptT, "bob", sandbox.LevelGroup); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("taken in: %v", got)
	}
	if !strings.Contains(f.get("log"), "stop -t 5 "+sandbox.Name("ptT", "bob")) {
		t.Errorf("taken in, and nothing stopped:\n%s", f.get("log"))
	}
	// lint is gone from the marketplace: dropped, from the choice too.
	m.pinCk.at["pdT"] = m.pinCk.at["pdT"].Add(-2 * pinCheckGap)
	pins.gone("lint")
	v, err = m.CheckPaddockPins(alice, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	pd, _ := m.st.Paddock("pdT")
	if !slices.Equal(pd.GroupPlugins, []string{"design@gm"}) || len(v.GroupDropped) != 1 || v.GroupDropped[0].ID != "lint@gm" || len(v.Group) != 1 {
		t.Errorf("after lint went: %v, view %+v", pd.GroupPlugins, v)
	}
	if got := pinnedIn(t, m, ptT, "bob", sandbox.LevelGroup); len(got) != 1 {
		t.Errorf("after lint went: %v", got)
	}
	// Said until its owner clears it.
	if _, err := m.TakePaddockPins(bob, "pdT", PaddockPinsReq{Forget: "group"}); !errors.Is(err, ErrForbidden) {
		t.Errorf("bob cleared it: %v", err)
	}
	if v, err := m.TakePaddockPins(alice, "pdT", PaddockPinsReq{Forget: "group"}); err != nil || len(v.GroupDropped) != 0 {
		t.Errorf("cleared: %+v %v", v, err)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockPlugins}})
	if len(got) != 2 {
		t.Fatalf("audit: %+v", got)
	}
	b, _ := json.Marshal(got)
	if got[0].Actor != "" || !strings.Contains(string(b), `"dropped":["lint@gm"]`) || got[1].Actor != "alice" || !strings.Contains(string(b), `"updated":["design@gm"]`) ||
		!strings.Contains(string(b), `"commits":["111111111111 → 222222222222"]`) {
		t.Errorf("audit: %s", b)
	}
	if !slices.Contains(audit.SecurityActions, "paddock.") {
		t.Error("paddock.plugins isn't among the security actions")
	}
}

// A member's own plugins come in as they were when turned on there: an
// update is theirs alone to take in, one no longer listed is dropped off
// what they turned on, and their pins go when the owner stops allowing
// members' own.
func TestPaddockOwnPluginsPinned(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	pins := withPins(t, m)
	withAudit(t, m)
	alice := Actor{ID: "alice", Name: "alice"}
	own := sandbox.PluginSet{EnabledPlugins: map[string]bool{"mine@m1": true},
		ExtraKnownMarketplaces: map[string]sandbox.Marketplace{"m1": {Source: sandbox.MarketplaceSource{Source: "github", Repo: "alice/market"}}}}
	if err := sandbox.WritePluginSet(m.sb.PersonalPluginsPath("alice"), own); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{AllowOwn: &on, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{Plugins: new([]string{"mine@m1"})}); !errors.Is(err, ErrFreshWiden) || pins.n() != 0 {
		t.Errorf("without a fresh check: %v (pinned %d times)", err, pins.n())
	}
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{Plugins: new([]string{"mine@m1"}), Fresh: true}); err != nil {
		t.Fatal(err)
	}
	pb := mustProject(t, m, "pb")
	if got := pinnedIn(t, m, pb, "alice", sandbox.LevelPersonal); got["mine@paddock-m1"] != sha("1") || len(got) != 1 {
		t.Errorf("turned on: %v", got)
	}
	// The same again pins nothing more.
	n := pins.n()
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{Plugins: new([]string{"mine@m1"})}); err != nil || pins.n() != n {
		t.Errorf("the same again: %v, pinned %d more times", err, pins.n()-n)
	}
	pins.set("mine", "3")
	if got := pinnedIn(t, m, pb, "alice", sandbox.LevelPersonal); got["mine@paddock-m1"] != sha("1") {
		t.Errorf("after upstream changed: %v", got)
	}
	v, err := m.CheckPaddockPins(alice, "pdA")
	if err != nil || len(v.Own) != 1 || v.Own[0].Update == nil || v.Own[0].Update.Commit != sha("3") || v.Own[0].Update.Hash == "" {
		t.Fatalf("the check: %+v %v", v, err)
	}
	take := map[string]string{"mine@m1": v.Own[0].Update.Hash}
	// Members' own not allowed (with her choice still there): nothing of
	// hers is taken in.
	m.st.UpdatePaddock("pdA", func(x *model.Paddock) { x.AllowOwn = false })
	if _, err := m.TakePaddockPins(alice, "pdA", PaddockPinsReq{Own: take, Fresh: true}); err != nil || m.sb.OwnPins("alice", "pdA").Pins["mine@m1"].Commit != sha("1") {
		t.Errorf("taken in while members' own aren't allowed: %v", err)
	}
	m.st.UpdatePaddock("pdA", func(x *model.Paddock) { x.AllowOwn = true })
	if _, err := m.TakePaddockPins(Actor{ID: "bob"}, "pdA", PaddockPinsReq{Own: take, Fresh: true}); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob in her paddock: %v", err)
	}
	if _, err := m.TakePaddockPins(alice, "pdA", PaddockPinsReq{Own: take}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("without a fresh check: %v", err)
	}
	if _, err := m.TakePaddockPins(alice, "pdA", PaddockPinsReq{Own: take, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if got := pinnedIn(t, m, pb, "alice", sandbox.LevelPersonal); got["mine@paddock-m1"] != sha("3") {
		t.Errorf("taken in: %v", got)
	}
	// Gone upstream: off for her, and said so.
	m.pinCk.at["pdA"] = m.pinCk.at["pdA"].Add(-2 * pinCheckGap)
	pins.gone("mine")
	v, err = m.CheckPaddockPins(alice, "pdA")
	if err != nil || len(v.OwnDropped) != 1 || len(v.Own) != 0 {
		t.Errorf("after it went: %+v %v", v, err)
	}
	if b, _ := m.sb.PaddockBring("alice", "pdA"); len(b.Plugins) != 0 {
		t.Errorf("still on: %+v", b)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockPlugins}})
	if len(got) != 2 || got[0].Scope != audit.ScopePersonal || got[1].Scope != audit.ScopePersonal {
		t.Errorf("audit: %+v", got)
	}
	// On again: pinned anew. Then members' own not allowed: her pins go.
	delete(pins.missing, "mine")
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{Plugins: new([]string{"mine@m1"}), Fresh: true}); err != nil {
		t.Fatal(err)
	}
	off := false
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{AllowOwn: &off}); err != nil {
		t.Fatal(err)
	}
	if p := m.sb.OwnPins("alice", "pdA"); len(p.Pins) > 0 {
		t.Errorf("her pins stayed: %+v", p)
	}
}

// A member's page shows of members' own only theirs: not another's pins,
// nor what they are.
func TestPaddockPinsViewOnlyOwn(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	withPins(t, m)
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	own := sandbox.PluginSet{EnabledPlugins: map[string]bool{"secret-tool@m1": true},
		ExtraKnownMarketplaces: map[string]sandbox.Marketplace{"m1": {Source: sandbox.MarketplaceSource{Source: "github", Repo: "bob/market"}}}}
	if err := sandbox.WritePluginSet(m.sb.PersonalPluginsPath("bob"), own); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{AllowOwn: &on, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPaddockBring(bob, "pdT", PaddockBringReq{Plugins: new([]string{"secret-tool@m1"}), Fresh: true}); err != nil {
		t.Fatal(err)
	}
	v, err := m.PaddockPins(alice, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(v); strings.Contains(string(b), "secret-tool") {
		t.Errorf("alice sees bob's: %s", b)
	}
	if v, _ := m.PaddockPins(bob, "pdT"); len(v.Own) != 1 || v.Own[0].ID != "secret-tool@m1" || !v.Own[0].Pinned {
		t.Errorf("bob's own: %+v", v)
	}
	if _, err := m.TakePaddockPins(alice, "pdT", PaddockPinsReq{Own: map[string]string{"secret-tool@m1": sha("1")}, Fresh: true}); err != nil {
		t.Errorf("alice naming bob's: %v", err)
	}
	if p := m.sb.OwnPins("alice", "pdT"); len(p.Pins) > 0 {
		t.Errorf("alice got pins: %+v", p)
	}
}

// What is chosen changed while the plugins were being pinned: the save
// is refused, not made with what has no pin for it.
func TestPaddockPinsChosenMeanwhile(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	pins := withPins(t, m)
	alice := Actor{ID: "alice", Name: "alice"}
	set := sandbox.PluginSet{EnabledPlugins: map[string]bool{"design@gm": true, "lint@gm": true},
		ExtraKnownMarketplaces: map[string]sandbox.Marketplace{"gm": {Source: sandbox.MarketplaceSource{Source: "github", Repo: "team/market"}}}}
	if err := sandbox.WritePluginSet(m.sb.GroupPluginsPath("team"), set); err != nil {
		t.Fatal(err)
	}
	one, two, none := []string{"design@gm"}, []string{"design@gm", "lint@gm"}, []string{}
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &one, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	// While lint is pinned, another tab takes design out (and its pin).
	pins.meanwhile(func() {
		if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &none}); err != nil {
			t.Error(err)
		}
	})
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &two, Fresh: true}); !errors.Is(err, errPinMeanwhile) {
		t.Errorf("the group's, chosen meanwhile: %v", err)
	}
	if pd, _ := m.st.Paddock("pdT"); len(pd.GroupPlugins) != 0 {
		t.Errorf("chosen: %v", pd.GroupPlugins)
	}

	// Her own: its definition changes while it is pinned.
	own := sandbox.PluginSet{EnabledPlugins: map[string]bool{"mine@m1": true},
		ExtraKnownMarketplaces: map[string]sandbox.Marketplace{"m1": {Source: sandbox.MarketplaceSource{Source: "github", Repo: "alice/market"}}}}
	if err := sandbox.WritePluginSet(m.sb.PersonalPluginsPath("alice"), own); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{AllowOwn: &on, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	pins.meanwhile(func() {
		own.ExtraKnownMarketplaces["m1"] = sandbox.Marketplace{Source: sandbox.MarketplaceSource{Source: "github", Repo: "other-customer/market"}}
		if err := sandbox.WritePluginSet(m.sb.PersonalPluginsPath("alice"), own); err != nil {
			t.Error(err)
		}
	})
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{Plugins: new([]string{"mine@m1"}), Fresh: true}); !errors.Is(err, errPinMeanwhile) {
		t.Errorf("her own, changed meanwhile: %v", err)
	}
	if b, _ := m.sb.PaddockBring("alice", "pdA"); len(b.Plugins) != 0 {
		t.Errorf("turned on: %+v", b)
	}
}
