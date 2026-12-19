package gitutil

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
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
// (https, ssh, or a local path where Collie runs git on its own machine:
// in a container, a path could be the member's own repository, which
// isn't shared; as written, without rewrites) and its fetch refspecs
// (those that map branches to the remote's tracking refs). What the fetch
// brings goes into repo's own .git afterwards, by Collie (packs and loose
// refs, written through an os.Root of that folder): no hook runs, and no
// link in it leads the writes out (to the member's own repository or
// home, which their container has too).
func fetchRemote(c context.Context, repo, r string, env []string) error {
	if !validRev(r) || strings.ContainsAny(r, "/:") {
		return fmt.Errorf("can't fetch remote %q", r)
	}
	g := guard(c, repo)
	urls, _ := g.run(c, repo, "config", "--get-all", "remote."+r+".url")
	first, _, _ := strings.Cut(urls, "\n")
	src, err := fetchURL(strings.TrimSpace(first), repo, !inContainer.Load() || pathRemotesInContainer)
	if err != nil {
		return fmt.Errorf("can't fetch %s: %w", r, err)
	}
	specs, _ := g.run(c, repo, "config", "--get-all", "remote."+r+".fetch")
	refspecs := fetchRefspecs(strings.Split(strings.TrimSpace(specs), "\n"), r)
	root, gitDir, err := ownGitDir(c, g, repo)
	if err != nil {
		return err
	}
	defer root.Close()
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
	// The repository's objects, read for what it has already (so that
	// only what is new comes), but not written to.
	if err := os.WriteFile(filepath.Join(tmp, "objects", "info", "alternates"), []byte(filepath.Join(gitDir, "objects")+"\n"), 0o600); err != nil {
		return err
	}
	// A shallow clone's boundary, so that the fetch doesn't look for
	// commits that were never there. (A fetch that would move it fails:
	// none is asked to.)
	if ids := shallowOf(root); ids != "" {
		if err := os.WriteFile(filepath.Join(tmp, "shallow"), []byte(ids), 0o600); err != nil {
			return err
		}
	}
	tenv := []string{"GIT_DIR=" + tmp}
	prefix := "refs/remotes/" + r + "/"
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
	refs := map[string]string{}
	for ref, id := range got {
		if have[ref] != id && validRev(ref) && strings.HasPrefix(ref, prefix) {
			refs[ref] = id
		}
	}
	if len(refs) == 0 {
		return nil
	}
	if err := copyPacks(filepath.Join(tmp, "objects", "pack"), root); err != nil {
		return err
	}
	return writeRefs(root, refs)
}

// inContainer: this process is `collie git-helper` in a container
// (ServeHelper), where a remote that is a path on this machine is refused.
var inContainer atomic.Bool

// pathRemotesInContainer lets tests that run the helper in-process fetch
// from the folders they use as remotes.
var pathRemotesInContainer bool

// ownGitDir opens repo's own git folder, the only place Collie's fetch
// writes to: its .git folder (not a .git file or commondir pointing
// elsewhere, nor a link), or repo itself when bare. Its objects folder
// must be one of its own too, and its refs in files (reftable isn't
// written here).
func ownGitDir(c context.Context, g guarded, repo string) (*os.Root, string, error) {
	common, err := g.run(c, repo, "rev-parse", "--git-common-dir")
	if err != nil {
		return nil, "", err
	}
	gitDir := strings.TrimSpace(common)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(repo, gitDir)
	}
	gitDir = filepath.Clean(gitDir)
	switch {
	case gitDir == filepath.Join(filepath.Clean(repo), ".git"):
		rr, err := os.OpenRoot(repo)
		if err != nil {
			return nil, "", err
		}
		fi, err := rr.Lstat(".git")
		rr.Close()
		if err != nil || !fi.IsDir() {
			return nil, "", errors.New("the repository's .git isn't a folder of its own")
		}
	case gitDir == filepath.Clean(repo) && isBare(repo):
	default:
		return nil, "", errors.New("the repository's git folder is elsewhere")
	}
	root, err := os.OpenRoot(gitDir)
	if err != nil {
		return nil, "", err
	}
	if fi, err := root.Lstat("objects"); err != nil || !fi.IsDir() {
		root.Close()
		return nil, "", errors.New("the repository's objects aren't in a folder of its own")
	}
	if _, err := root.Lstat("reftable"); err == nil {
		root.Close()
		return nil, "", errors.New("Collie doesn't fetch into a repository whose refs are in a reftable")
	}
	return root, gitDir, nil
}

