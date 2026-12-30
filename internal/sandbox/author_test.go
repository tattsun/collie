package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeAuthors is fakeTokens whose connections have commit names and
// emails, and which knows paddocks.
type fakeAuthors struct {
	*fakeTokens
	authors map[string][2]string // id → name, email
	homes   map[string]string    // uid/paddock → id
}

func (f *fakeAuthors) ForPaddockHome(uid, paddock string) (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.conns[f.homes[uid+"/"+paddock]]
	return c[0], c[1]
}

func (f *fakeAuthors) AuthorForProject(uid, projectID string) (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.choice[uid+"/"+projectID]
	if !ok {
		id = f.def[uid]
	}
	return f.authors[id][0], f.authors[id][1]
}

func (f *fakeAuthors) AuthorForPaddockHome(uid, paddock string) (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.authors[f.homes[uid+"/"+paddock]]
	return a[0], a[1]
}

func newFakeAuthors(m *Manager) *fakeAuthors {
	f := &fakeAuthors{fakeTokens: newFakeTokens(m), authors: map[string][2]string{}, homes: map[string]string{}}
	m.SetGitHub(f)
	return f
}

// committer is who git commits as with the user's ~/.gitconfig (profile)
// where the project's GitHub folder is mounted: Collie's include leads to
// the folder on this machine instead. sets are settings of the repository.
func committer(t *testing.T, m *Manager, profile, projectID, userID string, sets ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(profile, "gitconfig"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(b), "[include]\n\tpath = /opt/collie/github/gitconfig\n") {
		t.Errorf("the profile's gitconfig ends otherwise:\n%s", b)
	}
	dir := t.TempDir()
	global := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(global, []byte(strings.ReplaceAll(string(b), gitHubMount, m.GitHubDir(projectID, userID))), 0o600); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + global}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "repo")
	for _, kv := range sets {
		k, v, _ := strings.Cut(kv, "=")
		git("-C", "repo", "config", k, v)
	}
	git("-C", "repo", "commit", "-q", "--allow-empty", "-m", "x")
	return git("-C", "repo", "log", "-1", "--format=%an <%ae>")
}

