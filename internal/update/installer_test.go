package update

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// deploy/get.sh, the quick installer, checks the release signature itself
// (with openssl) before Collie is installed. It must trust the same keys
// and accept exactly what the release workflow signs.

func installerScript(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../deploy/get.sh")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallerTrustsTheReleaseKeys(t *testing.T) {
	m := regexp.MustCompile(`(?m)^keys="([^"]*)"$`).FindStringSubmatch(installerScript(t))
	if m == nil {
		t.Fatal(`deploy/get.sh has no keys="…" line`)
	}
	// (While the key is being replaced, get.sh may also have the old one:
	// the latest release is still signed with it. See docs/releasing.md.)
	got := strings.Fields(m[1])
	for _, k := range Keys() {
		if b64 := base64.StdEncoding.EncodeToString(k); !slices.Contains(got, b64) {
			t.Errorf("deploy/get.sh doesn't trust %s from internal/update/release.pub: add it to its keys", b64)
		}
	}
}

func TestInstallerVerifiesSignatures(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	out, err := exec.Command("openssl", "version").Output()
	if err != nil || !strings.HasPrefix(string(out), "OpenSSL ") || strings.HasPrefix(string(out), "OpenSSL 1.") {
		t.Skipf("needs OpenSSL 3 (have %q)", strings.TrimSpace(string(out)))
	}
	s := installerScript(t)
	start := strings.Index(s, "\nverify() {\n")
	end := strings.Index(s[start+1:], "\n}\n")
	if start < 0 || end < 0 {
		t.Fatal("no verify() in deploy/get.sh")
	}
	verify := s[start+1 : start+1+end+2]

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	release := func(t *testing.T, tag string) string {
		dir := t.TempDir()
		bin := []byte("collie binary")
		sums := fmt.Sprintf("%x  collie-linux-amd64\n%x  collie-linux-arm64\n", sha256.Sum256(bin), sha256.Sum256([]byte("other")))
		for name, b := range map[string][]byte{
			"collie-linux-amd64": bin,
			"SHA256SUMS":         []byte(sums),
			"SHA256SUMS.sig":     Sign(priv, tag, []byte(sums)),
		} {
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	// run reports whether verify accepted the release; anything other than
	// a plain rejection (exit status 1) fails the test.
	run := func(t *testing.T, keys []ed25519.PublicKey, dir, tag string) bool {
		var ks []string
		for _, k := range keys {
			ks = append(ks, base64.StdEncoding.EncodeToString(k))
		}
		cmd := exec.Command("bash", "-c", verify+"\n"+`keys="$1"; verify "$2" "$3" amd64`, "bash", strings.Join(ks, " "), dir, tag)
		out, err := cmd.CombinedOutput()
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
			return false
		}
		if err != nil || len(out) > 0 {
			t.Fatalf("verify: %v\n%s", err, out)
		}
		return true
	}

	t.Run("signed release", func(t *testing.T) {
		if !run(t, []ed25519.PublicKey{otherPub, pub}, release(t, "v1.2.3"), "v1.2.3") {
			t.Fatal("rejected a correctly signed release")
		}
	})
	t.Run("other tag", func(t *testing.T) {
		if run(t, []ed25519.PublicKey{pub}, release(t, "v1.2.3"), "v1.2.4") {
			t.Fatal("accepted the signature of v1.2.3 for v1.2.4")
		}
	})
	t.Run("unknown key", func(t *testing.T) {
		if run(t, []ed25519.PublicKey{otherPub}, release(t, "v1.2.3"), "v1.2.3") {
			t.Fatal("accepted a signature from a key it doesn't trust")
		}
	})
	t.Run("swapped binary", func(t *testing.T) {
		dir := release(t, "v1.2.3")
		if err := os.WriteFile(filepath.Join(dir, "collie-linux-amd64"), []byte("evil"), 0o644); err != nil {
			t.Fatal(err)
		}
		if run(t, []ed25519.PublicKey{pub}, dir, "v1.2.3") {
			t.Fatal("accepted a binary that doesn't match SHA256SUMS")
		}
	})
	t.Run("changed checksums", func(t *testing.T) {
		dir := release(t, "v1.2.3")
		sums := fmt.Sprintf("%x  collie-linux-amd64\n", sha256.Sum256([]byte("evil")))
		if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "collie-linux-amd64"), []byte("evil"), 0o644); err != nil {
			t.Fatal(err)
		}
		if run(t, []ed25519.PublicKey{pub}, dir, "v1.2.3") {
			t.Fatal("accepted checksums the signature doesn't cover")
		}
	})
	t.Run("no binary for this architecture", func(t *testing.T) {
		dir := release(t, "v1.2.3")
		sums := "\n"
		if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS.sig"), Sign(priv, "v1.2.3", []byte(sums)), 0o644); err != nil {
			t.Fatal(err)
		}
		if run(t, []ed25519.PublicKey{pub}, dir, "v1.2.3") {
			t.Fatal("accepted a release without a checksum for the binary")
		}
	})
}
