package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

const c4MCP = `{"mcpServers":{
  "sentry":{"type":"http","url":"https://mcp.sentry.io/mcp","headers":{"Authorization":"Bearer sentry_acme_tok"}},
  "linear":{"command":"linear-mcp","env":{"TOKEN":"lin_beta_tok"}}}}`

// writeProfile puts files into the user's personal profile.
func writeProfile(t *testing.T, m *Manager, uid string, files map[string]string) {
	t.Helper()
	for rel, s := range files {
		p := filepath.Join(m.sb.PersonalDir(uid), rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func onItems(v PaddockBringView) []string {
	var out []string
	for _, it := range v.Items {
		if it.On {
			out = append(out, it.Kind+":"+it.Name)
		}
	}
	return out
}

// What members may bring in is the paddock's owner's to allow: turning it
// on takes a passkey check made for it, off doesn't; the policy is told,
// a member can't, and the audit log says what.
func TestPaddockAllowBring(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	withAudit(t, m)
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	var seen []PaddockChange
	m.PaddockPolicy = func(a Actor, c PaddockChange) error { seen = append(seen, c); return nil }
	on, off := true, false
	for _, req := range []PaddockReq{{AllowOwn: &on}, {AllowConnectors: &on}} {
		if _, err := m.PatchPaddock(alice, "pdA", req); !errors.Is(err, ErrFreshWiden) {
			t.Errorf("%+v without a fresh check: %v", req, err)
		}
		if _, err := m.PatchPaddock(bob, "pdT", PaddockReq{AllowOwn: req.AllowOwn, AllowConnectors: req.AllowConnectors, Fresh: true}); !errors.Is(err, ErrForbidden) {
			t.Errorf("a member allowed %+v: %v", req, err)
		}
	}
	if len(seen) != 0 {
		t.Fatalf("the policy was asked about refused changes: %+v", seen)
	}
	pd, err := m.PatchPaddock(alice, "pdA", PaddockReq{AllowOwn: &on, AllowConnectors: &on, Fresh: true})
	if err != nil || !pd.AllowOwn || !pd.AllowConnectors {
		t.Fatalf("allowed: %+v %v", pd, err)
	}
	if len(seen) != 1 || !slices.Equal(seen[0].Changed, []string{"allowOwn", "allowConnectors"}) || !seen[0].Paddock.AllowOwn || seen[0].Was.AllowOwn {
		t.Errorf("the policy saw %+v", seen)
	}
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{AllowConnectors: &off}); err != nil {
		t.Errorf("off without a fresh check: %v", err)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockChange}})
	if len(got) != 2 || got[1].Detail["allowOwn"] != true || got[1].Detail["allowConnectors"] != true || got[0].Detail["allowConnectors"] != false {
		t.Errorf("audit: %+v", got)
	}
	// The policy can refuse.
	m.PaddockPolicy = func(a Actor, c PaddockChange) error {
		if slices.Contains(c.Changed, "allowConnectors") {
			return errors.New("not here")
		}
		return nil
	}
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{AllowConnectors: &on, Fresh: true}); err == nil || err.Error() != "not here" {
		t.Errorf("past the policy: %v", err)
	}
	// Made allowing them: a fresh check too.
	name := "Beta"
	if _, err := m.CreatePaddock(alice, PaddockReq{Name: &name, AllowOwn: &on}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("made allowing members' own without a fresh check: %v", err)
	}
}

