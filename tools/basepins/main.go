// Command basepins keeps what the agent image's base takes from others'
// releases current: GitHub CLI, Node.js and npm. Their versions and the
// SHA-256 of what is downloaded are pinned in the base's Containerfile, and
// nothing changes them by itself.
//
//	go run ./tools/basepins               pin the latest of each (mise run update-base)
//	go run ./tools/basepins node          of that one
//	go run ./tools/basepins gh 2.108.0    pin that version
//	go run ./tools/basepins -check        say which have a newer one
//
// `mise run release-notes`, which comes before every tag, ends with -check.
// That only tells: it never fails, whatever the others' servers answer. What
// to look at before a new version goes in is in docs/releasing.md.
package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const containerfile = "internal/sandbox/image/base/Containerfile"

var versionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// A tool is one of the pinned: its lines in the Containerfile, and where
// its releases are.
type tool struct {
	name  string   // in the Containerfile, and to this command
	title string   // to people
	sums  []string // the names its checksums have in the Containerfile
	from  source
}

type source interface {
	latest() (string, error)
	// pin gives the SHA-256 of a version's files, in the order of
	// tool.sums, having checked what the releaser signed.
	pin(version string) ([]string, error)
}

var tools = []tool{
	{"gh", "GitHub CLI", []string{"amd64", "arm64"}, ghReleases{"https://github.com/cli/cli/releases"}},
	{"node", "Node.js", []string{"amd64", "arm64"}, nodeReleases{"https://nodejs.org/dist", "https://github.com/nodejs/release-keys/raw/HEAD/gpg/pubring.kbx"}},
	{"npm", "npm", []string{"tgz"}, npmRegistry{"https://registry.npmjs.org", npmKey}},
}

// A pin is a version and its checksums.
type pin struct {
	version string
	sums    []string
}

// lines are the Containerfile's lines that hold the pin.
func (t tool) lines(p pin) string {
	s := t.name + "=" + p.version + " \\\n"
	for i, name := range t.sums {
		s += "    && " + name + "=" + p.sums[i] + " \\\n"
	}
	return s
}

func (t tool) re() *regexp.Regexp {
	s := `\b` + t.name + `=([0-9.]+) \\\n`
	for _, name := range t.sums {
		s += `    && ` + name + `=([0-9a-f]{64}) \\\n`
	}
	return regexp.MustCompile(s)
}

func (t tool) pinned(text string) (pin, error) {
	m := t.re().FindAllStringSubmatch(text, -1)
	if len(m) != 1 {
		return pin{}, fmt.Errorf("found %d pins of %s, want one", len(m), t.title)
	}
	return pin{m[0][1], m[0][2:]}, nil
}

func (t tool) repin(text string, p pin) string {
	return t.re().ReplaceAllLiteralString(text, t.lines(p))
}

// ghReleases is where GitHub CLI's releases are.
type ghReleases struct{ url string }

// latest is asked of the website: the API takes few requests without a token.
func (g ghReleases) latest() (string, error) {
	c := http.Client{Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Head(g.url + "/latest")
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	v := strings.TrimPrefix(path.Base(resp.Header.Get("Location")), "v")
	if !versionRe.MatchString(v) {
		return "", fmt.Errorf("%s/latest: %s, to %q", g.url, resp.Status, resp.Header.Get("Location"))
	}
	return v, nil
}

func (g ghReleases) pin(version string) ([]string, error) {
	url := fmt.Sprintf("%s/download/v%s/gh_%s_checksums.txt", g.url, version, version)
	b, err := get(url)
	if err != nil {
		return nil, err
	}
	return sumsOf(url, b, "gh_"+version+"_linux_amd64.deb", "gh_"+version+"_linux_arm64.deb")
}

// nodeReleases is where Node.js's releases are, and the keyring of the
// people who sign them.
type nodeReleases struct{ url, keys string }

// latest is the newest LTS version.
func (n nodeReleases) latest() (string, error) {
	b, err := get(n.url + "/index.json")
	if err != nil {
		return "", err
	}
	var all []struct {
		Version string
		LTS     any // its name, or false
	}
	if err := json.Unmarshal(b, &all); err != nil {
		return "", err
	}
	best := ""
	for _, r := range all {
		v := strings.TrimPrefix(r.Version, "v")
		if _, lts := r.LTS.(string); lts && versionRe.MatchString(v) && (best == "" || newer(v, best)) {
			best = v
		}
	}
	if best == "" {
		return "", errors.New(n.url + "/index.json: no LTS version")
	}
	return best, nil
}

func (n nodeReleases) pin(version string) ([]string, error) {
	url := n.url + "/v" + version + "/SHASUMS256.txt"
	b, err := get(url)
	if err != nil {
		return nil, err
	}
	sig, err := get(url + ".sig")
	if err != nil {
		return nil, err
	}
	keys, err := get(n.keys)
	if err != nil {
		return nil, err
	}
	if err := gpgv(keys, sig, b); err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	return sumsOf(url, b, "node-v"+version+"-linux-x64.tar.xz", "node-v"+version+"-linux-arm64.tar.xz")
}

// gpgv checks a signature against a keyring.
func gpgv(keys, sig, signed []byte) error {
	dir, err := os.MkdirTemp("", "basepins-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := func(name string) string { return filepath.Join(dir, name) }
	for name, b := range map[string][]byte{"keys": keys, "sig": sig, "signed": signed} {
		if err := os.WriteFile(file(name), b, 0o600); err != nil {
			return err
		}
	}
	out, err := exec.Command("gpgv", "--keyring", file("keys"), file("sig"), file("signed")).CombinedOutput()
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("checking its signature needs gpgv, which comes with GnuPG")
	} else if err != nil {
		return fmt.Errorf("its signature doesn't hold: %s", bytes.TrimSpace(out))
	}
	return nil
}

// npmKey is the key npm's registry signs packages with. It is here, not
// asked of the registry, so that the registry can't vouch for itself. When
// npm replaces it, pinning fails until the new one is here: from
// https://registry.npmjs.org/-/npm/v1/keys, compared with what `npm audit
// signatures` trusts (registry.npmjs.org/keys.json under ~/.npm/_tuf, which
// comes from Sigstore).
const npmKey = "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEY6Ya7W++7aUPzvMTrezH6Ycx3c+HOKYCcNGybJZSCJq/fd7Qa8uuAKtdIkUQtQiEKERhAmE5lMMJhP8OkDOa2g=="

type npmRegistry struct{ url, key string }

type npmVersion struct {
	Version string
	Dist    struct {
		Integrity, Tarball string
		Signatures         []struct{ Sig string }
	}
}

func (n npmRegistry) version(v string) (npmVersion, error) {
	var m npmVersion
	b, err := get(n.url + "/npm/" + v)
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err == nil && !versionRe.MatchString(m.Version) {
		err = fmt.Errorf("%s/npm/%s: version %q", n.url, v, m.Version)
	}
	return m, err
}

func (n npmRegistry) latest() (string, error) {
	m, err := n.version("latest")
	return m.Version, err
}

func (n npmRegistry) pin(version string) ([]string, error) {
	m, err := n.version(version)
	if err != nil {
		return nil, err
	}
	der, err := base64.StdEncoding.DecodeString(n.key)
	if err != nil {
		return nil, err
	}
	key, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, err
	}
	signed := sha256.Sum256([]byte("npm@" + version + ":" + m.Dist.Integrity))
	good := false
	for _, s := range m.Dist.Signatures {
		sig, err := base64.StdEncoding.DecodeString(s.Sig)
		good = good || err == nil && ecdsa.VerifyASN1(key.(*ecdsa.PublicKey), signed[:], sig)
	}
	if !good {
		return nil, fmt.Errorf("npm %s: no signature of the registry's that holds", version)
	}
	// Where the Containerfile gets it.
	tgz, err := get(n.url + "/npm/-/npm-" + version + ".tgz")
	if err != nil {
		return nil, err
	}
	sum := sha512.Sum512(tgz)
	if got := "sha512-" + base64.StdEncoding.EncodeToString(sum[:]); got != m.Dist.Integrity {
		return nil, fmt.Errorf("npm %s: the package is %s, the registry signed %s", version, got, m.Dist.Integrity)
	}
	return []string{fmt.Sprintf("%x", sha256.Sum256(tgz))}, nil
}

