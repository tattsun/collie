package gitutil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

// fetchRemote fetches remote r of repo as Collie does it itself (to know
// the freshest base, what landed, what is merged), with the credentials in
// env. git fetch runs what the repository's configuration and hooks say:
// a reference-transaction hook for each ref it updates, the
// remote's uploadpack, credential helpers (which would be handed the
// token), a proxy or TLS settings of the repository's choosing, URL
// rewrites to a transport that runs a command, gc's hooks. An agent can
// write all of that, and in a group project Collie runs this in another
// member's container, with that member's tokens.
//
// So the fetch itself runs in a bare repository Collie makes for it, with
// a configuration of its own: of repo it takes only the remote's URL
// (https, ssh or a local path, as written, without rewrites) and its fetch
// refspecs (those that map branches to the remote's tracking refs). The
// objects go into repo's object store, and the remote-tracking refs it got
// into repo, by an update-ref that runs no hooks.
func fetchRemote(c context.Context, repo, r string, env []string) error {
	if !validRev(r) || strings.ContainsAny(r, "/:") {
		return fmt.Errorf("can't fetch remote %q", r)
	}
	g := guard(c, repo)
	urls, _ := g.run(c, repo, "config", "--get-all", "remote."+r+".url")
	first, _, _ := strings.Cut(urls, "\n")
	src, err := fetchURL(strings.TrimSpace(first), repo)
	if err != nil {
		return fmt.Errorf("can't fetch %s: %w", r, err)
	}
	specs, _ := g.run(c, repo, "config", "--get-all", "remote."+r+".fetch")
	refspecs := fetchRefspecs(strings.Split(strings.TrimSpace(specs), "\n"), r)
	common, err := g.run(c, repo, "rev-parse", "--git-common-dir")
	if err != nil {
		return err
	}
	gitDir := strings.TrimSpace(common)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(repo, gitDir)
	}
	objects := filepath.Join(gitDir, "objects")
	if fi, err := os.Stat(objects); err != nil || !fi.IsDir() {
		return errors.New("the repository has no object store")
	}
	format := "sha1"
	if out, err := g.run(c, repo, "rev-parse", "--show-object-format"); err == nil && strings.TrimSpace(out) == "sha256" {
		format = "sha256"
	}

	tmp, err := os.MkdirTemp("", "collie-fetch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if _, err := runEnv(c, tmp, nil, "init", "-q", "--bare", "--template=", "--object-format="+format, tmp); err != nil {
		return err
	}
	// A shallow clone's boundary, so that the fetch doesn't look for
	// commits that were never there. (A fetch that would move it fails:
	// none is asked to.)
	if ids := shallowOf(gitDir); ids != "" {
		if err := os.WriteFile(filepath.Join(tmp, "shallow"), []byte(ids), 0o600); err != nil {
			return err
		}
	}
	tenv := []string{"GIT_DIR=" + tmp, "GIT_OBJECT_DIRECTORY=" + objects}
	prefix := "refs/remotes/" + r + "/"
	// What repo has of the remote already, so that only what is new
	// comes (the objects are there).
	have, _ := listRefs(c, g, repo, prefix)
	var seed strings.Builder
	for ref, id := range have {
		if validRev(ref) {
			fmt.Fprintf(&seed, "update %s %s\n", ref, id)
		}
	}
	if seed.Len() > 0 {
		_ = runInputEnv(c, tmp, tenv, seed.String(), "update-ref", "--stdin")
	}
	args := append(slices.Clone(fetchGuard), "fetch", "-q", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules", "--", src)
	fenv := append(append(append([]string{}, env...), tenv...), "GIT_ASKPASS=", "SSH_ASKPASS=")
	if _, err := runEnv(c, tmp, fenv, append(args, refspecs...)...); err != nil {
		return err
	}
	got, _ := listRefsEnv(c, tmp, tenv, prefix)
	var in strings.Builder
	for ref, id := range got {
		if have[ref] != id && validRev(ref) && strings.HasPrefix(ref, prefix) {
			fmt.Fprintf(&in, "update %s %s\n", ref, id)
		}
	}
	if in.Len() == 0 {
		return nil
	}
	return g.runInput(c, repo, in.String(), "update-ref", "--stdin")
}