// A member brings in their own MCP servers and plugins only while the
// paddock's owner allows it, only what they have, and turning one on takes
// a passkey check made for it; it comes in as it was then. Their running
// containers in the paddock stop for the change (no one else's), and the
// audit log names what, never what it holds.
func TestPaddockBringAPI(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	withPins(t, m)
	withAudit(t, m)
	alice := Actor{ID: "alice", Name: "alice"}
	writeProfile(t, m, "alice", map[string]string{"claude/mcp.json": c4MCP})
	if err := sandbox.WritePluginSet(m.sb.PersonalPluginsPath("alice"), sandbox.PluginSet{EnabledPlugins: map[string]bool{"mine@m1": true, "off@m1": false},
		ExtraKnownMarketplaces: map[string]sandbox.Marketplace{"m1": {Source: sandbox.MarketplaceSource{Source: "github", Repo: "alice/market"}}}}); err != nil {
		t.Fatal(err)
	}
	v, err := m.PaddockBring(alice, "pdA")
	if err != nil || v.AllowOwn || len(v.Items) != 3 || len(onItems(v)) != 0 {
		t.Fatalf("to begin with: %+v %v", v, err)
	}
	if b, _ := json.Marshal(v); strings.Contains(string(b), "sentry_acme_tok") || strings.Contains(string(b), "linear-mcp") {
		t.Errorf("the view shows what a server holds: %s", b)
	}
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{MCP: new([]string{"sentry"}), Fresh: true}); !errors.Is(err, ErrForbidden) {
		t.Errorf("brought in without the owner's allowing it: %v", err)
	}
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{Connectors: new(true), Fresh: true}); !errors.Is(err, ErrForbidden) {
		t.Errorf("connectors without the owner's allowing them: %v", err)
	}
	on := true
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{AllowOwn: &on, AllowConnectors: &on, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	for _, req := range []PaddockBringReq{{MCP: new([]string{"nope"})}, {Plugins: new([]string{"off@m1"})}, {Plugins: new([]string{"sentry"})}, {MCP: new([]string{"mine@m1"})}} {
		req.Fresh = true
		if _, err := m.SetPaddockBring(alice, "pdA", req); err == nil {
			t.Errorf("brought in what isn't hers: %+v", req)
		}
	}
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{MCP: new([]string{"sentry"})}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("turned on without a fresh check: %v", err)
	}
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{Connectors: new(true)}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("connectors on without a fresh check: %v", err)
	}
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{Connectors: new(true), Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if !m.sb.ConnectorsOn("hA", "alice") || !m.sb.ConnectorsOn("pb", "alice") || m.sb.ConnectorsOn("pa", "alice") || m.sb.ConnectorsOn("hA", "bob") {
		t.Error("where her connectors are on")
	}
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{Connectors: new(false)}); err != nil || m.sb.ConnectorsOn("hA", "alice") {
		t.Errorf("connectors off: %v", err)
	}
	// Her containers there run, and bob's of the team's project.
	f.set("ps", `[{"Id":"c1","Names":["x"],"State":"running","Labels":{"collie.project":"hA","collie.user":"alice"}},`+
		`{"Id":"c2","Names":["y"],"State":"running","Labels":{"collie.project":"pb","collie.user":"alice"}},`+
		`{"Id":"c3","Names":["z"],"State":"running","Labels":{"collie.project":"pa","collie.user":"alice"}},`+
		`{"Id":"c4","Names":["w"],"State":"running","Labels":{"collie.project":"pt","collie.user":"bob"}}]`)
	f.set("log", "")
	v, err = m.SetPaddockBring(alice, "pdA", PaddockBringReq{MCP: new([]string{"sentry"}), Plugins: new([]string{"mine@m1"}), Fresh: true})
	if err != nil || !slices.Equal(onItems(v), []string{"mcp:sentry", "plugin:mine@m1"}) {
		t.Fatalf("turned on: %+v %v", v, err)
	}
	log := f.get("log")
	for _, c := range []string{"hA", "pb"} {
		if !strings.Contains(log, "stop -t 5 "+sandbox.Name(c, "alice")) {
			t.Errorf("%s didn't stop:\n%s", c, log)
		}
	}
	if strings.Contains(log, sandbox.Name("pa", "alice")) || strings.Contains(log, sandbox.Name("pt", "bob")) {
		t.Errorf("a container outside the paddock stopped:\n%s", log)
	}
	// Into the profile there, at once.
	if err := os.MkdirAll(m.sb.PaddockEffectiveDir("alice", "pdA"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.sb.RebuildPaddockProfile("alice", "pdA"); err != nil {
		t.Fatal(err)
	}
	mcp, _ := os.ReadFile(filepath.Join(m.sb.PaddockEffectiveDir("alice", "pdA"), "claude", "mcp.json"))
	if !strings.Contains(string(mcp), "sentry_acme_tok") || strings.Contains(string(mcp), "lin_beta_tok") {
		t.Errorf("pdA's MCP servers: %s", mcp)
	}
	// The same again: nothing stops.
	f.set("log", "")
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{MCP: new([]string{"sentry"}), Plugins: new([]string{"mine@m1"})}); err != nil {
		t.Errorf("the same again: %v", err)
	}
	if strings.Contains(f.get("log"), "stop") {
		t.Errorf("stopped for nothing:\n%s", f.get("log"))
	}
	// Off needs no fresh check, and what isn't named at all stays on.
	if v, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{Plugins: new([]string{})}); err != nil || !slices.Equal(onItems(v), []string{"mcp:sentry"}) {
		t.Errorf("a plugin off: %+v %v", v, err)
	}
	// Changed in her profile: out, and on again only with a fresh check.
	writeProfile(t, m, "alice", map[string]string{"claude/mcp.json": strings.Replace(c4MCP, "sentry_acme_tok", "sentry_beta_tok", 1)})
	v, _ = m.PaddockBring(alice, "pdA")
	for _, it := range v.Items {
		if it.Name == "sentry" && (it.On || !it.Changed) {
			t.Errorf("a changed server: %+v", it)
		}
	}
	if _, err := m.SetPaddockBring(alice, "pdA", PaddockBringReq{MCP: new([]string{"sentry"})}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("a changed server on again without a fresh check: %v", err)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockBring}})
	b, _ := json.Marshal(got)
	if len(got) != 4 || strings.Contains(string(b), "_tok") || strings.Contains(string(b), "mcp.sentry.io") || !strings.Contains(string(b), "mine@m1") {
		t.Errorf("audit: %s", b)
	}
	if !slices.Contains(audit.SecurityActions, "paddock.") {
		t.Error("paddock.bring isn't among the security actions")
	}
	// Bob doesn't see her paddock.
	if _, err := m.PaddockBring(Actor{ID: "bob"}, "pdA"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob read hers: %v", err)
	}
	if _, err := m.SetPaddockBring(Actor{ID: "bob"}, "pdA", PaddockBringReq{Fresh: true}); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob set hers: %v", err)
	}
}

