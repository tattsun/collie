package fsutil

import (
	"io/fs"
	"os"
)

// RemoveAll deletes dir and what it holds, as os.RemoveAll does, also
// where folders were made read-only (by a tool, such as Go's module
// cache, or by an agent wanting to keep them): those are made writable
// first, never through a link. Nothing there is an error.
func RemoveAll(dir string) error {
	err := os.RemoveAll(dir)
	if err == nil {
		return nil
	}
	if fi, e := os.Lstat(dir); e != nil || !fi.IsDir() {
		return err
	}
	_ = os.Chmod(dir, 0o700)
	root, e := os.OpenRoot(dir)
	if e != nil {
		return err
	}
	_ = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = root.Chmod(p, 0o700)
		}
		return nil
	})
	root.Close()
	return os.RemoveAll(dir)
}