// shallowOf reads the commits a shallow repository's history stops at
// (its shallow file), "" if it has none.
func shallowOf(gitDir string) string {
	f, err := os.OpenFile(filepath.Join(gitDir, "shallow"), os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(f, 16<<20))
	var out strings.Builder
	for _, line := range strings.Split(string(b), "\n") {
		if isCommitID(line) {
			out.WriteString(line + "\n")
		}
	}
	return out.String()
}

// fetchGuard is what Collie's own fetch runs with, over its own
// repository's configuration (and the user's): no hooks, no gc or
// maintenance afterwards, no submodules, no refs of the object store's
// alternates told to the remote (core.alternateRefsCommand runs a
// command: its prefixes match nothing instead), and only the transports
// that run no command of the URL's choosing.
var fetchGuard = []string{
	"-c", "core.hooksPath=/dev/null",
	"-c", "core.fsmonitor=false",
	"-c", "gc.auto=0",
	"-c", "maintenance.auto=false",
	"-c", "fetch.writeCommitGraph=false",
	"-c", "fetch.recurseSubmodules=false",
	"-c", "submodule.recurse=false",
	"-c", "core.alternateRefsPrefixes=refs/collie/none/",
	"-c", "protocol.allow=never",
	"-c", "protocol.https.allow=always",
	"-c", "protocol.ssh.allow=always",
	"-c", "protocol.file.allow=always",
}

// helperRe is git's "<transport>::<address>", which runs
// git-remote-<transport>.
var helperRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*::`)

// fetchURL checks a remote's URL for Collie's fetch: https, ssh (also as
// user@host:path) or a local path (made absolute from repo); nothing that
// names a command or a transport helper.
func fetchURL(u, repo string) (string, error) {
	if u == "" {
		return "", errors.New("the remote has no URL")
	}
	for _, ch := range u {
		if ch < ' ' || ch == 0x7f {
			return "", errors.New("the remote's URL isn't one line")
		}
	}
	if strings.HasPrefix(u, "-") || helperRe.MatchString(u) {
		return "", errors.New("the remote's URL isn't one Collie fetches from")
	}
	if scheme, _, ok := strings.Cut(u, "://"); ok {
		switch strings.ToLower(scheme) {
		case "https", "ssh", "git+ssh", "ssh+git", "file":
		default:
			return "", fmt.Errorf("Collie fetches only over https, ssh or from a local path, not %s://", scheme)
		}
		if p, err := url.Parse(u); err != nil || (p.Scheme != "file" && p.Host == "") {
			return "", errors.New("the remote's URL doesn't parse")
		}
		return u, nil
	}
	if filepath.IsAbs(u) {
		return u, nil
	}
	// user@host:path (ssh) has a colon before any slash; anything else
	// is a path, relative to the repository.
	if i := strings.IndexByte(u, ':'); i > 0 && !strings.Contains(u[:i], "/") {
		return u, nil
	}
	return filepath.Join(repo, u), nil
}

// fetchRefspecs keeps the refspecs that map the remote's branches to its
// tracking refs (refs/remotes/<r>/), git's default if none does.
func fetchRefspecs(specs []string, r string) []string {
	var out []string
	for _, s := range specs {
		src, dst, ok := strings.Cut(strings.TrimPrefix(s, "+"), ":")
		if !ok || !strings.HasPrefix(src, "refs/heads/") || !strings.HasPrefix(dst, "refs/remotes/"+r+"/") ||
			!validRev(src) || !validRev(dst) || strings.Contains(dst, ":") ||
			strings.Count(src, "*") != strings.Count(dst, "*") || strings.Count(src, "*") > 1 {
			continue
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		out = []string{"+refs/heads/*:refs/remotes/" + r + "/*"}
	}
	return out
}

// listRefsEnv is listRefs in the repository env points at.
func listRefsEnv(c context.Context, dir string, env []string, patterns ...string) (map[string]string, error) {
	out, err := runEnv(c, dir, env, append([]string{"for-each-ref", "--format=%(objectname) %(refname)"}, patterns...)...)
	refs := map[string]string{}
	if err != nil {
		return refs, err
	}
	for _, line := range strings.Split(out, "\n") {
		id, ref, ok := strings.Cut(line, " ")
		if ok && isCommitID(id) {
			refs[ref] = id
		}
	}
	return refs, nil
}
