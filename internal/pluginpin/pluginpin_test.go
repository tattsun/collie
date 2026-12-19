package pluginpin

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo is a git repository of the test, with files committed to it.
type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T, name string) *repo {
	t.Helper()
	r := &repo{t: t, dir: filepath.Join(t.TempDir(), name)}
	r.git("init", "-q", "-b", "main", r.dir)
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes the files (name → content; "" removes it) and commits.
func (r *repo) commit(files map[string]string) string {
	r.t.Helper()
	for name, body := range files {
		p := filepath.Join(r.dir, name)
		if body == "" {
			os.Remove(p)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	r.git("-C", r.dir, "add", "-A")
	r.git("-C", r.dir, "commit", "-q", "-m", "c", "--allow-empty")
	return r.git("-C", r.dir, "rev-parse", "HEAD")
}

func (r *repo) url() string { return "file://" + r.dir }

func (r *repo) tree(at string) string { return r.git("-C", r.dir, "rev-parse", at) }

func market(plugins ...string) string {
	return `{"name":"mk","owner":{"name":"t"},"plugins":[` + strings.Join(plugins, ",") + `]}`
}

func resolve(t *testing.T, req Request) map[string]Result {
	t.Helper()
	res := Resolve(context.Background(), req, Env{Dir: t.TempDir(), File: true, Tries: 1})
	if len(res.Plugins) != len(req.Plugins) {
		t.Fatalf("got %d results for %d plugins", len(res.Plugins), len(req.Plugins))
	}
	out := map[string]Result{}
	for _, r := range res.Plugins {
		out[r.Name] = r
	}
	return out
}

func wants(mk string, names ...string) []Want {
	var out []Want
	for _, n := range names {
		out = append(out, Want{Market: mk, Name: n})
	}
	return out
}

func source(t *testing.T, p Pin) map[string]string {
	t.Helper()
	var v struct {
		Source map[string]string `json:"source"`
	}
	if err := json.Unmarshal(p.Entry, &v); err != nil {
		t.Fatal(err)
	}
	return v.Source
}

func TestResolveGitMarketplace(t *testing.T) {
	ext := newRepo(t, "ext")
	extV1 := ext.commit(map[string]string{".claude-plugin/plugin.json": `{"name":"ext","version":"1.0.0"}`, "commands/a.md": "a"})
	ext.git("-C", ext.dir, "tag", "v1")
	extV2 := ext.commit(map[string]string{"commands/a.md": "a2"})
	sub := newRepo(t, "sub")
	subAt := sub.commit(map[string]string{"tools/x/.claude-plugin/plugin.json": `{"name":"x"}`, "tools/x/skills/s.md": "s"})
	sub.commit(map[string]string{"tools/x/skills/s.md": "later"})
	mk := newRepo(t, "mk")
	commit := mk.commit(map[string]string{
		".claude-plugin/marketplace.json": market(
			`{"name":"rel","source":"./plugins/rel","description":"d","strict":true}`,
			`{"name":"ext","source":{"source":"url","url":"`+ext.url()+`"}}`,
			`{"name":"tagged","source":{"source":"github","repo":"nobody/none","sha":"zz"}}`,
			`{"name":"exttag","source":{"source":"url","url":"`+ext.url()+`","ref":"v1"}}`,
			`{"name":"sub","source":{"source":"git-subdir","url":"`+sub.url()+`","path":"tools/x","ref":"main","sha":"`+subAt+`"}}`,
			`{"name":"dep","source":"./plugins/dep"}`,
			`{"name":"entrydep","source":"./plugins/rel","dependencies":["other"]}`,
			`{"name":"npm","source":{"source":"npm","package":"x"}}`,
			`{"name":"climb","source":"../outside"}`,
			`{"name":"twice","source":"./plugins/rel"}`,
			`{"name":"twice","source":"./plugins/dep"}`,
			`{"name":"nofolder","source":"./plugins/none"}`,
		),
		"plugins/rel/.claude-plugin/plugin.json": `{"name":"rel","version":"0.3.0"}`,
		"plugins/rel/commands/hi.md":             "hi",
		"plugins/dep/.claude-plugin/plugin.json": `{"name":"dep","dependencies":["rel"]}`,
	})
	req := Request{Markets: []Market{{Name: "mk", Git: mk.url()}},
		Plugins: wants("mk", "rel", "ext", "exttag", "sub", "dep", "entrydep", "npm", "climb", "twice", "nofolder", "gone", "tagged")}
	got := resolve(t, req)

	pin := func(name string) Pin {
		t.Helper()
		p, err := Check(Want{Market: "mk", Name: name}, got[name], true)
		if err != nil {
			t.Fatalf("%s: %v (%+v)", name, err, got[name])
		}
		return p
	}
	rel := pin("rel")
	if s := source(t, rel); s["source"] != "git-subdir" || s["url"] != mk.url() || s["path"] != "plugins/rel" || s["sha"] != commit {
		t.Errorf("rel's source = %v", s)
	}
	if rel.Tree != mk.tree(commit+":plugins/rel") || rel.Version != "0.3.0" || rel.Commit != commit {
		t.Errorf("rel = %+v", rel)
	}
	if !strings.Contains(string(rel.Entry), `"strict":true`) || !strings.Contains(string(rel.Entry), `"description":"d"`) {
		t.Errorf("rel's entry lost its fields: %s", rel.Entry)
	}
	e := pin("ext")
	if s := source(t, e); s["source"] != "url" || s["sha"] != extV2 || s["path"] != "" {
		t.Errorf("ext's source = %v, want the default branch's commit %s", s, extV2)
	}
	if e.Tree != ext.tree(extV2+"^{tree}") {
		t.Errorf("ext's tree = %s", e.Tree)
	}
	if s := source(t, pin("exttag")); s["sha"] != extV1 {
		t.Errorf("exttag's source = %v, want the tag's commit %s", s, extV1)
	}
	if s := source(t, pin("sub")); s["source"] != "git-subdir" || s["sha"] != subAt || s["path"] != "tools/x" {
		t.Errorf("sub's source = %v", s)
	}
	for _, name := range []string{"dep", "entrydep", "npm", "climb", "twice", "nofolder", "tagged"} {
		if got[name].Err == "" || got[name].Entry != nil {
			t.Errorf("%s: pinned (%+v), want an error", name, got[name])
		}
		if _, err := Check(Want{Market: "mk", Name: name}, got[name], true); err == nil {
			t.Errorf("%s: Check took it", name)
		}
	}
	for name, want := range map[string]string{"dep": "depends", "entrydep": "depends", "npm": "npm", "climb": "outside", "twice": "two"} {
		if !strings.Contains(got[name].Err, want) {
			t.Errorf("%s: err %q, want it to say %q", name, got[name].Err, want)
		}
	}
	if !got["gone"].Missing || got["gone"].Err != "" {
		t.Errorf("gone = %+v, want missing", got["gone"])
	}

	// Another plugin's change leaves rel's content as it was; a change
	// to its files or its entry doesn't.
	mk.commit(map[string]string{"plugins/dep/x.md": "x"})
	if again := pin2(t, mk, "rel"); again.Content != rel.Content || again.Commit == rel.Commit {
		t.Errorf("rel after another plugin's change: content %v commit %v", again.Content == rel.Content, again.Commit == rel.Commit)
	}
	mk.commit(map[string]string{"plugins/rel/commands/hi.md": "changed"})
	if again := pin2(t, mk, "rel"); again.Content == rel.Content {
		t.Error("rel's files changed and its content didn't")
	}
}

func pin2(t *testing.T, mk *repo, name string) Pin {
	t.Helper()
	got := resolve(t, Request{Markets: []Market{{Name: "mk", Git: mk.url()}}, Plugins: wants("mk", name)})
	p, err := Check(Want{Market: "mk", Name: name}, got[name], true)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestContentIgnoresWhatIsOnlyShown(t *testing.T) {
	mk := newRepo(t, "mk")
	entry := func(desc, strict string) string {
		return market(`{"name":"rel","source":"./p","description":"` + desc + `","version":"1","strict":` + strict + `}`)
	}
	mk.commit(map[string]string{".claude-plugin/marketplace.json": entry("one", "true"), "p/a.md": "a"})
	a := pin2(t, mk, "rel")
	mk.commit(map[string]string{".claude-plugin/marketplace.json": entry("two", "true")})
	if b := pin2(t, mk, "rel"); b.Content != a.Content || b.Hash == a.Hash {
		t.Errorf("a new description: same content %v, same hash %v", b.Content == a.Content, b.Hash == a.Hash)
	}
	mk.commit(map[string]string{".claude-plugin/marketplace.json": entry("two", "false")})
	if b := pin2(t, mk, "rel"); b.Content == a.Content {
		t.Error("strict changed and the content didn't")
	}
}

func TestResolveDirectory(t *testing.T) {
	ext := newRepo(t, "ext")
	at := ext.commit(map[string]string{"plugins/fd/.claude-plugin/plugin.json": `{"name":"fd","version":"1.1.1"}`, "plugins/fd/s.md": "s"})
	ext.commit(map[string]string{"plugins/fd/s.md": "newer"})
	bin := t.TempDir()
	list := `{"installed":[],"available":[` +
		`{"pluginId":"fd@anthropic-plugin-directory","name":"fd","description":"Front","marketplaceName":"anthropic-plugin-directory","version":"1.1.1","source":{"source":"git-subdir","url":"` + ext.url() + `","path":"plugins/fd","sha":"` + at + `"}},` +
		`{"pluginId":"other@claude-plugins-official","name":"other","marketplaceName":"claude-plugins-official","source":"./x"}]}`
	if err := os.WriteFile(filepath.Join(bin, "list.json"), []byte(list), 0o644); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(bin, "claude")
	script := "#!/bin/sh\n[ \"$*\" = \"plugin list --available --json\" ] || exit 3\n[ -d \"$HOME\" ] || exit 4\ncat " + filepath.Join(bin, "list.json") + "\n"
	if err := os.WriteFile(claude, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	res := Resolve(context.Background(), Request{Markets: []Market{{Name: Directory, Directory: true}}, Plugins: wants(Directory, "fd", "other", "gone")},
		Env{Dir: t.TempDir(), File: true, Tries: 1, Claude: claude})
	got := map[string]Result{}
	for _, r := range res.Plugins {
		got[r.Name] = r
	}
	p, err := Check(Want{Market: Directory, Name: "fd"}, got["fd"], true)
	if err != nil {
		t.Fatalf("fd: %v (%+v)", err, got["fd"])
	}
	if s := source(t, p); s["sha"] != at || s["path"] != "plugins/fd" || p.Version != "1.1.1" || p.Tree != ext.tree(at+":plugins/fd") {
		t.Errorf("fd = %+v, source %v", p, s)
	}
	// Only the directory's own plugins: another marketplace's isn't it.
	if !got["other"].Missing || !got["gone"].Missing {
		t.Errorf("other %+v, gone %+v: want missing", got["other"], got["gone"])
	}

	// An empty directory is a failed fetch, not one without plugins.
	if err := os.WriteFile(filepath.Join(bin, "list.json"), []byte(`{"available":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res = Resolve(context.Background(), Request{Markets: []Market{{Name: Directory, Directory: true}}, Plugins: wants(Directory, "fd")},
		Env{Dir: t.TempDir(), File: true, Tries: 1, Claude: claude})
	if r := res.Plugins[0]; r.Missing || r.Err == "" {
		t.Errorf("an empty directory: %+v, want an error", r)
	}
}

func TestCheckRefuses(t *testing.T) {
	sha := strings.Repeat("a", 40)
	ok := `{"name":"p","source":{"source":"git-subdir","url":"https://h/r.git","path":"x/y","sha":"` + sha + `"}}`
	w := Want{Market: "m", Name: "p"}
	if _, err := Check(w, Result{Want: w, Entry: json.RawMessage(ok), Tree: sha}, false); err != nil {
		t.Fatalf("a good one: %v", err)
	}
	bad := map[string]string{
		"another name":      `{"name":"q","source":{"source":"url","url":"https://h/r.git","sha":"` + sha + `"}}`,
		"a ref, no sha":     `{"name":"p","source":{"source":"url","url":"https://h/r.git","ref":"main"}}`,
		"a short sha":       `{"name":"p","source":{"source":"url","url":"https://h/r.git","sha":"abc"}}`,
		"an extra key":      `{"name":"p","source":{"source":"url","url":"https://h/r.git","sha":"` + sha + `","ref":"main"}}`,
		"npm":               `{"name":"p","source":{"source":"npm","url":"https://h/r.git","sha":"` + sha + `"}}`,
		"a relative one":    `{"name":"p","source":"./p"}`,
		"a dash URL":        `{"name":"p","source":{"source":"url","url":"-uhttps://h","sha":"` + sha + `"}}`,
		"ssh":               `{"name":"p","source":{"source":"url","url":"ssh://h/r","sha":"` + sha + `"}}`,
		"plain http":        `{"name":"p","source":{"source":"url","url":"http://h/r.git","sha":"` + sha + `"}}`,
		"a look-alike host": `{"name":"p","source":{"source":"url","url":"https://g\u0456thub.com/r.git","sha":"` + sha + `"}}`,
		"a turned path":     `{"name":"p","source":{"source":"git-subdir","url":"https://h/r.git","path":"x\u202ey","sha":"` + sha + `"}}`,
		"a file URL":        `{"name":"p","source":{"source":"url","url":"file:///etc","sha":"` + sha + `"}}`,
		"a climbing path":   `{"name":"p","source":{"source":"git-subdir","url":"https://h/r.git","path":"x/../../y","sha":"` + sha + `"}}`,
		"an absolute path":  `{"name":"p","source":{"source":"git-subdir","url":"https://h/r.git","path":"/y","sha":"` + sha + `"}}`,
		"an unclean path":   `{"name":"p","source":{"source":"git-subdir","url":"https://h/r.git","path":"./y","sha":"` + sha + `"}}`,
		"no path":           `{"name":"p","source":{"source":"git-subdir","url":"https://h/r.git","sha":"` + sha + `"}}`,
		"a path on url":     `{"name":"p","source":{"source":"url","url":"https://h/r.git","path":"y","sha":"` + sha + `"}}`,
		"dependencies":      `{"name":"p","dependencies":["q"],"source":{"source":"url","url":"https://h/r.git","sha":"` + sha + `"}}`,
		"not an object":     `["p"]`,
	}
	for why, e := range bad {
		if _, err := Check(w, Result{Want: w, Entry: json.RawMessage(e), Tree: sha}, false); err == nil {
			t.Errorf("%s: taken", why)
		}
	}
	for why, r := range map[string]Result{
		"no tree":        {Want: w, Entry: json.RawMessage(ok)},
		"another plugin": {Want: Want{Market: "m", Name: "q"}, Entry: json.RawMessage(ok), Tree: sha},
		"an error too":   {Want: w, Entry: json.RawMessage(ok), Tree: sha, Err: "x"},
		"missing too":    {Want: w, Entry: json.RawMessage(ok), Tree: sha, Missing: true},
		"too big":        {Want: w, Entry: json.RawMessage(`{"name":"p","x":"` + strings.Repeat("x", maxEntry) + `"}`), Tree: sha},
	} {
		if _, err := Check(w, r, false); err == nil {
			t.Errorf("%s: taken", why)
		}
	}
	// A version is shown only as a version looks (not text that turns
	// the line around, say).
	for v, want := range map[string]string{"1.2.3-rc.1+b2": "1.2.3-rc.1+b2", "1.0\u202e3.0": "", "x y": "", strings.Repeat("1", 65): ""} {
		r := Result{Want: w, Entry: json.RawMessage(ok), Tree: sha, Version: v}
		if p, err := Check(w, r, false); err != nil || p.Version != want {
			t.Errorf("version %q: %q %v, want %q", v, p.Version, err, want)
		}
	}
	// What reads a pin back checks it is one Check made.
	p, _ := Check(w, Result{Want: w, Entry: json.RawMessage(ok), Tree: sha}, false)
	if !p.Valid(false) {
		t.Error("a pin Check made isn't valid")
	}
	q := p
	q.Entry = json.RawMessage(strings.Replace(string(p.Entry), "x/y", "x/z", 1))
	if q.Valid(false) {
		t.Error("an entry changed after pinning is valid")
	}
	q = p
	q.Tree = strings.Repeat("b", 40)
	if q.Valid(false) {
		t.Error("a tree changed after pinning is valid")
	}
}

func TestCleanPath(t *testing.T) {
	for in, want := range map[string]string{"a/b": "a/b", "./a": "a", "a//b/": "a/b", ".": "", "./": "", "": ""} {
		if got, ok := cleanPath(in); !ok || got != want {
			t.Errorf("cleanPath(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"..", "../a", "a/../../b", "a/..", "/a", `a\b`, "a\nb"} {
		if _, ok := cleanPath(in); ok {
			t.Errorf("cleanPath(%q) took it", in)
		}
	}
}

// A plugin.json that can't be read (fetching its contents failing, say),
// isn't JSON, or isn't a file refuses the pin: its dependencies would go
// unchecked.
func TestResolveUnreadableManifest(t *testing.T) {
	mk := newRepo(t, "mk")
	mk.commit(map[string]string{
		".claude-plugin/marketplace.json": market(`{"name":"dep","source":"./plugins/dep"}`, `{"name":"junk","source":"./plugins/junk"}`,
			`{"name":"linked","source":"./plugins/linked"}`, `{"name":"plain","source":"./plugins/plain"}`),
		"plugins/dep/.claude-plugin/plugin.json":  `{"name":"dep","dependencies":["other"]}`,
		"plugins/junk/.claude-plugin/plugin.json": `{"name":"junk",`,
		"plugins/plain/commands/a.md":             "a",
	})
	link := filepath.Join(mk.dir, "plugins/linked/.claude-plugin/plugin.json")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../dep/.claude-plugin/plugin.json", link); err != nil {
		t.Fatal(err)
	}
	mk.commit(nil)
	req := Request{Markets: []Market{{Name: "mk", Git: mk.url()}}, Plugins: wants("mk", "dep", "junk", "linked", "plain")}
	got := resolve(t, req)
	for name, want := range map[string]string{"dep": "depends", "junk": "JSON", "linked": "isn't a file"} {
		if !strings.Contains(got[name].Err, want) || got[name].Entry != nil {
			t.Errorf("%s: %+v, want an error saying %q", name, got[name], want)
		}
	}
	if got["plain"].Err != "" {
		t.Errorf("plain: %s", got["plain"].Err)
	}

	// No marketplace.json says so; one that can't be read says why.
	empty := newRepo(t, "empty")
	empty.commit(map[string]string{"README.md": "x"})
	none := resolve(t, Request{Markets: []Market{{Name: "e", Git: empty.url()}}, Plugins: wants("e", "x")})
	if !strings.Contains(none["x"].Err, "no .claude-plugin/marketplace.json") {
		t.Errorf("no marketplace.json: %q", none["x"].Err)
	}

	// A git that can't read files' contents, as when fetching them fails.
	wrapper := filepath.Join(t.TempDir(), "git")
	script := "#!/bin/sh\nfor a; do case \"$a\" in blob|*plugin.json) echo 'fatal: unable to access: Could not resolve host' >&2; exit 128;; esac; done\nexec git \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	res := Resolve(context.Background(), req, Env{Git: wrapper, Dir: t.TempDir(), File: true, Tries: 1})
	for _, r := range res.Plugins {
		switch {
		case r.Name == "plain" && r.Err != "":
			t.Errorf("plain, without contents to read: %s", r.Err)
		case r.Name != "plain" && (r.Err == "" || r.Entry != nil):
			t.Errorf("%s pinned without its plugin.json read: %+v", r.Name, r)
		case r.Name == "dep" && !strings.Contains(r.Err, "can't be read"):
			t.Errorf("dep: %s", r.Err)
		}
	}
}

// A JSON marketplace is read over https only, redirects included.
func TestHTTPSOnly(t *testing.T) {
	for u, ok := range map[string]bool{"https://h/m.json": true, "http://h/m.json": false, "file:///m.json": false} {
		req, _ := http.NewRequest("GET", u, nil)
		if err := httpsOnly.CheckRedirect(req, nil); (err == nil) != ok {
			t.Errorf("a redirect to %s: %v", u, err)
		}
	}
}
