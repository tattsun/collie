package mountcheck

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// ErrLink: a mount's source is a link, or is reached through one.
var ErrLink = errors.New("a link, which Collie doesn't mount")

// Open opens src, an absolute path, and says which folder or file it is.
// src itself is never a link, and neither is anything below under (an
// absolute path, "" for none), if src is there. While the file is open, no
// other folder or file gets the same ID.
func Open(src, under string) (*os.File, ID, error) {
	if !filepath.IsAbs(src) {
		return nil, ID{}, fmt.Errorf("mount %q: not an absolute path", src)
	}
	src = filepath.Clean(src)
	base, rest := filepath.Dir(src), filepath.Base(src)
	if src == "/" {
		base, rest = "/", "."
	}
	if under != "" {
		if r, err := filepath.Rel(under, src); err == nil && r != "." && r != ".." && !strings.HasPrefix(r, "../") {
			base, rest = filepath.Clean(under), r
		}
	}
	fd, err := unix.Open(base, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, ID{}, &os.PathError{Op: "open", Path: base, Err: err}
	}
	at := base
	var id ID
	for _, name := range strings.Split(rest, "/") {
		next, err := unix.Openat(fd, name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		unix.Close(fd)
		at = filepath.Join(at, name)
		if err != nil {
			return nil, ID{}, &os.PathError{Op: "open", Path: at, Err: err}
		}
		fd = next
		st, err := statx(fd, "", unix.AT_EMPTY_PATH)
		if err != nil {
			unix.Close(fd)
			return nil, ID{}, &os.PathError{Op: "stat", Path: at, Err: err}
		}
		if id = idOf(st); id.Type == unix.S_IFLNK {
			unix.Close(fd)
			return nil, ID{}, fmt.Errorf("mount %s: %w", at, ErrLink)
		}
	}
	return os.NewFile(uintptr(fd), src), id, nil
}

// check compares what is at m.Dst with what Collie opened. (Following
// links there: the image's own, on the way to the mount.)
func check(m Mount) error {
	st, err := statx(unix.AT_FDCWD, m.Dst, 0)
	if err != nil {
		return &os.PathError{Op: "stat", Path: m.Dst, Err: err}
	}
	if idOf(st) != m.ID {
		return fmt.Errorf("%s isn't what Collie checked: it changed while the container started", m.Dst)
	}
	// The mount itself, not the same folder within another one. (Kernels
	// before 5.8 don't say.)
	if st.Attributes_mask&unix.STATX_ATTR_MOUNT_ROOT != 0 && st.Attributes&unix.STATX_ATTR_MOUNT_ROOT == 0 {
		return fmt.Errorf("%s isn't a mount of its own", m.Dst)
	}
	return nil
}

func statx(fd int, path string, flags int) (*unix.Statx_t, error) {
	var st unix.Statx_t
	for {
		err := unix.Statx(fd, path, flags, unix.STATX_TYPE|unix.STATX_INO, &st)
		if err != unix.EINTR {
			return &st, err
		}
	}
}

func idOf(st *unix.Statx_t) ID {
	return ID{Dev: unix.Mkdev(st.Dev_major, st.Dev_minor), Ino: st.Ino, Type: uint32(st.Mode) & unix.S_IFMT}
}