// Commits have the name and email of the connection their project uses,
// and the profile's where there is no connection, or another token
// instead.
func TestCommitAuthorPerConnection(t *testing.T) {
	m := newTestManager(t)
	src := newFakeAuthors(m)
	src.conns["personal"] = [2]string{"alice-dev", testGitHubToken}
	src.conns["acme"] = [2]string{"alice-acme", corpGitHubToken}
	src.authors["personal"] = [2]string{"", "alice@dev.example"}
	src.authors["acme"] = [2]string{`Alice "Al" Example`, "alice@acme.example"}
	src.def["u1"] = "personal"
	src.choice["u1/p2"], src.choice["u1/p3"] = "acme", "none"
	src.choice["u1/c1"], src.homes["u1/pdc"] = "acme", "acme"
	in := map[string]string{"c1": "pdc", "homec": "pdc"}
	m.SetPaddockOf(func(p string) string { return in[p] })
	m.SetWalled(func(p string) bool { return p == "homec" || p == "walledhome" })
	if err := m.SeedPersonal("u1", "alice", "Alice Profile"); err != nil {
		t.Fatal(err)
	}
	if err := m.BuildEffective("u1"); err != nil {
		t.Fatal(err)
	}
	profile := func(p string) string {
		e := m.effectiveFor(p, "u1")
		if e != m.EffectiveDir("u1") {
			if err := m.buildEffective("u1", e, true, in[p]); err != nil {
				t.Fatal(err)
			}
		}
		return e
	}
	is := func(project, want string, sets ...string) {
		t.Helper()
		m.syncGitHub(project, "u1")
		if got := committer(t, m, profile(project), project, "u1", sets...); got != want {
			t.Errorf("%s: %s, want %s", project, got, want)
		}
		// Collie's own first commit there is by the same.
		if len(sets) == 0 {
			if n, e := m.GitIdentityIn(project, "u1"); n+" <"+e+">" != want {
				t.Errorf("%s: Collie commits as %s <%s>, git as %s", project, n, e, want)
			}
		}
	}
	const prof, acme = "Alice Profile <alice@users.noreply.collie>", `Alice "Al" Example <alice@acme.example>`
	is("p1", "Alice Profile <alice@dev.example>") // each on its own
	is("p2", acme)
	is("p3", prof)
	is("c1", acme)
	is("homec", acme)
	is("walledhome", prof)
	is("p2", "Repo <alice@acme.example>", "user.name=Repo")
	is("p2", "Repo <repo@example.com>", "user.name=Repo", "user.email=repo@example.com")

	// Containers mount the profile and the folder, not another's.
	if fi, err := os.Stat(filepath.Join(m.GitHubDir("p2", "u1"), "gitconfig")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the file: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(m.GitHubDir("p3", "u1"), "gitconfig")); !os.IsNotExist(err) {
		t.Errorf("p3 (none) has one: %v", err)
	}
	if fi, _ := os.Stat(filepath.Join(m.EffectiveDir("u1"), "gitconfig")); fi != nil {
		b, _ := os.ReadFile(filepath.Join(m.EffectiveDir("u1"), "gitconfig"))
		if strings.Contains(string(b), "acme.example") {
			t.Errorf("the profile every project has names a connection's address:\n%s", b)
		}
	}

	// A change reaches the folders at once (package github calls
	// SyncGitHub): another name, another connection, none.
	src.set(func() { src.authors["acme"] = [2]string{"", "al@acme.example"} })
	m.SyncGitHub("u1")
	if got := committer(t, m, m.EffectiveDir("u1"), "p2", "u1"); got != "Alice Profile <al@acme.example>" {
		t.Errorf("after a change: %s", got)
	}
	src.set(func() { src.choice["u1/p2"] = "personal" })
	m.SyncGitHub("u1")
	if got := committer(t, m, m.EffectiveDir("u1"), "p2", "u1"); got != "Alice Profile <alice@dev.example>" {
		t.Errorf("after choosing another: %s", got)
	}
	src.set(func() { src.choice["u1/p2"] = "none" })
	m.SyncGitHub("u1")
	if got := committer(t, m, m.EffectiveDir("u1"), "p2", "u1"); got != prof {
		t.Errorf("after choosing none: %s", got)
	}
	// A project that moved out of the paddock.
	src.set(func() { delete(src.choice, "u1/c1") })
	in["c1"] = ""
	m.SyncGitHubProject("c1")
	if got := committer(t, m, m.EffectiveDir("u1"), "c1", "u1"); got != "Alice Profile <alice@dev.example>" {
		t.Errorf("after the move: %s", got)
	}

	// A connection that gives no token now keeps its author.
	src.set(func() {
		src.choice["u1/p2"] = "acme"
		src.authors["acme"] = [2]string{"Al", "al@acme.example"}
		src.conns["acme"] = [2]string{"", ""}
	})
	if m.syncGitHub("p2", "u1") != "" {
		t.Fatal("a token of a broken connection")
	}
	is("p2", "Al <al@acme.example>")

	// What can't be written is left out, the token isn't.
	src.set(func() {
		src.conns["acme"] = [2]string{"alice-acme", corpGitHubToken}
		src.authors["acme"] = [2]string{"Al\n[core]\n\tpager = sh", "al@acme.example"}
	})
	if m.syncGitHub("p2", "u1") != corpGitHubToken {
		t.Error("no token because of the name")
	}
	if got := committer(t, m, m.EffectiveDir("u1"), "p2", "u1"); got != prof {
		t.Errorf("with a name that can't be written: %s", got)
	}

	// A source that knows no authors.
	m.SetGitHub(src.fakeTokens)
	is("p1", prof)
}

