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

	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
)

// standInGitHub answers the parts of GitHub's API a token connection
// uses: whose a token is, and which repositories it reaches.
func standInGitHub(t *testing.T, tokens map[string][]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		repos, ok := tokens[tok]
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
		Web: srv.URL, API: srv.URL, Client: srv.Client()})
	m.SetGitHub(g)
	m.sb.SetGitHub(g)
	m.sb.SetPaddockOf(m.ProjectPaddock)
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
	m.noteOwners("pdA")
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
	if f, err := m.SetPaddockGitHub(alice, "pdA", ac.ID); err != nil || f.State != FitOK {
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
	if _, err := m.SetPaddockGitHub(Actor{ID: "bob"}, "pdA", ac.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob chose for Acme: %v", err)
	}
	m.st.PutPaddock(model.Paddock{ID: "pdX", Name: "Other", OwnerUser: "carol"})
	if _, err := m.SetPaddockGitHub(alice, "pdX", ac.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("alice chose for carol's paddock: %v", err)
	}
	if _, err := m.PaddockGitHubFit(alice, "pdA", "token-999", false); !errors.Is(err, github.ErrUnknownConn) {
		t.Errorf("fit of a connection alice hasn't: %v", err)
	}
	// A Home has no choice of its own, which would get round its paddock's.
	if _, err := m.ChooseGitHubProject(alice, "hA", pc.ID); !errors.Is(err, errHomeGitHub) {
		t.Errorf("chose for the Acme Home itself: %v", err)
	}
	if tokenIn(t, m, "hA", "alice") != acmeTok {
		t.Errorf("the Acme Home's token: %q", tokenIn(t, m, "hA", "alice"))
	}
	// A project's own choice stays (with the fit to warn about).
	if f, err := m.ChooseGitHubProject(alice, "pb", pc.ID); err != nil || f.State != FitWarn {
		t.Errorf("beta's own choice: %+v %v", f, err)
	}
	if tokenIn(t, m, "pb", "alice") != personal {
		t.Errorf("beta's own choice isn't used: %q", tokenIn(t, m, "pb", "alice"))
	}
	if _, err := m.ChooseGitHubProject(alice, "pb", ""); err != nil || tokenIn(t, m, "pb", "alice") != acmeTok {
		t.Errorf("back to the paddock's: %v %q", err, tokenIn(t, m, "pb", "alice"))
	}

	// An agent in beta adding a remote doesn't make more connections fit:
	// the owners are noted when the paddock's projects change, or when
	// its owner asks (and sees them).
	gitRemote(t, pb.Path, "planted", srv.URL+"/beta-corp/app.git")
	if f, _ := m.PaddockGitHubFit(alice, "pdA", pc.ID, false); f.State != FitWarn {
		t.Errorf("a planted remote widened the paddock: %+v", f)
	}
	if _, err := m.NotePaddockOwners(Actor{ID: "bob"}, "pdA"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob noted Acme's owners: %v", err)
	}
	if pd, err := m.NotePaddockOwners(alice, "pdA"); err != nil || !slices.Equal(pd.GitHubOwners, []string{"acme", "beta-corp"}) {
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
