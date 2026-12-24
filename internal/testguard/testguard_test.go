package testguard

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The guard sees a sign-in written, made or removed where it watches,
// also when it is written through a link, and nothing where nothing
// changed.
func TestChanged(t *testing.T) {
	home := t.TempDir()
	auth := filepath.Join(home, ".codex-auth", "auth.json")
	os.MkdirAll(filepath.Dir(auth), 0o700)
	os.WriteFile(auth, []byte("{}"), 0o600)
	places := Under(home)
	before := Snapshot(places...)
	if d := Changed(before, Snapshot(places...)); len(d) != 0 {
		t.Fatalf("nothing changed, yet: %v", d)
	}

	// Written through a link elsewhere (a test home's ~/.codex/auth.json).
	elsewhere := t.TempDir()
	link := filepath.Join(elsewhere, "auth.json")
	if err := os.Symlink(auth, link); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	os.WriteFile(link, []byte(`{"auth_mode":"apikey"}`), 0o600)
	os.Chtimes(link, later, later)
	if d := Changed(before, Snapshot(places...)); !slices.Contains(d, "changed "+auth) {
		t.Errorf("a write through a link went unseen: %v", d)
	}

	before = Snapshot(places...)
	made := filepath.Join(home, ".opencode-auth", "auth.json")
	os.MkdirAll(filepath.Dir(made), 0o700)
	os.WriteFile(made, []byte("{}"), 0o600)
	os.Remove(auth)
	d := Changed(before, Snapshot(places...))
	if !slices.Contains(d, "made "+made) || !slices.Contains(d, "removed "+auth) {
		t.Errorf("changes = %v", d)
	}
}

// Its folder's name is short enough for the tests' Unix sockets on macOS
// (a socket path of TestAWSCredentialsOverTheToolsSocket took 105 bytes
// with os.MkdirTemp's name, 104 at most).
func TestShortTemp(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	seen := map[string]bool{}
	for range 50 {
		dir, err := shortTemp()
		if err != nil {
			t.Fatal(err)
		}
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			t.Fatalf("%s: %v %v", dir, fi, err)
		}
		if n := len(filepath.Base(dir)); n > 5 || seen[dir] || filepath.Dir(dir) != os.TempDir() {
			t.Fatalf("%s (%d bytes, again %v)", dir, n, seen[dir])
		}
		seen[dir] = true
	}
}
