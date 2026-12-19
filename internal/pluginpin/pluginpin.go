// Package pluginpin pins Claude Code plugins to what they are now: the
// entry a marketplace lists for each, with its files at a git commit, and
// the git tree those files are (the content an update check compares).
//
// Resolve does the fetching, in a throwaway container (Main is `collie
// plugin-pin` there): what it says goes through Check on the server, which
// trusts none of it. A pinned plugin installs from a marketplace Collie
// writes (sandbox/pins.go), whose entry names the commit, so what reaches
// an agent is that commit's files whatever its marketplace lists later.
//
// Only plugins whose files come from git can be pinned: a folder of a git
// marketplace, or a github, url or git-subdir source (at the commit it
// names, else at its ref or default branch now). Others (npm, pip, a
// command, a folder of a marketplace that isn't a git repository) can't,
// nor can a plugin that depends on other plugins, which Claude Code would
// install as their marketplace has them.
package pluginpin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Directory is Anthropic's plugin directory, which Claude Code lists
// without a marketplace being added (sandbox.BuiltinMarketplace).
const Directory = "anthropic-plugin-directory"

// Market is a marketplace to read: Directory (Anthropic's), or a git
// repository's URL (Git), or a marketplace.json's (JSON).
type Market struct {
	Name      string `json:"name"`
	Directory bool   `json:"directory,omitempty"`
	Git       string `json:"git,omitempty"`
	JSON      string `json:"json,omitempty"`
}

// Want is a plugin to pin: its name in a marketplace of the request.
type Want struct {
	Market string `json:"market"`
	Name   string `json:"name"`
}

// Request is what Main reads on stdin.
type Request struct {
	Markets []Market `json:"markets"`
	Plugins []Want   `json:"plugins"`
}

// Result is what Resolve found for a plugin: its entry with the source at
// a commit, and the git tree of its files there; or Missing, its
// marketplace was read and doesn't list it; or Err.
type Result struct {
	Want
	Entry   json.RawMessage `json:"entry,omitempty"`
	Tree    string          `json:"tree,omitempty"`
	Version string          `json:"version,omitempty"` // its plugin.json's
	Missing bool            `json:"missing,omitempty"`
	Err     string          `json:"err,omitempty"`
}

// Response is what Main prints, on one line.
type Response struct {
	Plugins []Result `json:"plugins"`
}

// Env is what Resolve runs.
type Env struct {
	Git    string // git ("" = from PATH)
	Claude string // Claude Code, for the directory ("" = from PATH)
	Dir    string // an empty folder to work in
	// File lets file:// URLs through, GitConfig sets more of git's
	// configuration (tests: url.<dir>.insteadOf).
	File      bool
	GitConfig []string
	// Tries: how many times a step on the network is tried (default 3).
	Tries int
}

var (
	shaRe = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// versionRe: a version shown as it is (else none is).
	versionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_~-]{0,63}$`)
	repoRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9._-]+$`)
	nameRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
)

// validURL: what a pinned plugin's files may come from: https only (file:
// file:// URLs too, for tests). Not plain http: where the commit isn't in
// the entry (a ref, a marketplace's own), whoever is on the way would
// choose it. Printable ASCII only, as the page shows it to whoever takes
// an update in: no letters that look like others, nothing that turns the
// line around. Nothing valid starts with "-" (it is passed to git as an
// argument).
func validURL(u string, file bool) bool {
	if len(u) > 2048 || strings.ContainsFunc(u, func(r rune) bool { return r <= ' ' || r >= 0x7f }) {
		return false
	}
	if rest, ok := strings.CutPrefix(u, "https://"); ok {
		return rest != "" && !strings.HasPrefix(rest, "/")
	}
	return file && strings.HasPrefix(u, "file:///") && len(u) > len("file:///")
}