// When the owner stops allowing members' own (or connectors), what each
// member turned on goes off for good: allowed again, nothing comes back
// until they turn it on again. Their containers there stop.
func TestPaddockBringRevoked(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	withAudit(t, m)
	m.st.PutProject(model.Project{ID: "ptT", Name: "client", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container", Paddock: "pdT"})
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	writeProfile(t, m, "bob", map[string]string{"claude/mcp.json": c4MCP, "codex/config.toml": "[mcp_servers.linear]\ncommand = \"linear-mcp\"\n"})
	on, off := true, false
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{AllowOwn: &on, AllowConnectors: &on, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	// His container there has been made: its profile, and its home with
	// the Codex config copied in.
	for _, d := range []string{m.sb.PaddockEffectiveDir("bob", "pdT"), m.sb.HomeDir("ptT", "bob")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	codexIn := func() string {
		b, _ := os.ReadFile(filepath.Join(m.sb.HomeDir("ptT", "bob"), ".codex", "config.toml"))
		return string(b)
	}
	if _, err := m.SetPaddockBring(bob, "pdT", PaddockBringReq{MCP: new([]string{"linear"}), Connectors: new(true), Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(codexIn(), "linear-mcp") {
		t.Errorf("his Codex config there, turned on: %q", codexIn())
	}
	f.set("ps", `[{"Id":"c1","Names":["x"],"State":"running","Labels":{"collie.project":"ptT","collie.user":"bob"}},`+
		`{"Id":"c2","Names":["y"],"State":"running","Labels":{"collie.project":"pb","collie.user":"alice"}}]`)
	f.set("log", "")
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{AllowOwn: &off}); err != nil {
		t.Fatal(err)
	}
	if log := f.get("log"); !strings.Contains(log, "stop -t 5 "+sandbox.Name("ptT", "bob")) || strings.Contains(log, sandbox.Name("pb", "alice")) {
		t.Errorf("what stopped:\n%s", log)
	}
	if b, _ := m.sb.PaddockBring("bob", "pdT"); len(b.MCP) > 0 || !b.Connectors {
		t.Errorf("bob's after his own were no longer allowed: %+v", b)
	}
	if strings.Contains(codexIn(), "linear-mcp") {
		t.Errorf("his Codex config there, no longer allowed: %q", codexIn())
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockChange}})
	if n := got[0].Detail["membersOff"]; n != 1 && n != float64(1) {
		t.Errorf("audit: %+v", got[0].Detail)
	}
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{AllowOwn: &on, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.PaddockBring(bob, "pdT"); len(onItems(v)) != 0 || !v.Connectors {
		t.Errorf("allowed again: %+v", v)
	}
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{AllowConnectors: &off}); err != nil {
		t.Fatal(err)
	}
	if b, _ := m.sb.PaddockBring("bob", "pdT"); b.Connectors {
		t.Errorf("bob's connectors after they were no longer allowed: %+v", b)
	}
}

// A group's paddock takes of the group's plugins those its owner chooses,
// for its projects; adding one takes a fresh check, and only one the
// group has turned on (or chosen already). A personal one has none.
func TestPaddockGroupPlugins(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	withPins(t, m)
	withAudit(t, m)
	m.st.PutProject(model.Project{ID: "ptT", Name: "client", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container", Paddock: "pdT"})
	m.st.PutProject(model.Project{ID: "hT", Name: "Home", Path: t.TempDir(), OwnerUser: "bob", Home: true, Runtime: "container", Paddock: "pdT", Network: model.NetAllowlist})
	alice := Actor{ID: "alice", Name: "alice"}
	set := sandbox.PluginSet{EnabledPlugins: map[string]bool{"team-linear@gm": true, "design@gm": true, "off@gm": false},
		ExtraKnownMarketplaces: map[string]sandbox.Marketplace{"gm": {Source: sandbox.MarketplaceSource{Source: "github", Repo: "team/market"}}}}
	if err := sandbox.WritePluginSet(m.sb.GroupPluginsPath("team"), set); err != nil {
		t.Fatal(err)
	}
	var seen []PaddockChange
	m.PaddockPolicy = func(a Actor, c PaddockChange) error { seen = append(seen, c); return nil }
	one := []string{"design@gm"}
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &one}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("without a fresh check: %v", err)
	}
	for _, bad := range [][]string{{"off@gm"}, {"nope@gm"}} {
		if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &bad, Fresh: true}); err == nil {
			t.Errorf("chose %v", bad)
		}
	}
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{GroupPlugins: &one, Fresh: true}); !errors.Is(err, errGroupPlugins) {
		t.Errorf("a personal paddock took a group's plugins: %v", err)
	}
	f.set("ps", `[{"Id":"c1","Names":["x"],"State":"running","Labels":{"collie.project":"ptT","collie.user":"bob"}},`+
		`{"Id":"c2","Names":["y"],"State":"running","Labels":{"collie.project":"hT","collie.user":"bob"}}]`)
	f.set("log", "")
	pd, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &one, Fresh: true})
	if err != nil || !slices.Equal(pd.GroupPlugins, one) {
		t.Fatalf("chose: %+v %v", pd, err)
	}
	if len(seen) != 1 || !slices.Equal(seen[0].Changed, []string{"groupPlugins"}) || !slices.Equal(seen[0].Paddock.GroupPlugins, one) {
		t.Errorf("the policy saw %+v", seen)
	}
	if log := f.get("log"); !strings.Contains(log, sandbox.Name("ptT", "bob")) || strings.Contains(log, sandbox.Name("hT", "bob")) {
		t.Errorf("what stopped (its projects', not its Homes'):\n%s", log)
	}
	names := func(p model.Project, uid string) []string {
		levels, _ := m.sb.PluginLevels(p, uid, "")
		for _, l := range levels {
			if l.Name == sandbox.LevelGroup {
				var out []string
				for id := range l.Set.EnabledPlugins {
					out = append(out, id)
				}
				return out
			}
		}
		return nil
	}
	if got := names(mustProject(t, m, "ptT"), "bob"); !slices.Equal(got, []string{"design@paddock-gm"}) {
		t.Errorf("the group's plugins in pdT's project: %v", got)
	}
	if got := names(mustProject(t, m, "hT"), "bob"); got != nil {
		t.Errorf("the group's plugins in bob's Home there: %v", got)
	}
	if got := names(mustProject(t, m, "pt"), "bob"); len(got) != 3 {
		t.Errorf("the group's plugins in the default paddock: %v", got)
	}
	// The group turned it off since: kept, as it was chosen; it doesn't
	// come in while the group has it off.
	set.EnabledPlugins["design@gm"] = false
	if err := sandbox.WritePluginSet(m.sb.GroupPluginsPath("team"), set); err != nil {
		t.Fatal(err)
	}
	both := []string{"design@gm", "team-linear@gm"}
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &both, Fresh: true}); err != nil {
		t.Errorf("keeping one the group turned off: %v", err)
	}
	if got := names(mustProject(t, m, "ptT"), "bob"); !slices.Equal(got, []string{"team-linear@paddock-gm"}) {
		t.Errorf("after the group turned one off: %v", got)
	}
	none := []string{}
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GroupPlugins: &none}); err != nil {
		t.Errorf("none, without a fresh check: %v", err)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockChange}})
	if b, _ := json.Marshal(got[0].Detail); !strings.Contains(string(b), `"groupPlugins":[]`) {
		t.Errorf("audit: %s", b)
	}
}

