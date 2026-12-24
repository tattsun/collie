package workfs

import (
	"errors"
	"os"
	"path"

	"golang.org/x/sys/unix"
)

// renameNoReplace renames from to to in root, unless something is at to
// already (fs.ErrExist), whatever came there since it was checked. Both
// are renamed in their folders' file descriptors, never through a link.
func renameNoReplace(root *os.Root, from, to string) error {
	fd, err := openDir(root, path.Dir(from))
	if err != nil {
		return err
	}
	defer fd.Close()
	td, err := openDir(root, path.Dir(to))
	if err != nil {
		return err
	}
	defer td.Close()
	var rerr error
	cerr := withFd(fd, func(a int) {
		rerr = withFd(td, func(b int) {
			for {
				err = unix.Renameat2(a, path.Base(from), b, path.Base(to), unix.RENAME_NOREPLACE)
				if err != unix.EINTR {
					return
				}
			}
		})
	})
	if cerr != nil {
		return cerr
	}
	if rerr != nil {
		return rerr
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EEXIST):
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrExist}
	case errors.Is(err, unix.EINVAL):
		// A folder into itself (through a link), or a file system without
		// RENAME_NOREPLACE: then as elsewhere.
		if _, serr := root.Lstat(to); serr == nil {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrExist}
		}
		if err := root.Rename(from, to); err != nil {
			if errors.Is(err, unix.EINVAL) {
				return ErrInto
			}
			return err
		}
		return nil
	}
	return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
}
