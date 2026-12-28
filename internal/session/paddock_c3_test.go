package session

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
)

// A paddock whose owner takes only GitHub connections that fit gives its
// members' agents, in its Home and in its projects, a connection only
// while it reaches nothing but the paddock's repositories, as last
// checked: none before it was checked, none once GitHub says it reaches
// further, also for a project's own choice. Turning the rule on needs no
// passkey, turning it off one made for it; either applies at once.
func TestPaddockGitHubFitOnly(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	withAudit(t, m)
	wide, acmeTok := "ghp_"+strings.Repeat("w", 36), "github_pat_"+strings.Repeat("a", 40)
	var mu sync.Mutex
	reaches := map[string][]string{wide: {"acme/api", "beta-corp/app"}, acmeTok: {"acme/api"}}
	srv := standInGitHubFunc(t, func(tok string) ([]string, bool) {
		mu.Lock()
		defer mu.Unlock()
		r, ok := reaches[tok]
		return slices.Clone(r), ok
	})
	g := withGitHub(t, m, srv)
	pb := mustProject(t, m, "pb")
	gitRemote(t, pb.Path, "origin", srv.URL+"/acme/api.git")
	m.noteProjectOwners(pb.ID, "alice")
	alice := Actor{ID: "alice", Name: "alice"}
	ctx := t.Context()
	wc, _, err := g.AddToken(ctx, "alice", wide, github.KindToken)
	if err != nil {
		t.Fatal(err)
	}
	ac, _, err := g.AddTokenAs(ctx, "alice", acmeTok, github.KindToken, github.TokenOpts{Label: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"pb", "hA"} {
		if err := os.MkdirAll(m.sb.GitHubDir(pid, "alice"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tokens := func() (string, string) { return tokenIn(t, m, "pb", "alice"), tokenIn(t, m, "hA", "alice") }
	if _, err := m.SetPaddockGitHub(alice, "pdA", wc.ID, nil); err != nil {
		t.Fatal(err)
	}
	if pbT, hT := tokens(); pbT != wide || hT != wide {
		t.Fatalf("without the rule: %q %q", pbT, hT)
	}

	// On: the wide one (⚠) is used no more, at once.
	on, off := true, false
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{GitHubFitOnly: &on}); err != nil {
		t.Fatal(err)
	}
	if pbT, hT := tokens(); pbT != "" || hT != "" {
		t.Errorf("with the rule, the wide connection still reaches in: %q %q", pbT, hT)
	}
	if f, _ := m.PaddockGitHubFit(alice, "pdA", "", false); f.State != FitWarn || !f.Unused {
		t.Errorf("its fit: %+v", f)
	}
	// The one that fits is.
	if _, err := m.SetPaddockGitHub(alice, "pdA", ac.ID, nil); err != nil {
		t.Fatal(err)
	}
	if pbT, hT := tokens(); pbT != acmeTok || hT != acmeTok {
		t.Errorf("the fitting connection: %q %q", pbT, hT)
	}
	// A project's own choice is held to the rule too.
	if _, err := m.ChooseGitHubProject(alice, "pb", wc.ID, true); err != nil {
		t.Fatal(err)
	}
	m.sb.SyncGitHub("alice")
	if pbT, _ := tokens(); pbT != "" {
		t.Errorf("beta's own wide choice: %q", pbT)
	}
	if _, err := m.ChooseGitHubProject(alice, "pb", "", true); err != nil {
		t.Fatal(err)
	}

	// GitHub now says the Acme token reaches further: gone, once checked.
	mu.Lock()
	reaches[acmeTok] = []string{"acme/api", "beta-corp/app"}
	mu.Unlock()
	if _, err := g.CheckReach(ctx, "alice", ac.ID); err != nil {
		t.Fatal(err)
	}
	if pbT, hT := tokens(); pbT != "" || hT != "" {
		t.Errorf("after it reached further: %q %q", pbT, hT)
	}
	// Replaced by a token never checked: not before it is.
	mu.Lock()
	reaches[acmeTok] = []string{"acme/api"}
	mu.Unlock()
	if _, err := g.CheckReach(ctx, "alice", ac.ID); err != nil {
		t.Fatal(err)
	}
	if _, hT := tokens(); hT != acmeTok {
		t.Fatalf("back to fitting: %q", hT)
	}
	newTok := "github_pat_" + strings.Repeat("n", 40)
	mu.Lock()
	reaches[newTok] = []string{"acme/api", "beta-corp/app"}
	mu.Unlock()
	if _, _, err := g.AddTokenAs(ctx, "alice", newTok, github.KindToken, github.TokenOpts{Replace: ac.ID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if _, hT := tokens(); hT != "" {
		t.Errorf("a replaced token, not checked yet: %q", hT)
	}

	// Off: only with a passkey check made for it.
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{GitHubFitOnly: &off}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("off without a fresh check: %v", err)
	}
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{GitHubFitOnly: &off, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if _, hT := tokens(); hT != newTok {
		t.Errorf("after the rule came off: %q", hT)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockChange}})
	if len(got) != 2 || got[0].Detail["githubFitOnly"] != false || got[1].Detail["githubFitOnly"] != true {
		t.Errorf("audit: %+v", got)
	}
	// Only its owner changes it.
	bob := Actor{ID: "bob", Name: "bob"}
	if _, err := m.PatchPaddock(bob, "pdT", PaddockReq{GitHubFitOnly: &on}); !errors.Is(err, ErrForbidden) {
		t.Errorf("a member set the team paddock's rule: %v", err)
	}
	// A paddock Collie doesn't know fits nothing.
	if m.PaddockGitHubFits("alice", "gone", ac.ID, &github.Reach{}) || !m.paddockRules("gone").GitHubFitOnly {
		t.Error("a connection fits a paddock that is gone")
	}
	// Nor one whose owners Collie doesn't know yet, even reaching nothing.
	m.st.UpdatePaddock("pdA", func(x *model.Paddock) { x.GitHubOwners, x.GitHubFitOnly = nil, true })
	if m.PaddockGitHubFits("alice", "pdA", ac.ID, &github.Reach{Owners: map[string]int{}}) {
		t.Error("a connection fits a paddock without owners")
	}
}

// A paddock's owner sees how each member's connection fits it (✓, ⚠, not
// checked, none), never which connection it is or where it reaches; only
// its owner.
func TestPaddockMembersGitHub(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	wide, none := "ghp_"+strings.Repeat("w", 36), "ghp_"+strings.Repeat("n", 36)
	srv := standInGitHub(t, map[string][]string{wide: {"acme/api", "beta-corp/app"}, none: {}})
	g := withGitHub(t, m, srv)
	wc, _, err := g.AddTokenAs(t.Context(), "bob", wide, github.KindToken, github.TokenOpts{Label: "Beta Corp work"})
	if err != nil {
		t.Fatal(err)
	}
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	if _, err := m.SetPaddockGitHub(bob, "pdT", wc.ID, nil); err != nil {
		t.Fatal(err)
	}
	members := func(gid string) []string { return []string{"alice", "bob", "mallory"} }
	if _, err := m.PaddockMembersGitHub(bob, "pdT", members); !errors.Is(err, ErrForbidden) {
		t.Errorf("a member saw the others': %v", err)
	}
	v, err := m.PaddockMembersGitHub(alice, "pdT", members)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if len(v.Members) != 2 || v.Members[0].User != "alice" || v.Members[0].State != FitNone || v.Members[1].State != FitWarn || !v.Members[1].Used {
		t.Errorf("members: %s", b)
	}
	for _, leak := range []string{wc.ID, "Beta Corp", "beta-corp", "ghp_", "acme"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("the owner sees %q: %s", leak, b)
		}
	}
	on := true
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GitHubFitOnly: &on}); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.PaddockMembersGitHub(alice, "pdT", members); v.Members[1].Used {
		t.Errorf("bob's ⚠ connection is used with the rule on: %+v", v.Members[1])
	}
	// A user's own paddock: only them, whatever the server says.
	if v, _ := m.PaddockMembersGitHub(alice, "pdA", members); len(v.Members) != 1 || v.Members[0].User != "alice" {
		t.Errorf("alice's own paddock: %+v", v.Members)
	}
	// Before Collie knows whose the paddock's repositories are, nothing
	// is used with the rule on, and neither the owner nor the member is
	// told otherwise: not even a connection that reaches nothing (✓).
	nc, _, err := g.AddTokenAs(t.Context(), "alice", none, github.KindToken, github.TokenOpts{Label: "Nothing"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPaddockGitHub(alice, "pdT", nc.ID, nil); err != nil {
		t.Fatal(err)
	}
	m.st.UpdatePaddock("pdT", func(x *model.Paddock) { x.GitHubOwners = nil })
	if v, _ := m.PaddockMembersGitHub(alice, "pdT", members); v.Members[0].State != FitOK || v.Members[0].Used {
		t.Errorf("no owners known, alice: %+v", v.Members[0])
	}
	if f, _ := m.PaddockGitHubFit(alice, "pdT", "", false); f.State != FitOK || !f.Unused {
		t.Errorf("no owners known, what alice is told: %+v", f)
	}
}

// A paddock's secrets are set by its owner only, and read back by nobody:
// its members and owner see their names. Giving a value takes a passkey
// check made for it, taking one away doesn't; what project secrets may
// not set, they may not either. The audit log and the build's policy see
// the names.
func TestPaddockSecretsAPI(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	withAudit(t, m)
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	var seen []PaddockChange
	m.PaddockPolicy = func(a Actor, c PaddockChange) error { seen = append(seen, c); return nil }
	set := map[string]string{"ACME_API_KEY": "acme-key-1234567890"}
	if _, err := m.SetPaddockSecrets(alice, "pdT", PaddockSecretsReq{Set: set}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("set without a fresh check: %v", err)
	}
	if _, err := m.SetPaddockSecrets(bob, "pdT", PaddockSecretsReq{Set: set, Fresh: true}); !errors.Is(err, ErrForbidden) {
		t.Errorf("a member set the team paddock's secrets: %v", err)
	}
	if _, err := m.SetPaddockSecrets(bob, "pdA", PaddockSecretsReq{Set: set, Fresh: true}); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob set alice's paddock's secrets: %v", err)
	}
	for _, bad := range []map[string]string{
		{"ANTHROPIC_BASE_URL": "https://gw.example"}, {"HTTPS_PROXY": "http://p"}, {"NODE_OPTIONS": "--require x"},
		{"GROQ_API_KEY": "gsk_owner"}, {"GIT_EXTERNAL_DIFF": "/tmp/x"}, {"PYTHONSTARTUP": "/tmp/x.py"}, {"SHELLOPTS": "xtrace"},
		{"1BAD": "x"}, {"EMPTY": " "}, {"TWO": "a\nB=b"},
	} {
		if _, err := m.SetPaddockSecrets(alice, "pdT", PaddockSecretsReq{Set: bad, Fresh: true}); err == nil {
			t.Errorf("set %v", bad)
		}
	}
	if len(seen) != 0 {
		t.Fatalf("the policy was asked about refused changes: %+v", seen)
	}
	pd, err := m.SetPaddockSecrets(alice, "pdT", PaddockSecretsReq{Set: map[string]string{"ACME_API_KEY": "acme-key-1234567890", "GH_TOKEN": "github_pat_acme1234567890123456"}, Fresh: true})
	if err != nil || !slices.Equal(pd.Secrets, []string{"ACME_API_KEY", "GH_TOKEN"}) {
		t.Fatalf("set: %+v %v", pd, err)
	}
	if len(seen) != 1 || seen[0].Op != "change" || !slices.Equal(seen[0].Changed, []string{"secrets"}) || !slices.Equal(seen[0].Paddock.Secrets, pd.Secrets) {
		t.Errorf("the policy saw %+v", seen)
	}
	// Names only, for everyone; no value anywhere a person reads.
	if _, err := m.SetPaddockSecrets(alice, "pdT", PaddockSecretsReq{Set: map[string]string{"ACME_BASE_URL": "https://acme-value.example"}, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	seen = nil
	for _, a := range []Actor{alice, bob} {
		v, err := m.PaddockSecrets(a, "pdT")
		if err != nil || !slices.Equal(v.Keys, []string{"ACME_API_KEY", "ACME_BASE_URL", "GH_TOKEN"}) || !slices.Equal(v.NotInHome, []string{"ACME_BASE_URL"}) {
			t.Errorf("%s sees %+v %v", a.ID, v, err)
		}
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), "acme-key") {
			t.Errorf("a value in what %s reads: %s", a.ID, b)
		}
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockSecrets}})
	if b, _ := json.Marshal(got); len(got) != 2 || strings.Contains(string(b), "acme-key") || strings.Contains(string(b), "acme-value") || strings.Contains(string(b), "github_pat") || !strings.Contains(string(b), "ACME_API_KEY") {
		t.Errorf("audit: %s", b)
	}
	if b, _ := json.Marshal(m.ClientPaddocks("bob")); strings.Contains(string(b), "acme-key") {
		t.Errorf("a value in the paddocks sent to bob: %s", b)
	}
	// Taking one away needs no fresh check; a new value for one does.
	if _, err := m.SetPaddockSecrets(alice, "pdT", PaddockSecretsReq{Set: map[string]string{"ACME_API_KEY": "other-value-123456"}}); !errors.Is(err, ErrFreshWiden) {
		t.Errorf("a new value without a fresh check: %v", err)
	}
	pd, err = m.SetPaddockSecrets(alice, "pdT", PaddockSecretsReq{Remove: []string{"GH_TOKEN", "ACME_BASE_URL"}})
	if err != nil || !slices.Equal(pd.Secrets, []string{"ACME_API_KEY"}) {
		t.Errorf("removed: %+v %v", pd, err)
	}
	// The policy can refuse.
	m.PaddockPolicy = func(a Actor, c PaddockChange) error {
		if slices.Contains(c.Changed, "secrets") {
			return errors.New("not here")
		}
		return nil
	}
	if _, err := m.SetPaddockSecrets(alice, "pdT", PaddockSecretsReq{Set: map[string]string{"X": "y"}, Fresh: true}); err == nil || err.Error() != "not here" {
		t.Errorf("past the policy: %v", err)
	}
	if v, _ := m.PaddockSecrets(alice, "pdT"); !slices.Equal(v.Keys, []string{"ACME_API_KEY"}) {
		t.Errorf("after the policy refused: %v", v.Keys)
	}
	// They go with the paddock.
	m.removePaddock(model.Paddock{ID: "pdT", OwnerGroup: "team"})
	if _, err := os.Stat(m.sb.PaddockSecretsPath("pdT")); !os.IsNotExist(err) {
		t.Errorf("pdT's secrets after it was deleted: %v", err)
	}
}

