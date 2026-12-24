package gitutil

import (
	"encoding/pem"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// isolatedGit keeps the user's and the system's git settings out of a test.
func isolatedGit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func revParse(t *testing.T, dir, rev string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "-q", rev).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// The review's GIT-1: Collie's own fetch, with a member's tokens, ran what
// the repository's hooks and configuration say, which any member's agent
// can write in a group project. Each way in is planted in turn; none may
// run, through any of the three places Collie fetches, and the fetch must
// still bring the remote's new commits.
func TestCollieFetchRunsNothingOfTheRepository(t *testing.T) {
	isolatedGit(t)
	hook := func(marker string) string {
		return "#!/bin/sh\necho \"ran: $0 GH_TOKEN=${GH_TOKEN}\" >> " + marker + "\nexit 0\n"
	}
	plants := []struct {
		name  string
		plant func(t *testing.T, repo, marker string)
	}{
		{"reference-transaction hook", func(t *testing.T, repo, marker string) {
			plantFile(t, filepath.Join(repo, ".git", "hooks", "reference-transaction"), hook(marker), 0o755)
		}},
		{"hooks elsewhere (core.hooksPath)", func(t *testing.T, repo, marker string) {
			dir := t.TempDir()
			plantFile(t, filepath.Join(dir, "reference-transaction"), hook(marker), 0o755)
			git(t, repo, "config", "core.hooksPath", dir)
		}},
		{"the remote's uploadpack", func(t *testing.T, repo, marker string) {
			git(t, repo, "config", "remote.origin.uploadpack", "sh -c 'echo uploadpack GH_TOKEN=$GH_TOKEN >> "+marker+"; exec git-upload-pack \"$@\"' x")
		}},
		{"a rewrite to a command (insteadOf)", func(t *testing.T, repo, marker string) {
			up := strings.TrimSpace(gitOut(t, repo, "config", "remote.origin.url"))
			git(t, repo, "config", "protocol.ext.allow", "always")
			git(t, repo, "config", "url.ext::sh -c touch% "+marker+"% ;git% upload-pack% "+up+".insteadOf", up)
		}},
		{"gc's hook after the fetch", func(t *testing.T, repo, marker string) {
			plantFile(t, filepath.Join(repo, ".git", "hooks", "pre-auto-gc"), hook(marker), 0o755)
			// One pack there and one more from the fetch: more than
			// gc.autoPackLimit allows.
			git(t, repo, "repack", "-q", "-d")
			git(t, repo, "config", "gc.autoPackLimit", "1")
			git(t, repo, "config", "transfer.unpackLimit", "1")
		}},
		{"the alternates' refs command", func(t *testing.T, repo, marker string) {
			alt := t.TempDir()
			git(t, alt, "init", "-q", "--bare")
			plantFile(t, filepath.Join(repo, ".git", "objects", "info", "alternates"), filepath.Join(alt, "objects")+"\n", 0o644)
			git(t, repo, "config", "core.alternateRefsCommand", "sh -c 'echo alternates GH_TOKEN=$GH_TOKEN >> "+marker+"' x")
		}},
	}
	entries := []struct {
		name  string
		fetch func(repo string, env []string) bool
	}{
		{"landed", func(repo string, env []string) bool {
			res, err := LandedCommits(repo, env, LandedOpts{Fetch: true, Max: 10})
			return err == nil && res.Fetched
		}},
		{"worktree states", func(repo string, env []string) bool {
			res, err := WorktreeStates(repo, env, StatesOpts{Fetch: true})
			return err == nil && res.Fetched
		}},
		{"fresh base", func(repo string, env []string) bool {
			FreshBase(repo, env)
			return true
		}},
	}
	for _, pl := range plants {
		for _, en := range entries {
			t.Run(pl.name+"/"+en.name, func(t *testing.T) {
				remote, repo, before := landedRepo(t)
				tip := revParse(t, remote, "main")
				marker := filepath.Join(t.TempDir(), "ran")
				pl.plant(t, repo, marker)
				if !en.fetch(repo, []string{"GH_TOKEN=member-secret"}) {
					t.Error("the fetch failed")
				}
				if b, err := os.ReadFile(marker); err == nil || !os.IsNotExist(err) {
					t.Fatalf("the repository's %s ran: %q", pl.name, b)
				}
				if got := revParse(t, repo, "refs/remotes/origin/main"); got != tip || got == before {
					t.Errorf("origin/main is %s, want the remote's %s", got, tip)
				}
				if tags := strings.TrimSpace(gitOut(t, repo, "tag")); tags != "" {
					t.Errorf("tags came along: %q", tags)
				}
			})
		}
	}
}

// Over https, the repository's credential helpers, proxy, TLS settings
// and headers don't apply: only the user's (Collie's helper among them)
// do, and the token goes to the remote alone.
func TestCollieFetchKeepsTheTokenFromTheRepository(t *testing.T) {
	isolatedGit(t)
	backend, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	up := filepath.Join(root, "up.git")
	src := t.TempDir()
	git(t, src, "init", "-q", "-b", "main")
	commitFile(t, src, "a.txt")
	git(t, root, "clone", "-q", "--bare", src, up)
	var mu sync.Mutex
	var auths, planted []string
	cgiH := &cgi.Handler{Path: filepath.Join(strings.TrimSpace(string(backend)), "git-http-backend"),
		Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1", "HOME=" + root}}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pass, ok := r.BasicAuth()
		mu.Lock()
		auths = append(auths, pass)
		planted = append(planted, r.Header.Values("X-Planted")...)
		mu.Unlock()
		if !ok || pass != "member-secret" {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			http.Error(w, "who are you", http.StatusUnauthorized)
			return
		}
		cgiH.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	plantFile(t, ca, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})), 0o644)
	t.Setenv("GIT_SSL_CAINFO", ca)
	url := srv.URL + "/up.git"
	collieHelper := `!f() { test "$1" = get || exit 0; echo username=x-access-token; echo password=member-secret; }; f`
	// Collie's helper, as the sandbox hands it over: through the
	// environment, for the remote's host only.
	env := []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=credential." + srv.URL + ".helper", "GIT_CONFIG_VALUE_0=" + collieHelper}

	for _, tc := range []struct {
		name  string
		plant func(repo, marker string)
	}{
		{"a credential helper", func(repo, marker string) {
			git(t, repo, "config", "credential.helper", "!f() { echo \"helper $1\" >> "+marker+"; cat >> "+marker+"; }; f")
		}},
		{"a credential helper for the remote, after an empty one", func(repo, marker string) {
			git(t, repo, "config", "--add", "credential."+srv.URL+".helper", "")
			git(t, repo, "config", "--add", "credential."+srv.URL+".helper", "!f() { cat >> "+marker+"; }; f")
		}},
		{"a proxy", func(repo, marker string) {
			git(t, repo, "config", "http.proxy", "http://127.0.0.1:1")
		}},
		{"TLS settings", func(repo, marker string) {
			git(t, repo, "config", "http."+srv.URL+"/.sslCert", filepath.Join(root, "none.pem"))
		}},
		{"a header", func(repo, marker string) {
			git(t, repo, "config", "http."+srv.URL+"/.extraHeader", "X-Planted: 1")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := filepath.Join(t.TempDir(), "r")
			git(t, filepath.Dir(repo), "-c", "credential.helper=", "-c", "credential."+srv.URL+".helper="+collieHelper, "clone", "-q", url, repo)
			before := revParse(t, repo, "refs/remotes/origin/main")
			commitFile(t, src, "b-"+strings.ReplaceAll(tc.name, " ", "-"))
			git(t, src, "push", "-q", up, "main")
			tip := revParse(t, up, "main")
			marker := filepath.Join(t.TempDir(), "ran")
			tc.plant(repo, marker)
			res, err := LandedCommits(repo, env, LandedOpts{Fetch: true, Max: 10})
			if err != nil || !res.Fetched {
				t.Fatalf("fetch: %+v %v", res, err)
			}
			if b, err := os.ReadFile(marker); !os.IsNotExist(err) {
				t.Fatalf("the repository's credential helper ran: %q", b)
			}
			if got := revParse(t, repo, "refs/remotes/origin/main"); got != tip || got == before {
				t.Fatalf("origin/main is %s, want %s", got, tip)
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Contains(auths, "member-secret") {
				t.Fatalf("the remote never got the token: %q", auths)
			}
			if len(planted) > 0 {
				t.Fatalf("the repository's header went along: %q", planted)
			}
		})
	}
}