// cleanPath is a plugin's folder in its repository, from a marketplace:
// relative and inside it ("" for its root).
func cleanPath(p string) (string, bool) {
	if len(p) > 1024 || strings.ContainsFunc(p, func(r rune) bool { return r < ' ' || r >= 0x7f || r == '\\' }) || strings.HasPrefix(p, "/") {
		return "", false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", false
		}
	}
	if c := path.Clean(p); c != "." {
		return c, true
	}
	return "", true
}

// ---- in the container ----

// Main is `collie plugin-pin`: a Request on stdin, the Response on stdout.
func Main(stdin io.Reader, stdout, stderr io.Writer) int {
	var req Request
	if err := json.NewDecoder(io.LimitReader(stdin, 1<<20)).Decode(&req); err != nil {
		fmt.Fprintln(stderr, "plugin-pin:", err)
		return 2
	}
	dir, err := os.MkdirTemp("", "collie-pin-")
	if err != nil {
		fmt.Fprintln(stderr, "plugin-pin:", err)
		return 1
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	b, _ := json.Marshal(Resolve(ctx, req, Env{Dir: dir}))
	fmt.Fprintf(stdout, "%s\n", b)
	return 0
}

// listing is what a marketplace lists: its entries by name; for a git
// one, where its folders' files are.
type listing struct {
	entries map[string]json.RawMessage
	root    string // metadata.pluginRoot
	url     string // the repository (git only)
	commit  string
	repo    string // the local clone
	err     error
}

type resolver struct {
	env   Env
	mu    sync.Mutex
	n     int
	fetch map[string]*fetched // url + "\x00" + sha
}

type fetched struct {
	once sync.Once
	repo string
	err  error
}

// Resolve pins the plugins req wants, each with an entry of its own in
// the Response, in order.
func Resolve(ctx context.Context, req Request, env Env) Response {
	if env.Git == "" {
		env.Git = "git"
	}
	if env.Claude == "" {
		env.Claude = "claude"
	}
	if env.Tries <= 0 {
		env.Tries = 3
	}
	r := &resolver{env: env, fetch: map[string]*fetched{}}
	markets := map[string]*listing{}
	for _, mk := range req.Markets {
		if _, ok := markets[mk.Name]; ok || !slices.ContainsFunc(req.Plugins, func(w Want) bool { return w.Market == mk.Name }) {
			continue
		}
		markets[mk.Name] = r.list(ctx, mk)
	}
	out := Response{Plugins: make([]Result, len(req.Plugins))}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, w := range req.Plugins {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res := Result{Want: w}
			l := markets[w.Market]
			switch {
			case l == nil:
				res.Err = "unknown marketplace " + w.Market
			case l.err != nil:
				res.Err = l.err.Error()
			default:
				e, ok := l.entries[w.Name]
				if !ok {
					res.Missing = true
					break
				}
				entry, tree, version, err := r.pin(ctx, l, e)
				if err != nil {
					res.Err = err.Error()
					break
				}
				res.Entry, res.Tree, res.Version = entry, tree, version
			}
			out.Plugins[i] = res
		}()
	}
	wg.Wait()
	return out
}

func (r *resolver) tmp() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.n++
	return fmt.Sprintf("%s/r%d", r.env.Dir, r.n)
}

