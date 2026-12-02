//go:build unix

package ops

import "syscall"

func statfs(path string) (fsStat, error) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err != nil {
		return fsStat{}, err
	}
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return fsStat{}, err
	}
	bs := uint64(fs.Bsize)
	return fsStat{dev: uint64(st.Dev), total: uint64(fs.Blocks) * bs, free: uint64(fs.Bfree) * bs, avail: uint64(fs.Bavail) * bs}, nil
}
