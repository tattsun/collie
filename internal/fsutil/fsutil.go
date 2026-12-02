// Package fsutil writes Collie's small state files so that a crash, a
// power cut or a full disk never leaves one half-written.
package fsutil

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// WriteFile replaces path with data: it writes a temporary file next to
// it, syncs it to disk, renames it over path and syncs the directory. A
// reader sees the old content or the new, never a mix, and once it returns
// the new content survives a crash.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	return write(path, data, perm, false)
}

// WriteFileKeep is WriteFile that first keeps the current file as
// path+".1" (a hard link, so it costs no copy), for when the new content
// turns out to be wrong.
func WriteFileKeep(path string, data []byte, perm fs.FileMode) error {
	return write(path, data, perm, true)
}

// PrevPath is where WriteFileKeep keeps the previous version.
func PrevPath(path string) string { return path + ".1" }

func write(path string, data []byte, perm fs.FileMode, keep bool) error {
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	f, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(perm)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if keep {
		if err := keepPrevious(path); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return SyncDir(dir)
}

// keepPrevious links path's current content to its PrevPath (replacing
// the one before). Nothing to keep is fine.
func keepPrevious(path string) error {
	link := PrevPath(path) + ".tmp"
	_ = os.Remove(link)
	if err := os.Link(path, link); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	return os.Rename(link, PrevPath(path))
}

// SyncDir syncs a directory, making the renames and new files in it
// durable.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	return err
}