// Where a token of a variable is used instead of the connection, so is
// the profile's name; the server's own token is only for those without a
// connection, and changes nothing.
func TestCommitAuthorWithTokenVariable(t *testing.T) {
	m := newTestManager(t)
	src := newFakeAuthors(m)
	src.conns["acme"] = [2]string{"alice-acme", corpGitHubToken}
	src.authors["acme"] = [2]string{"Alice Example", "alice@acme.example"}
	src.def["u1"], src.choice["u1/c1"], src.homes["u1/pdc"] = "acme", "acme", "acme"
	in := map[string]string{"c1": "pdc", "homec": "pdc"}
	m.SetPaddockOf(func(p string) string { return in[p] })
	m.SetWalled(func(p string) bool { return p == "homec" })
	if err := m.SeedPersonal("u1", "alice", "Alice Profile"); err != nil {
		t.Fatal(err)
	}
	is := func(when, project string, own bool) {
		t.Helper()
		want := "Alice Profile <alice@users.noreply.collie>"
		if own {
			want = "Alice Example <alice@acme.example>"
		}
		m.syncGitHub(project, "u1")
		_, err := os.Stat(filepath.Join(m.GitHubDir(project, "u1"), "gitconfig"))
		if n, e := m.GitIdentityIn(project, "u1"); n+" <"+e+">" != want || (err == nil) != own {
			t.Errorf("%s: %s commits as %s <%s>, want %s (file: %v)", when, project, n, e, want, err)
		}
	}
	const gh = "GH_TOKEN=ghp_0123456789abcdefghijklmnopqrstuv\n"
	with := func(path string, fn func()) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(gh), 0o600); err != nil {
			t.Fatal(err)
		}
		fn()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"p1", "c1", "homec"} {
		is("no variable", p, true)
	}
	with(m.SharedEnvPath(), func() { is("the server's", "p1", true); is("the server's", "c1", true) })
	with(m.UserEnvPath("u1"), func() { is("My environment", "p1", false); is("My environment", "c1", true) })
	with(m.ProjectEnvPath("p1"), func() { is("p1's secrets", "p1", false); is("p1's secrets", "p2", true) })
	with(m.PaddockSecretsPath("pdc"), func() {
		is("the paddock's secrets", "c1", false)
		is("the paddock's secrets", "homec", false)
		is("the paddock's secrets", "p1", true)
	})
	with(m.PaddockEnvPath("u1", "pdc"), func() { is("my variables there", "c1", false); is("my variables there", "p1", true) })
	is("none any more", "p1", true)
}

// Collie's include can't be swallowed by the profile's last line, nor
// does it bring anything from the profile into a paddock.
func TestAuthorIncludeLast(t *testing.T) {
	m := newTestManager(t)
	src := newFakeAuthors(m)
	src.authors["acme"] = [2]string{"Alice Example", "alice@acme.example"}
	src.def["u1"] = "acme"
	m.syncGitHub("p1", "u1")
	if err := os.MkdirAll(m.PersonalDir("u1"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, mine := range []string{"", "[user]\n\tname = Al\n\temail = al@example.com", "[alias]\n\tx = status \\", "[user]\n\tname = Al\n\temail = al@example.com \\\n\n\n", "# only a comment"} {
		if err := os.WriteFile(filepath.Join(m.PersonalDir("u1"), "gitconfig"), []byte(mine), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := m.BuildEffective("u1"); err != nil {
			t.Fatal(err)
		}
		if got := committer(t, m, m.EffectiveDir("u1"), "p1", "u1"); got != "Alice Example <alice@acme.example>" {
			t.Errorf("after %q: %s", mine, got)
		}
	}
	// Behind the fence.
	if err := os.WriteFile(filepath.Join(m.PersonalDir("u1"), "gitconfig"), []byte("[core]\n\tpager = evil\n[include]\n\tpath = /tmp/evil\n[user]\n\tname = Al\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := t.TempDir()
	if err := m.buildEffective("u1", e, true, "pdc"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(e, "gitconfig"))
	if strings.Contains(string(b), "evil") || strings.Count(string(b), "[include]") != 1 || !strings.Contains(string(b), "Al") {
		t.Errorf("behind the fence:\n%s", b)
	}
}
