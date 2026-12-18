// Package testguard keeps a package's tests from writing where people's
// credentials are: tests that make container homes, links and sign-in
// files run as if in a container, and the links Collie makes in a home
// point to absolute paths there (/home/agent/.codex-auth/auth.json, say).
// Run where those paths are real (Collie's own agents run tests in such a
// container, with the owner's sign-ins mounted there), a test that writes
// through such a link writes into a real sign-in.
//
// Run gives the tests a HOME and TMPDIR of their own, and fails them if
// any of the watched places changed while they ran.
package testguard

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
)

// Credentials lists the places under a home where agents' and tools'
// sign-ins are kept (relative to it).
var Credentials = []string{
	".codex-auth", ".opencode-auth", ".codex/auth.json", ".local/share/opencode",
	".gemini/antigravity-cli", ".config/antigravity", ".claude/.credentials.json",
	".config/gh", ".aws", ".git-credentials", ".netrc", ".docker/config.json", ".npmrc",
}

// Under is the places of Credentials under each of homes.
func Under(homes ...string) []string {
	var out []string
	for _, h := range homes {
		if h == "" {
			continue
		}
		for _, c := range Credentials {
			out = append(out, filepath.Join(h, c))
		}
	}
	return out
}

// Run runs the tests (m.Run) with HOME and TMPDIR in a fresh temporary
// folder, and returns the exit code: 1 if they failed, or if any of the
// watched places (and the credentials under the HOME the tests were run
// with) changed while they ran.
func Run(m *testing.M, watched ...string) int {
	realHome, _ := os.UserHomeDir()
	watched = append(watched, Under(realHome)...)
	tmp, err := shortTemp()
	if err != nil {
		fmt.Fprintln(os.Stderr, "testguard:", err)
		return 1
	}
	defer os.RemoveAll(tmp)
	home := filepath.Join(tmp, "h")
	if err := os.Mkdir(home, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "testguard:", err)
		return 1
	}
	os.Setenv("HOME", home)
	os.Setenv("TMPDIR", tmp)
	before := Snapshot(watched...)
	code := m.Run()
	if diff := Changed(before, Snapshot(watched...)); len(diff) > 0 {
		fmt.Fprintln(os.Stderr, "testguard: the tests changed what they must not touch (credentials outside their temporary folders):")
		for _, d := range diff {
			fmt.Fprintln(os.Stderr, "  "+d)
		}
		return 1
	}
	return code
}

// entry is what a snapshot keeps of a file: its kind, size and time.
type entry struct {
	mode fs.FileMode
	size int64
	mod  int64
}

// The most entries a snapshot walks under one place.
const maxEntries = 5000

// Snapshot notes what is at the places, and below them (links are noted,
// never followed).
func Snapshot(places ...string) map[string]entry {
	out := map[string]entry{}
	for _, p := range places {
		n := 0
		_ = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if n++; n > maxEntries {
				return filepath.SkipAll
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			e := entry{mode: fi.Mode().Type()}
			if !fi.IsDir() {
				// (A folder's own time changes with what is made in it,
				// which its entries show.)
				e.size, e.mod = fi.Size(), fi.ModTime().UnixNano()
			}
			out[path] = e
			return nil
		})
	}
	return out
}

// Changed lists what differs between two snapshots.
func Changed(before, after map[string]entry) []string {
	var out []string
	for p, b := range before {
		a, ok := after[p]
		switch {
		case !ok:
			out = append(out, "removed "+p)
		case a != b:
			out = append(out, "changed "+p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, "made "+p)
		}
	}
	sort.Strings(out)
	return out
}

// shortTemp makes a new folder in the temporary one with a short name:
// tests listen on Unix sockets in their temporary folders, whose paths
// have at most 104 bytes on macOS (108 on Linux), and os.MkdirTemp's
// names took one test past that.
func shortTemp() (string, error) {
	for range 10000 {
		dir := filepath.Join(os.TempDir(), "g"+strconv.FormatUint(rand.Uint64N(1<<20), 36))
		err := os.Mkdir(dir, 0o700)
		if !errors.Is(err, fs.ErrExist) {
			return dir, err
		}
	}
	return "", errors.New("no free name for a temporary folder")
}
