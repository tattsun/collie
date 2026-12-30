package session

import (
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/gitutil"
)

// Collie's first commit in an empty repository is by whoever the user's
// agents commit as in that project: the connection used there, though it
// may not work now, else their profile.
func TestInitialAuthorPerConnection(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	withAudit(t, m)
	own, acmeTok := "ghp_"+strings.Repeat("w", 36), "github_pat_"+strings.Repeat("a", 40)
	srv := standInGitHub(t, map[string][]string{own: {"alice/dots", "acme/api"}, acmeTok: {"acme/api"}})
	g := withGitHub(t, m, srv)
	alice := Actor{ID: "alice", Name: "alice"}
	if err := m.sb.SeedPersonal("alice", "alice", "Alice Profile"); err != nil {
		t.Fatal(err)
	}
	is := func(when, pid, want string) {
		t.Helper()
		a := m.initialAuthor(alice, mustProject(t, m, pid))
		if got := a.Name + " <" + a.Email + ">"; got != want || a.PreferGit {
			t.Errorf("%s: %s in %s, want %s", when, got, pid, want)
		}
	}
	const prof = "Alice Profile <alice@users.noreply.collie>"
	is("no connection", "pa", prof)
	wc, _, err := g.AddToken(t.Context(), "alice", own, github.KindToken)
	if err != nil {
		t.Fatal(err)
	}
	ac, _, err := g.AddTokenAs(t.Context(), "alice", acmeTok, github.KindToken, github.TokenOpts{Label: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	name, mail, acme := "Alice Example", "alice@example.com", "alice@acme.example"
	if _, err := g.Edit("alice", wc.ID, github.ConnEdit{AuthorEmail: &mail}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Edit("alice", ac.ID, github.ConnEdit{AuthorName: &name, AuthorEmail: &acme}); err != nil {
		t.Fatal(err)
	}
	is("the default", "pa", "Alice Profile <alice@example.com>")
	is("none for the paddock", "pb", prof)
	is("none for the paddock", "hA", prof)
	if _, err := m.SetPaddockGitHub(alice, "pdA", ac.ID, nil); err != nil {
		t.Fatal(err)
	}
	is("the paddock's", "pb", "Alice Example <alice@acme.example>")
	is("the paddock's", "hA", "Alice Example <alice@acme.example>")
	is("the default", "pa", "Alice Profile <alice@example.com>")

	// The paddock takes only connections that fit, which this one doesn't:
	// it gives no token, and stays the author.
	if _, err := m.SetPaddockGitHub(alice, "pdA", wc.ID, nil); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := m.PatchPaddock(alice, "pdA", PaddockReq{GitHubFitOnly: &on}); err != nil {
		t.Fatal(err)
	}
	if _, tok := g.ForProject("alice", "pb"); tok != "" {
		t.Fatal("the connection fits after all")
	}
	is("one that doesn't fit", "pb", "Alice Profile <alice@example.com>")

	// Another member's project gets theirs.
	if a := m.initialAuthor(Actor{ID: "bob", Name: "bob"}, mustProject(t, m, "pt")); a != (gitutil.Author{Name: "bob", Email: "bob@users.noreply.collie"}) {
		t.Errorf("bob: %+v", a)
	}
}