// copyPacks puts the packs the fetch wrote into the repository (root),
// each file written anew and renamed into place, its index last: git
// finds a pack by it.
func copyPacks(from string, root *os.Root) error {
	ents, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range ents {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), "pack-") && !strings.HasSuffix(e.Name(), ".keep") {
			names = append(names, e.Name())
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Compare(boolInt(strings.HasSuffix(a, ".idx")), boolInt(strings.HasSuffix(b, ".idx")))
	})
	if len(names) > 0 {
		if err := root.MkdirAll(filepath.Join("objects", "pack"), 0o755); err != nil {
			return err
		}
	}
	for _, n := range names {
		dst := filepath.Join("objects", "pack", n)
		if _, err := root.Lstat(dst); err == nil {
			continue // there already
		}
		if err := copyInto(filepath.Join(from, n), root, dst, 0o444); err != nil {
			return err
		}
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func copyInto(src string, root *os.Root, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := filepath.Join(filepath.Dir(dst), "tmp_collie_"+filepath.Base(dst))
	_ = root.Remove(tmp)
	out, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, werr := io.Copy(out, in)
	if cerr := out.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = root.Rename(tmp, dst)
	}
	if werr != nil {
		_ = root.Remove(tmp)
	}
	return werr
}

// writeRefs sets refs (the remote's tracking refs) in the repository
// (root) as loose refs, with git's lock files: written to ref.lock, made
// only if no one else holds it, then renamed into place.
func writeRefs(root *os.Root, refs map[string]string) error {
	var errs []error
	for _, ref := range slices.Sorted(maps.Keys(refs)) {
		if err := root.MkdirAll(filepath.Dir(ref), 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		lock := ref + ".lock"
		f, err := root.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s is being changed: %w", ref, err))
			continue
		}
		_, werr := f.WriteString(refs[ref] + "\n")
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = root.Rename(lock, ref)
		}
		if werr != nil {
			_ = root.Remove(lock)
			errs = append(errs, werr)
		}
	}
	return errors.Join(errs...)
}

// shallowOf reads the commits a shallow repository's history stops at
// (its shallow file), "" if it has none.
func shallowOf(root *os.Root) string {
	f, err := root.OpenFile("shallow", os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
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
	// A pack, however little comes (copyPacks takes packs).
	"-c", "fetch.unpackLimit=1",
	"-c", "transfer.unpackLimit=1",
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
// user@host:path) or, with paths, a local path (made absolute from repo);
// nothing that names a command or a transport helper.
func fetchURL(u, repo string, paths bool) (string, error) {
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
		case "https", "ssh", "git+ssh", "ssh+git":
		case "file":
			if !paths {
				return "", errLocalRemote
			}
		default:
			return "", fmt.Errorf("Collie fetches only over https, ssh or from a local path, not %s://", scheme)
		}
		if p, err := url.Parse(u); err != nil || (p.Scheme != "file" && p.Host == "") {
			return "", errors.New("the remote's URL doesn't parse")
		}
		return u, nil
	}
	// user@host:path (ssh) has a colon before any slash; anything else
	// is a path, relative to the repository.
	if i := strings.IndexByte(u, ':'); i > 0 && !strings.Contains(u[:i], "/") && !filepath.IsAbs(u) {
		return u, nil
	}
	if !paths {
		return "", errLocalRemote
	}
	if filepath.IsAbs(u) {
		return u, nil
	}
	return filepath.Join(repo, u), nil
}

var errLocalRemote = errors.New("in a container, Collie doesn't fetch from a path: the remote is a folder on this machine, which may be a member's own")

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
