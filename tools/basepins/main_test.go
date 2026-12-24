package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

// serve answers with what files has at a path; "→ /x" redirects.
func serve(t *testing.T, files map[string]string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if to, is := strings.CutPrefix(body, "→ "); is {
			http.Redirect(w, r, to, http.StatusFound)
		} else if !ok {
			http.NotFound(w, r)
		} else {
			fmt.Fprint(w, body)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// The pins in the Containerfile are ones this tool can move, and moving one
// changes nothing else.
func TestPins(t *testing.T) {
	b, err := os.ReadFile("../../" + containerfile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, x := range tools {
		have, err := x.pinned(text)
		if err != nil {
			t.Error(err)
			continue
		}
		if !versionRe.MatchString(have.version) || len(have.sums) > 1 && have.sums[0] == have.sums[1] {
			t.Errorf("%s: pinned %+v", x.name, have)
		}
		next := pin{"9.10.11", nil}
		for i := range x.sums {
			next.sums = append(next.sums, strings.Repeat(string(rune('a'+i)), 64))
		}
		moved := x.repin(text, next)
		if got, err := x.pinned(moved); err != nil || !reflect.DeepEqual(got, next) {
			t.Errorf("%s: moved to %+v, %v", x.name, got, err)
		}
		for _, other := range tools {
			was, _ := other.pinned(text)
			if got, err := other.pinned(moved); other.name != x.name && (err != nil || !reflect.DeepEqual(got, was)) {
				t.Errorf("moving %s: %s is %+v, %v", x.name, other.name, got, err)
			}
		}
		if x.repin(moved, have) != text {
			t.Errorf("moving %s changed more than its pin", x.name)
		}
	}
}

func TestGitHubCLI(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	url := serve(t, map[string]string{
		"/latest": "→ /tag/v9.10.11",
		"/download/v9.10.11/gh_9.10.11_checksums.txt": "→ /file", // (GitHub's files are on another host)
		"/file": a + "  gh_9.10.11_linux_amd64.deb\n" + b + "  gh_9.10.11_linux_amd64.rpm\n" + b + "  gh_9.10.11_linux_arm64.deb\n",
		"/download/v9.10.12/gh_9.10.12_checksums.txt": a + "  gh_9.10.12_linux_amd64.deb\n",
	})
	gh := ghReleases{url}
	if v, err := gh.latest(); err != nil || v != "9.10.11" {
		t.Errorf("latest: %q, %v", v, err)
	}
	if p, err := gh.pin("9.10.11"); err != nil || !reflect.DeepEqual(p, []string{a, b}) {
		t.Errorf("pin: %+v, %v", p, err)
	}
	for _, v := range []string{"9.10.12", "9.10.13"} { // without arm64; no such release
		if p, err := gh.pin(v); err == nil {
			t.Errorf("%s: %+v", v, p)
		}
	}
	if v, err := (ghReleases{url + "/none"}).latest(); err == nil {
		t.Errorf("latest of nothing: %q", v)
	}
}

// testdata has a release's checksums, signed with a key made for this test
// (and thrown away), and that key's public half.
func TestNode(t *testing.T) {
	data := func(name string) string {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	sums, sig := data("SHASUMS256.txt"), data("SHASUMS256.txt.sig")
	url := serve(t, map[string]string{
		"/index.json": `[{"version":"v27.0.0","lts":false},{"version":"v24.30.0","lts":"Krypton"},{"version":"v26.9.1","lts":"Lithium"},
			{"version":"v26.15.1","lts":"Lithium"},{"version":"v26.2.0","lts":false}]`,
		"/v26.15.1/SHASUMS256.txt":     sums,
		"/v26.15.1/SHASUMS256.txt.sig": sig,
		"/v26.15.2/SHASUMS256.txt":     strings.Replace(sums, "aaaa", "aaab", 1),
		"/v26.15.2/SHASUMS256.txt.sig": sig,
		"/v26.15.3/SHASUMS256.txt":     sums,
		"/keys":                        data("release-key.gpg"),
	})
	node := nodeReleases{url, url + "/keys"}
	if v, err := node.latest(); err != nil || v != "26.15.1" {
		t.Errorf("latest: %q, %v", v, err)
	}
	if v, err := (nodeReleases{url + "/none", ""}).latest(); err == nil {
		t.Errorf("latest of nothing: %q", v)
	}
	if _, err := exec.LookPath("gpgv"); err != nil {
		t.Skip("needs gpgv")
	}
	p, err := node.pin("26.15.1")
	if err != nil || !reflect.DeepEqual(p, []string{strings.Repeat("a", 64), strings.Repeat("b", 64)}) {
		t.Errorf("pin: %q, %v", p, err)
	}
	if p, err := node.pin("26.15.2"); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Errorf("changed after signing: %q, %v", p, err)
	}
	for _, v := range []string{"26.15.3", "26.15.4"} { // not signed; no such release
		if p, err := node.pin(v); err == nil {
			t.Errorf("%s: %q", v, p)
		}
	}
}

func TestNpm(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	// version is what the registry says of a version of tgz, signed as of.
	version := func(v, of, tgz string) string {
		sum := sha512.Sum512([]byte(tgz))
		integrity := "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
		signed := sha256.Sum256([]byte("npm@" + of + ":" + integrity))
		sig, err := ecdsa.SignASN1(rand.Reader, key, signed[:])
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"version":%q,"dist":{"integrity":%q,"signatures":[{"sig":"AAAA"},{"sig":%q}]}}`, v, integrity, base64.StdEncoding.EncodeToString(sig))
	}
	url := serve(t, map[string]string{
		"/npm/latest":           version("12.2.3", "12.2.3", "npm"),
		"/npm/12.2.3":           version("12.2.3", "12.2.3", "npm"),
		"/npm/-/npm-12.2.3.tgz": "npm",
		"/npm/12.2.4":           version("12.2.4", "12.2.4", "npm"),
		"/npm/-/npm-12.2.4.tgz": "something else",
		"/npm/12.2.5":           version("12.2.5", "12.2.3", "npm"),
		"/npm/-/npm-12.2.5.tgz": "npm",
	})
	npm := npmRegistry{url, base64.StdEncoding.EncodeToString(der)}
	if v, err := npm.latest(); err != nil || v != "12.2.3" {
		t.Errorf("latest: %q, %v", v, err)
	}
	if p, err := npm.pin("12.2.3"); err != nil || !reflect.DeepEqual(p, []string{fmt.Sprintf("%x", sha256.Sum256([]byte("npm")))}) {
		t.Errorf("pin: %q, %v", p, err)
	}
	for _, v := range []string{"12.2.4", "12.2.5", "12.2.6"} { // another package; signed as another version; no such release
		if p, err := npm.pin(v); err == nil {
			t.Errorf("%s: %q", v, p)
		}
	}
	if p, err := (npmRegistry{url, npmKey}).pin("12.2.3"); err == nil {
		t.Errorf("signed with another key: %q", p)
	}
}
