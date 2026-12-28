// Package backup is `collie backup`: a consistent copy of Collie's state
// files, the part of the data directory that only Collie can recreate
// (users, passkeys, projects, sessions and their timelines, settings,
// agent accounts, environment files), taken while Collie runs.
//
// It leaves out what is big and belongs to a file system backup or a disk
// snapshot (worktrees, the agents' home folders in containers, Podman's
// storage, the projects' folders) and what Collie makes again by itself
// (sockets, caches, staged updates).
package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Skipped are the parts of the data directory a backup leaves out, and why
// (shown by `collie backup`, and in docs/operations.md).
var Skipped = []struct{ Path, Why string }{
	{"worktrees/", "session worktrees (work in progress): back them up with the file system"},
	{"homes/<project>/", "the agents' home folders in containers (their conversations to resume, caches): back them up with the file system"},
	{"users/<user>/home/", "each user's Home folder: back it up with the file system, like ~/projects"},
	{"nested/", "Podman's storage inside containers"},
	{"update/staged/, update/backup/", "a downloaded update, and the copy the last update kept"},
	{"run/, toolsock/, netsock/, attach/", "sockets and temporary files"},
	{"plugin-catalog.json, probed-caps.json, opencode-providers.json, users/<user>/opencode-models/", "caches"},
}

// skip reports whether a path (relative to the data directory, with
// slashes) is left out.
func skip(rel string, d fs.DirEntry) bool {
	parts := strings.Split(rel, "/")
	top := parts[0]
	switch top {
	case "worktrees", "nested", "run", "toolsock", "netsock", "attach":
		return true
	case "plugin-catalog.json", "probed-caps.json", "opencode-providers.json":
		return len(parts) == 1
	case "homes":
		return len(parts) == 2 && d.IsDir()
	case "users":
		return len(parts) == 3 && (parts[2] == "home" || parts[2] == "opencode-models")
	case "update":
		return len(parts) == 2 && (parts[1] == "staged" || parts[1] == "backup" || parts[1] == "apply.lock")
	}
	base := parts[len(parts)-1]
	return strings.HasSuffix(base, ".lock") || strings.Contains(base, ".tmp")
}

// Run copies the state files of dataDir into a new folder in dest and
// returns that folder and how much it copied.
func Run(dataDir, dest string, now time.Time) (string, int64, error) {
	data, err := filepath.Abs(dataDir)
	if err != nil {
		return "", 0, err
	}
	if _, err := os.Stat(filepath.Join(data, "state.json")); err != nil {
		return "", 0, fmt.Errorf("%s doesn't look like Collie's data directory (no state.json): %w", data, err)
	}
	dest, err = filepath.Abs(dest)
	if err != nil {
		return "", 0, err
	}
	if rel, err := filepath.Rel(data, dest); err == nil && !strings.HasPrefix(rel, "..") {
		return "", 0, errors.New("put the backup outside the data directory")
	}
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return "", 0, err
	}
	out := filepath.Join(dest, "collie-backup-"+now.Format("20060102-150405"))
	if err := os.Mkdir(out, 0o700); err != nil {
		return "", 0, err
	}
	root, err := os.OpenRoot(data)
	if err != nil {
		return "", 0, err
	}
	defer root.Close()
	var total int64
	cp := func(rel string) error {
		n, err := copyFile(root, rel, filepath.Join(out, rel))
		total += n
		return err
	}
	// state.json first: the timelines copied after it are at least as new
	// as the sessions it lists. It is replaced whole when Collie writes it,
	// so the copy is one version of it.
	if err := cp("state.json"); err != nil {
		return out, total, err
	}
	if b, err := os.ReadFile(filepath.Join(out, "state.json")); err != nil || !json.Valid(b) {
		return out, total, errors.New("state.json is not valid JSON: Collie keeps the previous version in state.json.1; see docs/operations.md")
	}
	// auth.json under its lock, as Collie and its commands write it.
	if err := withLock(filepath.Join(data, "auth.json.lock"), func() error {
		if _, err := os.Stat(filepath.Join(data, "auth.json")); err != nil {
			return nil
		}
		return cp("auth.json")
	}); err != nil {
		return out, total, err
	}
	err = filepath.WalkDir(data, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path != data && errors.Is(err, fs.ErrPermission) {
				return nil // a container's file Collie's user can't read
			}
			return err
		}
		rel, _ := filepath.Rel(data, path)
		rel = filepath.ToSlash(rel)
		switch {
		case rel == ".":
			return nil
		case rel == "state.json", rel == "auth.json":
			return nil // done above
		case skip(rel, d):
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.IsDir():
			return os.MkdirAll(filepath.Join(out, rel), 0o700)
		case !d.Type().IsRegular():
			return nil // sockets, links
		}
		if err := cp(rel); err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) && !errors.Is(err, errNotRegular) {
			return err
		}
		return nil
	})
	return out, total, err
}

func withLock(path string, fn func() error) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}

// errNotRegular: there is no regular file there (any more).
var errNotRegular = errors.New("not a regular file")

// copyFile copies the regular file at rel in root. Agents write some of
// the folders in the data directory: no link is followed out of it or at
// the end of the path, and nothing but a file is waited for.
func copyFile(root *os.Root, rel, dst string) (int64, error) {
	in, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if fi, serr := root.Lstat(rel); serr != nil || !fi.Mode().IsRegular() {
			return 0, fmt.Errorf("%s: %w: %w", rel, errNotRegular, err)
		}
		return 0, err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return 0, err
	}
	if !fi.Mode().IsRegular() {
		return 0, fmt.Errorf("%s: %w", rel, errNotRegular)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return 0, err
	}
	o, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fi.Mode().Perm()&0o700)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(o, in)
	if err == nil {
		err = o.Sync()
	}
	if cerr := o.Close(); err == nil {
		err = cerr
	}
	return n, err
}
