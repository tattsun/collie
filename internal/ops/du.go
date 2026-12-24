package ops

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Sizer adds up the disk space files take, counting each file once even
// when it has several names (hard links). One Sizer is for one scan.
type Sizer struct {
	seen map[[2]uint64]bool
	// Partial lists the folders it couldn't read all of (files of other
	// users, such as a container's root).
	Partial []string
}

// Size is the space path takes on disk: a file's, or a folder's with
// everything in it (symbolic links are not followed). Missing is 0.
func (s *Sizer) Size(path string) int64 {
	if s.seen == nil {
		s.seen = map[[2]uint64]bool{}
	}
	var total int64
	unreadable := false
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				unreadable = true
			}
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		n, id, links := onDisk(fi)
		if links > 1 {
			if s.seen[id] {
				return nil
			}
			s.seen[id] = true
		}
		total += n
		return nil
	})
	if unreadable {
		s.Partial = append(s.Partial, path)
	}
	return total
}

// Exists reports whether path exists (without following a symbolic link).
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