// Where only connections that fit are used, a member who makes a project
// there from another owner's repository doesn't make their connections
// that reach it fit: only the paddock's owner adds owners, by noting them
// again (or moving a project in). Fewer owners apply at once.
func TestPaddockFitOnlyOwnersGrowByItsOwner(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	wide := "ghp_" + strings.Repeat("w", 36)
	srv := standInGitHub(t, map[string][]string{wide: {"acme/api", "beta-corp/app"}})
	g := withGitHub(t, m, srv)
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	for _, p := range []struct{ id, repo string }{{"pt", "acme/api"}, {"pt2", "beta-corp/app"}} {
		dir := t.TempDir()
		gitRemote(t, dir, "origin", srv.URL+"/"+p.repo+".git")
		m.st.PutProject(model.Project{ID: p.id, Name: p.id, Path: dir, OwnerGroup: "team", Runtime: "container", Paddock: "pdT"})
		if err := os.MkdirAll(m.sb.GitHubDir(p.id, "bob"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	m.noteProjectOwners("pt", "alice")
	on := true
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GitHubFitOnly: &on}); err != nil {
		t.Fatal(err)
	}
	wc, _, err := g.AddToken(t.Context(), "bob", wide, github.KindToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPaddockGitHub(bob, "pdT", wc.ID, nil); err != nil {
		t.Fatal(err)
	}
	owners := func() []string { pd, _ := m.st.Paddock("pdT"); return pd.GitHubOwners }
	if tok := tokenIn(t, m, "pt", "bob"); tok != "" || !slices.Equal(owners(), []string{"acme"}) {
		t.Fatalf("bob's ⚠ connection: %q, owners %v", tok, owners())
	}
	// Bob's new project from beta-corp: no more owners, no token; nor
	// when alice then makes one of her own (it adds only its owners).
	m.noteProjectOwners("pt2", "bob")
	if tok := tokenIn(t, m, "pt", "bob"); tok != "" || !slices.Equal(owners(), []string{"acme"}) {
		t.Errorf("after bob's project: %q, owners %v", tok, owners())
	}
	dir4 := t.TempDir()
	gitRemote(t, dir4, "origin", srv.URL+"/acme/web.git")
	m.st.PutProject(model.Project{ID: "pt4", Name: "pt4", Path: dir4, OwnerGroup: "team", Runtime: "container", Paddock: "pdT"})
	m.noteProjectOwners("pt4", "alice")
	if tok := tokenIn(t, m, "pt", "bob"); tok != "" || !slices.Equal(owners(), []string{"acme"}) {
		t.Errorf("after alice's own acme project: %q, owners %v", tok, owners())
	}
	// Its owner notes them: now it fits.
	if _, err := m.NotePaddockOwners(alice, "pdT", []string{"acme", "beta-corp"}); err != nil {
		t.Fatal(err)
	}
	if tok := tokenIn(t, m, "pt", "bob"); tok != wide || !slices.Equal(owners(), []string{"acme", "beta-corp"}) {
		t.Errorf("after alice noted them: %q, owners %v", tok, owners())
	}
	// The project goes: the owner goes with it, and the token.
	m.deleteProject("pt2")
	if tok := tokenIn(t, m, "pt", "bob"); tok != "" || !slices.Equal(owners(), []string{"acme"}) {
		t.Errorf("after pt2 was deleted: %q, owners %v", tok, owners())
	}
	// Without the rule, a new project's owners count at once, as before.
	off := false
	if _, err := m.PatchPaddock(alice, "pdT", PaddockReq{GitHubFitOnly: &off, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gitRemote(t, dir, "origin", srv.URL+"/beta-corp/app.git")
	m.st.PutProject(model.Project{ID: "pt3", Name: "pt3", Path: dir, OwnerGroup: "team", Runtime: "container", Paddock: "pdT"})
	m.noteProjectOwners("pt3", "bob")
	if !slices.Equal(owners(), []string{"acme", "beta-corp"}) {
		t.Errorf("without the rule: owners %v", owners())
	}
}
