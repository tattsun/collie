//go:build !linux

package workfs

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// renameNoReplace renames from to to in root, unless something is at to
// already (fs.ErrExist). A name that differs only in case is the same
// file on a case-insensitive file system.
func renameNoReplace(root *os.Root, from, to string) error {
	ti, err := root.Lstat(to)
	switch {
	case err == nil:
		if fi, ferr := root.Lstat(from); ferr != nil || !os.SameFile(fi, ti) {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrExist}
		}
	case errors.Is(err, syscall.ENOTDIR):
		return ErrNotDir // (a file on the way to to, as openDir says on Linux)
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	err = root.Rename(from, to)
	if errors.Is(err, syscall.ENOTDIR) {
		return ErrNotDir
	}
	return err
}
