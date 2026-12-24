package fsutil

import (
	"os"
)

// RemoveAll deletes dir and what it holds, as os.RemoveAll does, also
// where folders were made read-only (by a tool, such as Go's module
// cache, or by an agent wanting to keep them): those are made writable
// first, never through a link. Nothing there is an error.
//
// It goes down one folder at a time from the one above, open, so that a
// deep tree (an agent may make one) costs no more than its size.
func RemoveAll(dir string) error {
	err := os.RemoveAll(dir)
	if err == nil {
		return nil
	}
	fi, e := os.Lstat(dir)
	if e != nil || !fi.IsDir() {
		return err
	}
	if fi.Mode().Perm()&0o700 != 0o700 {
		_ = os.Chmod(dir, fi.Mode().Perm()|0o700)
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return err
	}
	if st, e := root.Stat("."); e == nil && os.SameFile(fi, st) {
		openUp(root)
	}
	root.Close()
	return os.RemoveAll(dir)
}

// openUp makes the folders in root, and in those below, writable and
// searchable by their owner. Only folders are followed, and each only
// when the one opened is the folder that was looked at (not a link put in
// its place meanwhile).
func openUp(root *os.Root) {
	f, err := root.Open(".")
	if err != nil {
		return
	}
	defer f.Close()
	for {
		ents, err := f.ReadDir(512)
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			fi, err := root.Lstat(e.Name())
			if err != nil || !fi.IsDir() {
				continue
			}
			if fi.Mode().Perm()&0o700 != 0o700 {
				_ = root.Chmod(e.Name(), fi.Mode().Perm()|0o700)
			}
			sub, err := root.OpenRoot(e.Name())
			if err != nil {
				continue
			}
			if st, err := sub.Stat("."); err == nil && os.SameFile(fi, st) {
				openUp(sub)
			}
			sub.Close()
		}
		if err != nil {
			return
		}
	}
}