// git runs git in dir ("" = none), tries times when it fails (a network
// step), and returns what it printed.
func (r *resolver) git(ctx context.Context, dir string, tries int, args ...string) (string, error) {
	protos := "https"
	if r.env.File {
		protos += ":file"
	}
	// (fsck: a tree with two entries of one name, say, is refused: which
	// of them a checkout writes isn't what was checked.)
	base := []string{"-c", "protocol.allow=never", "-c", "maintenance.auto=false", "-c", "gc.auto=0",
		"-c", "fetch.fsckObjects=true", "-c", "transfer.fsckObjects=true"}
	for _, p := range strings.Split(protos, ":") {
		base = append(base, "-c", "protocol."+p+".allow=always")
	}
	for _, c := range r.env.GitConfig {
		base = append(base, "-c", c)
	}
	if dir != "" {
		base = append(base, "-C", dir)
	}
	var last error
	for i := 0; i < tries; i++ {
		if i > 0 {
			select {
			case <-time.After(time.Duration(i) * 2 * time.Second):
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		c, cancel := context.WithTimeout(ctx, 3*time.Minute)
		cmd := exec.CommandContext(c, r.env.Git, append(base, args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/false", "SSH_ASKPASS=/bin/false", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &limited{w: &out, n: 32 << 20}, &limited{w: &errb, n: 4 << 10}
		err := cmd.Run()
		cancel()
		if err == nil {
			return out.String(), nil
		}
		last = fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(lastLine(errb.String(), err.Error())))
	}
	return "", last
}

func lastLine(s, or string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return or
	}
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

// list reads a marketplace.
func (r *resolver) list(ctx context.Context, mk Market) *listing {
	l := &listing{entries: map[string]json.RawMessage{}}
	var raw []byte
	switch {
	case mk.Directory:
		l.err = r.directory(ctx, l)
		return l
	case mk.Git != "":
		if !validURL(mk.Git, r.env.File) {
			l.err = errors.New("the marketplace's URL can't be pinned from")
			return l
		}
		repo := r.tmp()
		if _, err := r.git(ctx, "", r.env.Tries, "clone", "-q", "--depth", "1", "--filter=blob:none", "--no-checkout", "--", mk.Git, repo); err != nil {
			l.err = fmt.Errorf("marketplace %s: %v", mk.Name, err)
			return l
		}
		commit, err := r.git(ctx, repo, 1, "rev-parse", "--verify", "HEAD^{commit}")
		if err != nil {
			l.err = err
			return l
		}
		l.url, l.commit, l.repo = mk.Git, strings.TrimSpace(commit), repo
		s, err := r.git(ctx, repo, r.env.Tries, "show", "HEAD:.claude-plugin/marketplace.json")
		if err != nil {
			if strings.Contains(err.Error(), "does not exist") {
				err = errors.New("no .claude-plugin/marketplace.json")
			}
			l.err = fmt.Errorf("marketplace %s: %v", mk.Name, err)
			return l
		}
		raw = []byte(s)
	case mk.JSON != "":
		if !validURL(mk.JSON, false) {
			l.err = errors.New("the marketplace's URL can't be read")
			return l
		}
		b, err := r.get(ctx, mk.JSON)
		if err != nil {
			l.err = fmt.Errorf("marketplace %s: %v", mk.Name, err)
			return l
		}
		raw = b
	default:
		l.err = errors.New("the marketplace has no source")
		return l
	}
	var v struct {
		Metadata struct {
			PluginRoot string `json:"pluginRoot"`
		} `json:"metadata"`
		Plugins []json.RawMessage `json:"plugins"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		l.err = fmt.Errorf("marketplace %s: %v", mk.Name, err)
		return l
	}
	l.root = v.Metadata.PluginRoot
	for _, e := range v.Plugins {
		var n struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(e, &n) == nil && n.Name != "" {
			if _, dup := l.entries[n.Name]; dup {
				l.entries[n.Name] = nil // two of that name: can't tell which
				continue
			}
			l.entries[n.Name] = e
		}
	}
	return l
}

// httpsOnly follows redirects to https only.
var httpsOnly = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" || len(via) >= 5 {
		return errors.New("it redirects elsewhere than https")
	}
	return nil
}}

func (r *resolver) get(ctx context.Context, u string) ([]byte, error) {
	var last error
	for i := 0; i < r.env.Tries; i++ {
		c, cancel := context.WithTimeout(ctx, time.Minute)
		req, _ := http.NewRequestWithContext(c, "GET", u, nil)
		res, err := httpsOnly.Do(req)
		if err == nil {
			b, rerr := io.ReadAll(io.LimitReader(res.Body, 16<<20))
			res.Body.Close()
			cancel()
			if res.StatusCode != 200 {
				return nil, fmt.Errorf("HTTP %d", res.StatusCode) // (not its text: the server's words)
			}
			return b, rerr
		}
		cancel()
		last = err
	}
	return nil, last
}

// directory reads Anthropic's directory as the agents' Claude Code lists
// it (in a home of its own): each plugin's files are in a git repository,
// at a commit it names.
func (r *resolver) directory(ctx context.Context, l *listing) error {
	home := r.tmp()
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	var last error
	for i := 0; i < r.env.Tries; i++ {
		c, cancel := context.WithTimeout(ctx, 3*time.Minute)
		cmd := exec.CommandContext(c, r.env.Claude, "plugin", "list", "--available", "--json")
		cmd.Env = append(os.Environ(), "HOME="+home, "DISABLE_TELEMETRY=1", "DISABLE_AUTOUPDATER=1")
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &limited{w: &out, n: 64 << 20}, io.Discard
		err := cmd.Run()
		cancel()
		if err != nil {
			last = fmt.Errorf("the plugin directory: %v", err)
			continue
		}
		var v struct {
			Available []struct {
				Name        string          `json:"name"`
				Description string          `json:"description,omitempty"`
				Version     string          `json:"version,omitempty"`
				Market      string          `json:"marketplaceName"`
				Source      json.RawMessage `json:"source"`
			} `json:"available"`
		}
		if err := json.Unmarshal(out.Bytes(), &v); err != nil {
			last = fmt.Errorf("the plugin directory: %v", err)
			continue
		}
		for _, a := range v.Available {
			if a.Market != Directory || a.Name == "" {
				continue
			}
			e, _ := json.Marshal(struct {
				Name        string          `json:"name"`
				Description string          `json:"description,omitempty"`
				Version     string          `json:"version,omitempty"`
				Source      json.RawMessage `json:"source"`
			}{a.Name, a.Description, a.Version, a.Source})
			l.entries[a.Name] = e
		}
		// An empty list is a fetch that failed (as for the catalog).
		if len(l.entries) > 0 {
			return nil
		}
		last = errors.New("the plugin directory came back empty")
	}
	return last
}

// pin is the entry with its source at a commit, and the tree of its files.
func (r *resolver) pin(ctx context.Context, l *listing, e json.RawMessage) (json.RawMessage, string, string, error) {
	if e == nil {
		return nil, "", "", errors.New("the marketplace lists two plugins of that name")
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(e, &m); err != nil {
		return nil, "", "", err
	}
	if hasDeps(m["dependencies"]) {
		return nil, "", "", errDeps
	}
	var url, dir, sha string
	var s string
	if json.Unmarshal(m["source"], &s) == nil {
		// A folder of the marketplace's repository.
		if l.repo == "" {
			return nil, "", "", errors.New("it is a folder of a marketplace that isn't a git repository, which can't be pinned")
		}
		p, ok := cleanPath(path.Join(l.root, s))
		if !ok {
			return nil, "", "", errors.New("its folder is outside the marketplace")
		}
		url, dir, sha = l.url, p, l.commit
	} else {
		var src struct {
			Source string `json:"source"`
			Repo   string `json:"repo"`
			URL    string `json:"url"`
			Path   string `json:"path"`
			Ref    string `json:"ref"`
			Sha    string `json:"sha"`
		}
		if err := json.Unmarshal(m["source"], &src); err != nil {
			return nil, "", "", errors.New("its source can't be read")
		}
		switch src.Source {
		case "github":
			if !repoRe.MatchString(src.Repo) {
				return nil, "", "", errors.New("its GitHub repository can't be read")
			}
			url = "https://github.com/" + src.Repo + ".git"
		case "url":
			url = src.URL
		case "git-subdir":
			url = src.URL
			p, ok := cleanPath(src.Path)
			if !ok || p == "" {
				return nil, "", "", errors.New("its folder can't be read")
			}
			dir = p
		default:
			return nil, "", "", fmt.Errorf("its source (%s) can't be pinned: only plugins from git can", cmpOr(src.Source, "?"))
		}
		if !validURL(url, r.env.File) {
			return nil, "", "", errors.New("its repository's URL can't be pinned from")
		}
		switch {
		case shaRe.MatchString(src.Sha):
			sha = src.Sha
		case src.Sha != "":
			return nil, "", "", errors.New("the commit it names can't be read")
		default:
			var err error
			if sha, err = r.lsRemote(ctx, url, src.Ref); err != nil {
				return nil, "", "", err
			}
		}
	}
	repo := l.repo
	if url != l.url || sha != l.commit {
		var err error
		if repo, err = r.fetchAt(ctx, url, sha); err != nil {
			return nil, "", "", err
		}
	}
	at := sha
	if dir != "" {
		at += ":" + dir
	} else {
		at += "^{tree}"
	}
	tree, err := r.git(ctx, repo, 1, "rev-parse", "--verify", "-q", at)
	tree = strings.TrimSpace(tree)
	if err != nil || !shaRe.MatchString(tree) {
		return nil, "", "", errors.New("its folder isn't in its repository at that commit")
	}
	if t, err := r.git(ctx, repo, 1, "cat-file", "-t", tree); err != nil || strings.TrimSpace(t) != "tree" {
		return nil, "", "", errors.New("its folder isn't a folder at that commit")
	}
	// Whether it has a plugin.json, from the trees (all fetched): reading
	// a file may need the network again, and one that can't be read is
	// never taken for none (its dependencies would go unchecked).
	version := ""
	man, err := r.manifest(ctx, repo, tree)
	if err != nil {
		return nil, "", "", err
	}
	if man != "" {
		s, err := r.git(ctx, repo, r.env.Tries, "cat-file", "blob", man)
		if err != nil {
			return nil, "", "", fmt.Errorf("its plugin.json can't be read: %v", err)
		}
		var pm map[string]json.RawMessage
		if err := json.Unmarshal([]byte(s), &pm); err != nil || pm == nil {
			return nil, "", "", errors.New("its plugin.json can't be read: it isn't a JSON object")
		}
		if hasDeps(pm["dependencies"]) {
			return nil, "", "", errDeps
		}
		_ = json.Unmarshal(pm["version"], &version)
	}
	src := map[string]string{"source": "url", "url": url, "sha": sha}
	if dir != "" {
		src = map[string]string{"source": "git-subdir", "url": url, "path": dir, "sha": sha}
	}
	m["source"], _ = json.Marshal(src)
	out, err := json.Marshal(m)
	return out, tree, version, err
}

var errDeps = errors.New("it depends on other plugins, which Claude Code would install unpinned")

// hasDeps: a manifest's or entry's dependencies say there are some.
// manifest is the blob of the plugin's .claude-plugin/plugin.json in its
// folder's tree ("" = it has none), read from trees only.
func (r *resolver) manifest(ctx context.Context, repo, tree string) (string, error) {
	dir, err := r.entry(ctx, repo, tree, ".claude-plugin")
	if err != nil || dir.id == "" {
		return "", err
	}
	if dir.mode != "040000" {
		return "", errors.New("its .claude-plugin isn't a folder")
	}
	f, err := r.entry(ctx, repo, dir.id, "plugin.json")
	if err != nil || f.id == "" {
		return "", err
	}
	if f.mode != "100644" && f.mode != "100755" {
		return "", errors.New("its plugin.json isn't a file")
	}
	return f.id, nil
}

type treeEntry struct{ mode, id string }

// entry is the entry name of the tree (none: id "").
func (r *resolver) entry(ctx context.Context, repo, tree, name string) (treeEntry, error) {
	out, err := r.git(ctx, repo, 1, "ls-tree", "-z", tree)
	if err != nil {
		return treeEntry{}, fmt.Errorf("its folder can't be read: %v", err)
	}
	for _, l := range strings.Split(out, "\x00") {
		// <mode> SP <type> SP <id> TAB <name>
		meta, n, ok := strings.Cut(l, "\t")
		f := strings.Fields(meta)
		if ok && n == name && len(f) == 3 && shaRe.MatchString(f[2]) {
			return treeEntry{mode: f[0], id: f[2]}, nil
		}
	}
	return treeEntry{}, nil
}

func hasDeps(raw json.RawMessage) bool {
	t := strings.TrimSpace(string(raw))
	return t != "" && t != "null" && t != "[]" && t != "{}" && t != `""`
}

func cmpOr(s, or string) string {
	if s == "" {
		return or
	}
	return s
}

// lsRemote is the commit a ref of the repository is at ("" = its default
// branch): a tag's peeled commit before a branch's, as git takes them.
func (r *resolver) lsRemote(ctx context.Context, url, ref string) (string, error) {
	if shaRe.MatchString(ref) {
		return ref, nil
	}
	if strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\n\\:?*[~^") || strings.Contains(ref, "..") {
		return "", errors.New("its ref can't be read")
	}
	var want []string
	switch {
	case ref == "":
		want = []string{"HEAD"}
	case strings.HasPrefix(ref, "refs/"):
		want = []string{ref + "^{}", ref}
	default:
		want = []string{"refs/tags/" + ref + "^{}", "refs/tags/" + ref, "refs/heads/" + ref}
	}
	args := []string{"ls-remote", "--", url}
	if ref == "" {
		args = append(args, "HEAD")
	} else {
		args = append(args, ref)
	}
	out, err := r.git(ctx, "", r.env.Tries, args...)
	if err != nil {
		return "", err
	}
	got := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		sha, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && shaRe.MatchString(sha) {
			got[name] = sha
		}
	}
	for _, w := range want {
		if sha, ok := got[w]; ok {
			return sha, nil
		}
	}
	if ref == "" {
		return "", errors.New("its repository has no default branch")
	}
	return "", fmt.Errorf("its repository has no ref %s", ref)
}

// fetchAt fetches the commit of the repository (its trees, blobs when
// read), once per (URL, commit).
func (r *resolver) fetchAt(ctx context.Context, url, sha string) (string, error) {
	r.mu.Lock()
	f, ok := r.fetch[url+"\x00"+sha]
	if !ok {
		f = &fetched{}
		r.fetch[url+"\x00"+sha] = f
	}
	r.mu.Unlock()
	f.once.Do(func() {
		repo := r.tmp()
		if _, err := r.git(ctx, "", 1, "init", "-q", repo); err != nil {
			f.err = err
			return
		}
		if _, err := r.git(ctx, repo, r.env.Tries, "fetch", "-q", "--depth", "1", "--filter=blob:none", "--", url, sha); err != nil {
			f.err = fmt.Errorf("its commit can't be fetched: %v", err)
			return
		}
		f.repo = repo
	})
	return f.repo, f.err
}

// ---- on the server ----

// Pin is a plugin as it was pinned: Entry, what the marketplace Collie
// writes for it lists (its source at Commit); Content, the hash an update
// check compares (of its files' tree and what of the entry isn't only
// shown); Hash, of Entry, which a container's install is checked against.
type Pin struct {
	Entry   json.RawMessage `json:"entry"`
	Tree    string          `json:"tree"`
	Commit  string          `json:"commit"`
	Version string          `json:"version,omitempty"`
	Content string          `json:"content"`
	Hash    string          `json:"hash"`
}

// shown are the entry's keys that change nothing an agent gets.
var shown = []string{"$schema", "author", "category", "description", "displayName", "homepage", "keywords", "license", "repository", "tags", "version"}

const maxEntry = 64 << 10

// Check makes the Pin of what Resolve said for w (file: file:// URLs
// pass, for tests).
func Check(w Want, r Result, file bool) (Pin, error) {
	if r.Market != w.Market || r.Name != w.Name {
		return Pin{}, errors.New("the answer is for another plugin")
	}
	if r.Err != "" || r.Missing {
		return Pin{}, errors.New("not pinned")
	}
	if len(r.Entry) == 0 || len(r.Entry) > maxEntry || !shaRe.MatchString(r.Tree) {
		return Pin{}, errors.New("the answer can't be read")
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(r.Entry, &m); err != nil || m == nil {
		return Pin{}, errors.New("the entry can't be read")
	}
	var name string
	if json.Unmarshal(m["name"], &name) != nil || name != w.Name || !nameRe.MatchString(name) {
		return Pin{}, errors.New("the entry is for another plugin")
	}
	if hasDeps(m["dependencies"]) {
		return Pin{}, errDeps
	}
	var src map[string]string
	if err := json.Unmarshal(m["source"], &src); err != nil {
		return Pin{}, errors.New("the entry's source can't be read")
	}
	for k := range src {
		if !slices.Contains([]string{"source", "url", "path", "sha"}, k) {
			return Pin{}, errors.New("the entry's source can't be read")
		}
	}
	if !shaRe.MatchString(src["sha"]) || !validURL(src["url"], file) {
		return Pin{}, errors.New("the entry's source isn't at a commit")
	}
	switch src["source"] {
	case "url":
		if _, ok := src["path"]; ok {
			return Pin{}, errors.New("the entry's source can't be read")
		}
	case "git-subdir":
		p, ok := cleanPath(src["path"])
		if !ok || p == "" || p != src["path"] {
			return Pin{}, errors.New("the entry's folder can't be read")
		}
	default:
		return Pin{}, errors.New("the entry's source isn't at a commit")
	}
	m["source"], _ = json.Marshal(src)
	entry, err := json.Marshal(m) // keys sorted
	if err != nil {
		return Pin{}, err
	}
	p := Pin{Entry: entry, Tree: r.Tree, Commit: src["sha"], Hash: hashOf(entry)}
	var v string
	if json.Unmarshal(m["version"], &v) != nil || v == "" {
		v = r.Version
	}
	if versionRe.MatchString(v) {
		p.Version = v
	}
	p.Content = content(m, r.Tree)
	return p, nil
}

// Source is where the pin's files come from: its repository's URL and
// the folder in it ("" for its root).
func (p Pin) Source() (url, dir string) {
	var e struct {
		Source struct {
			URL  string `json:"url"`
			Path string `json:"path"`
		} `json:"source"`
	}
	_ = json.Unmarshal(p.Entry, &e)
	return e.Source.URL, e.Source.Path
}

// content: the files' tree and the entry, but for its source (the tree
// is the files) and what is only shown.
func content(m map[string]json.RawMessage, tree string) string {
	c := map[string]json.RawMessage{}
	for k, v := range m {
		if k != "source" && !slices.Contains(shown, k) {
			c[k] = v
		}
	}
	b, _ := json.Marshal(c)
	return hashOf(append(append(b, 0), tree...))
}

func hashOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Name is the entry's plugin name.
func (p Pin) Name() string {
	var v struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(p.Entry, &v)
	return v.Name
}

// Valid reports whether p (read back from a file) is one Check made.
func (p Pin) Valid(file bool) bool {
	var v struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(p.Entry, &v) != nil {
		return false
	}
	q, err := Check(Want{Name: v.Name}, Result{Want: Want{Name: v.Name}, Entry: p.Entry, Tree: p.Tree, Version: p.Version}, file)
	return err == nil && q.Hash == p.Hash && q.Content == p.Content && q.Commit == p.Commit
}
