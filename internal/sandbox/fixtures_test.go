package sandbox

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The fixtures that write homes and sign-ins for tests do it inside the
// test's data folder, through an os.Root: a link that leaves it is refused,
// never followed. The links Collie makes in a home point where a container
// mounts the sign-ins (/home/agent/.codex-auth/auth.json…), and on a
// machine where that path is real, a write through one would land in a
// real sign-in (see package testguard, which watches those places too).

// inData is path (in the manager's data folder) relative to it, or an
// error if it lies outside.
func inData(m *Manager, path string) (string, error) {
	rel, err := filepath.Rel(m.cfg.DataDir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
		return "", errors.New("outside the test's data folder: " + path)
	}
	return rel, nil
}

func dataRoot(m *Manager) (*os.Root, error) { return os.OpenRoot(m.cfg.DataDir) }

// writeData writes data at path, in the data folder; through a link only
// if it stays inside.
func writeData(m *Manager, path, data string) error {
	rel, err := inData(m, path)
	if err != nil {
		return err
	}
	root, err := dataRoot(m)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
		return err
	}
	return root.WriteFile(rel, []byte(data), 0o600)
}

// plantData puts a regular file at path, in the data folder, in place of
// whatever is there (a link is removed, never followed), written at mod.
func plantData(m *Manager, path, data string, mod time.Time) error {
	rel, err := inData(m, path)
	if err != nil {
		return err
	}
	root, err := dataRoot(m)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
		return err
	}
	if err := root.Remove(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return root.Chtimes(rel, mod, mod)
}

// readData reads path, in the data folder ("" if nothing is there); a
// link that leaves it is an error.
func readData(m *Manager, path string) (string, error) {
	rel, err := inData(m, path)
	if err != nil {
		return "", err
	}
	root, err := dataRoot(m)
	if err != nil {
		return "", err
	}
	defer root.Close()
	b, err := root.ReadFile(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}

func readHome(t *testing.T, m *Manager, projectID, name string) string {
	t.Helper()
	s, err := readData(m, filepath.Join(m.HomeDir(projectID, "u1"), name))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func writeHome(t *testing.T, m *Manager, projectID, name, data string) {
	t.Helper()
	if err := writeData(m, filepath.Join(m.HomeDir(projectID, "u1"), name), data); err != nil {
		t.Fatal(err)
	}
}

// plantHome is what an agent does in its home once a link Collie made
// there is gone: a file of its own in its place.
func plantHome(t *testing.T, m *Manager, projectID, name, data string, mod time.Time) {
	t.Helper()
	if err := plantData(m, filepath.Join(m.HomeDir(projectID, "u1"), name), data, mod); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, m *Manager, path, data string) {
	t.Helper()
	if err := writeData(m, path, data); err != nil {
		t.Fatal(err)
	}
}

// The fixtures refuse what would take them out of the test's data
// folder: a link Collie made in a home (to where a container mounts the
// sign-ins), one to a file elsewhere, a folder linked elsewhere, a path
// outside. What is outside stays as it was.
func TestFixturesStayInside(t *testing.T) {
	m := newTestManager(t)
	if err := m.prepare(Spec{Project: projectWith("p0"), UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	home := m.HomeDir("p0", "u1")
	if target, _ := os.Readlink(filepath.Join(home, ".codex", "auth.json")); target != codexAuthLink {
		t.Fatalf("~/.codex/auth.json links to %q", target)
	}
	outside := filepath.Join(t.TempDir(), "real-auth.json")
	os.WriteFile(outside, []byte("REAL"), 0o600)
	os.Symlink(outside, filepath.Join(home, "elsewhere.json"))
	os.Symlink(filepath.Dir(outside), filepath.Join(home, "elsewhere-dir"))

	for _, name := range []string{".codex/auth.json", openCodeAuthName, "elsewhere.json", "elsewhere-dir/real-auth.json"} {
		if err := writeData(m, filepath.Join(home, name), "PLANTED"); err == nil {
			t.Errorf("wrote through ~/%s", name)
		}
		if _, err := readData(m, filepath.Join(home, name)); err == nil {
			t.Errorf("read through ~/%s", name)
		}
	}
	if err := plantData(m, filepath.Join(home, "elsewhere-dir/real-auth.json"), "PLANTED", time.Now()); err == nil {
		t.Error("planted through a folder linked elsewhere")
	}
	if err := writeData(m, outside, "PLANTED"); err == nil {
		t.Error("wrote outside the data folder")
	}
	// Planting replaces the link itself.
	if err := plantData(m, filepath.Join(home, "elsewhere.json"), "PLANTED", time.Now()); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(filepath.Join(home, "elsewhere.json")); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("planting kept the link: %v", err)
	}
	if b, _ := os.ReadFile(outside); string(b) != "REAL" {
		t.Errorf("the file outside became %q", b)
	}
}