// A paddock moved to someone else with its owner's projects comes to them
// letting nobody bring their own in: that is theirs to choose.
func TestPaddockTransferDropsBring(t *testing.T) {
	m := leaverFixture(t)
	withPodman(t, m)
	m.st.PutPaddock(model.Paddock{ID: "pdX", Name: "Acme", OwnerUser: "alice", AllowOwn: true, AllowConnectors: true})
	if err := m.sb.SetPaddockBring("alice", "pdX", sandbox.Bring{MCP: map[string]string{"sentry": "h"}, Connectors: true}); err != nil {
		t.Fatal(err)
	}
	res, err := m.TransferUser("alice", TransferReq{To: "user:carol"})
	if err != nil {
		t.Fatal(err)
	}
	pd, _ := m.st.Paddock("pdX")
	if pd.AllowOwn || pd.AllowConnectors || pd.OwnerUser != "carol" || !slices.Equal(res.BringOff, []string{"Acme"}) {
		t.Errorf("moved: %+v %+v", pd, res)
	}
	// Allowed again by carol, nothing of alice's comes back.
	if b, _ := m.sb.PaddockBring("alice", "pdX"); len(b.MCP) > 0 || b.Connectors {
		t.Errorf("alice's after the move: %+v", b)
	}
}

// Codex's apps stay off in a walled Home but for a member who turned
// connectors on there; its web search goes with the internet.
func TestCodexWallArgs(t *testing.T) {
	web, apps := `web_search="disabled"`, "features.apps=false"
	for _, c := range []struct {
		walled, shut, conn bool
		want               []string
	}{
		{true, true, false, []string{web, apps}},
		{true, true, true, []string{web}},
		{true, false, false, []string{apps}},
		{true, false, true, nil},
		{false, false, false, nil},
	} {
		var got []string
		for _, a := range codexWallArgs(c.walled, c.shut, c.conn) {
			if a != "-c" {
				got = append(got, a)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// What the sandbox is told of a paddock's rules is the paddock's own: a
// personal paddock never has a group's plugins.
func TestPaddockRulesBring(t *testing.T) {
	m := paddockFixture(t)
	m.st.PutPaddock(model.Paddock{ID: "pdA", Name: "Acme", OwnerUser: "alice", GroupPlugins: []string{"design@gm"}})
	m.st.PutPaddock(model.Paddock{ID: "pdT", Name: "Team client", OwnerGroup: "team", AllowOwn: true, AllowConnectors: true, GroupPlugins: []string{"design@gm"}})
	if r := m.paddockRules("pdA"); r.AllowOwn || r.Connectors || r.GroupPlugins != nil {
		t.Errorf("pdA: %+v", r)
	}
	if r := m.paddockRules("pdT"); !r.AllowOwn || !r.Connectors || !slices.Equal(r.GroupPlugins, []string{"design@gm"}) {
		t.Errorf("pdT: %+v", r)
	}
}

// Picks left from when it was allowed (as the drop failed) show as
// neither on nor changed while it isn't.
func TestPaddockBringViewNotAllowed(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	writeProfile(t, m, "alice", map[string]string{"claude/mcp.json": c4MCP})
	b := sandbox.Bring{MCP: map[string]string{}}
	for _, it := range m.sb.OwnItems("alice") {
		b.MCP[it.Name] = it.Hash
	}
	b.MCP["linear"] = "old"
	if err := m.sb.SetPaddockBring("alice", "pdA", b); err != nil {
		t.Fatal(err)
	}
	v, err := m.PaddockBring(Actor{ID: "alice"}, "pdA")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range v.Items {
		if it.On || it.Changed {
			t.Errorf("not allowed: %+v", it)
		}
	}
}