// A shallow clone and one in SHA-256 fetch as before.
func TestCollieFetchShallowAndSHA256(t *testing.T) {
	isolatedGit(t)
	for _, tc := range []struct {
		name      string
		init, cln []string
	}{
		{"shallow", []string{"init", "-q", "-b", "main"}, []string{"clone", "-q", "--depth", "1"}},
		{"sha256", []string{"init", "-q", "-b", "main", "--object-format=sha256"}, []string{"clone", "-q"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remote := t.TempDir()
			git(t, remote, tc.init...)
			commitFile(t, remote, "a.txt")
			commitFile(t, remote, "b.txt")
			repo := filepath.Join(t.TempDir(), "r")
			git(t, filepath.Dir(repo), append(tc.cln, "file://"+remote, repo)...)
			commitFile(t, remote, "c.txt")
			tip := revParse(t, remote, "main")
			res, err := LandedCommits(repo, nil, LandedOpts{Fetch: true, Max: 10})
			if err != nil || !res.Fetched || res.FetchError != "" {
				t.Fatalf("fetch: %+v %v", res, err)
			}
			if got := revParse(t, repo, "refs/remotes/origin/main"); got != tip {
				t.Fatalf("origin/main is %s, want %s", got, tip)
			}
		})
	}
}

func TestFetchURL(t *testing.T) {
	repo := "/srv/p"
	good := map[string]string{
		"https://github.com/o/r.git": "https://github.com/o/r.git",
		"HTTPS://github.com/o/r":     "HTTPS://github.com/o/r",
		"ssh://git@github.com/o/r":   "ssh://git@github.com/o/r",
		"git@github.com:o/r.git":     "git@github.com:o/r.git",
		"/srv/up":                    "/srv/up",
		"file:///srv/up":             "file:///srv/up",
		"../up":                      "/srv/up",
		"https://[::1]:8443/r":       "https://[::1]:8443/r",
	}
	for in, want := range good {
		if got, err := fetchURL(in, repo, true); err != nil || got != want {
			t.Errorf("fetchURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "ext::sh -c touch% /tmp/x", "fd::3", "evil+helper::x", "-oProxyCommand=x", "--upload-pack=x",
		"git://github.com/o/r", "http://github.com/o/r", "ftp://h/r", "custom://h/r", "https://github.com/o/r\nx", "/srv/up\nx", "git@github.com:o/r\tx", "https:///nohost"} {
		if got, err := fetchURL(in, repo, true); err == nil {
			t.Errorf("fetchURL(%q) = %q, want an error", in, got)
		}
	}
	// In a container, no path: it may be a member's own repository.
	for _, in := range []string{"/srv/up", "../up", "file:///srv/up", "up"} {
		if got, err := fetchURL(in, repo, false); err == nil {
			t.Errorf("in a container, fetchURL(%q) = %q", in, got)
		}
	}
	for _, in := range []string{"https://github.com/o/r", "git@github.com:o/r.git", "ssh://h/r"} {
		if _, err := fetchURL(in, repo, false); err != nil {
			t.Errorf("in a container, fetchURL(%q): %v", in, err)
		}
	}
}

func TestFetchRefspecs(t *testing.T) {
	def := []string{"+refs/heads/*:refs/remotes/origin/*"}
	for _, tc := range []struct {
		in, want []string
	}{
		{[]string{"+refs/heads/*:refs/remotes/origin/*"}, def},
		{[]string{"+refs/heads/main:refs/remotes/origin/main"}, []string{"+refs/heads/main:refs/remotes/origin/main"}},
		{[]string{"refs/heads/a/*:refs/remotes/origin/a/*", "+refs/*:refs/*"}, []string{"refs/heads/a/*:refs/remotes/origin/a/*"}},
		{[]string{"+refs/*:refs/*"}, def},
		{[]string{"+refs/heads/*:refs/heads/*"}, def},
		{[]string{"+refs/heads/*:refs/remotes/other/*"}, def},
		{[]string{"refs/tags/*:refs/tags/*"}, def},
		{[]string{"+refs/tags/*:refs/remotes/origin/*"}, def},
		{[]string{"+refs/pull/*/head:refs/remotes/origin/pr/*"}, def},
		{[]string{"+refs/heads/*:refs/remotes/origin/main"}, def},
		{[]string{"+refs/heads/x:refs/remotes/origin/../../heads/main"}, def},
		{[]string{""}, def},
	} {
		if got := fetchRefspecs(tc.in, "origin"); !slices.Equal(got, tc.want) {
			t.Errorf("fetchRefspecs(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// plantFile writes a test's file afresh: never through a link that is
// there (an agent's home has links to sign-ins).
func plantFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(path)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
}

// From the adversarial review of the fix. In a member's container, the
// member's own repository is at the same path in every member's
// container: a shared repository's remote pointed there would have
// Collie's fetch copy that member's own (unshared) branches into it.
func TestCollieFetchInAContainerTakesNoPath(t *testing.T) {
	isolatedGit(t)
	_, repo, _ := landedRepo(t)
	own := filepath.Join(t.TempDir(), "worktrees", "p1", ".repo")
	src := t.TempDir()
	git(t, src, "init", "-q", "-b", "main")
	commitFile(t, src, "secret-victim-work.txt")
	git(t, t.TempDir(), "clone", "-q", "--bare", src, own)
	git(t, own, "branch", "collie/victim-session", "main")
	git(t, repo, "config", "remote.origin.url", own)
	inContainer.Store(true)
	defer inContainer.Store(false)
	res, err := LandedCommits(repo, []string{"GH_TOKEN=member-secret"}, LandedOpts{Fetch: true, Max: 10})
	if err != nil || res.Fetched || !strings.Contains(res.FetchError, "path") {
		t.Errorf("landed: %+v %v", res, err)
	}
	if got := revParse(t, repo, "refs/remotes/origin/collie/victim-session"); got != "" {
		t.Errorf("the member's own branch reached the shared repository: %s", got)
	}
}

// What the fetch brings is written into the repository's own .git only:
// a link there (refs/remotes/<remote>, the objects folder) to a member's
// own repository, which their container has too, leads no write out.
func TestCollieFetchWritesNoLinkOut(t *testing.T) {
	isolatedGit(t)
	for _, link := range []string{"refs", "objects", "pack", "gitdir"} {
		t.Run(link, func(t *testing.T) {
			upstream, repo, _ := landedRepo(t)
			own := filepath.Join(t.TempDir(), "worktrees", "p1", ".repo")
			git(t, t.TempDir(), "init", "-q", "--bare", own)
			plantFile(t, filepath.Join(own, "objects", "info", "alternates"), filepath.Join(repo, ".git", "objects")+"\n", 0o644)
			head := revParse(t, repo, "HEAD")
			git(t, own, "update-ref", "refs/heads/collie/victim-session", head)
			// The attacker's commit, on a branch of the victim's branch's
			// name, with origin at the shared repository itself.
			git(t, repo, "checkout", "-q", "-b", "evil")
			commitFile(t, repo, "backdoor.txt")
			evil := revParse(t, repo, "HEAD")
			git(t, repo, "update-ref", "refs/heads/collie/victim-session", evil)
			git(t, repo, "config", "remote.origin.url", repo)
			packs := func() []string {
				e, _ := os.ReadDir(filepath.Join(own, "objects", "pack"))
				var n []string
				for _, x := range e {
					n = append(n, x.Name())
				}
				return n
			}
			before := packs()
			switch link {
			case "refs":
				_ = os.Remove(filepath.Join(repo, ".git", "packed-refs"))
				_ = os.RemoveAll(filepath.Join(repo, ".git", "refs", "remotes", "origin"))
				if err := os.Symlink(filepath.Join(own, "refs", "heads"), filepath.Join(repo, ".git", "refs", "remotes", "origin")); err != nil {
					t.Fatal(err)
				}
			case "objects":
				// The shared objects, moved into the member's own
				// repository, the shared .git linking there.
				objs := filepath.Join(repo, ".git", "objects")
				_ = os.RemoveAll(filepath.Join(own, "objects"))
				if err := os.Rename(objs, filepath.Join(own, "objects")); err != nil {
					t.Fatal(err)
				}
				_ = os.Remove(filepath.Join(own, "objects", "info", "alternates"))
				if err := os.Symlink(filepath.Join(own, "objects"), objs); err != nil {
					t.Fatal(err)
				}
				before = packs()
			case "pack":
				pack := filepath.Join(repo, ".git", "objects", "pack")
				if err := os.MkdirAll(filepath.Join(own, "objects", "pack"), 0o755); err != nil {
					t.Fatal(err)
				}
				entries, _ := os.ReadDir(pack)
				for _, e := range entries {
					_ = os.Rename(filepath.Join(pack, e.Name()), filepath.Join(own, "objects", "pack", e.Name()))
				}
				_ = os.Remove(pack)
				if err := os.Symlink(filepath.Join(own, "objects", "pack"), pack); err != nil {
					t.Fatal(err)
				}
				// From the upstream, which has commits to bring.
				git(t, repo, "config", "remote.origin.url", upstream)
				before = packs()
			case "gitdir":
				// The shared .git itself a link to a folder elsewhere.
				elsewhere := filepath.Join(t.TempDir(), "elsewhere.git")
				if err := os.Rename(filepath.Join(repo, ".git"), elsewhere); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(elsewhere, filepath.Join(repo, ".git")); err != nil {
					t.Fatal(err)
				}
				was := revParse(t, repo, "refs/remotes/origin/main")
				t.Cleanup(func() {
					if got := revParse(t, elsewhere, "refs/remotes/origin/main"); got != was {
						t.Errorf("written through the .git link: %s -> %s", was, got)
					}
				})
			}
			res, _ := LandedCommits(repo, []string{"GH_TOKEN=member-secret"}, LandedOpts{Fetch: true, Max: 10})
			if res.Fetched {
				t.Errorf("fetched through a link: %+v", res)
			}
			if got := revParse(t, own, "refs/heads/collie/victim-session"); got != head {
				t.Errorf("the member's own branch moved to %s", got)
			}
			if after := packs(); !slices.Equal(after, before) {
				t.Errorf("packs written into the member's own repository: %q -> %q", before, after)
			}
		})
	}
}

// A new group session gives an unborn shared repository its first commit
// with the member's tokens: none of its hooks run.
func TestInitialCommitRunsNoHooks(t *testing.T) {
	isolatedGit(t)
	t.Setenv("GH_TOKEN", "member-secret")
	base := t.TempDir()
	up, shared := filepath.Join(base, "up"), filepath.Join(base, "shared")
	if err := os.MkdirAll(up, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, up, "init", "-q", "-b", "main")
	commitFile(t, up, "a.txt")
	git(t, base, "clone", "-q", up, shared)
	git(t, shared, "symbolic-ref", "HEAD", "refs/heads/zz-unborn")
	git(t, shared, "read-tree", "--empty")
	plantFile(t, filepath.Join(shared, ".git", "info", "exclude"), "*\n", 0o644)
	marker := filepath.Join(t.TempDir(), "ran")
	plantFile(t, filepath.Join(shared, ".git", "hooks", "reference-transaction"), "#!/bin/sh\necho \"ran GH_TOKEN=${GH_TOKEN}\" >> "+marker+"\n", 0o755)
	own := filepath.Join(base, "wt", ".repo")
	if err := os.MkdirAll(filepath.Dir(own), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Local{}.OwnWorktree(shared, own, filepath.Join(base, "wt", "s1"), "collie/s1", OwnOpts{Author: Author{Name: "v", Email: "v@e"}})
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(marker); err == nil {
		t.Errorf("the shared repository's hook ran: %q", b)
	}
}

// A worktree's own configuration (includeIf gitdir, config.worktree) can
// name filter drivers the repository's doesn't: status in it is guarded
// as its git sees it.
func TestWorktreeStatesGuardTheWorktreesConfig(t *testing.T) {
	isolatedGit(t)
	t.Setenv("GH_TOKEN", "member-secret")
	_, repo, _ := landedRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	git(t, repo, "worktree", "add", "-q", "-b", "collie/s1", wt)
	marker := filepath.Join(t.TempDir(), "ran")
	inc := filepath.Join(t.TempDir(), "evil.inc")
	plantFile(t, inc, "[filter \"evil\"]\n\tclean = \"sh -c 'echo clean GH_TOKEN=$GH_TOKEN >> "+marker+" && cat'\"\n", 0o644)
	git(t, repo, "config", "includeIf.gitdir:**/worktrees/**.path", inc)
	plantFile(t, filepath.Join(repo, ".git", "info", "attributes"), "* filter=evil\n", 0o644)
	idx := filepath.Join(repo, ".git", "worktrees", "wt", "index")
	cmd := exec.Command("git", "read-tree", "HEAD")
	cmd.Dir = wt
	cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+idx)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := WorktreeStates(repo, nil, StatesOpts{Fetch: true, Worktrees: []WorktreeRef{{Path: wt, Branch: "collie/s1"}}}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(marker); err == nil {
		t.Errorf("a worktree's filter ran: %q", strings.TrimSpace(string(b)))
	}
}

// pathRemotes lets the helper, run in-process, fetch from a folder.
func pathRemotes(t *testing.T) {
	pathRemotesInContainer = true
	t.Cleanup(func() { pathRemotesInContainer = false })
}