func get(url string) ([]byte, error) {
	resp, err := (&http.Client{Timeout: time.Minute}).Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

// sumsOf finds files' checksums in what sha256sum wrote.
func sumsOf(url string, list []byte, files ...string) ([]string, error) {
	sums := map[string]string{}
	for line := range strings.Lines(string(list)) {
		if f := strings.Fields(line); len(f) == 2 && len(f[0]) == 64 {
			sums[f[1]] = f[0]
		}
	}
	var out []string
	for _, f := range files {
		if sums[f] == "" {
			return nil, fmt.Errorf("%s: no checksum of %s", url, f)
		}
		out = append(out, sums[f])
	}
	return out, nil
}

// newer says whether version a comes after b.
func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range x {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

func main() {
	check := flag.Bool("check", false, "only say which have a newer version")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: basepins [-check | gh|node|npm [version]]")
	}
	flag.Parse()
	these := tools
	if name := flag.Arg(0); name != "" {
		these = nil
		for _, t := range tools {
			if t.name == name {
				these = []tool{t}
			}
		}
	}
	if len(these) == 0 || flag.NArg() > 2 || *check && flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	failed := false
	for _, t := range these {
		if *check {
			t.say()
		} else if err := t.update(flag.Arg(1)); err != nil {
			fmt.Fprintf(os.Stderr, "basepins: %s: %v\n", t.name, err)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}

func (t tool) say() {
	b, err := os.ReadFile(containerfile)
	if err == nil {
		var have pin
		if have, err = t.pinned(string(b)); err == nil {
			var latest string
			if latest, err = t.from.latest(); err == nil && latest != have.version {
				fmt.Printf("\n%s %s is out; the agent image has %s. `mise run update-base %s` takes it in, for a pull request of its own (docs/releasing.md).\n", t.title, latest, have.version, t.name)
			}
		}
	}
	if err != nil {
		fmt.Printf("\nCouldn't tell whether the agent image's %s is the latest: %v\n", t.title, err)
	}
}

func (t tool) update(version string) error {
	b, err := os.ReadFile(containerfile)
	if err != nil {
		return err
	}
	have, err := t.pinned(string(b))
	if err != nil {
		return fmt.Errorf("%s: %w", containerfile, err)
	}
	if version == "" {
		if version, err = t.from.latest(); err != nil {
			return err
		}
	} else if version = strings.TrimPrefix(version, "v"); !versionRe.MatchString(version) {
		return errors.New("not a version: " + version)
	}
	sums, err := t.from.pin(version)
	if err != nil {
		return err
	}
	want := pin{version, sums}
	if t.lines(want) == t.lines(have) {
		fmt.Printf("the agent image already has %s %s\n", t.title, version)
		return nil
	}
	if err := os.WriteFile(containerfile, []byte(t.repin(string(b), want)), 0o644); err != nil {
		return err
	}
	fmt.Printf("%s %s → %s in %s. Before the pull request, see “What the agent image takes from others” in docs/releasing.md.\n", t.title, have.version, version, containerfile)
	return nil
}
