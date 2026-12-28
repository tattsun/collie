package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
)

// standInGitHub answers the parts of GitHub's API a token connection
// uses: whose a token is, and which repositories it reaches.
func standInGitHub(t *testing.T, tokens map[string][]string) *httptest.Server {
	t.Helper()
	return standInGitHubFunc(t, func(tok string) ([]string, bool) { r, ok := tokens[tok]; return r, ok })
}

// standInGitHubFunc is standInGitHub with what each token reaches from
// reach (which may change as the test goes).
func standInGitHubFunc(t *testing.T, reach func(tok string) ([]string, bool)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		repos, ok := reach(tok)
		if !ok {
			http.Error(w, `{"message":"Bad credentials"}`, 401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "alice", "id": 42})
		case "/user/repos":
			var out []any
			if r.URL.Query().Get("page") == "1" {
				for _, x := range repos {
					o, _, _ := strings.Cut(x, "/")
					out = append(out, map[string]any{"full_name": x, "owner": map[string]any{"login": o}})
				}
			}
			if out == nil {
				out = []any{}
			}
			_ = json.NewEncoder(w).Encode(out)
		default:
			http.Error(w, "", 404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// withGitHub gives m package github's connections, against a stand-in
// GitHub at srv, wired as the server wires them.
func withGitHub(t *testing.T, m *Manager, srv *httptest.Server) *github.Service {
	t.Helper()
	g := github.New(github.Config{DataDir: m.st.Dir(), UserDir: m.sb.UserDir, Changed: m.sb.SyncGitHub, PaddockOf: m.ProjectPaddock,
		PaddockFits: m.PaddockGitHubFits, Web: srv.URL, API: srv.URL, Client: srv.Client()})
	m.SetGitHub(g)
	m.sb.SetGitHub(g)
	m.sb.SetPaddockOf(m.ProjectPaddock)
	m.sb.SetPaddockRules(m.paddockRules)
	return g
}

// tokenIn is the GitHub token the user's containers for the project have
// (after SyncGitHub), "" none.
func tokenIn(t *testing.T, m *Manager, pid, uid string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(m.sb.GitHubDir(pid, uid), "token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func gitRemote(t *testing.T, dir, name, url string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", name, url}} {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil && args[0] == "init" {
			continue
		}
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// A paddock's projects (and the Home there) get the GitHub connection
// chosen for that paddock, none until one is: never the user's default,
// which reaches every customer's repositories. Collie says whether a
// connection reaches only the paddock's repositories.
func TestPaddockGitHub(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	personal, acmeTok := "ghp_"+strings.Repeat("p", 36), "github_pat_"+strings.Repeat("a", 40)
	srv := standInGitHub(t, map[string][]string{
		personal: {"acme/api", "beta-corp/app", "beta-corp/web", "alice/dots"},
		acmeTok:  {"acme/api"},
	})
	g := withGitHub(t, m, srv)
	pb := mustProject(t, m, "pb")
	gitRemote(t, pb.Path, "origin", srv.URL+"/acme/api.git")
	m.noteProjectOwners(pb.ID, "alice")
	if pd, _ := m.st.Paddock("pdA"); !slices.Equal(pd.GitHubOwners, []string{"acme"}) {
		t.Fatalf("Acme's owners: %v", pd.GitHubOwners)
	}
	alice := Actor{ID: "alice"}
	ctx := t.Context()
	pc, _, err := g.AddToken(ctx, "alice", personal, github.KindToken)
	if err != nil {
		t.Fatal(err)
	}
	ac, _, err := g.AddTokenAs(ctx, "alice", acmeTok, github.KindToken, github.TokenOpts{Label: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"pa", "pb", "hA", "ha"} {
		if err := os.MkdirAll(m.sb.GitHubDir(pid, "alice"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	m.sb.SyncGitHub("alice")
	// The default reaches the default paddock's projects and Home only.
	if tokenIn(t, m, "pa", "alice") != personal || tokenIn(t, m, "ha", "alice") != personal {
		t.Errorf("default paddock: pa %q, ha %q", tokenIn(t, m, "pa", "alice"), tokenIn(t, m, "ha", "alice"))
	}
	if tok := tokenIn(t, m, "pb", "alice"); tok != "" {
		t.Errorf("the default connection reached beta, in Acme: %q", tok)
	}
	if tok := tokenIn(t, m, "hA", "alice"); tok != "" {
		t.Errorf("the default connection reached the Acme Home: %q", tok)
	}

	// How each fits: the personal one reaches beta-corp's and alice's too.
	f, err := m.PaddockGitHubFit(alice, "pdA", pc.ID, false)
	if err != nil || f.State != FitWarn || f.Inside != 1 || f.OutsideRepos != 3 || !slices.Equal(f.Outside, []string{"beta-corp", "alice"}) {
		t.Errorf("personal's fit: %+v %v", f, err)
	}
	if f, err := m.PaddockGitHubFit(alice, "pdA", ac.ID, false); err != nil || f.State != FitOK || f.Inside != 1 || !slices.Equal(f.InsideRepos, []string{"acme/api"}) {
		t.Errorf("Acme's fit: %+v %v", f, err)
	}
	if f, err := m.PaddockGitHubFit(alice, "pdA", "", false); err != nil || f.State != FitNone {
		t.Errorf("before a choice: %+v %v", f, err)
	}

	// Choosing one for Acme: beta and the Acme Home get it, nothing else.
	if f, err := m.SetPaddockGitHub(alice, "pdA", ac.ID, nil); err != nil || f.State != FitOK {
		t.Fatalf("SetPaddockGitHub: %+v %v", f, err)
	}
	if tokenIn(t, m, "pb", "alice") != acmeTok || tokenIn(t, m, "hA", "alice") != acmeTok || tokenIn(t, m, "pa", "alice") != personal {
		t.Errorf("after choosing: pb %q hA %q pa %q", tokenIn(t, m, "pb", "alice"), tokenIn(t, m, "hA", "alice"), tokenIn(t, m, "pa", "alice"))
	}
	// The Home's processes find it (and none from the env files).
	argv, _ := m.sb.Exec("hA", "alice", "/", "x", false, nil, []string{"true"})
	line := strings.Join(argv, " ")
	if !strings.Contains(line, "GH_CONFIG_DIR=/opt/collie/github") || !strings.Contains(line, "GH_TOKEN=") {
		t.Errorf("the Acme Home's exec: %s", line)
	}

	// Bob can't choose for alice's paddock, nor alice for one she doesn't see.
	if _, err := m.SetPaddockGitHub(Actor{ID: "bob"}, "pdA", ac.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob chose for Acme: %v", err)
	}
	m.st.PutPaddock(model.Paddock{ID: "pdX", Name: "Other", OwnerUser: "carol"})
	if _, err := m.SetPaddockGitHub(alice, "pdX", ac.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("alice chose for carol's paddock: %v", err)
	}
	if _, err := m.PaddockGitHubFit(alice, "pdA", "token-999", false); !errors.Is(err, github.ErrUnknownConn) {
		t.Errorf("fit of a connection alice hasn't: %v", err)
	}
	// A Home has no choice of its own, which would get round its paddock's.
	if _, err := m.ChooseGitHubProject(alice, "hA", pc.ID, true); !errors.Is(err, errHomeGitHub) {
		t.Errorf("chose for the Acme Home itself: %v", err)
	}
	if tokenIn(t, m, "hA", "alice") != acmeTok {
		t.Errorf("the Acme Home's token: %q", tokenIn(t, m, "hA", "alice"))
	}
	// Without a fresh passkey check (as the server says), a project in a
	// paddock gets no connection of its own; none needs no check.
	if _, err := m.ChooseGitHubProject(alice, "pb", pc.ID, false); !errors.Is(err, ErrFreshPaddock) {
		t.Errorf("beta's own choice without a fresh check: %v", err)
	}
	if tokenIn(t, m, "pb", "alice") != acmeTok {
		t.Errorf("beta's token after a refused choice: %q", tokenIn(t, m, "pb", "alice"))
	}
	if _, err := m.ChooseGitHubProject(alice, "pb", github.None, false); err != nil || tokenIn(t, m, "pb", "alice") != "" {
		t.Errorf("none for beta: %v %q", err, tokenIn(t, m, "pb", "alice"))
	}
	// A project's own choice is used while it stays (with the fit to warn
	// about).
	if f, err := m.ChooseGitHubProject(alice, "pb", pc.ID, true); err != nil || f.State != FitWarn {
		t.Errorf("beta's own choice: %+v %v", f, err)
	}
	if tokenIn(t, m, "pb", "alice") != personal {
		t.Errorf("beta's own choice isn't used: %q", tokenIn(t, m, "pb", "alice"))
	}
	if _, err := m.ChooseGitHubProject(alice, "pb", "", true); err != nil || tokenIn(t, m, "pb", "alice") != acmeTok {
		t.Errorf("back to the paddock's: %v %q", err, tokenIn(t, m, "pb", "alice"))
	}

	// An agent in beta adding a remote doesn't make more connections fit:
	// the owners are noted when the paddock's projects change, or when
	// its owner asks (and sees them).
	gitRemote(t, pb.Path, "planted", srv.URL+"/beta-corp/app.git")
	if f, _ := m.PaddockGitHubFit(alice, "pdA", pc.ID, false); f.State != FitWarn {
		t.Errorf("a planted remote widened the paddock: %+v", f)
	}
	if _, err := m.NotePaddockOwners(Actor{ID: "bob"}, "pdA", []string{"beta-corp"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob noted Acme's owners: %v", err)
	}
	if pd, err := m.NotePaddockOwners(alice, "pdA", []string{"acme", "beta-corp"}); err != nil || !slices.Equal(pd.GitHubOwners, []string{"acme", "beta-corp"}) {
		t.Errorf("noted by its owner: %+v %v", pd.GitHubOwners, err)
	}

	// A walled default Home (a build's) still gets no GitHub at all.
	m.DefaultHomeWall = func() (bool, []string) { return true, nil }
	m.DefaultHomeWallChanged()
	m.sb.SyncGitHub("alice")
	if tok := tokenIn(t, m, "ha", "alice"); tok != "" {
		t.Errorf("the walled default Home got %q", tok)
	}
	if tokenIn(t, m, "hA", "alice") != acmeTok {
		t.Errorf("the Acme Home lost its paddock's connection: %q", tokenIn(t, m, "hA", "alice"))
	}

	// Disconnecting the paddock's connection leaves it none.
	if _, err := g.Disconnect(ctx, "alice", ac.ID); err != nil {
		t.Fatal(err)
	}
	if tokenIn(t, m, "pb", "alice") != "" || tokenIn(t, m, "hA", "alice") != "" {
		t.Errorf("after disconnecting: pb %q hA %q", tokenIn(t, m, "pb", "alice"), tokenIn(t, m, "hA", "alice"))
	}
	// A project Collie doesn't know is in no paddock's default either.
	if got := m.ProjectPaddock("gone"); got == "" {
		t.Error("an unknown project falls to the default connection")
	}
	_ = fmt.Sprint
}

// Ways round the paddock's GitHub connection that a review found: each
// fails without its fix.
func TestPaddockGitHubNoWayRound(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	personal, acmeTok, wide := "ghp_"+strings.Repeat("p", 36), "github_pat_"+strings.Repeat("a", 40), "gho_"+strings.Repeat("w", 36)
	srv := standInGitHub(t, map[string][]string{
		personal: {"alice/dots", "beta-corp/app"},
		acmeTok:  {"acme/api"},
		wide:     {"acme/api", "beta-corp/app"},
	})
	g := withGitHub(t, m, srv)
	m.st.PutPaddock(model.Paddock{ID: "pdB", Name: "Beta", OwnerUser: "alice"})
	alice := Actor{ID: "alice", Name: "alice"}
	ctx := t.Context()
	pc, _, err := g.AddToken(ctx, "alice", personal, github.KindToken)
	if err != nil {
		t.Fatal(err)
	}
	ac, _, err := g.AddTokenAs(ctx, "alice", acmeTok, github.KindToken, github.TokenOpts{Label: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"pa", "pb", "hA"} {
		_ = os.MkdirAll(m.sb.GitHubDir(pid, "alice"), 0o700)
	}

	// A Home's own choice, kept from before Homes were refused one, is
	// not what the paddock's Home gets.
	if err := g.SetProject("alice", "hA", pc.ID); err != nil {
		t.Fatal(err)
	}
	m.sb.SyncGitHub("alice")
	if got := tokenIn(t, m, "hA", "alice"); got != "" {
		t.Errorf("an old choice of the Home's own reached it: %q", got)
	}
	if _, err := m.SetPaddockGitHub(alice, "pdA", ac.ID, nil); err != nil {
		t.Fatal(err)
	}
	if tokenIn(t, m, "hA", "alice") != acmeTok || tokenIn(t, m, "pb", "alice") != acmeTok {
		t.Fatalf("Acme's connection: hA %q pb %q", tokenIn(t, m, "hA", "alice"), tokenIn(t, m, "pb", "alice"))
	}

	// A project moved to another paddock has that one's connection at
	// once (its folder is mounted live): Beta has none, the default
	// paddock the default.
	if _, err := m.MoveToPaddock(alice, "pb", "pdB", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if got := tokenIn(t, m, "pb", "alice"); got != "" {
		t.Errorf("Acme's token went along to Beta: %q", got)
	}
	if _, err := m.MoveToPaddock(alice, "pb", "", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if got := tokenIn(t, m, "pb", "alice"); got != personal {
		t.Errorf("back in the default paddock: %q", got)
	}
	if _, err := m.MoveToPaddock(alice, "pb", "pdA", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if got := tokenIn(t, m, "pb", "alice"); got != acmeTok {
		t.Errorf("back in Acme: %q", got)
	}

	// The global environment's GH_TOKEN reaches no project in a paddock,
	// with or without a connection there; outside, as before, only when
	// there is none.
	_ = os.MkdirAll(m.sb.SharedPath(), 0o700)
	if err := os.WriteFile(m.sb.SharedEnvPath(), []byte("GH_TOKEN=ghp_"+strings.Repeat("g", 36)+"\nGITHUB_ENTERPRISE_TOKEN=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	blanked := func(pid string) (gh, ent bool) {
		argv, _ := m.sb.Exec(pid, "alice", "/", "x", false, nil, []string{"true"})
		return slices.Contains(argv, "GH_TOKEN="), slices.Contains(argv, "GITHUB_ENTERPRISE_TOKEN=")
	}
	if gh, ent := blanked("pb"); !gh || !ent {
		t.Errorf("the global GitHub tokens in Acme's project: GH_TOKEN blanked %v, GITHUB_ENTERPRISE_TOKEN %v", gh, ent)
	}
	if _, err := m.SetPaddockGitHub(alice, "pdA", github.None, nil); err != nil {
		t.Fatal(err)
	}
	if gh, ent := blanked("pb"); !gh || !ent {
		t.Errorf("the global GitHub tokens in Acme's project without a connection: %v %v", gh, ent)
	}
	if gh, _ := blanked("pa"); !gh {
		t.Errorf("outside a paddock, with a connection: GH_TOKEN not blanked")
	}

	// GitHub CLI's sign-in (or an unnamed token) for the same account
	// doesn't renew a connection that a paddock uses: the new token can
	// reach more. It becomes a connection of its own.
	_, _ = m.SetPaddockGitHub(alice, "pdA", pc.ID, nil)
	c2, updated, err := g.AddToken(ctx, "alice", wide, github.KindGH)
	if err != nil {
		t.Fatal(err)
	}
	if updated || c2.ID == pc.ID || tokenIn(t, m, "hA", "alice") != personal || g.PaddockChoice("alice", "pdA") != pc.ID {
		t.Errorf("the paddock's connection was renewed with a wider token: %+v %v, hA %q", c2, updated, tokenIn(t, m, "hA", "alice"))
	}
	if _, _, err := g.AddTokenAs(ctx, "alice", wide, github.KindToken, github.TokenOpts{Replace: pc.ID}); !errors.Is(err, github.ErrFreshCheck) {
		t.Errorf("renewed in place without a fresh check: %v", err)
	}

	// Collie notes owners only from the project it is acting on: a
	// remote planted in another project of the paddock isn't, when a
	// project is made there.
	pb, _ := m.st.Project("pb")
	gitRemote(t, pb.Path, "origin", srv.URL+"/acme/api.git")
	m.noteProjectOwners("pb", "alice")
	gitRemote(t, pb.Path, "planted", srv.URL+"/beta-corp/app.git")
	if _, err := m.CreateProject(alice, CreateProjectReq{Kind: "empty", Name: "other", Paddock: "pdA"}); err != nil {
		t.Fatal(err)
	}
	if pd, _ := m.st.Paddock("pdA"); !slices.Equal(pd.GitHubOwners, []string{"acme"}) {
		t.Errorf("a planted remote was noted when another project was made: %v", pd.GitHubOwners)
	}
	// Nor when a project leaves: the others are as noted.
	if _, err := m.MoveToPaddock(alice, "pb", "pdB", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if pd, _ := m.st.Paddock("pdA"); len(pd.GitHubOwners) != 0 {
		t.Errorf("Acme's owners after its only remote left: %v", pd.GitHubOwners)
	}
	// Moving it back in notes its remotes as they are: the move says so
	// beforehand (and takes its owner's passkey).
	if mv, err := m.PaddockMovePreview(alice, "pb", "pdA"); err != nil || !slices.Equal(mv.GitHubOwners, []string{"acme", "beta-corp"}) {
		t.Errorf("the move's preview: %v %v", mv.GitHubOwners, err)
	}

	// Only part counted, and all of it inside: not ✓.
	if f := fit("c", github.Reach{Owners: map[string]int{"acme": 1000}, More: true}, true, []string{"acme"}); f.State != FitUnknown {
		t.Errorf("a count cut short fits: %+v", f)
	}
	if f := fit("c", github.Reach{Owners: map[string]int{"acme": 3}}, true, []string{"acme"}); f.State != FitOK {
		t.Errorf("all inside: %+v", f)
	}
}

// A project's own GitHub choices don't follow it into another paddock:
// one made for it in the default paddock took no passkey check, and may
// reach every customer's repositories. Everyone's are dropped with the
// move (which says so first); it then uses the connection each chose for
// the paddock it went to, or none.
func TestPaddockMoveDropsProjectGitHub(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	withAudit(t, m)
	personal, acmeTok, bobTok := "ghp_"+strings.Repeat("p", 36), "github_pat_"+strings.Repeat("a", 40), "ghp_"+strings.Repeat("b", 36)
	srv := standInGitHub(t, map[string][]string{
		personal: {"acme/api", "beta-corp/app"},
		acmeTok:  {"acme/api"},
		bobTok:   {"acme/api", "bob/dots"},
	})
	g := withGitHub(t, m, srv)
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	ctx := t.Context()
	pc, _, err := g.AddToken(ctx, "alice", personal, github.KindToken)
	if err != nil {
		t.Fatal(err)
	}
	ac, _, err := g.AddTokenAs(ctx, "alice", acmeTok, github.KindToken, github.TokenOpts{Label: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	bc, _, err := g.AddToken(ctx, "bob", bobTok, github.KindToken)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range [][2]string{{"pa", "alice"}, {"pt", "alice"}, {"pt", "bob"}} {
		_ = os.MkdirAll(m.sb.GitHubDir(d[0], d[1]), 0o700)
	}
	if _, err := m.SetPaddockGitHub(alice, "pdA", ac.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPaddockGitHub(alice, "pdT", ac.ID, nil); err != nil {
		t.Fatal(err)
	}

	// In the default paddock a project's own choice takes no fresh check.
	if _, err := m.ChooseGitHubProject(alice, "pa", pc.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ChooseGitHubProject(alice, "pt", pc.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ChooseGitHubProject(bob, "pt", bc.ID, false); err != nil {
		t.Fatal(err)
	}
	if tokenIn(t, m, "pa", "alice") != personal || tokenIn(t, m, "pt", "bob") != bobTok {
		t.Fatalf("before the moves: pa %q, pt bob %q", tokenIn(t, m, "pa", "alice"), tokenIn(t, m, "pt", "bob"))
	}

	// Alice's project into Acme: Acme's connection, not her broad one.
	if mv, err := m.PaddockMovePreview(alice, "pa", "pdA"); err != nil || mv.GitHubChoices != 1 {
		t.Errorf("the preview of pa's move: %d %v", mv.GitHubChoices, err)
	}
	if mv, err := m.MoveToPaddock(alice, "pa", "pdA", MoveReq{}); err != nil || mv.GitHubChoices != 1 {
		t.Fatalf("pa's move: %d %v", mv.GitHubChoices, err)
	}
	if got := tokenIn(t, m, "pa", "alice"); got != acmeTok {
		t.Errorf("pa in Acme has %q, not Acme's connection", got)
	}
	if got := g.UsedIn("alice", "pa"); got != ac.ID {
		t.Errorf("pa in Acme uses %q", got)
	}

	// The group's project into its paddock: every member's choice goes,
	// not only the mover's. Bob chose none for the paddock: none.
	if mv, err := m.PaddockMovePreview(alice, "pt", "pdT"); err != nil || mv.GitHubChoices != 2 {
		t.Errorf("the preview of pt's move: %d %v", mv.GitHubChoices, err)
	}
	if _, err := m.MoveToPaddock(alice, "pt", "pdT", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if got := tokenIn(t, m, "pt", "bob"); got != "" {
		t.Errorf("bob's own choice went along into the group's paddock: %q", got)
	}
	if got := tokenIn(t, m, "pt", "alice"); got != acmeTok {
		t.Errorf("pt in the group's paddock has alice's %q", got)
	}
	if got := g.UsedIn("bob", "pt"); got != "" {
		t.Errorf("bob's connection for pt: %q", got)
	}

	// Back to the default paddock, a choice made inside (with a fresh
	// check) goes too: each one's default.
	if _, err := m.ChooseGitHubProject(alice, "pa", github.None, false); err != nil {
		t.Fatal(err)
	}
	if mv, err := m.MoveToPaddock(alice, "pa", "", MoveReq{}); err != nil || mv.GitHubChoices != 1 {
		t.Fatalf("pa's move back: %d %v", mv.GitHubChoices, err)
	}
	if got := tokenIn(t, m, "pa", "alice"); got != personal {
		t.Errorf("pa back in the default paddock: %q", got)
	}

	// The move's entry says how many it dropped.
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockMove}})
	var dropped []string
	for _, e := range got {
		dropped = append(dropped, fmt.Sprint(e.Detail["githubChoicesDropped"]))
	}
	slices.Sort(dropped)
	if !slices.Equal(dropped, []string{"1", "1", "2"}) {
		t.Errorf("the moves' entries: %v", dropped)
	}
}
